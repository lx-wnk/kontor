package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const developerID = `identifier "com.lxwnk.kontor" and anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] /* exists */ and certificate leaf[subject.OU] = ABCDE12345`

type zipEntry struct {
	name, body string
	mode       fs.FileMode
}

func appZip(t *testing.T, version string, extra ...zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range append([]zipEntry{
		{"Kontor.app/Contents/Info.plist", version, 0o644},
		{"Kontor.app/Contents/MacOS/Kontor", "new app", 0o755},
	}, extra...) {
		h := &zip.FileHeader{Name: e.name}
		h.SetMode(e.mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(e.body))
	}
	_ = zw.Close()
	return buf.Bytes()
}

// fakeMac stands in for the macOS tools: ditto unpacks the zip, PlistBuddy
// prints the plist (a bare version here), codesign answers as told.
type fakeMac struct {
	requirement string
	verifyErr   error
	calls       []string
}

func (m *fakeMac) run(_ context.Context, name string, args ...string) (string, error) {
	m.calls = append(m.calls, name+" "+strings.Join(args, " "))
	last := args[len(args)-1]
	switch {
	case name == "/usr/bin/codesign" && args[0] == "-d":
		return m.requirement, nil
	case name == "/usr/bin/codesign":
		return "", m.verifyErr
	case name == "/usr/libexec/PlistBuddy":
		b, err := os.ReadFile(last)
		return string(b) + "\n", err
	case name == "/usr/bin/ditto":
		zr, err := zip.OpenReader(args[2])
		if err != nil {
			return "", err
		}
		defer zr.Close()
		return "", os.CopyFS(last, zr)
	}
	return "", errors.New("unexpected command " + name)
}

