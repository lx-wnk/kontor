// Package config loads and validates server configuration.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
	"github.com/knadh/koanf/parsers/json"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"

	"github.com/lx-wnk/kontor/server/internal/pairing"
	"github.com/lx-wnk/kontor/server/internal/pathutil"
	"github.com/lx-wnk/kontor/server/internal/worktree"
)

// Config holds bootstrap and secret configuration. Operational config now lives
// in the DB-backed settings registry; these keys are the only ones still read
// from the environment. Keys match environment variable names after stripping
// EnvPrefix and lowercasing.
type Config struct {
	Host      string `koanf:"host"`
	Port      int    `koanf:"port"`
	JWTSecret string `koanf:"jwt_secret"`
	DBPath    string `koanf:"db_path"`
	PluginDir string `koanf:"plugin_dir"`
	// ProviderDir is an optional directory of user provider descriptors merged
	// over the built-ins. Set via KONTOR_PROVIDER_DIR.
	ProviderDir  string `koanf:"provider_dir"`
	WorktreeRoot string `koanf:"worktree_root"`
	HooksSecret  string `koanf:"hooks_secret"`
	// PairingSecretPath is where Load put the pairing secret (internal/pairing).
	// Not configurable: `kontor open` and the hook script look in the same place.
	PairingSecretPath string `koanf:"-"`
	MCPToken          string `koanf:"mcp_token"`
	// RemotesEnabled allows binding to a non-loopback address. Set via KONTOR_REMOTES_ENABLED=true.
	// Must be explicitly opted in because the dashboard exposes sensitive Claude session data.
	RemotesEnabled bool `koanf:"remotes_enabled"`
	// AuthPluginSecret is the shared secret between core and auth plugins.
	// Set via KONTOR_AUTH_PLUGIN_SECRET. When set, enables POST /api/auth/session
	// so an external auth plugin can establish sessions after completing OAuth.
	AuthPluginSecret string        `koanf:"auth_plugin_secret"`
	Adapters         AdapterConfig `koanf:"adapters"`
	// RateLimitRPS overrides the per-IP sustained request rate (F-SEC-010).
	// Zero — the normal case — keeps the measured production default. The E2E
	// server raises it via KONTOR_RATE_LIMIT_RPS because the suite drives more
	// requests per second than a human ever will, and every local client shares
	// one bucket.
	RateLimitRPS int `koanf:"rate_limit_rps"`
	// RestartMode controls how POST /api/admin/restart relaunches the server:
	// "reexec" (default) replaces the process image in place (no supervisor needed);
	// "exit" exits 0 so an external supervisor (systemd/launchd/wrapper) restarts it.
	RestartMode string `koanf:"restart_mode"`
}

// Defaults returns a Config populated with safe defaults.
func Defaults() Config {
	home, _ := os.UserHomeDir()
	return Config{
		Host:         "127.0.0.1",
		Port:         13120,
		DBPath:       keepExisting(filepath.Join(home, ".claude", "kontor-tasks.db"), filepath.Join(home, ".claude", "dashboard-tasks.db")),
		WorktreeRoot: keepExisting(filepath.Join(home, worktree.DefaultRootDirName), filepath.Join(home, worktree.RenamedRootDirName)),
		RestartMode:  "reexec",
	}
}

// keepExisting returns preferred unless it is absent and legacy is present, in
// which case the installation keeps using what it already has. Nothing is
// copied or moved: a database can be large and a worktree root holds checkouts
// that running agents are working in, so relocating either behind the
// operator's back would be the more dangerous of the two options. An empty file
// counts as absent: opening a database that is not there, as the sqlite3 shell
// does, leaves one behind.
func keepExisting(preferred, legacy string) string {
	if info, err := os.Stat(preferred); err == nil && (info.IsDir() || info.Size() > 0) {
		return preferred
	}
	if _, err := os.Stat(legacy); err == nil {
		slog.Info("using the pre-rename path because the new one is missing or empty", "path", legacy, "new", preferred)
		return legacy
	}
	return preferred
}

// EnvPrefix is the prefix every configuration variable carries. legacyEnvPrefix
// is the name it had before the project was renamed; it is still read so an
// installation whose shell profile or .env file predates the rename keeps its
// configuration.
const (
	EnvPrefix       = "KONTOR_"
	legacyEnvPrefix = "DASHBOARD_"
)

// warnIfOnlyLegacyEnvPrefix says once, at boot, that the configuration came in
// under the old prefix — the only signal an operator gets that a future release
// dropping it will change their setup.
func warnIfOnlyLegacyEnvPrefix() {
	legacy, current := 0, 0
	for _, kv := range os.Environ() {
		switch {
		case strings.HasPrefix(kv, EnvPrefix):
			current++
		case strings.HasPrefix(kv, legacyEnvPrefix):
			legacy++
		}
	}
	if legacy > 0 && current == 0 {
		slog.Warn("configuration read from the old environment prefix",
			"old", legacyEnvPrefix, "new", EnvPrefix, "variables", legacy)
	}
}

