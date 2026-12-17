package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"0.2.0", "0.1.0", true},
		{"v0.1.10", "0.1.9", true},
		{"0.1.0", "0.1.0", false},
		{"0.1.0", "0.2.0", false},
		{"1.0.0", "dev", false},
		{"0.2.0-rc.1", "0.1.0", false},
	} {
		if got := newer(tc.latest, tc.current); got != tc.want {
			t.Errorf("newer(%q, %q) = %v", tc.latest, tc.current, got)
		}
	}
}

func archiveWith(t *testing.T, binary string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range map[string]string{"README.md": "readme", "kontor": binary} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

// fakeGitHub serves a release whose checksums.txt names sum for the archive.
func fakeGitHub(t *testing.T, archive []byte, sum string) *httptest.Server {
	name := fmt.Sprintf("kontor_0.2.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.2.0", "body": "### Added\n- things", "html_url": "https://example.invalid/r",
				"assets": []map[string]string{
					{"name": name, "browser_download_url": srv.URL + "/a"},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/sums"},
				},
			})
		case "/a":
			_, _ = w.Write(archive)
		case "/sums":
			fmt.Fprintf(w, "%s  %s\n%s  other.tar.gz\n", sum, name, strings.Repeat("0", 64))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func checkerFor(t *testing.T, srv *httptest.Server) (*Checker, string) {
	exe := filepath.Join(t.TempDir(), "kontor")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Checker{current: "0.1.0", client: srv.Client(), url: srv.URL + "/latest", exe: exe, now: time.Now}, exe
}

func TestStatusThenApplyReplacesTheBinary(t *testing.T) {
	archive := archiveWith(t, "new binary")
	h := sha256.Sum256(archive)
	c, exe := checkerFor(t, fakeGitHub(t, archive, hex.EncodeToString(h[:])))

	s := c.Status(context.Background(), false)
	if !s.Available || s.Latest.Version != "0.2.0" || s.Method != MethodSelf || !strings.Contains(s.Latest.Notes, "Added") {
		t.Fatalf("status = %+v", s)
	}
	v, err := c.Apply(context.Background())
	if err != nil || v != "0.2.0" {
		t.Fatalf("apply: %q %v", v, err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new binary" {
		t.Fatalf("binary = %q", got)
	}
}

func TestApplyRefusesAnArchiveThatDoesNotMatchItsChecksum(t *testing.T) {
	c, exe := checkerFor(t, fakeGitHub(t, archiveWith(t, "tampered"), strings.Repeat("a", 64)))
	c.Status(context.Background(), false)
	if _, err := c.Apply(context.Background()); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Fatalf("binary was touched: %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(exe))
	if len(entries) != 1 {
		t.Fatalf("leftovers: %v", entries)
	}
}

func TestOnlyTheInstallerBinaryUpdatesItself(t *testing.T) {
	c := &Checker{current: "0.1.0", exe: "/opt/homebrew/Caskroom/kontor/0.1.0/kontor"}
	if m, cmd := c.method(); m != MethodHomebrew || !strings.HasPrefix(cmd, "brew upgrade") {
		t.Fatalf("homebrew: %s %q", m, cmd)
	}
	c.exe = "/Applications/Kontor.app/Contents/MacOS/kontor"
	if m, _ := c.method(); m != MethodManual {
		t.Fatalf("desktop: %s", m)
	}
	c.docker = true
	if m, _ := c.method(); m != MethodDocker {
		t.Fatalf("docker: %s", m)
	}
	if _, err := c.Apply(context.Background()); err != ErrNotApplicable {
		t.Fatalf("apply on docker: %v", err)
	}
}

func TestDisabledChecksAskNothingUntilForced(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"tag_name":"v0.1.0"}`))
	}))
	t.Cleanup(srv.Close)
	c, _ := checkerFor(t, srv)
	c.enabled = func() bool { return false }
	if s := c.Status(context.Background(), false); calls != 0 || s.Enabled || s.CheckedAt != "" {
		t.Fatalf("disabled check called GitHub: calls=%d %+v", calls, s)
	}
	if s := c.Status(context.Background(), true); calls != 1 || s.Available {
		t.Fatalf("forced: calls=%d %+v", calls, s)
	}
	dev, _ := checkerFor(t, srv)
	dev.current = "dev"
	if dev.Status(context.Background(), false); calls != 1 {
		t.Fatalf("a source build asked GitHub on its own: calls=%d", calls)
	}
}