func appChecker(t *testing.T, mac *fakeMac, archive []byte) (*Checker, string) {
	t.Helper()
	h := sha256.Sum256(archive)
	const name = "Kontor_0.4.0-rc.2_macos.zip"
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"tag_name": "v0.4.0-rc.2", "assets": []map[string]string{
				{"name": name, "browser_download_url": srv.URL + "/a"},
				{"name": "checksums.txt", "browser_download_url": srv.URL + "/sums"},
			}}})
		case "/a":
			_, _ = w.Write(archive)
		case "/sums":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(h[:]), name)
		}
	}))
	t.Cleanup(srv.Close)
	c, _ := checkerFor(t, srv)
	tmp, err := filepath.EvalSymlinks(t.TempDir()) // a symlink on macOS, and c.exe is resolved
	if err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(tmp, "Kontor.app")
	c.exe = filepath.Join(bundle, "Contents", "MacOS", "Kontor")
	if err := os.MkdirAll(filepath.Dir(c.exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.exe, []byte("old app"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.current = "0.4.0-rc.1"
	c.prerelease = func() bool { return true }
	c.run = mac.run
	return c, bundle
}

func signedMac() *fakeMac { return &fakeMac{requirement: "designated => " + developerID + "\n"} }

// onlyApp checks that the folder of the app holds the app and nothing else.
func onlyApp(t *testing.T, c *Checker, bundle, body string) {
	t.Helper()
	if got, _ := os.ReadFile(c.exe); string(got) != body {
		t.Errorf("app = %q, want %q", got, body)
	}
	if entries, _ := os.ReadDir(filepath.Dir(bundle)); len(entries) != 1 {
		t.Errorf("leftovers: %v", entries)
	}
}

func TestTheAppReplacesItsBundle(t *testing.T) {
	mac := signedMac()
	c, bundle := appChecker(t, mac, appZip(t, "0.4.0", zipEntry{"._Kontor.app", "attributes", 0o644}))
	if s := c.Status(context.Background(), false); s.Method != MethodSelf || !s.Available || s.Reason != "" {
		t.Fatalf("status = %+v", s)
	}
	if p := applyNow(t, c); p.State != StateRestarting {
		t.Fatalf("progress = %+v", p)
	}
	onlyApp(t, c, bundle, "new app")
	verify := slices.IndexFunc(mac.calls, func(s string) bool {
		return strings.HasPrefix(s, "/usr/bin/codesign --verify --deep --strict -R ="+developerID+" ")
	})
	if verify < 0 {
		t.Fatalf("the running app's requirement was not checked: %v", mac.calls)
	}
}

func TestALinkInsideTheAppIsFine(t *testing.T) {
	file := filepath.Join(t.TempDir(), "app.zip")
	link := zipEntry{"Kontor.app/Contents/Frameworks/X.framework/Versions/Current", "A", fs.ModeSymlink | 0o777}
	if err := os.WriteFile(file, appZip(t, "0.4.0", link), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkAppArchive(file); err != nil {
		t.Fatal(err)
	}
}

func TestTheAppRefusesWhatIsNotItsNextVersion(t *testing.T) {
	for name, tc := range map[string]struct {
		archive   []byte
		verifyErr error
		want      string
	}{
		"someone else's signature": {appZip(t, "0.4.0"), errors.New("does not satisfy its requirement"), "not signed by the same developer"},
		"another version":          {appZip(t, "0.3.0"), nil, "says it is version 0.3.0, not 0.4.0"},
		"a path out of the archive": {
			appZip(t, "0.4.0", zipEntry{"Kontor.app/../../evil", "x", 0o644}), nil, "unexpected file"},
		"an absolute path":    {appZip(t, "0.4.0", zipEntry{"/tmp/evil", "x", 0o644}), nil, "unexpected file"},
		"a second top folder": {appZip(t, "0.4.0", zipEntry{"Other.app/x", "x", 0o644}), nil, "unexpected file"},
		"a link up":           {appZip(t, "0.4.0", zipEntry{"Kontor.app/up", "a/..", fs.ModeSymlink | 0o777}), nil, `links "Kontor.app/up"`},
		"a link to a system path": {
			appZip(t, "0.4.0", zipEntry{"Kontor.app/etc", "/etc", fs.ModeSymlink | 0o777}), nil, `links "Kontor.app/etc"`},
	} {
		t.Run(name, func(t *testing.T) {
			mac := signedMac()
			mac.verifyErr = tc.verifyErr
			c, bundle := appChecker(t, mac, tc.archive)
			c.Status(context.Background(), false)
			wantFailed(t, applyNow(t, c), tc.want)
			onlyApp(t, c, bundle, "old app")
		})
	}
}

func TestAFailedSwapPutsTheOldAppBack(t *testing.T) {
	mac := signedMac()
	c, bundle := appChecker(t, mac, appZip(t, "0.4.0"))
	c.Status(context.Background(), false)
	run := c.run
	c.run = func(ctx context.Context, name string, args ...string) (string, error) {
		out, err := run(ctx, name, args...)
		if name == "/usr/libexec/PlistBuddy" { // the last check before the swap
			_ = os.RemoveAll(filepath.Dir(filepath.Dir(args[len(args)-1])))
		}
		return out, err
	}
	wantFailed(t, applyNow(t, c), "no such file")
	onlyApp(t, c, bundle, "old app")
}

func TestAnAppThatCannotReplaceItselfSaysWhy(t *testing.T) {
	c, _ := appChecker(t, &fakeMac{requirement: "# designated => cdhash H\"0123\"\n"}, nil)
	if m, _ := c.method(nil); m != MethodManual || !strings.Contains(c.blocked(), "not signed") {
		t.Fatalf("ad-hoc: %s %q", m, c.blocked())
	}
	for _, req := range []string{"designated => identifier \"com.lxwnk.kontor\"\n", "designated => anchor apple generic\n", ""} {
		c, _ := appChecker(t, &fakeMac{requirement: req}, nil)
		if !strings.Contains(c.blocked(), "not signed") {
			t.Errorf("%q names no signer but is accepted", req)
		}
	}
	c.exe = "/private/var/folders/x/AppTranslocation/1/d/Kontor.app/Contents/MacOS/Kontor"
	if !strings.Contains(c.blocked(), "temporary place") {
		t.Errorf("translocated: %q", c.blocked())
	}
	c.exe = "/Volumes/Kontor/Kontor.app/Contents/MacOS/Kontor"
	if !strings.Contains(c.blocked(), "disk image") {
		t.Errorf("disk image: %q", c.blocked())
	}
	c.exe = "/nowhere/Kontor.app/Contents/MacOS/Kontor"
	if !strings.Contains(c.blocked(), "may not replace /nowhere/Kontor.app") {
		t.Errorf("not writable: %q", c.blocked())
	}

	c, bundle := appChecker(t, signedMac(), nil)
	c.caskrooms = []string{t.TempDir()}
	version := filepath.Join(c.caskrooms[0], "kontor", "0.4.0")
	if err := os.MkdirAll(version, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bundle, filepath.Join(version, "Kontor.app")); err != nil {
		t.Fatal(err)
	}
	if m, cmd := c.method(nil); m != MethodHomebrew || cmd == "" {
		t.Errorf("cask: %s %q", m, cmd)
	}
}
