package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
		{"0.4.0-rc.1", "0.3.0", true},
		{"0.4.0", "0.4.0-rc.1", true},
		{"0.4.0-rc.2", "0.4.0-rc.1", true},
		{"0.4.0-rc.10", "0.4.0-rc.2", true}, // numeric identifiers compare as numbers
		{"0.4.0-rc.1", "0.4.0", false},
		{"0.4.0-rc.1", "0.4.0-rc.1", false},
		{"0.3.0", "0.4.0-rc.1", false},              // a release candidate is never offered an older stable release
		{"1.0.0-alpha.beta", "1.0.0-alpha.1", true}, // alphanumeric ranks above numeric
		{"1.0.0-alpha.1", "1.0.0-alpha", true},      // more identifiers rank higher
		{"1.0.0-beta", "1.0.0-alpha.beta", true},    // compared as ASCII
		{"0.5.0", "0.4.0+build.1", false},           // build metadata is not a version
		{"0.5.0+build.1", "0.4.0", false},
		{"0.5.0-", "0.4.0", false},
		{"0.5.0-rc..1", "0.4.0", false},
		{"0.5.0-rc.01", "0.4.0", false}, // leading zero in a numeric identifier
		{"0.5.0-rc_1", "0.4.0", false},
		{"0.5.0", "0.4.0-dev", true},
		{"0.5.0", "+0.4.0", false},
		// a source build stamped by git describe is not a version
		{"0.3.0", "v0.3.0-5-g49da219f", false},
		{"0.3.0", "v0.3.0-5-g49da219f-dirty", false},
		{"0.3.0", "0.3.0-dirty", false},
		{"0.4.0-rc.2", "0.4.0-rc.1-3-gabc1234", false},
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
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	return &Checker{current: "0.1.0", client: srv.Client(), url: srv.URL + "/latest", listURL: srv.URL + "/releases", exe: exe, now: time.Now}, exe
}

// applyNow runs an update to its end and returns what became of it: nil when
// it was cancelled.
func applyNow(t *testing.T, c *Checker) *Progress {
	t.Helper()
	if err := c.Start(func(context.Context) error { return nil }); err != nil {
		t.Fatalf("start: %v", err)
	}
	<-c.finished
	return c.currentProgress()
}

func wantFailed(t *testing.T, p *Progress, text string) {
	t.Helper()
	if p == nil || p.State != StateFailed || !strings.Contains(p.Error, text) {
		t.Fatalf("progress = %+v, want failed with %q", p, text)
	}
}

