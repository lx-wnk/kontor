package acpagent

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipped(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func serve(t *testing.T, body []byte, hits *atomic.Int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestEnsureInstallsOnceAndReusesTheInstall(t *testing.T) {
	for _, tc := range []struct {
		name string
		ext  string
		body func(*testing.T, map[string]string) []byte
	}{{"tar.gz", ".tar.gz", tarGz}, {"zip", ".zip", zipped}} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.body(t, map[string]string{"claude-agent-acp": "#!/bin/sh\n", "claude": "cli", "../escape": "x"})
			var hits atomic.Int32
			srv := serve(t, body, &hits)
			root := t.TempDir()
			in := &Installer{Root: root, key: "p", archives: map[string]archive{"p": {srv.URL + "/a" + tc.ext, sum(body)}}}

			bin, err := in.Ensure(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(root, "claude-acp", Version, "claude-agent-acp"); bin != want {
				t.Fatalf("bin = %s, want %s", bin, want)
			}
			fi, err := os.Stat(bin)
			if err != nil || fi.Mode().Perm()&0o100 == 0 {
				t.Fatalf("agent not executable: %v %v", fi, err)
			}
			if _, err := os.Stat(filepath.Join(root, "claude-acp", Version, "claude")); err != nil {
				t.Fatalf("bundled CLI missing: %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, "claude-acp", "escape")); !os.IsNotExist(err) {
				t.Fatalf("a path outside the root was written: %v", err)
			}
			if _, err := in.Ensure(context.Background()); err != nil || hits.Load() != 1 {
				t.Fatalf("second Ensure: err=%v downloads=%d", err, hits.Load())
			}
		})
	}
}

func TestEnsureRefusesAnArchiveWithTheWrongChecksum(t *testing.T) {
	body := tarGz(t, map[string]string{"claude-agent-acp": "tampered"})
	var hits atomic.Int32
	srv := serve(t, body, &hits)
	root := t.TempDir()
	in := &Installer{Root: root, key: "p", archives: map[string]archive{"p": {srv.URL + "/a.tar.gz", strings.Repeat("0", 64)}}}

	if _, err := in.Ensure(context.Background()); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("err = %v, want a sha256 mismatch", err)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("a failed install left %v behind", entries)
	}
}

func TestEnsureReportsAnUnsupportedPlatform(t *testing.T) {
	in := &Installer{Root: t.TempDir(), key: "plan9/386"}
	if _, err := in.Ensure(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestArchiveTableCoversTheSupportedPlatforms(t *testing.T) {
	for _, k := range []string{"darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"} {
		a, ok := archives[k]
		if !ok || len(a.sha256) != 64 || !strings.Contains(a.url, "/v"+Version+"/") {
			t.Errorf("%s: %+v", k, a)
		}
	}
}
