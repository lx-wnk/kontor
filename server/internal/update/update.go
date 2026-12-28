// Package update tells the dashboard whether a newer Kontor release exists and
// replaces the running copy with it: the one-line installer's binary, or the
// macOS app (app.go). Homebrew, Docker and source builds get the command or
// link that updates them instead, so their own bookkeeping stays right.
package update

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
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

const (
	requestTimeout = 30 * time.Second // one small GitHub answer
	applyTimeout   = 30 * time.Minute // a whole update, on a slow line
)

// Install methods.
const (
	MethodSelf     = "self"     // the one-line installer's binary or the macOS app: replaced in place
	MethodHomebrew = "homebrew" // brew owns the file
	MethodDocker   = "docker"   // the image is replaced, not the binary
	MethodManual   = "manual"   // cannot replace itself; Status.Reason says why
)

// States of a running update.
const (
	StateDownloading = "downloading"
	StateChecking    = "checking"
	StateInstalling  = "installing" // from here on it cannot be cancelled
	StateRestarting  = "restarting"
	StateFailed      = "failed"
)

// Progress is the update that runs, or the one that failed last.
type Progress struct {
	State   string `json:"state"`
	Version string `json:"version"`
	Done    int64  `json:"done"`  // bytes downloaded
	Total   int64  `json:"total"` // 0 when the server did not say
	Error   string `json:"error,omitempty"`
}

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
	// Skipped: the user does not want to hear about Latest (updates.skipped).
	Skipped bool   `json:"skipped"`
	Method  string `json:"method"`
	// Command updates a Homebrew or Docker install.
	Command string `json:"command,omitempty"`
	// Reason says why a manual install cannot replace itself.
	Reason    string    `json:"reason,omitempty"`
	CheckedAt string    `json:"checkedAt,omitempty"`
	Error     string    `json:"error,omitempty"`
	Progress  *Progress `json:"progress,omitempty"`
}

// Checker caches the latest release and applies it.
type Checker struct {
	current    string
	enabled    func() bool
	prerelease func() bool
	skipped    func() string
	client     *http.Client
	url        string // stable channel
	listURL    string // beta channel
	exe        string // resolved path of the running binary
	now        func() time.Time
	docker     bool
	run        runFunc  // runs the macOS tools an app update needs
	caskrooms  []string // where Homebrew keeps its casks

	signerOnce sync.Once
	signer     string // designated requirement of the running app
	signerErr  error

	// A lock of its own: mu is held while GitHub is asked.
	progressMu sync.Mutex
	progress   *Progress
	cancel     context.CancelFunc
	finished   chan struct{}

	mu      sync.Mutex
	latest  *Release
	checked time.Time
	beta    bool // the channel latest was fetched for
	err     error
}

// New builds a Checker for the running binary. enabled, prerelease and skipped
// read the settings updates.check, updates.prerelease and updates.skipped on
// every call, so a change applies at once.
func New(current string, enabled, prerelease func() bool, skipped func() string) *Checker {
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
		skipped:    skipped,
		client:     &http.Client{CheckRedirect: httpsOnly},
		url:        LatestURL,
		listURL:    ReleasesURL,
		exe:        exe,
		now:        time.Now,
		docker:     dockerErr == nil,
		run:        runCommand,
		caskrooms:  []string{"/opt/homebrew/Caskroom", "/usr/local/Caskroom"},
	}
}

func httpsOnly(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return fmt.Errorf("refusing a redirect to %s", req.URL.Redacted())
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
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
	s := Status{Current: c.current, Enabled: enabled, Latest: c.latest, Method: method, Command: command, Progress: c.currentProgress()}
	if method == MethodManual {
		s.Reason = c.blocked()
	}
	if !c.checked.IsZero() {
		s.CheckedAt = c.checked.UTC().Format(time.RFC3339)
	}
	if c.err != nil {
		s.Error = c.err.Error()
	}
	if c.latest != nil {
		s.Available = newer(c.latest.Version, c.current)
		s.Skipped = c.skipped != nil && c.skipped() == c.latest.Version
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
	case strings.Contains(c.exe, "/Caskroom/") || strings.Contains(c.exe, "/Homebrew/") || strings.Contains(c.exe, "/homebrew/") || c.caskOwnsApp():
		return MethodHomebrew, "brew upgrade --cask lx-wnk/tap/kontor"
	case c.blocked() != "":
		return MethodManual, ""
	}
	return MethodSelf, ""
}

// blocked says why this copy cannot replace itself, or "" when it can.
func (c *Checker) blocked() string {
	if bundle := c.App(); bundle != "" {
		return c.appBlocked(bundle)
	}
	dir := filepath.Dir(c.exe)
	switch {
	case filepath.Base(c.exe) != "kontor":
		return "This copy was not installed with the one-line installer or as the Mac app."
	case !writable(dir):
		return "Kontor may not write to " + dir + "."
	}
	return ""
}

func writable(path string) bool { return syscall.Access(path, 2 /* W_OK */) == nil }

func (c *Checker) get(ctx context.Context, url string) (*http.Response, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("refusing %q: not https", url)
	}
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
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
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