func TestStatusThenApplyReplacesTheBinary(t *testing.T) {
	archive := archiveWith(t, "new binary")
	h := sha256.Sum256(archive)
	c, exe := checkerFor(t, fakeGitHub(t, archive, hex.EncodeToString(h[:])))

	s := c.Status(context.Background(), false)
	if !s.Available || s.Latest.Version != "0.2.0" || s.Method != MethodSelf || !strings.Contains(s.Latest.Notes, "Added") {
		t.Fatalf("status = %+v", s)
	}
	p := applyNow(t, c)
	if p.State != StateRestarting || p.Version != "0.2.0" || p.Done != int64(len(archive)) || p.Total != p.Done {
		t.Fatalf("progress = %+v", p)
	}
	if err := c.Start(nil); err != ErrRunning {
		t.Fatalf("a second update while the first restarts: %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new binary" {
		t.Fatalf("binary = %q", got)
	}
}

func TestApplyRefusesAnArchiveThatDoesNotMatchItsChecksum(t *testing.T) {
	c, exe := checkerFor(t, fakeGitHub(t, archiveWith(t, "tampered"), strings.Repeat("a", 64)))
	c.Status(context.Background(), false)
	wantFailed(t, applyNow(t, c), "sha256")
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
	if m, cmd := c.method(nil); m != MethodHomebrew || !strings.HasPrefix(cmd, "brew upgrade") {
		t.Fatalf("homebrew: %s %q", m, cmd)
	}
	c.exe = "/src/bin/kontor-desktop"
	if m, _ := c.method(nil); m != MethodManual {
		t.Fatalf("source build: %s", m)
	}
	c.docker = true
	if m, cmd := c.method(nil); m != MethodDocker || cmd != "docker pull ghcr.io/lx-wnk/kontor:latest" {
		t.Fatalf("docker: %s %q", m, cmd)
	}
	if _, cmd := c.method(&Release{Version: "0.4.0-rc.1", Prerelease: true}); cmd != "docker pull ghcr.io/lx-wnk/kontor:0.4.0-rc.1" {
		t.Fatalf("docker, release candidate: %q", cmd)
	}
	if err := c.Start(nil); err != ErrNotApplicable {
		t.Fatalf("apply on docker: %v", err)
	}
}

func TestDisabledChecksAskNothingUntilForced(t *testing.T) {
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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

// channels serves releases/latest (stable 0.3.0) and a release list holding a
// draft, a tag that is not a version, the stable release and two candidates.
func channels(t *testing.T, list string) (*httptest.Server, *[]string) {
	var calls []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v0.3.0","prerelease":false}`))
		case "/releases":
			_, _ = w.Write([]byte(list))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

const candidates = `[
	{"tag_name":"v0.5.0","draft":true},
	{"tag_name":"nightly","prerelease":true},
	{"tag_name":"v0.4.0-rc.2","prerelease":true,"body":"rc2 notes"},
	{"tag_name":"v0.4.0-rc.10","prerelease":true,"body":"rc10 notes"},
	{"tag_name":"v0.3.0"}
]`

func TestBetaChannelOffersTheHighestReleaseCandidate(t *testing.T) {
	srv, calls := channels(t, candidates)
	c, _ := checkerFor(t, srv)
	c.current = "0.3.0"
	c.prerelease = func() bool { return true }
	s := c.Status(context.Background(), false)
	if !s.Available || s.Latest.Version != "0.4.0-rc.10" || !s.Latest.Prerelease || s.Latest.Notes != "rc10 notes" {
		t.Fatalf("status = %+v latest=%+v", s, s.Latest)
	}
	if len(*calls) != 1 || (*calls)[0] != "/releases" {
		t.Fatalf("calls = %v", *calls)
	}
}

func TestBetaChannelAlsoOffersAStableReleaseNewerThanTheCandidates(t *testing.T) {
	srv, _ := channels(t, `[{"tag_name":"v0.4.0"},{"tag_name":"v0.4.0-rc.2","prerelease":true}]`)
	c, _ := checkerFor(t, srv)
	c.current = "0.4.0-rc.2"
	c.prerelease = func() bool { return true }
	if s := c.Status(context.Background(), false); !s.Available || s.Latest.Version != "0.4.0" || s.Latest.Prerelease {
		t.Fatalf("status = %+v latest=%+v", s, s.Latest)
	}
}

func TestStableChannelOffersAReleaseCandidateItsFinalReleaseButNothingOlder(t *testing.T) {
	srv, calls := channels(t, candidates)
	c, _ := checkerFor(t, srv)
	c.current = "0.3.0-rc.1"
	if s := c.Status(context.Background(), false); !s.Available || s.Latest.Version != "0.3.0" || s.Latest.Prerelease {
		t.Fatalf("status = %+v", s)
	}
	c.current = "0.4.0-rc.1"
	if s := c.Status(context.Background(), true); s.Available {
		t.Fatalf("offered an older stable release: %+v", s)
	}
	if (*calls)[0] != "/latest" {
		t.Fatalf("calls = %v", *calls)
	}
}

func TestSwitchingTheChannelAsksAgainAtOnce(t *testing.T) {
	srv, calls := channels(t, candidates)
	c, _ := checkerFor(t, srv)
	c.current = "0.3.0"
	beta := false
	c.prerelease = func() bool { return beta }
	if s := c.Status(context.Background(), false); s.Available {
		t.Fatalf("stable: %+v", s)
	}
	beta = true
	if s := c.Status(context.Background(), false); !s.Available || s.Latest.Version != "0.4.0-rc.10" {
		t.Fatalf("after switching to beta: %+v", s)
	}
	beta = false
	if s := c.Status(context.Background(), false); s.Available || s.Latest.Version != "0.3.0" {
		t.Fatalf("after switching back: %+v", s)
	}
	if got := strings.Join(*calls, ","); got != "/latest,/releases,/latest" {
		t.Fatalf("calls = %s", got)
	}
	c.Status(context.Background(), false)
	if len(*calls) != 3 {
		t.Fatalf("same channel within a day asked again: %v", *calls)
	}
}

func TestSwitchingTheChannelWithChecksOffDropsTheOtherChannelsRelease(t *testing.T) {
	srv, calls := channels(t, candidates)
	c, _ := checkerFor(t, srv)
	c.current = "0.3.0"
	c.enabled = func() bool { return false }
	beta := true
	c.prerelease = func() bool { return beta }
	if s := c.Status(context.Background(), true); !s.Available {
		t.Fatalf("forced beta: %+v", s)
	}
	beta = false
	if s := c.Status(context.Background(), false); s.Latest != nil || s.Available || s.CheckedAt != "" || len(*calls) != 1 {
		t.Fatalf("kept the candidate or asked with checks off: %+v calls=%v", s, *calls)
	}
	if err := c.Start(nil); err == nil {
		t.Fatal("applied a release from the other channel")
	}
}

func TestApplyInstallsAReleaseCandidate(t *testing.T) {
	archive := archiveWith(t, "candidate")
	h := sha256.Sum256(archive)
	name := fmt.Sprintf("kontor_0.4.0-rc.1_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"tag_name": "v0.4.0-rc.1", "prerelease": true,
				"assets": []map[string]string{
					{"name": name, "browser_download_url": srv.URL + "/a"},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/sums"},
				},
			}})
		case "/a":
			_, _ = w.Write(archive)
		case "/sums":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(h[:]), name)
		}
	}))
	t.Cleanup(srv.Close)
	c, exe := checkerFor(t, srv)
	c.prerelease = func() bool { return true }
	c.Status(context.Background(), false)
	if p := applyNow(t, c); p.State != StateRestarting || p.Version != "0.4.0-rc.1" {
		t.Fatalf("progress = %+v", p)
	}
	if got, _ := os.ReadFile(exe); string(got) != "candidate" {
		t.Fatalf("binary = %q", got)
	}
}

