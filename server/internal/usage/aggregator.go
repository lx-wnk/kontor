package usage

import (
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/lx-wnk/kontor/server/internal/parser"
)

const (
	window5h = 5 * time.Hour
	window7d = 7 * 24 * time.Hour
	cacheTTL = 60 * time.Second
)

// sessionFileRE matches Claude session JSONL filenames (UUID + .jsonl).
var sessionFileRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.jsonl$`)

// WindowUsage is the token and cost aggregate for one rolling window.
type WindowUsage struct {
	Tokens      int64
	CostCents   int64 // USD cost rounded to cents
	CostUnknown bool  // CostCents leaves out usage of a model without a price

	usd float64 // unrounded; most single responses cost less than a cent
}

func (w *WindowUsage) add(tokens int64, usd float64, unknown bool) {
	w.Tokens += tokens
	w.usd += usd
	w.CostCents = int64(math.Round(w.usd * 100))
	w.CostUnknown = w.CostUnknown || unknown
}

// Account is one config-dir's usage (one Claude account/identity).
type Account struct {
	Label string
	W5h   WindowUsage
	W7d   WindowUsage
}

// Result is the full aggregation output.
type Result struct {
	W5h      WindowUsage
	W7d      WindowUsage
	Accounts []Account
}

// Options controls aggregator behaviour. All fields are optional.
type Options struct {
	// ConfigDirs returns the Claude config directories to scan.
	// Defaults to parser.AllClaudeConfigDirs.
	ConfigDirs func() []string
	// Now returns the current time. Defaults to time.Now.
	Now func() time.Time
	// OnScan is called each time a real scan executes (not a cache hit).
	// Useful for tests to count scans.
	OnScan func()
}

// Aggregator scans session JSONLs and aggregates token usage per rolling window.
type Aggregator struct {
	opts Options

	mu       sync.Mutex
	cached   *Result
	cachedAt time.Time
	group    singleflight.Group
}

// NewAggregator constructs an Aggregator with optional overrides.
func NewAggregator(opts Options) *Aggregator {
	if opts.ConfigDirs == nil {
		opts.ConfigDirs = parser.AllClaudeConfigDirs
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.OnScan == nil {
		opts.OnScan = func() {}
	}
	return &Aggregator{opts: opts}
}

// Aggregate returns cached results if within the 60 s TTL, else re-scans.
// Concurrent cold-cache callers share one in-flight scan via singleflight.
func (a *Aggregator) Aggregate() (*Result, error) {
	now := a.opts.Now()

	a.mu.Lock()
	if a.cached != nil && now.Sub(a.cachedAt) < cacheTTL {
		r := a.cached
		a.mu.Unlock()
		return r, nil
	}
	a.mu.Unlock()

	v, err, _ := a.group.Do("scan", func() (any, error) {
		a.opts.OnScan()
		res, err := a.scan(now)
		if err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.cached = res
		a.cachedAt = now
		a.mu.Unlock()
		return res, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*Result), nil
}

func (a *Aggregator) scan(now time.Time) (*Result, error) {
	cutoff7d := now.Add(-window7d)
	cutoff5h := now.Add(-window5h)

	dirs := a.opts.ConfigDirs()

	// Count how many dirs share each basename so collisions can be disambiguated.
	baseCount := make(map[string]int, len(dirs))
	for _, dir := range dirs {
		baseCount[filepath.Base(dir)]++
	}

	var total Result
	for _, dir := range dirs {
		base := filepath.Base(dir)
		label := base
		if baseCount[base] > 1 {
			// Prefix the parent segment to make colliding basenames unique.
			label = filepath.Base(filepath.Dir(dir)) + "/" + base
		}
		acc := Account{Label: label}
		if err := scanConfigDir(dir, now, cutoff7d, cutoff5h, &acc.W5h, &acc.W7d); err != nil {
			slog.Debug("usage: scan dir skipped", "dir", dir, "err", err)
			continue
		}
		total.Accounts = append(total.Accounts, acc)
		total.W5h.add(acc.W5h.Tokens, acc.W5h.usd, acc.W5h.CostUnknown)
		total.W7d.add(acc.W7d.Tokens, acc.W7d.usd, acc.W7d.CostUnknown)
	}
	return &total, nil
}

func scanConfigDir(configDir string, now, cutoff7d, cutoff5h time.Time, w5h, w7d *WindowUsage) error {
	projectsDir := filepath.Join(configDir, "projects")
	projectDirs, err := os.ReadDir(projectsDir)
	if err != nil {
		return err
	}
	var responses parser.Responses // of all sessions: a fork repeats those of its original
	for _, pDir := range projectDirs {
		if !pDir.IsDir() {
			continue
		}
		dirPath := filepath.Join(projectsDir, pDir.Name())
		files, err := os.ReadDir(dirPath)
		if err != nil {
			slog.Debug("usage: skip project dir", "path", dirPath, "err", err)
			continue
		}
		for _, f := range files {
			name := f.Name()
			if f.IsDir() || !sessionFileRE.MatchString(name) {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			if info.ModTime().Before(cutoff7d) {
				continue // mtime prefilter: skip files untouched in >7d
			}
			path := filepath.Join(dirPath, name)
			if err := scanJSONLFile(path, &responses); err != nil {
				slog.Debug("usage: skip file", "path", path, "err", err)
			}
		}
	}
	for _, r := range responses.All() {
		if r.At.IsZero() || r.At.After(now) {
			continue
		}
		tokens := int64(r.Usage.InputTokens + r.Usage.OutputTokens +
			r.Usage.CacheCreationTokens + r.Usage.CacheReadTokens)
		if !r.At.Before(cutoff7d) {
			w7d.add(tokens, r.Cost.Total, r.Cost.Unknown)
		}
		if !r.At.Before(cutoff5h) {
			w5h.add(tokens, r.Cost.Total, r.Cost.Unknown)
		}
	}
	return nil
}

func scanJSONLFile(path string, all *parser.Responses) error {
	var responses parser.Responses
	if err := parser.ScanMessages(path, 0, func(m parser.Message) error {
		if m.Role == "assistant" {
			responses.Add(m.ID, m.Timestamp, m.Model, m.Usage)
		}
		return nil
	}); err != nil {
		return err
	}
	all.Merge(&responses)
	return nil
}
