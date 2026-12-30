// Package settings defines the DB-backed configuration registry (the single
// source of truth for non-bootstrap settings) and a service to read/write them.
package settings

import (
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/lx-wnk/kontor/server/internal/pathutil"
)

// Type is the value type of a setting; the stored value is always a string.
type Type string

const (
	TypeBool        Type = "bool"
	TypeInt         Type = "int"
	TypeFloat       Type = "float"
	TypeString      Type = "string"
	TypeStringSlice Type = "stringSlice" // comma-joined in storage
	TypeEnum        Type = "enum"
)

// Apply describes when a change takes effect.
type Apply string

const (
	ApplyLive    Apply = "live"
	ApplyRestart Apply = "restart"
)

// Definition declares one setting. Default is the string form of the value.
type Definition struct {
	Key      string
	Type     Type
	Default  string
	Apply    Apply
	Category string
	Enum     []string // for TypeEnum
	// Secret routes the value through secretbox on write and masks it on
	// every read that is not Service.Secret. A secret definition must not
	// carry a Default: a default would be returned in clear by the
	// registry-fallback path before anything was ever stored.
	Secret bool
	// Adjustable, when set, lets the Kontor session change this setting (see
	// Changes) and tells it what the setting does. Only for display and
	// notification choices: never for a setting that grants access, spends
	// money, moves data or needs a restart.
	Adjustable string
	// AnyUser lets every signed-in user change the setting. Without it only an
	// admin may, so a new key is closed until someone decides otherwise.
	AnyUser  bool
	validate func(raw string) error // extra constraint beyond type parsing
}

// Validate checks raw against the type, enum, and any extra constraint.
func (d Definition) Validate(raw string) error {
	switch d.Type {
	case TypeBool:
		if _, err := strconv.ParseBool(raw); err != nil {
			return fmt.Errorf("%s: must be a boolean", d.Key)
		}
	case TypeInt:
		if _, err := strconv.Atoi(raw); err != nil {
			return fmt.Errorf("%s: must be an integer", d.Key)
		}
	case TypeFloat:
		if _, err := strconv.ParseFloat(raw, 64); err != nil {
			return fmt.Errorf("%s: must be a number", d.Key)
		}
	case TypeEnum:
		for _, e := range d.Enum {
			if raw == e {
				if d.validate != nil {
					return d.validate(raw)
				}
				return nil
			}
		}
		return fmt.Errorf("%s: must be one of %v", d.Key, d.Enum)
	case TypeString, TypeStringSlice:
		// any string accepted
	}
	if d.validate != nil {
		return d.validate(raw)
	}
	return nil
}

func positiveInt(key string) func(string) error {
	return func(raw string) error {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return fmt.Errorf("%s: must be a positive integer", key)
		}
		return nil
	}
}

func nonNegativeInt(key string) func(string) error {
	return func(raw string) error {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return fmt.Errorf("%s: must be >= 0", key)
		}
		return nil
	}
}

func nonNegativeFloat(key string) func(string) error {
	return func(raw string) error {
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil || f < 0 {
			return fmt.Errorf("%s: must be >= 0", key)
		}
		return nil
	}
}

// absolutePathOrEmpty accepts "" (unset), an absolute path, or one starting
// with ~/ — a relative path would resolve against the server's cwd, which is
// / for an app opened from Finder.
func absolutePathOrEmpty(key string) func(string) error {
	return func(raw string) error {
		if raw == "" || filepath.IsAbs(pathutil.ExpandLeadingTilde(raw)) {
			return nil
		}
		return fmt.Errorf("%s: must be an absolute path or start with ~/", key)
	}
}