func TestStableChannelNeverOffersAReleaseCandidateTag(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// A candidate whose GitHub prerelease flag was cleared by hand.
		_, _ = w.Write([]byte(`{"tag_name":"v0.4.0-rc.1","prerelease":false}`))
	}))
	t.Cleanup(srv.Close)
	c, _ := checkerFor(t, srv)
	if s := c.Status(context.Background(), false); s.Latest != nil || s.Available || !strings.Contains(s.Error, "release candidate") {
		t.Fatalf("status = %+v", s)
	}
}

func TestBetaChannelWithNothingPublishedSaysSo(t *testing.T) {
	for name, list := range map[string]string{
		"empty":      `[]`,
		"all drafts": `[{"tag_name":"v0.5.0","draft":true},{"tag_name":"v0.4.0-rc.1","draft":true,"prerelease":true}]`,
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := channels(t, list)
			c, _ := checkerFor(t, srv)
			c.prerelease = func() bool { return true }
			if s := c.Status(context.Background(), false); s.Latest != nil || s.Available || !strings.Contains(s.Error, "no published release") {
				t.Fatalf("status = %+v", s)
			}
		})
	}
}

func TestApplyRefusesAReleaseFetchedForTheOtherChannel(t *testing.T) {
	srv, _ := channels(t, candidates)
	c, exe := checkerFor(t, srv)
	c.current = "0.3.0"
	beta := true
	c.prerelease = func() bool { return beta }
	if s := c.Status(context.Background(), false); !s.Available {
		t.Fatalf("beta: %+v", s)
	}
	beta = false // switched, and no Status call in between
	if err := c.Start(nil); err == nil || !strings.Contains(err.Error(), "no newer release known") {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Fatalf("binary was touched: %q", got)
	}
}

