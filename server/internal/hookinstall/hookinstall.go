package hookinstall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"strings"

	"github.com/lx-wnk/kontor/server/internal/hookscript"
	"github.com/spf13/cobra"
)

// permissionHookTimeoutSeconds is the per-hook timeout written into settings.
// It must exceed the server's longest hold (580s) and the script's curl budget
// (590s), so the side that gives up first is ours. The terminal prompt stays
// open and answerable all that time, and after it.
const permissionHookTimeoutSeconds = 600

// notificationHookTimeoutSeconds bounds the fire-and-forget Notification hook.
// It must stay at or above the script's own curl budget for that path.
const notificationHookTimeoutSeconds = 5

// permissionEvent fires when Claude Code is about to show a permission prompt,
// AskUserQuestion included, so the hook costs nothing for calls nobody is asked
// about.
const permissionEvent = "PermissionRequest"

// replacedEvent is where installs before 0.4.0-rc.4 registered the script. It
// fired before every gated tool call, prompt or not. An entry of ours found
// there is removed.
const replacedEvent = "PreToolUse"

// notificationArg selects the script's fire-and-forget path.
const notificationArg = "notification"

// permissionPromptNotification narrows the Notification hook to the one type the
// bridge acts on. Claude Code filters by matcher, so an idle reminder or an auth
// success no longer spawns a process and a round trip to be discarded.
const permissionPromptNotification = "permission_prompt"

// statusLineKey is the settings key Claude Code reads the statusline command
// from. It is a single object, not a list, so there is no room for two owners.
const statusLineKey = "statusLine"

// statusLineChainEnv is the variable the statusline script pipes its payload
// through, which is how an existing statusline survives next to ours.
const statusLineChainEnv = "KONTOR_STATUSLINE_CMD"

// statusLineOwnedDir is the part of the command that makes the statusLine entry
// ours, for the same reason ownedDirs exists for the hooks.
var statusLineOwnedDir = hookscript.Dir + string(os.PathSeparator) + hookscript.StatuslineName

// NewCommand builds `kontor hooks`.
//
// The permission bridge only reaches sessions whose settings name the hook, and
// settings are read at session start. This command writes that entry; sessions
// already running are unaffected and have to be restarted to pick it up.
func NewCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hooks",
		Short: "Install or remove the dashboard's Claude Code hooks",
	}
	cmd.AddCommand(newHooksInstallCmd(), newHooksUninstallCmd())
	return cmd
}

func newHooksInstallCmd() *cobra.Command {
	var settingsPath, scriptPath string
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "install",
		Short: "Register the permission bridge hooks and the plan-usage statusline",
		Long: "Adds two hook entries to the Claude Code settings file so a permission\n" +
			"prompt can be answered in the dashboard instead of in the session's\n" +
			"terminal, and sets statusLine to the script that reports plan usage.\n" +
			"Existing hooks are preserved; running it twice changes nothing.\n\n" +
			"A statusLine you configured yourself is never overwritten: it is left in\n" +
			"place and the command prints how to chain it through the dashboard's\n" +
			"script with " + statusLineChainEnv + ".\n\n" +
			"Sessions read settings at start, so restart any session that should use it.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := install(settingsPath, scriptPath, dryRun)
			if err != nil {
				return err
			}
			path, script, statusline, notice, outcome := res.SettingsPath, res.Script, res.Statusline, res.Notice, res.outcome
			fmt.Fprint(cmd.ErrOrStderr(), notice)
			if outcome == hooksUnchanged {
				if notice != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "permission hooks unchanged in %s, statusLine left alone (see above)\n", path)
					return nil
				}
				fmt.Fprintf(cmd.OutOrStdout(), "already installed: %s\n", path)
				return nil
			}
			if dryRun {
				out, _ := json.MarshalIndent(res.settings, "", "  ")
				fmt.Fprintf(cmd.OutOrStdout(), "%s\n", out)
				return nil
			}
			verb := "installed"
			if outcome == hooksRepaired {
				verb = "updated"
			}
			fmt.Fprintf(cmd.OutOrStdout(),
				"%s the dashboard hooks in %s\nscript: %s\nstatusline: %s\nRestart any running session to pick it up.\n",
				verb, path, script, statusline)
			return nil
		},
	}
	cmd.Flags().StringVar(&settingsPath, "settings", "", "settings file to edit (default ~/.claude/settings.json)")
	cmd.Flags().StringVar(&scriptPath, "script", "", "use this script instead of the embedded one (development)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the resulting settings instead of writing them")
	return cmd
}