// definitions is the SSOT for every DB-backed setting.
var definitions = func() map[string]Definition {
	list := []Definition{
		{Key: "auth.mode", Type: TypeEnum, Enum: []string{"none", "plugin"}, Default: "none", Apply: ApplyRestart, Category: "auth"},
		{Key: "updates.check", Type: TypeBool, Default: "true", Apply: ApplyLive, Category: "updates"},
		{Key: "updates.prerelease", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "updates"},
		{Key: "updates.skipped", Type: TypeString, Default: "", Apply: ApplyLive, Category: "updates"},
		{Key: "git.allowPush", Type: TypeBool, Default: "false", Apply: ApplyRestart, Category: "git"},
		{Key: "git.followPullRequests", Type: TypeBool, Default: "true", Apply: ApplyLive, Category: "git"},
		{Key: "git.allowPull", Type: TypeBool, Default: "false", Apply: ApplyRestart, Category: "git"},
		{Key: "worktree.force", Type: TypeBool, Default: "true", Apply: ApplyRestart, Category: "worktree"},
		{Key: "sse.intervalMs", Type: TypeInt, Default: "3000", Apply: ApplyRestart, Category: "sse", validate: positiveInt("sse.intervalMs")},
		{Key: "shutdown.timeoutSeconds", Type: TypeInt, Default: "10", Apply: ApplyRestart, Category: "server", validate: positiveInt("shutdown.timeoutSeconds")},
		{Key: "hooks.debounceMs", Type: TypeInt, Default: "100", Apply: ApplyRestart, Category: "hooks", validate: positiveInt("hooks.debounceMs")},
		{Key: "hooks.eventsPerSession", Type: TypeInt, Default: "50", Apply: ApplyRestart, Category: "hooks", validate: positiveInt("hooks.eventsPerSession")},
		{Key: "spawn.rateLimit", Type: TypeInt, Default: "5", Apply: ApplyRestart, Category: "spawn"},
		{Key: "spawn.allowedCommands", Type: TypeStringSlice, Default: "", Apply: ApplyRestart, Category: "spawn"},
		{Key: "spawn.rateWindowMs", Type: TypeInt, Default: "60000", Apply: ApplyRestart, Category: "spawn", validate: positiveInt("spawn.rateWindowMs")},
		{Key: "inject.rateLimit", Type: TypeInt, Default: "30", Apply: ApplyRestart, Category: "inject"},
		{Key: "inject.rateWindowMs", Type: TypeInt, Default: "60000", Apply: ApplyRestart, Category: "inject", validate: positiveInt("inject.rateWindowMs")},
		{Key: "cost.scanIntervalMs", Type: TypeInt, Default: "300000", Apply: ApplyRestart, Category: "cost", validate: positiveInt("cost.scanIntervalMs")},
		{Key: "eval.scanIntervalMs", Type: TypeInt, Default: "3600000", Apply: ApplyRestart, Category: "eval", validate: positiveInt("eval.scanIntervalMs")},
		{Key: "eval.windowHours", Type: TypeInt, Default: "168", Apply: ApplyRestart, Category: "eval", validate: positiveInt("eval.windowHours")},
		{Key: "eval.minSamples", Type: TypeInt, Default: "20", Apply: ApplyRestart, Category: "eval", validate: nonNegativeInt("eval.minSamples")},
		{Key: "eval.rateDropPP", Type: TypeFloat, Default: "15", Apply: ApplyRestart, Category: "eval", validate: nonNegativeFloat("eval.rateDropPP")},
		{Key: "eval.stddevK", Type: TypeFloat, Default: "3", Apply: ApplyRestart, Category: "eval", validate: nonNegativeFloat("eval.stddevK")},
		{Key: "usage.budget.session", Type: TypeInt, Default: "0", Apply: ApplyLive, Category: "usage", Adjustable: "Token budget the 5-hour usage bar is drawn against; 0 means no bar limit. Display only, it stops nothing.", validate: nonNegativeInt("usage.budget.session")},
		{Key: "usage.budget.weekly", Type: TypeInt, Default: "0", Apply: ApplyLive, Category: "usage", Adjustable: "Token budget the 7-day usage bar is drawn against; 0 means no bar limit. Display only, it stops nothing.", validate: nonNegativeInt("usage.budget.weekly")},
		{Key: "onboarding.completed", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "onboarding"},
		{Key: "claude.configDir", Type: TypeString, Default: "", Apply: ApplyRestart, Category: "claude", validate: absolutePathOrEmpty("claude.configDir")},
		// appearance.* is the theme shared by every browser. Empty means each
		// browser keeps its own choice, which is how it stays until the Kontor
		// session changes one. Palettes mirror PALETTES in src/utils/themes.ts.
		{Key: "appearance.mode", Type: TypeEnum, Enum: []string{"", "dark", "light", "system"}, Default: "", Apply: ApplyLive, Category: "appearance", AnyUser: true, Adjustable: "Dark or light mode; system follows the operating system. Empty means each browser keeps its own choice."},
		{Key: "appearance.palette", Type: TypeEnum, Enum: []string{"", "kontor", "graphite", "forest", "plum"}, Default: "", Apply: ApplyLive, Category: "appearance", AnyUser: true, Adjustable: "Colour palette. Empty means each browser keeps its own choice."},
		// workspace.layout is the operator's arrangement of pages and tiles, as
		// JSON. Empty means the built-in layout. Edited on the page itself, never
		// in the settings list (AppSettings hides the category).
		{Key: "workspace.layout", Type: TypeString, Default: "", Apply: ApplyLive, Category: "workspace", AnyUser: true, Adjustable: "Pages and tiles of the workspace. Empty means the built-in layout.", validate: validWorkspaceLayout},
		// workspace.ownTiles turns all own tiles off, also from the command line
		// when one of them makes the page unusable (see internal/owntiles).
		{Key: "workspace.ownTiles", Type: TypeBool, Default: "true", Apply: ApplyLive, Category: "workspace"},
		{Key: "obsidian.apiKey", Type: TypeString, Secret: true, Apply: ApplyLive, Category: "obsidian"},
		{Key: "obsidian.baseURL", Type: TypeString, Default: "", Apply: ApplyLive, Category: "obsidian"},
		{Key: "obsidian.vaultRoot", Type: TypeString, Default: "", Apply: ApplyLive, Category: "obsidian"},
		{Key: "obsidian.tlsMode", Type: TypeEnum, Enum: []string{"verify", "pinned", "insecure-loopback"}, Default: "verify", Apply: ApplyLive, Category: "obsidian"},
		// github.token is the fine-grained PAT the GitHub Application
		// authenticates with. Secret, so it is encrypted at rest and masked on
		// every read except Service.Secret — and therefore carries no Default,
		// which Definition's own doc comment forbids for a secret.
		//
		// A token is all the integration needs: it tracks every repository the
		// token can see except those github.exclude lists (owner/name, or
		// owner/* for everything an owner holds). github.repos is the older
		// allow-list, kept as "also list the open pull requests of these".
		// github.baseURL has a Default, so it is never unset.
		// github.tokenSource decides where the token comes from. "gh-cli" reads
		// it from the GitHub CLI's credential store at start, so no token is held
		// here at all and github.token is unused.
		{Key: "github.tokenSource", Type: TypeEnum, Enum: []string{"setting", "gh-cli"}, Default: "setting", Apply: ApplyRestart, Category: "github"},
		{Key: "github.token", Type: TypeString, Secret: true, Apply: ApplyRestart, Category: "github"},
		{Key: "github.repos", Type: TypeString, Default: "", Apply: ApplyRestart, Category: "github"},
		{Key: "github.exclude", Type: TypeString, Default: "", Apply: ApplyLive, Category: "github"},
		{Key: "github.baseURL", Type: TypeString, Default: "https://api.github.com", Apply: ApplyRestart, Category: "github"},
		{Key: "usageGate.fiveHourPct", Type: TypeInt, Default: "90", Apply: ApplyLive, Category: "usageGate", validate: nonNegativeInt("usageGate.fiveHourPct")},
		{Key: "usageGate.sevenDayPct", Type: TypeInt, Default: "95", Apply: ApplyLive, Category: "usageGate", validate: nonNegativeInt("usageGate.sevenDayPct")},
		{Key: "usageGate.staleMinutes", Type: TypeInt, Default: "15", Apply: ApplyLive, Category: "usageGate", validate: positiveInt("usageGate.staleMinutes")},
		// notify.* are the switches of Settings > General > Notifications. Browser
		// push has none: each browser is on while its subscription is stored.
		{Key: "notify.needsYou", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "notify", Adjustable: "Notify when something waits for the user."},
		{Key: "notify.taskFailed", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "notify", Adjustable: "Notify when a task failed."},
		{Key: "notify.taskFinished", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "notify", Adjustable: "Notify when a task finished."},
		{Key: "notify.desktop", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "notify"},
		{Key: "notify.webhook", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "notify"},
		{Key: "notify.webhookUrl", Type: TypeString, Default: "", Apply: ApplyLive, Category: "notify"},
		{Key: "notify.webhookSecret", Type: TypeString, Secret: true, Apply: ApplyLive, Category: "notify"},
		// calendar.feeds is the JSON list of iCal links, edited through /api/calendar.
		{Key: "calendar.feeds", Type: TypeString, Secret: true, Apply: ApplyLive, Category: "calendar"},
		{Key: "calendar.mac", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "calendar"},
		{Key: "calendar.macHidden", Type: TypeStringSlice, Default: "", Apply: ApplyLive, Category: "calendar"},
		{Key: "features.preview", Type: TypeBool, Default: "false", Apply: ApplyLive, Category: "features"},
	}
	m := make(map[string]Definition, len(list))
	for _, d := range list {
		m[d.Key] = d
	}
	if err := validateDefinitions(m); err != nil {
		panic(err)
	}
	return m
}()

// validateDefinitions checks registry-wide invariants across every
// definition. A secret definition must not carry a Default: the
// registry-fallback path in Service.raw would return it in clear before
// anything was ever stored. Called once at package init (a mis-registered
// definition is a programming error, not a runtime condition), and exposed
// separately so the invariant itself is unit-testable without a
// registration API.
func validateDefinitions(defs map[string]Definition) error {
	for _, d := range defs {
		if d.Secret && d.Default != "" {
			return fmt.Errorf("settings: %s: secret settings must not have a Default", d.Key)
		}
	}
	return nil
}

// Lookup returns the definition for key.
func Lookup(key string) (Definition, bool) { d, ok := definitions[key]; return d, ok }

// All returns every definition (unordered).
func All() []Definition {
	out := make([]Definition, 0, len(definitions))
	for _, d := range definitions {
		out = append(out, d)
	}
	return out
}
