package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/server/internal/httputil"
)

const (
	webhookTimeout    = 10 * time.Second
	webhookRetryDelay = 2 * time.Second
	// SignatureHeader carries "sha256=<hex HMAC-SHA256 of the body>" when a secret is set.
	SignatureHeader = "X-Kontor-Signature"
)

// notPublic lists what the IANA special-purpose registries reserve; of IPv6 only
// 2000::/3 is handed out at all.
var notPublic = prefixes("0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3",
	"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20")

var (
	publicIPv6 = netip.MustParsePrefix("2000::/3")
	// nat64 is how an IPv6-only network reaches IPv4; the last four bytes are the real address.
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
)

var errNotPublic = errors.New("the address is private, local or reserved")

func prefixes(all ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(all))
	for i, p := range all {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}

func publicAddress(ip net.IP) error {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return errNotPublic
	}
	addr = addr.Unmap()
	if nat64.Contains(addr) {
		b := addr.As16()
		addr = netip.AddrFrom4([4]byte(b[12:]))
	}
	if (addr.Is6() && !publicIPv6.Contains(addr)) ||
		slices.ContainsFunc(notPublic, func(p netip.Prefix) bool { return p.Contains(addr) }) {
		return errNotPublic
	}
	return nil
}

// CheckWebhookURL rejects a URL whose host does not resolve to public addresses
// only. It gives an answer while the user types; the check that protects is the
// one on the address dialled.
func CheckWebhookURL(ctx context.Context, raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return errors.New("webhook URL: must start with https:// or http:// and name a host")
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil {
		return fmt.Errorf("webhook URL: the host %s was not found", u.Hostname())
	}
	for _, a := range addrs {
		if err := publicAddress(a.IP); err != nil {
			return fmt.Errorf("webhook URL: %w", err)
		}
	}
	return nil
}

// Webhook posts notifications to one URL.
type Webhook struct {
	URL    func() string
	Secret func(ctx context.Context) (string, error)
	// Origin is where a reader of the message opens Kontor.
	Origin string
	client *http.Client
}

// NewWebhook builds a Webhook that only ever connects to public addresses.
func NewWebhook(origin string, url func() string, secret func(ctx context.Context) (string, error)) *Webhook {
	return &Webhook{URL: url, Secret: secret, Origin: origin, client: webhookClient(publicAddress)}
}

// webhookClient connects only to addresses allow accepts. The check sits on the
// address being dialled, so a name that resolves differently after the save, or
// between a lookup and the connection, does not get past it. No proxy: it would
// do the lookup out of reach of the check.
func webhookClient(allow func(net.IP) error) *http.Client {
	dialer := &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		return allow(net.ParseIP(host))
	}}
	return &http.Client{
		Timeout:       webhookTimeout,
		Transport:     &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// escapeMarkup keeps a name an agent chose from being read as Slack markup
// (<!channel>, <@user>, links) or as tags in a desktop notification.
var escapeMarkup = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// Send posts m, with one retry when trying again can help.
func (h *Webhook) Send(ctx context.Context, m Message) error {
	target := h.URL()
	if target == "" {
		return errors.New("no webhook URL is saved")
	}
	secret, err := h.Secret(ctx)
	if err != nil {
		return fmt.Errorf("the signing secret cannot be read: %w", err) // never send unsigned instead
	}
	body, err := json.Marshal(map[string]string{
		"event":   m.Event,
		"title":   m.Title,
		"message": m.Body,
		"text":    escapeMarkup.Replace(m.Title + "\n" + m.Body),
		"url":     h.Origin + m.Path(),
	})
	if err != nil {
		return err
	}
	again, err := h.post(ctx, target, secret, body)
	if !again {
		return err
	}
	select {
	case <-ctx.Done():
		return err
	case <-time.After(webhookRetryDelay):
	}
	_, err = h.post(ctx, target, secret, body)
	return err
}

// post reports whether another try can succeed where this one failed.
func (h *Webhook) post(ctx context.Context, target, secret string, body []byte) (again bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return false, errors.New("the webhook URL is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Kontor")
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		req.Header.Set(SignatureHeader, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := h.client.Do(req)
	if err != nil {
		// A webhook URL is often a credential, and url.Error repeats it.
		if ue := (*url.Error)(nil); errors.As(err, &ue) {
			err = ue.Err
		}
		return !errors.Is(err, errNotPublic), err
	}
	defer resp.Body.Close() //nolint:errcheck
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch {
	case httputil.Is2xx(resp.StatusCode):
		return false, nil
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return false, fmt.Errorf("the webhook answered with a redirect (HTTP %d), which Kontor does not follow", resp.StatusCode)
	default:
		return resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests, fmt.Errorf("the webhook answered HTTP %d", resp.StatusCode)
	}
}
