package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/pairing"
)

// startKontor serves the real pairing handler and returns an opener for it.
func startKontor(t *testing.T) opener {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	secret, err := pairing.SecretPath()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(nil)
	_, port, _ := strings.Cut(srv.Listener.Addr().String(), ":")
	h := pairing.NewHandler(pairing.New(secret, port), false)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/pairing", h.Status)
	mux.HandleFunc("POST /api/pairing", h.Pair)
	srv.Config.Handler = mux
	srv.Start()
	t.Cleanup(srv.Close)
	return opener{base: srv.URL, secret: secret}
}

// redeem does what the page behind link does.
func redeem(t *testing.T, base, link string) int {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"code": strings.TrimPrefix(u.Fragment, "pair=")})
	resp, err := http.Post(base+"/api/pairing", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestOpenPairsTheBrowserWithoutShowingTheCode(t *testing.T) {
	o := startKontor(t)
	var page string
	o.launch = func(target string) error {
		page = target
		if strings.Contains(target, "pair=") {
			t.Errorf("the code is on the command line: %s", target)
		}
		info, err := os.Stat(target)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("redirect page: %v, %v", info, err)
		}
		html, _ := os.ReadFile(target)
		var link string
		m := regexp.MustCompile(`replace\((".*")\)`).FindSubmatch(html)
		if m == nil || json.Unmarshal(m[1], &link) != nil {
			t.Fatalf("no redirect in %s", html)
		}
		if got := redeem(t, o.base, link); got != http.StatusOK {
			t.Errorf("redeem = %d", got)
		}
		return nil
	}
	if err := o.open(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(page); !os.IsNotExist(err) {
		t.Fatalf("the page with the code was left behind: %v", err)
	}
}

func TestPrintedLinkWorksOnce(t *testing.T) {
	o := startKontor(t)
	link, err := o.link()
	if err != nil {
		t.Fatal(err)
	}
	if first, second := redeem(t, o.base, link), redeem(t, o.base, link); first != http.StatusOK || second != http.StatusUnauthorized {
		t.Fatalf("redeem = %d, then %d", first, second)
	}
}

func TestOpenSaysWhatIsWrong(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	serve := func(status int, body string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	gone := httptest.NewServer(nil)
	gone.Close()

	for name, tc := range map[string]struct{ base, want string }{
		"not running":     {gone.URL, "kontor serve"},
		"an older Kontor": {serve(http.StatusOK, "<!DOCTYPE html>"), "restart it"},
	} {
		launched := false
		o := opener{base: tc.base, secret: filepath.Join(home, "secret"), launch: func(string) error { launched = true; return nil }}
		if err := o.open(context.Background()); err == nil || !strings.Contains(err.Error(), tc.want) || launched {
			t.Errorf("%s: err = %v, launched = %v", name, err, launched)
		}
	}

	var target string
	o := opener{base: serve(http.StatusUnauthorized, "{}"), launch: func(s string) error { target = s; return nil }}
	if err := o.open(context.Background()); err != nil || target != o.base {
		t.Errorf("with a login: opened %q, %v, want the plain address", target, err)
	}
}

// A browser may try [::1] first for localhost, where another program can listen
// and would get the code.
func TestTheLinkNeverNamesLocalhost(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cmd := newOpenCmd(&CLIConfig{Host: "http://localhost:4000/"})
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--print"})
	if err := cmd.Execute(); err != nil || !strings.HasPrefix(out.String(), "http://127.0.0.1:4000/#pair=") {
		t.Fatalf("link = %q, %v", out.String(), err)
	}
}

func TestCtrlCLeavesNoPageBehind(t *testing.T) {
	o := startKontor(t)
	ctx, cancel := context.WithCancel(context.Background())
	var page string
	o.launch = func(target string) error { page = target; cancel(); return nil }
	if err := o.open(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(page); page == "" || !os.IsNotExist(err) {
		t.Fatalf("%q was left behind: %v", page, err)
	}
}

func TestOpenCommand(t *testing.T) {
	for addr, want := range map[string]string{
		"127.0.0.1:13120": "kontor open",
		"0.0.0.0:13120":   "kontor open",
		"[::]:4000":       "kontor open --url http://127.0.0.1:4000",
		"localhost:13120": "kontor open",
		"localhost:4000":  "kontor open --url http://127.0.0.1:4000",
	} {
		if got := OpenCommand(addr); got != want {
			t.Errorf("OpenCommand(%q) = %q, want %q", addr, got, want)
		}
	}
}
