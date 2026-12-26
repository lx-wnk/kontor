package pairing

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const origin = "http://127.0.0.1:13120"

type browser struct {
	cookies []*http.Cookie
	token   string
}

func (b browser) request(method string) *http.Request {
	r := httptest.NewRequest(method, origin+"/api/x", nil)
	for _, c := range b.cookies {
		r.AddCookie(c)
	}
	if b.token != "" {
		r.Header.Set(TokenHeader, b.token)
	}
	return r
}

// redeem posts code as a page on origin would.
func redeem(t *testing.T, h *Handler, code string) (browser, int) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"code": code})
	r := httptest.NewRequest(http.MethodPost, origin+"/api/pairing", strings.NewReader(string(body)))
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	h.Pair(w, r)
	var out struct{ Token string }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return browser{cookies: w.Result().Cookies(), token: out.Token}, w.Code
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
	if got := gate(h, b.request(http.MethodPost)); got != http.StatusNoContent || !p.Seen() {
		t.Fatalf("gate = %d, seen = %v for a paired browser", got, p.Seen())
	}
	if !p.Redeemed(nonce) {
		t.Fatal("the CLI cannot see that its code was used")
	}
	c := b.cookies[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure || c.MaxAge < 300*24*3600 {
		t.Fatalf("cookie attributes = %+v", c)
	}
}

func TestTheGateRefusesEverythingShortOfAFullPairing(t *testing.T) {
	path, _, h := setup(t)
	code, _ := mustCode(t, path)
	b, _ := redeem(t, h, code)
	code2, _ := mustCode(t, path)
	other, _ := redeem(t, h, code2)

	forged := *b.cookies[0]
	forged.Value = "00.99999999999.deadbeef"
	extended := *b.cookies[0]
	id, rest, _ := strings.Cut(extended.Value, ".")
	_, sig, _ := strings.Cut(rest, ".")
	extended.Value = id + ".99999999999." + sig
	secret, _ := readSecret(path)

	for name, r := range map[string]*http.Request{
		"nothing":                   browser{}.request(http.MethodPost),
		"cookie only":               browser{cookies: b.cookies}.request(http.MethodPost),
		"token only":                browser{token: b.token}.request(http.MethodPost),
		"token of another pairing":  browser{cookies: b.cookies, token: other.token}.request(http.MethodPost),
		"forged cookie":             browser{cookies: []*http.Cookie{&forged}, token: b.token}.request(http.MethodPost),
		"cookie with a later end":   browser{cookies: []*http.Cookie{&extended}, token: b.token}.request(http.MethodPost),
		"code used as the token":    browser{cookies: b.cookies, token: code}.request(http.MethodPost),
		"cookie mac used as token":  browser{cookies: b.cookies, token: sig}.request(http.MethodPost),
		"pairing for another port":  func() *http.Request { r := b.request(http.MethodPost); r.Host = "127.0.0.1:9"; return r }(),
		"the secret itself, posted": browser{cookies: b.cookies, token: secret}.request(http.MethodPost),
	} {
		if got := gate(h, r); got != http.StatusUnauthorized {
			t.Errorf("%s: gate = %d, want 401", name, got)
		}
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
		"a cookie, not a code": func() string {
			b, _ := redeem(t, h, func() string { c, _ := mustCode(t, path); return c }())
			return b.cookies[0].Value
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
	path, _, h := setup(t)
	code, _ := mustCode(t, path)
	b, _ := redeem(t, h, code)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := gate(h, b.request(http.MethodPost)); got != http.StatusUnauthorized {
		t.Fatalf("gate = %d without a secret file", got)
	}
	if _, err := EnsureSecret(path); err != nil {
		t.Fatal(err)
	}
	if got := gate(h, b.request(http.MethodPost)); got != http.StatusUnauthorized {
		t.Fatalf("gate = %d after the secret was replaced", got)
	}
}

func TestAPairingExpires(t *testing.T) {
	path, p, h := setup(t)
	code, _ := mustCode(t, path)
	b, _ := redeem(t, h, code)
	p.now = func() time.Time { return time.Now().Add(pairingTTL + time.Second) }
	if got := gate(h, b.request(http.MethodPost)); got != http.StatusUnauthorized {
		t.Fatalf("gate = %d a year later", got)
	}
}

func TestALoginNeedsNoPairing(t *testing.T) {
	if got := gate(NewHandler(nil, true), browser{}.request(http.MethodPost)); got != http.StatusNoContent {
		t.Fatalf("gate = %d with a login", got)
	}
	if got := gate(NewHandler(nil, false), browser{}.request(http.MethodPost)); got != http.StatusUnauthorized {
		t.Fatalf("gate = %d without a login and without a pairer", got)
	}
}

func TestTheCookieIsSecureOverHTTPS(t *testing.T) {
	path, p, _ := setup(t)
	code, _ := mustCode(t, path)
	r := httptest.NewRequest(http.MethodPost, "http://kontor.example/api/pairing", nil)
	r.Header.Set("Origin", "https://kontor.example")
	c, _, err := p.pair(r, code)
	if err != nil || !c.Secure {
		t.Fatalf("cookie = %+v, err = %v", c, err)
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
	if b, status := redeem(t, h, code); status != http.StatusUnauthorized || len(b.cookies) != 0 {
		t.Fatalf("redeem = %d, cookies %v", status, b.cookies)
	}
}