// Result is what an install did.
type Result struct {
	SettingsPath string `json:"settingsPath"`
	Script       string `json:"script"`
	Statusline   string `json:"statusline"`
	// Notice explains a statusLine of the user's own that was left alone.
	Notice string `json:"notice,omitempty"`
	// Changed is false when everything was already in place.
	Changed bool `json:"changed"`

	outcome  hooksOutcome
	settings map[string]any
}

// Install writes the scripts and registers the hooks in the default settings
// file, as `kontor hooks install` does. The dashboard calls it for users who
// never open a terminal.
func Install() (Result, error) { return install("", "", false) }

func install(settingsOverride, scriptOverride string, dryRun bool) (Result, error) {
	path, err := resolveSettingsPath(settingsOverride)
	if err != nil {
		return Result{}, err
	}
	settings, err := readSettings(path)
	if err != nil {
		return Result{}, err
	}
	script := scriptOverride
	if !dryRun || script == "" {
		// A dry run still needs a path to print, but must not write the
		// script out; fall back to the path it would use.
		if dryRun {
			script = filepath.Join(filepath.Dir(path), hookscript.Dir, hookscript.Name)
		} else if script, err = materialiseHookScript(scriptOverride, filepath.Dir(path)); err != nil {
			return Result{}, err
		}
	}

	statusline := filepath.Join(filepath.Dir(path), hookscript.Dir, hookscript.StatuslineName)
	if !dryRun {
		if statusline, err = hookscript.InstallStatusline(filepath.Dir(path)); err != nil {
			return Result{}, err
		}
	}

	permOutcome, err := applyPermissionHooks(settings, script)
	if err != nil {
		return Result{}, err
	}
	statusLineOutcome, notice := applyStatusLine(settings, path, statusline)
	res := Result{SettingsPath: path, Script: script, Statusline: statusline, Notice: notice,
		outcome: max(permOutcome, statusLineOutcome), settings: settings}
	res.Changed = res.outcome != hooksUnchanged
	if res.Changed && !dryRun {
		if err := writeSettings(path, settings); err != nil {
			return Result{}, err
		}
	}
	return res, nil
}

// State is whether the hooks in the default settings file match this binary.
type State string

const (
	StateInstalled State = "installed"
	StateOutdated  State = "outdated" // registered, but an older entry or script
	StateMissing   State = "missing"
)

// Check reports the State without writing anything. err is set when the
// settings file cannot be read or holds a shape install would refuse.
func Check() (State, string, error) {
	path, err := resolveSettingsPath("")
	if err != nil {
		return "", "", err
	}
	settings, err := readSettings(path)
	if err != nil {
		return "", path, err
	}
	dir := filepath.Dir(path)
	outcome, err := applyPermissionHooks(settings, filepath.Join(dir, hookscript.Dir, hookscript.Name))
	switch {
	case err != nil:
		return "", path, err
	case outcome == hooksInstalled:
		return StateMissing, path, nil
	case outcome == hooksRepaired || !hookscript.Current(dir):
		return StateOutdated, path, nil
	}
	return StateInstalled, path, nil
}

func newHooksUninstallCmd() *cobra.Command {
	var settingsPath string
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the dashboard's permission-bridge hooks and plan-usage statusline",
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := resolveSettingsPath(settingsPath)
			if err != nil {
				return err
			}
			settings, err := readSettings(path)
			if err != nil {
				return err
			}
			removed, foreign := removePermissionHooks(settings)
			statusLineChanged, unrestorable := removeStatusLine(settings)
			removed = removed || statusLineChanged
			if unrestorable != "" {
				fmt.Fprintf(cmd.ErrOrStderr(),
					"left in place: statusLine runs %s, which chains your own command in a form this command cannot unpack — restore it by hand\n", unrestorable)
			}
			for _, cmdLine := range foreign {
				fmt.Fprintf(cmd.ErrOrStderr(),
					"left in place: %s — it runs the same script from a path this command did not install\n", cmdLine)
			}
			if !removed {
				fmt.Fprintf(cmd.OutOrStdout(), "nothing to remove in %s\n", path)
				return nil
			}
			if err := writeSettings(path, settings); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "removed the dashboard hooks from %s\n", path)
			return nil
		},
	}
	cmd.Flags().StringVar(&settingsPath, "settings", "", "settings file to edit (default ~/.claude/settings.json)")
	return cmd
}

