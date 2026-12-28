package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func anyAddress(net.IP) error { return nil }

func webhookTo(url, secret string, allow func(net.IP) error) *Webhook {
	h := NewWebhook("http://127.0.0.1:13120", func() string { return url }, func(context.Context) (string, error) { return secret, nil })
	h.client = webhookClient(allow)
	return h
}

func TestWebhookPostsASignedMessage(t *testing.T) {
	var body []byte
	var header http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		header = r.Header
	}))
	defer srv.Close()

	m := Message{Event: EventTaskFailed, Key: "failed:a", Title: "Task failed", Body: "Ship <!channel> & rest"}
	require.NoError(t, webhookTo(srv.URL, "s3cret", anyAddress).Send(t.Context(), m))

	var got map[string]string
	require.NoError(t, json.Unmarshal(body, &got))
	assert.Equal(t, map[string]string{
		"event": "task_failed", "title": "Task failed", "message": "Ship <!channel> & rest",
		"text": "Task failed\nShip &lt;!channel&gt; &amp; rest", "url": "http://127.0.0.1:13120/?open=failed%3Aa",
	}, got)
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(body)
	assert.Equal(t, "sha256="+hex.EncodeToString(mac.Sum(nil)), header.Get(SignatureHeader))
	assert.Equal(t, "application/json", header.Get("Content-Type"))

	require.NoError(t, webhookTo(srv.URL, "", anyAddress).Send(t.Context(), m))
	assert.Empty(t, header.Get(SignatureHeader))
}

func TestWebhookRefusesAnAddressThatTurnedPrivate(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()

	// What a rebound name looks like at dial time: the URL was saved, the name now points here.
	url := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/token-in-path"
	err := webhookTo(url, "", publicAddress).Send(t.Context(), Message{})
	require.ErrorIs(t, err, errNotPublic)
	assert.NotContains(t, err.Error(), "token-in-path", "a webhook URL is often a credential")
	assert.Zero(t, hits.Load())
}

func TestWebhookDoesNotFollowARedirect(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer target.Close()
	srv := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
	defer srv.Close()

	assert.ErrorContains(t, webhookTo(srv.URL, "", anyAddress).Send(t.Context(), Message{}), "HTTP 307")
	assert.Zero(t, hits.Load())
}

func TestWebhookTriesOnceMoreWhenThatCanHelp(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []int
		wantErr  string
		wantHits int32
	}{
		{"down once", []int{503, 200}, "", 2},
		{"down twice", []int{503, 502, 200}, "HTTP 502", 2},
		{"rejected", []int{404, 200}, "HTTP 404", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statuses[hits.Add(1)-1])
			}))
			defer srv.Close()
			err := webhookTo(srv.URL, "", anyAddress).Send(t.Context(), Message{})
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
			assert.Equal(t, tc.wantHits, hits.Load())
		})
	}
}

func TestPublicAddress(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1", "10.1.2.3", "192.168.1.1", "169.254.169.254", "fe80::1", "fc00::1", "100.64.0.1", "0.0.0.0", "224.0.0.1", "::ffff:127.0.0.1", "::ffff:100.64.0.1", "not an address",
		"0.1.2.3", "192.0.0.8", "192.0.2.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "240.0.0.1", "255.255.255.255",
		"64:ff9b::a00:1", "64:ff9b:1::1", "2002:a00:1::1", "2002:5db8:d822::1", "2001::1", "2001:db8::1", "100::1", "::127.0.0.1", "ff02::1", "fec0::1"} {
		assert.Error(t, publicAddress(net.ParseIP(ip)), ip)
	}
	for _, ip := range []string{"93.184.216.34", "2606:2800:220:1::1", "2001:4860:4860::8888", "64:ff9b::5db8:d822", "::ffff:93.184.216.34"} {
		assert.NoError(t, publicAddress(net.ParseIP(ip)), ip)
	}
}

func TestCheckWebhookURL(t *testing.T) {
	assert.NoError(t, CheckWebhookURL(t.Context(), ""))
	assert.NoError(t, CheckWebhookURL(t.Context(), "https://93.184.216.34/hook"))
	for _, raw := range []string{"ftp://93.184.216.34/", "hooks.example.com", "https://", "http://localhost:9/", "http://127.0.0.1/", "http://[::1]/", "http://10.0.0.1/"} {
		assert.Error(t, CheckWebhookURL(t.Context(), raw), raw)
	}
}
