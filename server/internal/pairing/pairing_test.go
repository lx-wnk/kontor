package pairing

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const origin = "http://127.0.0.1:13120"

const respondPath = "/api/hooks/permission/respond"

// browser does what usePairing.ts does.
type browser struct{ pairing, key string }

// prove returns the header for one request, given the nonce a server named.
func (b browser) prove(nonce, method, path, body string) string {
	return b.pairing + "." + mac(b.key, "proof", nonce+"\n"+method+" "+path+"\n"+body)
}

func respond(proof, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, origin+respondPath, strings.NewReader(body))
	r.Header.Set(ProofHeader, proof)
	return r
}

const allowX = `{"id":"x","decision":"allow"}`

func (b browser) allow(p *Pairer) *http.Request {
	return respond(b.prove(p.Nonce(), http.MethodPost, respondPath, allowX), allowX)
}

// redeem posts code as a page on origin would.
func redeem(t *testing.T, h *Handler, code string) (browser, int) {
	t.Helper()
	return redeemAt(t, h, origin, code)
}

func redeemAt(t *testing.T, h *Handler, origin, code string) (browser, int) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"code": code})
	w := httptest.NewRecorder()
	h.Pair(w, httptest.NewRequest(http.MethodPost, origin+"/api/pairing", strings.NewReader(string(body))))
	var out struct{ Pairing, Key string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return browser{out.Pairing, out.Key}, w.Code
}

func gate(h *Handler, r *http.Request) int {
	w := httptest.NewRecorder()
	h.Require(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(w, r)
	return w.Code
}

func setup(t *testing.T) (path string, p *Pairer, h *Handler) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "cfg", "secret")
	p = New(path, "13120")
	return path, p, NewHandler(p, false)
}

func mustCode(t *testing.T, path string) (code, nonce string) {
	t.Helper()
	code, nonce, err := NewCode(path, "13120")
	if err != nil {
		t.Fatal(err)
	}
	return code, nonce
}

func TestAPairedBrowserPassesTheGate(t *testing.T) {
	path, p, h := setup(t)
	code, nonce := mustCode(t, path)
	if p.Redeemed(nonce) {
		t.Fatal("redeemed before anyone used the code")
	}
	b, status := redeem(t, h, code)
	if status != http.StatusOK {
		t.Fatalf("redeem = %d", status)
	}
	if p.Seen() {
		t.Fatal("a paired browser was seen before one sent a request")
	}
	var got string
	w := httptest.NewRecorder()
	h.Require(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = string(body)
	})).ServeHTTP(w, b.allow(p))
	if got != allowX || !p.Seen() {
		t.Fatalf("status = %d, body = %q, seen = %v for a paired browser", w.Code, got, p.Seen())
	}
	if !p.Redeemed(nonce) {
		t.Fatal("the CLI cannot see that its code was used")
	}
}

