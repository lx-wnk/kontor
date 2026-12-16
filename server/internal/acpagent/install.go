// Package acpagent installs the pinned default ACP agent, claude-agent-acp,
// from the ACP Agent Registry's binary distribution. A stage then executes a
// file whose bytes were checked against a sha256 kept in this source tree,
// instead of whatever npx resolves at spawn time.
package acpagent

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Version is the claude-agent-acp release Kontor runs by default. Bump it
// together with the archive table below, copied from
// https://raw.githubusercontent.com/agentclientprotocol/registry/main/claude-acp/agent.json.
const Version = "0.118.1"

// NpxPackage is the same release as an npm package, run through npx where no
// binary is published for the platform.
const NpxPackage = "@agentclientprotocol/claude-agent-acp@" + Version

// binaryName is the agent's executable inside the archive. The archive also
// carries the claude CLI it drives, which is why it is extracted whole.
const binaryName = "claude-agent-acp"

// maxArchiveBytes caps the download: the release archives are about 210 MB.
const maxArchiveBytes = 1 << 30

type archive struct{ url, sha256 string }

const releaseBase = "https://github.com/agentclientprotocol/claude-agent-acp/releases/download/v" + Version + "/"

// archives maps runtime.GOOS/GOARCH, plus "-musl" on musl Linux, to the release archive.
var archives = map[string]archive{
	"darwin/arm64":     {releaseBase + "claude-agent-acp-darwin-arm64.zip", "70b58429c886114e06c808ae7f3fa5367999920d2859eceaff6321aa431cabf0"},
	"darwin/amd64":     {releaseBase + "claude-agent-acp-darwin-x64.zip", "e3a36cbbeb9bd322ece5c8acd032a07858ad50a3a2f6b26a796caf1d8d7c54a5"},
	"linux/arm64":      {releaseBase + "claude-agent-acp-linux-arm64.tar.gz", "fe94ba58d0057920098b038c367af9ccf8bdc129cdaaf4f158876b22a54907bb"},
	"linux/amd64":      {releaseBase + "claude-agent-acp-linux-x64.tar.gz", "803c87cf98d0b4e2b2ac14bf7d29b8c95618df77f6be6bf6b6d1170ec6b568d3"},
	"linux/arm64-musl": {releaseBase + "claude-agent-acp-linux-arm64-musl.tar.gz", "61078c8cdcb82e9ace63b7ab7ba6910e2b5d526069ca95c0ab8615f3d93d771b"},
	"linux/amd64-musl": {releaseBase + "claude-agent-acp-linux-x64-musl.tar.gz", "a8da9bcf2ef1d717641e1f81a1a5b68747affe0fa0c4271a2a14eed629fd833c"},
}

// ErrUnsupported means no binary is published for this platform; callers fall
// back to NpxPackage.
var ErrUnsupported = errors.New("acpagent: no claude-agent-acp binary for this platform")

// DefaultRoot is where installed agents live, next to Kontor's other state.
func DefaultRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("acpagent: %w", err)
	}
	return filepath.Join(home, ".claude", "kontor", "acp"), nil
}

func platformKey() string {
	key := runtime.GOOS + "/" + runtime.GOARCH
	if runtime.GOOS == "linux" {
		if m, _ := filepath.Glob("/lib/ld-musl-*.so.1"); len(m) > 0 {
			key += "-musl"
		}
	}
	return key
}

var shared Installer

// EnsureDefault installs into DefaultRoot through one process-wide installer,
// so concurrent stages share a single download.
func EnsureDefault(ctx context.Context) (string, error) {
	shared.mu.Lock()
	if shared.Root == "" {
		root, err := DefaultRoot()
		if err != nil {
			shared.mu.Unlock()
			return "", err
		}
		shared.Root = root
	}
	shared.mu.Unlock()
	return shared.Ensure(ctx)
}

// Installer fetches the pinned release once and reports the executable.
type Installer struct {
	Root   string
	Client *http.Client

	key      string // platform override for tests; empty means this machine
	mu       sync.Mutex
	archives map[string]archive // override for tests
}