// LookupEnv reads a variable the server consumes outside Config, such as
// CLAUDE_CONFIG_DIRS: under EnvPrefix first, then under the old prefix.
func LookupEnv(name string) (string, bool) {
	if v, ok := os.LookupEnv(EnvPrefix + name); ok {
		return v, true
	}
	return os.LookupEnv(legacyEnvPrefix + name)
}

// LoadDotEnv loads a .env file from the working directory into the process
// environment, so `task dev` (air), `kontor serve` and the direct-DB commands
// all see it. Non-overriding: an explicit shell export always wins over the
// file. Absence is fine — the file is optional.
func LoadDotEnv() {
	if err := godotenv.Load(); err == nil {
		slog.Info("loaded configuration from .env file")
	} else if !os.IsNotExist(err) {
		slog.Warn("failed to parse .env file — its values were ignored", "err", err)
	}
}

// Read returns a Config merged from defaults → optional JSON file → env vars.
// It validates nothing and writes nothing, so a CLI command can resolve the
// same paths as the server. Env vars carry EnvPrefix and are case-insensitive;
// legacyEnvPrefix is still accepted, see the loop below.
func Read(cfgFile string) (Config, error) {
	LoadDotEnv()

	k := koanf.New(".")
	cfg := Defaults()

	defaultDBPath := cfg.DBPath

	// Load defaults as base
	defaults := map[string]any{
		"host":          cfg.Host,
		"port":          cfg.Port,
		"db_path":       cfg.DBPath,
		"worktree_root": cfg.WorktreeRoot,
	}
	if err := k.Load(confmap.Provider(defaults, "."), nil); err != nil {
		return Config{}, fmt.Errorf("config defaults: %w", err)
	}

	// Optional file override
	if cfgFile != "" {
		if err := k.Load(file.Provider(cfgFile), json.Parser()); err != nil {
			return Config{}, fmt.Errorf("config file %s: %w", cfgFile, err)
		}
	}

	// Env vars: KONTOR_HOST → host, KONTOR_JWT_SECRET → jwt_secret.
	//
	// The old prefix is loaded first and the new one after it, so a value set
	// under both wins under the new name. Reading the old prefix is not a
	// courtesy: it lives in shell profiles and .env files this process cannot
	// see, and dropping it would change an existing installation's configuration
	// without anyone touching it.
	for _, prefix := range []string{legacyEnvPrefix, EnvPrefix} {
		if err := k.Load(env.ProviderWithValue(prefix, ".", func(name, value string) (string, any) {
			key := strings.ToLower(strings.TrimPrefix(name, prefix))
			if key == "db_path" && value == "" {
				return "", nil // unset: must not hide the config file or the old prefix
			}
			return key, value
		}), nil); err != nil {
			return Config{}, fmt.Errorf("config env %s: %w", prefix, err)
		}
	}
	if err := k.Unmarshal("", &cfg); err != nil {
		return Config{}, fmt.Errorf("config unmarshal: %w", err)
	}

	if cfg.DBPath == "" {
		// SQLite reads an empty name as a throwaway temporary database.
		cfg.DBPath = defaultDBPath
	}
	warnOnUnexpandedDB(cfg.DBPath)
	for _, p := range []*string{&cfg.DBPath, &cfg.PluginDir, &cfg.ProviderDir, &cfg.WorktreeRoot} {
		*p = pathutil.ExpandLeadingTilde(*p)
	}
	return cfg, nil
}

// warnOnUnexpandedDB points at the database an earlier version left in a folder
// literally named "~" when db_path came from a .env file. It is only reported:
// which of the two databases holds the user's tasks is theirs to decide.
func warnOnUnexpandedDB(path string) {
	if !strings.HasPrefix(path, "~/") {
		return
	}
	if _, err := os.Stat(path); err != nil {
		return
	}
	stray, err := filepath.Abs(path)
	if err != nil {
		stray = path
	}
	slog.Warn(`config: found a database in a folder literally named "~" — an earlier version did not expand "~" in the database path. It is not used; stop Kontor and move it if it holds your tasks`,
		"found", stray, "using", pathutil.ExpandLeadingTilde(path))
}

