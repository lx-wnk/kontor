// Package update tells the dashboard whether a newer Kontor release exists and,
// for a binary installed by the one-line installer, replaces it in place.
// Homebrew, Docker, the desktop shell and source builds get the command or
// link that updates them instead, so their own bookkeeping stays right.
package update

import (
	"archive/tar"
	"bufio"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// LatestURL is the GitHub API for the newest non-prerelease release.
const LatestURL = "https://api.github.com/repos/lx-wnk/kontor/releases/latest"

// ReleasesURL lists the newest releases, release candidates included: the beta
// channel (updates.prerelease) picks the highest version from it.
const ReleasesURL = "https://api.github.com/repos/lx-wnk/kontor/releases?per_page=20"

// checkEvery bounds how often GitHub is asked: anonymous calls are limited to
// 60 an hour per address, and a release a day late is no harm.
const checkEvery = 24 * time.Hour

// maxDownloadBytes caps the archive download; a release archive is ~30 MB.
const maxDownloadBytes = 256 << 20

// Install methods.
const (
	MethodSelf     = "self"     // the one-line installer's binary: replaced in place
	MethodHomebrew = "homebrew" // brew owns the file
	MethodDocker   = "docker"   // the image is replaced, not the binary
	MethodManual   = "manual"   // desktop shell, source build, unwritable directory
)

// Release is the newest published release.
type Release struct {
	Version     string `json:"version"`
	Prerelease  bool   `json:"prerelease"` // a release candidate such as 0.4.0-rc.1
	Notes       string `json:"notes"`
	URL         string `json:"url"`
	PublishedAt string `json:"publishedAt"`

	assets map[string]string // name -> download URL
}

// Status is what GET /api/update returns.
type Status struct {
	Current   string   `json:"current"`
	Enabled   bool     `json:"enabled"`
	Latest    *Release `json:"latest,omitempty"`
	Available bool     `json:"available"`
	Method    string   `json:"method"`
	// Command updates a Homebrew or Docker install.
	Command   string `json:"command,omitempty"`
	CheckedAt string `json:"checkedAt,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Checker caches the latest release and applies it.
type Checker struct {
	current    string
	enabled    func() bool
	prerelease func() bool
	client     *http.Client
	url        string // stable channel
	listURL    string // beta channel
	exe        string // resolved path of the running binary
	now        func() time.Time
	docker     bool

	mu      sync.Mutex
	latest  *Release
	checked time.Time
	beta    bool // the channel latest was fetched for
	err     error
}

// New builds a Checker for the running binary. enabled reads the
// updates.check setting and prerelease the updates.prerelease setting on every
// call, so turning either on or off applies at once.
func New(current string, enabled, prerelease func() bool) *Checker {
	exe, err := os.Executable()
	if err == nil {
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = resolved
		}
	}
	_, dockerErr := os.Stat("/.dockerenv")
	return &Checker{
		current:    strings.TrimPrefix(current, "v"),
		enabled:    enabled,
		prerelease: prerelease,
		client:     &http.Client{Timeout: 30 * time.Second},
		url:        LatestURL,
		listURL:    ReleasesURL,
		exe:        exe,
		now:        time.Now,
		docker:     dockerErr == nil,
	}
}

// Status returns the cached state, asking GitHub first when the cache is a day
// old and checks are on. force asks regardless of age and of the setting: it
// is the user pressing "Check now". A cache fetched for the other channel is
// dropped, so switching updates.prerelease asks again at once when checks are on.
func (c *Checker) Status(ctx context.Context, force bool) Status {
	enabled := c.enabled == nil || c.enabled()
	beta := c.betaOn()
	// A source build has no version to compare, so it never asks on its own.
	_, versioned := parse(c.current)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.beta != beta {
		c.latest, c.err, c.checked, c.beta = nil, nil, time.Time{}, beta
	}
	if force || (enabled && versioned && c.now().Sub(c.checked) >= checkEvery) {
		c.latest, c.err = c.fetch(ctx, beta)
		c.checked = c.now()
	}
	method, command := c.method(c.latest)
	s := Status{Current: c.current, Enabled: enabled, Latest: c.latest, Method: method, Command: command}
	if !c.checked.IsZero() {
		s.CheckedAt = c.checked.UTC().Format(time.RFC3339)
	}
	if c.err != nil {
		s.Error = c.err.Error()
	}
	if c.latest != nil {
		s.Available = newer(c.latest.Version, c.current)
	}
	return s
}

func (c *Checker) betaOn() bool { return c.prerelease != nil && c.prerelease() }

// method says how this install updates to latest (nil when none is known).
func (c *Checker) method(latest *Release) (string, string) {
	switch {
	case c.docker && latest != nil && latest.Prerelease:
		// :latest only moves for full releases.
		return MethodDocker, "docker pull ghcr.io/lx-wnk/kontor:" + latest.Version
	case c.docker:
		return MethodDocker, "docker pull ghcr.io/lx-wnk/kontor:latest"
	case strings.Contains(c.exe, "/Caskroom/") || strings.Contains(c.exe, "/Homebrew/") || strings.Contains(c.exe, "/homebrew/"):
		return MethodHomebrew, "brew upgrade --cask lx-wnk/tap/kontor"
	case c.exe == "" || filepath.Base(c.exe) != "kontor" || strings.Contains(c.exe, ".app/Contents/"):
		return MethodManual, ""
	case syscall.Access(filepath.Dir(c.exe), 2 /* W_OK */) != nil:
		return MethodManual, ""
	}
	return MethodSelf, ""
}

func (c *Checker) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "kontor/"+c.current)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp, nil
}

// ghRelease is the part of a GitHub release the check reads.
type ghRelease struct {
	Tag       string `json:"tag_name"`
	Draft     bool   `json:"draft"`
	Body      string `json:"body"`
	HTMLURL   string `json:"html_url"`
	Published string `json:"published_at"`
	Assets    []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// fetch asks for releases/latest, or on the beta channel for the release list
// and takes its highest version, stable or release candidate.
func (c *Checker) fetch(ctx context.Context, beta bool) (*Release, error) {
	url := c.url
	if beta {
		url = c.listURL
	}
	resp, err := c.get(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("update check: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body := io.LimitReader(resp.Body, 4<<20)
	var pick ghRelease
	if beta {
		var list []ghRelease
		if err := json.NewDecoder(body).Decode(&list); err != nil {
			return nil, fmt.Errorf("update check: %w", err)
		}
		var best version
		for _, r := range list {
			if v, ok := parse(r.Tag); ok && !r.Draft && (pick.Tag == "" || v.compare(best) > 0) {
				pick, best = r, v
			}
		}
		if pick.Tag == "" {
			return nil, errors.New("update check: no published release has a version tag")
		}
	} else if err := json.NewDecoder(body).Decode(&pick); err != nil {
		return nil, fmt.Errorf("update check: %w", err)
	}
	v, ok := parse(pick.Tag)
	if !ok {
		return nil, fmt.Errorf("update check: release tag %q is not a version", pick.Tag)
	}
	if !beta && len(v.pre) > 0 { // the stable channel holds even if a candidate lost its prerelease flag
		return nil, fmt.Errorf("update check: latest release %q is a release candidate", pick.Tag)
	}
	r := &Release{Version: strings.TrimPrefix(pick.Tag, "v"), Prerelease: len(v.pre) > 0, Notes: pick.Body, URL: pick.HTMLURL, PublishedAt: pick.Published, assets: map[string]string{}}
	for _, a := range pick.Assets {
		r.assets[a.Name] = a.URL
	}
	return r, nil
}

// ErrNotApplicable means this install cannot replace itself.
var ErrNotApplicable = errors.New("update: this install is not updated in place")

// Apply downloads the latest release for this platform, checks it against the
// release's checksums.txt, and replaces the running binary. The caller restarts.
func (c *Checker) Apply(ctx context.Context) (string, error) {
	beta := c.betaOn()
	c.mu.Lock()
	latest := c.latest
	if c.beta != beta { // fetched for the other channel; Status has not seen the switch yet
		latest = nil
	}
	c.mu.Unlock()
	if method, _ := c.method(latest); method != MethodSelf {
		return "", ErrNotApplicable
	}
	if latest == nil || !newer(latest.Version, c.current) {
		return "", errors.New("update: no newer release known; check first")
	}
	name := fmt.Sprintf("kontor_%s_%s_%s.tar.gz", latest.Version, runtime.GOOS, runtime.GOARCH)
	archiveURL, sumsURL := latest.assets[name], latest.assets["checksums.txt"]
	if archiveURL == "" || sumsURL == "" {
		return "", fmt.Errorf("update: release %s has no %s or checksums.txt", latest.Version, name)
	}
	want, err := c.checksum(ctx, sumsURL, name)
	if err != nil {
		return "", err
	}

	dir := filepath.Dir(c.exe)
	tmp, err := os.CreateTemp(dir, ".kontor-update-*")
	if err != nil {
		return "", fmt.Errorf("update: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := c.extract(ctx, archiveURL, want, tmp); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("update: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil { // #nosec G302 -- an executable on PATH
		return "", fmt.Errorf("update: %w", err)
	}
	// Rename over the running file: the process keeps its open inode, and the
	// re-exec that follows starts the new one.
	if err := os.Rename(tmp.Name(), c.exe); err != nil {
		return "", fmt.Errorf("update: %w", err)
	}
	return latest.Version, nil
}

func (c *Checker) checksum(ctx context.Context, url, name string) (string, error) {
	resp, err := c.get(ctx, url)
	if err != nil {
		return "", fmt.Errorf("update: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && f[1] == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("update: checksums.txt has no entry for %s", name)
}

// extract downloads the archive, verifies its sha256 over the whole stream,
// and writes the kontor binary to dst only once the hash matched.
func (c *Checker) extract(ctx context.Context, url, want string, dst *os.File) error {
	resp, err := c.get(ctx, url)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	buf, err := os.CreateTemp("", "kontor-archive-*")
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	defer func() { _ = buf.Close(); _ = os.Remove(buf.Name()) }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(buf, h), io.LimitReader(resp.Body, maxDownloadBytes+1))
	if err != nil {
		return fmt.Errorf("update: download: %w", err)
	}
	if n > maxDownloadBytes {
		return fmt.Errorf("update: archive is over %d bytes", maxDownloadBytes)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("update: archive sha256 %s, checksums.txt says %s", got, want)
	}
	if _, err := buf.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	gz, err := gzip.NewReader(buf)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("update: archive has no kontor binary")
		}
		if err != nil {
			return fmt.Errorf("update: %w", err)
		}
		if hdr.Typeflag == tar.TypeReg && strings.TrimPrefix(hdr.Name, "./") == "kontor" {
			if _, err := io.Copy(dst, io.LimitReader(tr, maxDownloadBytes)); err != nil {
				return fmt.Errorf("update: %w", err)
			}
			return nil
		}
	}
}

// version is a parsed SemVer 2.0 version without build metadata.
type version struct {
	core [3]int
	pre  []string // dot-separated pre-release identifiers, e.g. ["rc", "1"]
}

// sourceBuild matches what `git describe --tags --dirty` (Taskfile VERSION)
// appends off a tag or to a modified tree: 0.3.0-5-g49da219f, 0.3.0-dirty.
var sourceBuild = regexp.MustCompile(`-(\d+-g[0-9a-f]+(-dirty)?|dirty)$`)

// parse reads MAJOR.MINOR.PATCH or MAJOR.MINOR.PATCH-PRE with an optional
// leading v. Build metadata (+...), a source build's git describe suffix, or
// anything else fails it.
func parse(v string) (version, bool) {
	var out version
	if sourceBuild.MatchString(v) {
		return out, false
	}
	core, pre, hasPre := strings.Cut(strings.TrimPrefix(v, "v"), "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		if !digits(p) {
			return out, false
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out.core[i] = n
	}
	if !hasPre {
		return out, true
	}
	out.pre = strings.Split(pre, ".")
	for _, id := range out.pre {
		if id == "" || strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-") != "" ||
			(digits(id) && len(id) > 1 && id[0] == '0') {
			return out, false
		}
	}
	return out, true
}

func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// compare orders versions by SemVer 2.0 §11: the core numerically, then a
// pre-release below its release, then identifier by identifier.
func (a version) compare(b version) int {
	for i := range a.core {
		if a.core[i] != b.core[i] {
			return cmp.Compare(a.core[i], b.core[i])
		}
	}
	if len(a.pre) == 0 || len(b.pre) == 0 {
		return cmp.Compare(len(b.pre), len(a.pre)) // no pre-release ranks higher
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		x, y := a.pre[i], b.pre[i]
		if x == y {
			continue
		}
		xn, yn := digits(x), digits(y)
		switch {
		case xn && yn: // no leading zeros, so the longer number is the larger
			if len(x) != len(y) {
				return cmp.Compare(len(x), len(y))
			}
			return strings.Compare(x, y)
		case xn:
			return -1 // numeric identifiers rank below alphanumeric ones
		case yn:
			return 1
		}
		return strings.Compare(x, y)
	}
	return cmp.Compare(len(a.pre), len(b.pre))
}

// newer reports whether latest is a later release than current. An
// unversioned current (a source build, "dev") is never offered an update.
func newer(latest, current string) bool {
	l, ok1 := parse(latest)
	c, ok2 := parse(current)
	return ok1 && ok2 && l.compare(c) > 0
}