func TestARefusedRestartSaysTheUpdateIsInstalled(t *testing.T) {
	archive := archiveWith(t, "new binary")
	h := sha256.Sum256(archive)
	c, _ := checkerFor(t, fakeGitHub(t, archive, hex.EncodeToString(h[:])))
	c.Status(context.Background(), false)
	if err := c.Start(func(context.Context) error { return errors.New("auth plugin down") }); err != nil {
		t.Fatal(err)
	}
	<-c.finished
	wantFailed(t, c.currentProgress(), "installed 0.2.0, but restart refused: auth plugin down")
}

func TestCancelStopsTheDownloadAndLeavesNothingBehind(t *testing.T) {
	name := fmt.Sprintf("kontor_0.2.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v0.2.0", "assets": []map[string]string{
				{"name": name, "browser_download_url": srv.URL + "/a"},
				{"name": "checksums.txt", "browser_download_url": srv.URL + "/sums"},
			}})
		case "/sums":
			fmt.Fprintf(w, "%s  %s\n", strings.Repeat("a", 64), name)
		case "/a": // sends a first piece, then hangs
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("0123456789"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("TMPDIR", t.TempDir())
	c, exe := checkerFor(t, srv)
	c.Status(context.Background(), false)
	if c.Cancel() {
		t.Fatal("cancelled an update that does not run")
	}
	if err := c.Start(func(context.Context) error { t.Error("restarted"); return nil }); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if p := c.Status(context.Background(), false).Progress; p != nil && p.Done == 10 && p.Total == 1000 && p.State == StateDownloading {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("progress = %+v", p)
		}
	}
	if !c.Cancel() {
		t.Fatal("could not cancel the download")
	}
	if p := c.currentProgress(); p != nil {
		t.Fatalf("progress after cancel = %+v", p)
	}
	for _, dir := range []string{os.Getenv("TMPDIR"), filepath.Dir(exe)} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.Name() != "kontor" {
				t.Errorf("left behind: %s", filepath.Join(dir, e.Name()))
			}
		}
	}
}

func TestInstallingCannotBeCancelled(t *testing.T) {
	c := &Checker{progress: &Progress{State: StateChecking}}
	if err := c.beginInstall(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.Cancel() {
		t.Fatal("cancelled while installing")
	}
	c.progress.State = StateChecking
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.beginInstall(ctx); err == nil || c.progress.State != StateChecking {
		t.Fatalf("installs after a cancel: %v %+v", err, c.progress)
	}
}

func TestOnlyHTTPSIsFetched(t *testing.T) {
	c, _ := checkerFor(t, fakeGitHub(t, nil, ""))
	if _, err := c.get(context.Background(), "http://example.invalid/a"); err == nil || !strings.Contains(err.Error(), "not https") {
		t.Fatalf("err = %v", err)
	}
	srv := httptest.NewTLSServer(http.RedirectHandler("http://example.invalid/a", http.StatusFound))
	t.Cleanup(srv.Close)
	c.client = srv.Client()
	c.client.CheckRedirect = httpsOnly
	if _, err := c.get(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "refusing a redirect") {
		t.Fatalf("err = %v", err)
	}
}

func TestASkippedVersionStaysAvailableUntilANewerOne(t *testing.T) {
	c, _ := checkerFor(t, fakeGitHub(t, nil, ""))
	skipped := "0.2.0"
	c.skipped = func() string { return skipped }
	if s := c.Status(context.Background(), false); !s.Skipped || !s.Available {
		t.Fatalf("status = %+v", s)
	}
	skipped = "0.1.5"
	if s := c.Status(context.Background(), false); s.Skipped {
		t.Fatal("0.2.0 counts as skipped although 0.1.5 was")
	}
}