// Load returns the server's configuration: Read, then validation and the
// secrets the server generates when none are set.
func Load(cfgFile string) (Config, error) {
	cfg, err := Read(cfgFile)
	if err != nil {
		return Config{}, err
	}
	warnIfOnlyLegacyEnvPrefix()
	warnOnMovedEnvKeys()

	if cfg.RestartMode != "reexec" && cfg.RestartMode != "exit" {
		if cfg.RestartMode != "" {
			slog.Warn("invalid KONTOR_RESTART_MODE — falling back to reexec", "value", cfg.RestartMode)
		}
		cfg.RestartMode = "reexec"
	}

	// Reject operator-set JWT secrets that are too short (< 32 chars).
	// The auto-generated secret is always 64 hex chars so this only fires for short manually-set values.
	if cfg.JWTSecret != "" && len(cfg.JWTSecret) < 32 {
		return Config{}, fmt.Errorf("config: KONTOR_JWT_SECRET must be at least 32 characters, got %d", len(cfg.JWTSecret))
	}

	// Reject auth plugin secrets that are too short — a short shared secret offers trivial brute-force surface.
	if cfg.AuthPluginSecret != "" && len(cfg.AuthPluginSecret) < 32 {
		return Config{}, fmt.Errorf("config: KONTOR_AUTH_PLUGIN_SECRET must be at least 32 characters, got %d", len(cfg.AuthPluginSecret))
	}

	if cfg.JWTSecret == "" {
		secret, err := randomHex(32)
		if err != nil {
			return Config{}, fmt.Errorf("config: generate jwt secret: %w", err)
		}
		cfg.JWTSecret = secret
		slog.Warn("KONTOR_JWT_SECRET not set — generated ephemeral secret; sessions will invalidate on restart")
	}

	// Refuse boot when binding to a non-loopback address unless the operator has
	// explicitly opted in via KONTOR_REMOTES_ENABLED=true. The dashboard reads
	// sensitive Claude session data; accidental public exposure is a high-impact mistake.
	loopback := map[string]bool{"127.0.0.1": true, "::1": true, "localhost": true}
	if !loopback[cfg.Host] {
		if !cfg.RemotesEnabled {
			return Config{}, fmt.Errorf(
				"config: KONTOR_HOST=%q is a non-loopback address and would expose sensitive Claude session data to the network. "+
					"Set KONTOR_REMOTES_ENABLED=true to confirm this is intentional (use a VPN or SSH tunnel), "+
					"or set KONTOR_HOST=127.0.0.1 to bind to loopback only",
				cfg.Host,
			)
		}
		slog.Warn("KONTOR_HOST is non-loopback — server will expose sensitive Claude session data to the network. Use VPN/SSH tunnel only.", "host", cfg.Host)
	}

	// Auto-generate and persist hooks secret when KONTOR_HOOKS_SECRET is not set.
	// This ensures /api/hooks/event is always protected, even on first boot.
	hooksSecret, err := loadOrGenerateHooksSecret(cfg.HooksSecret)
	if err != nil {
		return Config{}, err
	}
	cfg.HooksSecret = hooksSecret

	// Without it permission prompts are answered in the terminal only, which is
	// no reason not to start.
	cfg.PairingSecretPath, err = pairing.SecretPath()
	if err == nil {
		_, err = pairing.EnsureSecret(cfg.PairingSecretPath)
	}
	if err != nil {
		slog.Warn("permission prompts can only be answered in the terminal", "error", err)
	}

	return cfg, nil
}

// IsLoopback reports whether the configured host is a loopback address.
func (c Config) IsLoopback() bool {
	return c.Host == "127.0.0.1" || c.Host == "::1" || c.Host == "localhost"
}

// Addr returns the bind address string.
func (c Config) Addr() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}

// CallbackURL returns the OAuth redirect URI derived from Host and Port.
// Uses https for non-loopback hosts.
func (c Config) CallbackURL() string {
	scheme := "http"
	if !c.IsLoopback() {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/api/auth/callback", scheme, c.Addr())
}

// warnOnMovedEnvKeys logs a warning for any env var whose value moved
// to the DB-backed settings registry and is therefore no longer read here.
func warnOnMovedEnvKeys() {
	movedKeys := []string{
		"AUTH", "PROVIDERS_ENABLED", "ALLOW_GIT_PUSH",
		"ALLOW_GIT_PULL", "SPAWNER_ALLOWED_COMMANDS",
		"FORCE_WORKTREES", "SSE_INTERVAL_MS", "SHUTDOWN_TIMEOUT_SECONDS",
		"HOOKS_DEBOUNCE_MS", "HOOK_EVENTS_PER_SESSION",
		"SPAWN_RATE_LIMIT", "SPAWN_RATE_WINDOW_MS",
		"INJECT_RATE_LIMIT", "INJECT_RATE_WINDOW_MS",
		"COST_SCAN_INTERVAL_MS", "EVAL_SCAN_INTERVAL_MS",
		"EVAL_WINDOW_HOURS", "EVAL_MIN_SAMPLES",
		"EVAL_RATE_DROP_PP", "EVAL_STDDEV_K",
	}
	for _, name := range movedKeys {
		for _, prefix := range []string{legacyEnvPrefix, EnvPrefix} {
			if _, ok := os.LookupEnv(prefix + name); ok {
				slog.Warn("config: env var is no longer read — manage it via the Settings UI or 'kontor settings set'", "key", prefix+name)
			}
		}
	}
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