func TestTheGateRefusesEverythingShortOfAProof(t *testing.T) {
	path, p, h := setup(t)
	code, _ := mustCode(t, path)
	b, _ := redeem(t, h, code)
	code2, _ := mustCode(t, path)
	other, _ := redeem(t, h, code2)
	secret, _ := readSecret(path)

	id, rest, _ := strings.Cut(b.pairing, ".")
	_, port, _ := strings.Cut(rest, ".")
	later := browser{id + ".99999999999." + port, b.key}
	// What a page of another Kontor of this user, on port 9, holds.
	elsewhere := browser{pairing: id + ".99999999999.9"}
	elsewhere.key = mac(secret, "page", elsewhere.pairing)
	deny := `{"id":"x","decision":"deny"}`
	other2 := `{"id":"y","decision":"allow"}`
	nonce := p.Nonce()

	for name, r := range map[string]*http.Request{
		"nothing":                       respond("", allowX),
		"the pairing without a proof":   respond(b.pairing, allowX),
		"the pairing and its key":       respond(b.pairing+"."+b.key, allowX),
		"the key of another pairing":    respond(browser{b.pairing, other.key}.prove(nonce, "POST", respondPath, allowX), allowX),
		"a later end":                   respond(later.prove(nonce, "POST", respondPath, allowX), allowX),
		"the pairing of another Kontor": respond(elsewhere.prove(nonce, "POST", respondPath, allowX), allowX),
		"the nonce of another run":      respond(b.prove(New(path, "13120").Nonce(), "POST", respondPath, allowX), allowX),
		"no nonce":                      respond(b.prove("", "POST", respondPath, allowX), allowX),
		"the proof of a deny":           respond(b.prove(nonce, "POST", respondPath, deny), allowX),
		"the proof for another request": respond(b.prove(nonce, "POST", respondPath, other2), allowX),
		"the proof for another route":   respond(b.prove(nonce, "POST", "/api/capabilities/decisions/respond", allowX), allowX),
		"the proof of a status request": respond(b.prove(nonce, "GET", "/api/pairing", ""), allowX),
		"the secret as the key":         respond(browser{b.pairing, secret}.prove(nonce, "POST", respondPath, allowX), allowX),
	} {
		if got := gate(h, r); got != http.StatusUnauthorized {
			t.Errorf("%s: gate = %d, want 401", name, got)
		}
	}
	if p.Seen() {
		t.Error("a refused request counts as a paired browser")
	}
}

// Whoever holds Kontor's port while Kontor is down can choose the nonce and
// record what an open page sends. None of it may work once Kontor is back.
func TestWhatAPortSquatterRecordsIsWorthless(t *testing.T) {
	path, p, h := setup(t)
	code, _ := mustCode(t, path)
	b, _ := redeem(t, h, code)
	recorded := []string{
		b.prove(p.Nonce(), "GET", "/api/pairing", ""),
		b.prove(p.Nonce(), "POST", respondPath, allowX), // of the run before
		b.prove("chosen by the squatter", "POST", respondPath, allowX),
	}
	back := NewHandler(New(path, "13120"), false)
	for _, proof := range recorded {
		if got := gate(back, respond(proof, allowX)); got != http.StatusUnauthorized {
			t.Errorf("gate = %d for %s", got, proof)
		}
		r := httptest.NewRequest(http.MethodGet, origin+"/api/pairing", nil)
		r.Header.Set(ProofHeader, proof)
		w := httptest.NewRecorder()
		back.Status(w, r)
		if !strings.Contains(w.Body.String(), `"paired":false`) {
			t.Errorf("status = %s for %s", w.Body, proof)
		}
	}
}

func TestLocalhostIsNeverPaired(t *testing.T) {
	path, p, h := setup(t)
	code, _ := mustCode(t, path)
	for _, host := range []string{"http://localhost:13120", "http://LOCALHOST:13120", "http://localhost"} {
		if b, status := redeemAt(t, h, host, code); status != http.StatusUnauthorized || b.key != "" {
			t.Errorf("%s: redeem = %d", host, status)
		}
	}
	b, status := redeem(t, h, code)
	if status != http.StatusOK {
		t.Fatalf("the refused attempts used the code up: %d", status)
	}
	r := b.allow(p)
	r.Host = "localhost:13120"
	if got := gate(h, r); got != http.StatusUnauthorized {
		t.Errorf("gate = %d under localhost", got)
	}
}

func TestCodesAreRefused(t *testing.T) {
	path, p, h := setup(t)

	used, _ := mustCode(t, path)
	if _, status := redeem(t, h, used); status != http.StatusOK {
		t.Fatalf("first use = %d", status)
	}
	foreign, _ := mustCode(t, filepath.Join(t.TempDir(), "other-instance"))
	expired, _ := mustCode(t, path)
	fresh, _ := mustCode(t, path)

	for name, code := range map[string]string{
		"used twice":            used,
		"another secret":        foreign,
		"empty":                 "",
		"tampered":              fresh[:len(fresh)-1] + "x",
		"without its signature": fresh[:strings.LastIndexByte(fresh, '.')],
		"a pairing, not a code": func() string {
			c, _ := mustCode(t, path)
			b, _ := redeem(t, h, c)
			return b.pairing + "." + b.key
		}(),
	} {
		if _, status := redeem(t, h, code); status != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, status)
		}
	}

	p.now = func() time.Time { return time.Now().Add(CodeTTL) }
	if _, status := redeem(t, h, expired); status != http.StatusUnauthorized {
		t.Errorf("expired: %d, want 401", status)
	}

	// A restarted server has forgotten which codes were used.
	p.now = time.Now
	time.Sleep(2 * time.Millisecond)
	restarted := NewHandler(New(path, "13120"), false)
	if _, status := redeem(t, restarted, used); status != http.StatusUnauthorized {
		t.Errorf("used before the restart: %d, want 401", status)
	}
}