func resolveSettingsPath(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	// CLAUDE_CONFIG_DIR moves the whole config tree, settings included, so it
	// wins over the default location.
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".claude", "settings.json"), nil
}

// materialiseHookScript writes the embedded script under the Claude config dir
// and returns its path. An explicit override is honoured for development, where
// pointing the hook at a working copy is the point.
func materialiseHookScript(override, configDir string) (string, error) {
	if override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(abs); err != nil {
			return "", fmt.Errorf("hook script not found at %s: %w", abs, err)
		}
		return abs, nil
	}
	return hookscript.Install(configDir)
}

func readSettings(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		// Refuse rather than overwrite: this file holds the user's own
		// configuration and a parse failure is not a reason to discard it.
		return nil, fmt.Errorf("%s is not valid JSON — fix or move it first: %w", path, err)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// writeSettings replaces the file atomically. This is the user's own
// configuration, often tracked in dotfiles; os.WriteFile truncates in place, so
// a full disk or a signal between truncate and write left a stump behind — the
// exact unparseable file readSettings then refuses to touch.
//
// 0700 on the directory, not 0755: it is the same ~/.claude that holds session
// transcripts and the hooks secret, and the secret store already creates it 0700.
// Whichever command ran first would otherwise decide the mode.
func writeSettings(path string, settings map[string]any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", tmp.Name(), err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmp.Name(), err)
	}
	// Explicit chmod: os.CreateTemp makes the file 0600, but an existing target
	// keeps its own mode across a rename, so tighten the replacement itself.
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return fmt.Errorf("chmod %s: %w", tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// hookMarker is what makes an entry recognisably about the permission bridge.
// It is not by itself proof of ownership: a hand-written entry pointing at
// somebody's own fork of the script carries it too, and treating that as ours
// meant uninstall deleted it and install reported "already installed" for a
// script this command never wrote.
var hookMarkers = []string{hookscript.Name, hookscript.LegacyName}

// ownedDir is the path fragment this command does own. Everything it installs
// lives in the directory it creates next to the settings file, so a stale entry
// from an older install is still recognisable there and can be repaired, while
// a marker match anywhere else is somebody else's file.
var ownedDirs = []string{
	hookscript.Dir + string(os.PathSeparator) + hookscript.Name,
	hookscript.LegacyDir + string(os.PathSeparator) + hookscript.LegacyName,
}

type hooksOutcome int

const (
	hooksUnchanged hooksOutcome = iota
	hooksInstalled
	hooksRepaired
)

// applyPermissionHooks adds or repairs the two entries, removes the one they
// replace, and reports what it did. Repair matters because the command written
// into settings is an absolute path: after a binary upgrade or a moved checkout
// it points at nothing, and Claude Code then reports a non-blocking hook failure
// on every prompt while the CLI happily said "already installed".
func applyPermissionHooks(settings map[string]any, script string) (hooksOutcome, error) {
	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	for _, event := range []string{permissionEvent, replacedEvent, "Notification"} {
		if v, present := hooks[event]; present {
			if _, isArray := v.([]any); !isArray {
				// Refuse rather than overwrite: this is a shape the command did
				// not write, and readSettings already declines to discard what
				// it cannot parse for the same reason.
				return hooksUnchanged, fmt.Errorf("hooks.%s is not a list — fix or remove it first", event)
			}
		}
	}
	command := shellQuote(script)
	replaced, foreign := removeOwnedEntries(hooks, replacedEvent, script)
	if len(foreign) > 0 {
		return hooksUnchanged, foreignEntryError(replacedEvent, foreign[0])
	}
	permission, err := upsertHookEntry(hooks, permissionEvent, script, map[string]any{
		"matcher": "*",
		"hooks": []any{map[string]any{
			"type":    "command",
			"command": command,
			"timeout": permissionHookTimeoutSeconds,
		}},
	})
	if err != nil {
		return hooksUnchanged, err
	}
	// Not folded into one expression: both entries must be attempted, and || or
	// && would skip the second whenever the first already decided the outcome.
	notifyCommand := command + " " + notificationArg
	notify, err := upsertHookEntry(hooks, "Notification", script, map[string]any{
		"matcher": permissionPromptNotification,
		"hooks": []any{map[string]any{
			"type":    "command",
			"command": notifyCommand,
			"timeout": notificationHookTimeoutSeconds,
		}},
	})
	if err != nil {
		return hooksUnchanged, err
	}

	outcome := max(permission, notify)
	if replaced {
		outcome = hooksRepaired
	}
	if outcome != hooksUnchanged {
		settings["hooks"] = hooks
	}
	return outcome, nil
}

func foreignEntryError(event, cmd string) error {
	return fmt.Errorf(
		"hooks.%s already runs %s, which this command did not install — remove it first, or re-run with --script %s",
		event, cmd, cmd)
}

// upsertHookEntry adds the entry, or replaces an existing one of ours that has
// drifted. An entry that already equals it is left untouched; an older install
// wrote the script path raw, which differs and is therefore rewritten to the
// quoted form in place. script is the path being installed.
//
// A foreign entry running the same script from elsewhere stops the install: two
// registrations would both fire on every tool call, and silently replacing one
// the user wrote by hand is not this command's decision to make.
func upsertHookEntry(hooks map[string]any, event, script string, entry map[string]any) (hooksOutcome, error) {
	existing, _ := hooks[event].([]any)
	kept := make([]any, 0, len(existing)+1)
	found, changed := false, false
	for _, e := range existing {
		rest, ours, foreign := splitEntry(e, script)
		if foreign != "" {
			return hooksUnchanged, foreignEntryError(event, foreign)
		}
		// The matcher and timeout count too, or an install that changes them
		// would never reach someone who already has the entry.
		if !ours || (!found && sameEntry(e, entry)) {
			found = found || ours
			kept = append(kept, e)
			continue
		}
		changed = true
		if rest != nil {
			kept = append(kept, rest)
		}
		if !found {
			found = true
			kept = append(kept, entry)
		}
	}
	switch {
	case !found:
		hooks[event] = append(kept, entry)
		return hooksInstalled, nil
	case changed:
		hooks[event] = kept
		return hooksRepaired, nil
	}
	return hooksUnchanged, nil
}

// sameEntry compares two hook entries as JSON, which is how settings stores
// them: a timeout read back from the file is a float64, the one built here an
// int.
func sameEntry(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

// removePermissionHooks deletes the entries this command installed and returns
// the commands of any it recognised but does not own, which it leaves in place.
func removePermissionHooks(settings map[string]any) (changed bool, foreign []string) {

	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		return false, nil
	}
	for _, event := range []string{permissionEvent, replacedEvent, "Notification"} {
		// No script here: uninstall has no install to compare against, so only
		// the directory this command owns identifies an entry.
		removed, others := removeOwnedEntries(hooks, event, "")
		changed = changed || removed
		foreign = append(foreign, others...)
	}
	if len(hooks) == 0 {
		delete(settings, "hooks")
	}
	return changed, foreign
}

// removeOwnedEntries deletes this command's entries from one event and returns
// the commands of those it recognised but does not own.
func removeOwnedEntries(hooks map[string]any, event, script string) (changed bool, foreign []string) {
	raw, isArray := hooks[event].([]any)
	if !isArray {
		// Some other shape entirely: not something this command wrote, and not
		// something it may discard.
		return false, nil
	}
	kept := make([]any, 0, len(raw))
	for _, e := range raw {
		rest, ours, other := splitEntry(e, script)
		changed = changed || ours
		if other != "" {
			foreign = append(foreign, other)
		}
		if !ours || rest != nil {
			kept = append(kept, rest)
		}
	}
	switch {
	case !changed:
	case len(kept) == 0:
		delete(hooks, event)
	default:
		hooks[event] = kept
	}
	return changed, foreign
}

// splitEntry takes this command's own hooks out of an entry. rest is what stays,
// the entry itself when nothing in it is ours and nil when nothing else is: a
// user can have put a hook of their own next to ours.
//
// Ownership is the whole point: only what this command installed may be rewritten
// or deleted. foreign is a hook that runs the same script from elsewhere, which
// the user registered by hand; the callers surface it instead of touching it.
func splitEntry(entry any, wantScript string) (rest any, ours bool, foreign string) {
	m, ok := entry.(map[string]any)
	if !ok {
		return entry, false, ""
	}
	inner, _ := m["hooks"].([]any)
	others := make([]any, 0, len(inner))
	for _, h := range inner {
		hm, _ := h.(map[string]any)
		c, _ := hm["command"].(string)
		switch {
		case !containsAny(c, hookMarkers):
		// wantScript is the path being installed, which for a --script override
		// is the only thing identifying it. It is compared as a path so the raw
		// form older versions wrote and the quoted form match alike.
		case (wantScript != "" && hookScriptPath(c) == wantScript) || containsAny(c, ownedDirs):
			ours = true
			continue
		case foreign == "":
			foreign = c
		}
		others = append(others, h)
	}
	switch {
	case !ours:
		return entry, false, foreign
	case len(others) == 0:
		return nil, true, ""
	}
	kept := maps.Clone(m)
	kept["hooks"] = others
	return kept, true, foreign
}

// hookScriptPath extracts the script path from a permission hook command,
// whether it is the shell-quoted form or the raw path older versions wrote.
func hookScriptPath(command string) string {
	if word, rest, ok := readQuotedWord(command); ok && (rest == "" || rest == " "+notificationArg) {
		return word
	}
	return strings.TrimSuffix(command, " "+notificationArg)
}

// statusLineCommand returns the statusLine command, empty when the entry is not
// a command object, and whether the entry is set at all.
func statusLineCommand(settings map[string]any) (cmd string, present bool) {
	v := settings[statusLineKey]
	m, _ := v.(map[string]any)
	cmd, _ = m["command"].(string)
	return cmd, v != nil
}

// applyStatusLine writes the statusLine entry, repairs the path of one this
// command owns, and leaves anything else alone, returning the notice that tells
// the user why. statusLine holds a single command, so overwriting the user's
// would silently replace their status bar.
func applyStatusLine(settings map[string]any, settingsPath, script string) (outcome hooksOutcome, notice string) {
	quoted := shellQuote(script)
	cmd, present := statusLineCommand(settings)
	if !present {
		settings[statusLineKey] = map[string]any{"type": "command", "command": quoted}
		return hooksInstalled, ""
	}
	if !strings.Contains(cmd, statusLineOwnedDir) {
		return hooksUnchanged, foreignStatusLineNotice(settingsPath, cmd, script)
	}
	repointed, ok := repointStatusLine(cmd, quoted)
	if !ok {
		return hooksUnchanged, unrepairableStatusLineNotice(settingsPath, cmd, quoted)
	}
	if repointed == cmd {
		return hooksUnchanged, ""
	}
	settings[statusLineKey].(map[string]any)["command"] = repointed
	return hooksRepaired, ""
}

// repointStatusLine rebuilds an owned command around the current script path. A
// user who chained their own statusline put a KONTOR_STATUSLINE_CMD prefix in
// front of it, and replacing the whole command would delete exactly that. A
// command that is not an optional chain prefix plus one script word is not
// rewritten, because guessing where the path ends is how it got mangled before.
func repointStatusLine(cmd, quotedScript string) (repointed string, ok bool) {
	if !strings.HasPrefix(cmd, statusLineChainEnv+"=") {
		_, isWord := scriptWord(cmd)
		return quotedScript, isWord
	}
	original, script, ok := unchainStatusLine(cmd)
	if _, isWord := scriptWord(script); !ok || !isWord {
		return "", false
	}
	return chainedStatusLine(original, quotedScript), true
}

// removeStatusLine undoes applyStatusLine for an entry this command owns. A plain
// one is deleted. One that chains the user's own command is rewritten to that
// command, because deleting it would take their status bar with it; when the
// chain cannot be unpacked the entry stays and is returned as unrestorable.
func removeStatusLine(settings map[string]any) (changed bool, unrestorable string) {
	cmd, _ := statusLineCommand(settings)
	if !strings.Contains(cmd, statusLineOwnedDir) {
		return false, ""
	}
	if !strings.Contains(cmd, statusLineChainEnv+"=") {
		delete(settings, statusLineKey)
		return true, ""
	}
	original, _, ok := unchainStatusLine(cmd)
	if !ok {
		return false, cmd
	}
	if original == "" {
		delete(settings, statusLineKey)
		return true, ""
	}
	settings[statusLineKey].(map[string]any)["command"] = original
	return true, ""
}

// unchainStatusLine is the inverse of chainedStatusLine. It returns the user's
// command and the text after it, which must mention the script. Anything else,
// including a hand-edited quoting style, is reported as not unpackable.
func unchainStatusLine(cmd string) (original, script string, ok bool) {
	rest, found := strings.CutPrefix(cmd, statusLineChainEnv+"=")
	if !found {
		return "", "", false
	}
	original, rest, ok = readQuotedWord(rest)
	if !ok || !strings.Contains(rest, statusLineOwnedDir) {
		return "", "", false
	}
	return original, strings.TrimSpace(rest), true
}

// readQuotedWord reads the word shellQuote writes, single-quoted runs and \'
// escapes up to the next space, and returns it with the text after it.
func readQuotedWord(s string) (word, rest string, ok bool) {
	var sb strings.Builder
	for s != "" && s[0] != ' ' {
		switch {
		case s[0] == '\'':
			end := strings.IndexByte(s[1:], '\'')
			if end < 0 {
				return "", "", false
			}
			sb.WriteString(s[1 : 1+end])
			s = s[end+2:]
		case strings.HasPrefix(s, `\'`):
			sb.WriteByte('\'')
			s = s[2:]
		default:
			return "", "", false
		}
	}
	return sb.String(), s, true
}

// scriptWordMeta is what stops a bare word from being a single literal path.
const scriptWordMeta = " \t\r\n'\"\\$`;&|<>(){}*?[]#!"

// scriptWord returns the literal value of s when s is exactly one shell word:
// bare, single-quoted as shellQuote writes it, or double-quoted without
// expansions.
func scriptWord(s string) (string, bool) {
	switch {
	case s == "":
		return "", false
	case s[0] == '\'':
		word, rest, closed := readQuotedWord(s)
		return word, closed && rest == ""
	case s[0] == '"':
		inner, closed := strings.CutSuffix(s[1:], `"`)
		return inner, closed && !strings.ContainsAny(inner, "\"\\$`")
	}
	return s, !strings.ContainsAny(s, scriptWordMeta)
}

// foreignStatusLineNotice tells the user what was left alone and gives them the
// exact statusLine entry that keeps their command running behind ours.
func foreignStatusLineNotice(settingsPath, foreignCmd, script string) string {
	if foreignCmd == "" {
		return fmt.Sprintf("left in place: statusLine in %s is not a command this tool can chain, so plan usage is not collected\n", settingsPath)
	}
	chained := chainedStatusLine(foreignCmd, shellQuote(script))
	var entry bytes.Buffer
	enc := json.NewEncoder(&entry)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{statusLineKey: map[string]any{"type": "command", "command": chained}})
	return fmt.Sprintf(
		"left in place: statusLine in %s already runs %s, which this command did not install,\n"+
			"so plan usage is not collected. To keep it and collect usage, replace statusLine with:\n%s",
		settingsPath, foreignCmd, entry.String())
}

// unrepairableStatusLineNotice covers an entry that is ours by path but not in a
// form repointStatusLine can rebuild without guessing.
func unrepairableStatusLineNotice(settingsPath, cmd, quotedScript string) string {
	return fmt.Sprintf(
		"left in place: statusLine in %s runs %s, which points at the dashboard's script in a form this command cannot repair — set it to run %s by hand\n",
		settingsPath, cmd, quotedScript)
}

// chainedStatusLine is the one spelling of a statusLine command that runs the
// user's own command behind the dashboard's script.
func chainedStatusLine(original, quotedScript string) string {
	return statusLineChainEnv + "=" + shellQuote(original) + " " + quotedScript
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// containsAny reports whether s contains any of the fragments. Both the marker
// and the owned directory exist in a current and a pre-rename spelling, and an
// entry written by either is this command's to repair.
func containsAny(s string, fragments []string) bool {
	for _, f := range fragments {
		if strings.Contains(s, f) {
			return true
		}
	}
	return false
}