// Ensure returns the path of the installed agent, downloading and verifying it
// on first use. Concurrent stages share one download.
func (in *Installer) Ensure(ctx context.Context) (string, error) {
	key, table := in.key, in.archives
	if key == "" {
		key = platformKey()
	}
	if table == nil {
		table = archives
	}
	a, ok := table[key]
	if !ok {
		return "", ErrUnsupported
	}
	dir := filepath.Join(in.Root, "claude-acp", Version)
	bin := filepath.Join(dir, binaryName)

	in.mu.Lock()
	defer in.mu.Unlock()
	if fi, err := os.Stat(bin); err == nil && fi.Mode().IsRegular() {
		return bin, nil
	}
	if err := os.MkdirAll(in.Root, 0o700); err != nil {
		return "", fmt.Errorf("acpagent: %w", err)
	}
	staging, err := os.MkdirTemp(in.Root, ".install-")
	if err != nil {
		return "", fmt.Errorf("acpagent: %w", err)
	}
	defer func() { _ = os.RemoveAll(staging) }()

	file := filepath.Join(staging, "archive")
	if err := in.download(ctx, a, file); err != nil {
		return "", err
	}
	tree := filepath.Join(staging, "tree")
	if err := extract(file, a.url, tree); err != nil {
		return "", err
	}
	if fi, err := os.Stat(filepath.Join(tree, binaryName)); err != nil || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("acpagent: archive has no %s", binaryName)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return "", fmt.Errorf("acpagent: %w", err)
	}
	// The rename makes the install all or nothing; another Kontor process that
	// won the race leaves a complete directory, which is as good as ours.
	if err := os.Rename(tree, dir); err != nil {
		if fi, statErr := os.Stat(bin); statErr == nil && fi.Mode().IsRegular() {
			return bin, nil
		}
		return "", fmt.Errorf("acpagent: %w", err)
	}
	return bin, nil
}

func (in *Installer) download(ctx context.Context, a archive, dst string) error {
	client := in.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url, nil)
	if err != nil {
		return fmt.Errorf("acpagent: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("acpagent: download %s: %w", a.url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("acpagent: download %s: %s", a.url, resp.Status)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("acpagent: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxArchiveBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("acpagent: download %s: %w", a.url, err)
	}
	if n > maxArchiveBytes {
		return fmt.Errorf("acpagent: download %s: over %d bytes", a.url, maxArchiveBytes)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != a.sha256 {
		return fmt.Errorf("acpagent: %s: sha256 %s, want %s", a.url, got, a.sha256)
	}
	return nil
}

// extract unpacks the flat release archive into dir. Only regular files at the
// archive root are taken: the archive is verified, but a path never leaves dir.
func extract(file, url, dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("acpagent: %w", err)
	}
	if strings.HasSuffix(url, ".zip") {
		return extractZip(file, dir)
	}
	return extractTarGz(file, dir)
}

func flatName(name string) (string, bool) {
	name = strings.TrimPrefix(name, "./")
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", false
	}
	return name, true
}

// writeFile makes every file executable: the archive holds exactly two
// programs, the agent and the claude CLI it drives, and zips may carry no mode.
func writeFile(dir, name string, r io.Reader) error {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o700)
	if err != nil {
		return fmt.Errorf("acpagent: %w", err)
	}
	if _, err := io.Copy(f, io.LimitReader(r, maxArchiveBytes)); err != nil {
		_ = f.Close()
		return fmt.Errorf("acpagent: extract %s: %w", name, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("acpagent: %w", err)
	}
	return nil
}

func extractTarGz(file, dir string) error {
	f, err := os.Open(file) // #nosec G304 -- our own staging file
	if err != nil {
		return fmt.Errorf("acpagent: %w", err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("acpagent: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("acpagent: %w", err)
		}
		name, ok := flatName(hdr.Name)
		if !ok || hdr.Typeflag != tar.TypeReg {
			continue
		}
		if err := writeFile(dir, name, tr); err != nil {
			return err
		}
	}
}

func extractZip(file, dir string) error {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return fmt.Errorf("acpagent: %w", err)
	}
	defer func() { _ = zr.Close() }()
	for _, zf := range zr.File {
		name, ok := flatName(zf.Name)
		if !ok || !zf.Mode().IsRegular() {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return fmt.Errorf("acpagent: %w", err)
		}
		err = writeFile(dir, name, rc)
		_ = rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