func TestReplacingOrDeletingTheSecretEndsEveryPairing(t *testing.T) {
	path, p, h := setup(t)
	code, _ := mustCode(t, path)
	b, _ := redeem(t, h, code)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := gate(h, b.allow(p)); got != http.StatusUnauthorized {
		t.Fatalf("gate = %d without a secret file", got)
	}
	if _, err := EnsureSecret(path); err != nil {
		t.Fatal(err)
	}
	if got := gate(h, b.allow(p)); got != http.StatusUnauthorized {
		t.Fatalf("gate = %d after the secret was replaced", got)
	}
}

func TestAPairingExpires(t *testing.T) {
	path, p, h := setup(t)
	code, _ := mustCode(t, path)
	b, _ := redeem(t, h, code)
	p.now = func() time.Time { return time.Now().Add(pairingTTL + time.Second) }
	if got := gate(h, b.allow(p)); got != http.StatusUnauthorized {
		t.Fatalf("gate = %d a year later", got)
	}
}

func TestALoginNeedsNoPairing(t *testing.T) {
	if got := gate(NewHandler(nil, true), respond("", allowX)); got != http.StatusNoContent {
		t.Fatalf("gate = %d with a login", got)
	}
	if got := gate(NewHandler(nil, false), respond("", allowX)); got != http.StatusUnauthorized {
		t.Fatalf("gate = %d without a login and without a pairer", got)
	}
}

func TestEnsureSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg", "secret")
	first, err := EnsureSecret(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := EnsureSecret(path)
	if err != nil || second != first {
		t.Fatalf("second call = %q, %v; want the same secret", second, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v; want 0600", info.Mode(), err)
	}
	// A file cut short by a full disk must not lock the user out.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := EnsureSecret(path); err != nil || len(s) != 64 {
		t.Fatalf("after truncation: %q, %v", s, err)
	}
}

// A program waiting on a port the user opened by mistake gets a valid code. It
// must be worth nothing at the real Kontor.
func TestACodeForAnotherPortIsRefused(t *testing.T) {
	path, _, h := setup(t)
	code, _, err := NewCode(path, "4444")
	if err != nil {
		t.Fatal(err)
	}
	if b, status := redeem(t, h, code); status != http.StatusUnauthorized || b.key != "" {
		t.Fatalf("redeem = %d", status)
	}
}

func TestRecognizeMarksOnlyAPairedBrowser(t *testing.T) {
	path, p, h := setup(t)
	code, _ := mustCode(t, path)
	b, _ := redeem(t, h, code)
	recognized := func(h *Handler, r *http.Request) (confirmed bool, body string) {
		h.Recognize(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			confirmed, body = Confirmed(r.Context()), string(raw)
		})).ServeHTTP(httptest.NewRecorder(), r)
		return confirmed, body
	}
	for name, tc := range map[string]struct {
		h    *Handler
		r    *http.Request
		want bool
	}{
		"a proof":              {h, b.allow(p), true},
		"nothing":              {h, respond("", allowX), false},
		"another body's proof": {h, respond(b.prove(p.Nonce(), "POST", respondPath, "{}"), allowX), false},
		"a login":              {NewHandler(p, true), respond("", allowX), true},
	} {
		if got, body := recognized(tc.h, tc.r); got != tc.want || body != allowX {
			t.Errorf("%s: confirmed = %v, body = %q", name, got, body)
		}
	}
}
