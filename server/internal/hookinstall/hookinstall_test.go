package hookinstall

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/hookscript"
	"github.com/spf13/cobra"
)

const testScript = "/opt/dash/kontor-hooks/kontor-permission.sh"

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestApplyPermissionHooksIsIdempotent(t *testing.T) {
	settings := map[string]any{}

	if got, err := applyPermissionHooks(settings, testScript); err != nil || got != hooksInstalled {
		t.Fatalf("first install = (%v, %v), want (installed, nil)", got, err)
	}
	if got, err := applyPermissionHooks(settings, testScript); err != nil || got != hooksUnchanged {
		t.Fatalf("second install = (%v, %v), want (unchanged, nil)", got, err)
	}

	hooks := settings["hooks"].(map[string]any)
	for _, event := range []string{"PermissionRequest", "Notification"} {
		entries, _ := hooks[event].([]any)
		if len(entries) != 1 {
			t.Fatalf("%s has %d entries, want exactly 1", event, len(entries))
		}
	}
}

// PermissionRequest fires only when Claude Code is about to ask, so it must cover
// every tool: MCP tools prompt too.
func TestThePermissionHookCoversEveryPromptAndNoOtherCall(t *testing.T) {
	settings := map[string]any{}
	mustApply(t, settings, testScript)

	hooks := settings["hooks"].(map[string]any)
	entry := hooks["PermissionRequest"].([]any)[0].(map[string]any)
	if entry["matcher"] != "*" {
		t.Fatalf("matcher = %v, want every tool", entry["matcher"])
	}
	if _, ok := hooks["PreToolUse"]; ok {
		t.Fatal("install still registers PreToolUse, which fires for every tool call")
	}
}

// The Notification hook filters by type in the settings file, so an idle
// reminder or an auth success no longer spawns a process to be discarded.
func TestNotificationHookIsFilteredByType(t *testing.T) {
	settings := map[string]any{}
	mustApply(t, settings, testScript)

	entry := settings["hooks"].(map[string]any)["Notification"].([]any)[0].(map[string]any)
	if matcher, _ := entry["matcher"].(string); matcher != "permission_prompt" {
		t.Fatalf("Notification matcher = %q, want permission_prompt", matcher)
	}
}

// The settings file is the user's own; an install must never drop what is
// already in it.
func TestApplyPermissionHooksKeepsForeignHooks(t *testing.T) {
	settings := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "Bash",
				"hooks":   []any{map[string]any{"type": "command", "command": "/usr/local/bin/my-own-guard"}},
			}},
		},
		"permissions": map[string]any{"defaultMode": "auto"},
	}

	mustApply(t, settings, testScript)

	hooks := settings["hooks"].(map[string]any)
	if entries := hooks["PreToolUse"].([]any); len(entries) != 1 {
		t.Fatalf("PreToolUse has %d entries, want the user's own one", len(entries))
	}
	if entries := hooks["PermissionRequest"].([]any); len(entries) != 1 {
		t.Fatalf("PermissionRequest has %d entries, want ours", len(entries))
	}
	if settings["permissions"] == nil {
		t.Fatal("an unrelated settings key was dropped")
	}
}

// The command written into settings is an absolute path. After a binary upgrade
// or a moved checkout it points at nothing, and Claude Code then reports a
// non-blocking hook failure on every tool call — while a basename-matching
// install cheerfully said "already installed".
func TestApplyPermissionHooksRepairsAStalePath(t *testing.T) {
	settings := map[string]any{}
	mustApply(t, settings, "/old/location/dashboard-hooks/dashboard-permission.sh")

	got, err := applyPermissionHooks(settings, testScript)
	if err != nil || got != hooksRepaired {
		t.Fatalf("re-install after a move = (%v, %v), want (repaired, nil)", got, err)
	}

	hooks := settings["hooks"].(map[string]any)
	for _, event := range []string{"PermissionRequest", "Notification"} {
		entries := hooks[event].([]any)
		if len(entries) != 1 {
			t.Fatalf("%s has %d entries — repair appended instead of replacing", event, len(entries))
		}
		cmd, _ := entries[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
		if !strings.HasPrefix(cmd, shellQuote(testScript)) {
			t.Fatalf("%s still points at %q", event, cmd)
		}
	}
}

// An entry with the right command but another matcher or timeout, read back from
// the file with its timeout as a float64, must be rewritten.
func TestApplyPermissionHooksRepairsAStaleMatcher(t *testing.T) {
	settings := map[string]any{}
	mustApply(t, settings, testScript)
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	stale := strings.Replace(string(raw), `"matcher":"*"`, `"matcher":"Bash"`, 1)
	stale = strings.Replace(stale, `"timeout":600`, `"timeout":30`, 1)
	settings = map[string]any{}
	if err := json.Unmarshal([]byte(stale), &settings); err != nil {
		t.Fatal(err)
	}

	if got, err := applyPermissionHooks(settings, testScript); err != nil || got != hooksRepaired {
		t.Fatalf("re-install over a stale matcher = (%v, %v), want (repaired, nil)", got, err)
	}
	entry := settings["hooks"].(map[string]any)["PermissionRequest"].([]any)[0].(map[string]any)
	if entry["matcher"] != "*" {
		t.Fatalf("matcher = %v", entry["matcher"])
	}
	if got, err := applyPermissionHooks(settings, testScript); err != nil || got != hooksUnchanged {
		t.Fatalf("third install = (%v, %v), want (unchanged, nil)", got, err)
	}
}

func TestRemovePermissionHooksLeavesForeignHooks(t *testing.T) {
	settings := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "Bash",
				"hooks":   []any{map[string]any{"type": "command", "command": "/usr/local/bin/my-own-guard"}},
			}},
		},
	}
	mustApply(t, settings, testScript)

	if removed, _ := removePermissionHooks(settings); !removed {
		t.Fatal("uninstall reported no change")
	}
	hooks := settings["hooks"].(map[string]any)
	entries := hooks["PreToolUse"].([]any)
	if len(entries) != 1 {
		t.Fatalf("PreToolUse has %d entries, want only the foreign one", len(entries))
	}
	if _, ok := hooks["Notification"]; ok {
		t.Fatal("an emptied event key was left behind")
	}
}

// A hooks.<event> value that is not an array is something this command did not
// write and may not discard — readSettings refuses to overwrite an unparseable
// file for the same reason.
func TestApplyPermissionHooksRefusesANonArrayValue(t *testing.T) {
	settings := map[string]any{
		"hooks": map[string]any{
			"Notification": map[string]any{"handwritten": true},
		},
	}

	if _, err := applyPermissionHooks(settings, testScript); err == nil {
		t.Fatal("install overwrote a shape it did not write")
	}
	hooks := settings["hooks"].(map[string]any)
	if _, ok := hooks["Notification"].(map[string]any); !ok {
		t.Fatalf("Notification = %#v, want the hand-written object untouched", hooks["Notification"])
	}
}

func TestRemovePermissionHooksLeavesANonArrayValueAlone(t *testing.T) {
	settings := map[string]any{
		"hooks": map[string]any{
			"Notification": map[string]any{"handwritten": true},
			"PreToolUse": []any{map[string]any{
				"hooks": []any{map[string]any{"type": "command", "command": testScript}},
			}},
		},
	}

	removePermissionHooks(settings)

	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		t.Fatal("the whole hooks key was deleted")
	}
	if _, ok := hooks["Notification"].(map[string]any); !ok {
		t.Fatalf("Notification = %#v, want the hand-written object untouched", hooks["Notification"])
	}
}

func mustApply(t *testing.T, settings map[string]any, script string) {
	t.Helper()
	if _, err := applyPermissionHooks(settings, script); err != nil {
		t.Fatalf("applyPermissionHooks: %v", err)
	}
}

func TestRemovePermissionHooksOnCleanSettings(t *testing.T) {
	settings := map[string]any{}
	if removed, _ := removePermissionHooks(settings); removed {
		t.Fatal("uninstall reported a change with nothing installed")
	}
}

// A settings file that does not parse must abort the command: overwriting it
// would discard configuration the user wrote by hand.
func TestReadSettingsRefusesInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := readSettings(path); err == nil {
		t.Fatal("readSettings accepted a malformed file")
	}
}

func TestReadSettingsTreatsAMissingFileAsEmpty(t *testing.T) {
	settings, err := readSettings(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatalf("readSettings: %v", err)
	}
	if len(settings) != 0 {
		t.Fatalf("settings = %v, want empty", settings)
	}
}

// os.WriteFile's perm applies only on create, so the previous version of this
// test proved nothing about the real target: an existing settings.json, often
// 0644. Pre-create it loose and assert the write tightens it.
func TestWriteSettingsTightensAnExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("pre-create: %v", err)
	}

	if err := writeSettings(path, map[string]any{"a": 1}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 600 — the file sits next to the hooks secret", perm)
	}
}

// A failed write must leave the original intact rather than a stump.
func TestWriteSettingsLeavesTheOriginalOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	original := []byte(`{"permissions":{"defaultMode":"auto"}}` + "\n")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatalf("pre-create: %v", err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod dir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if err := writeSettings(path, map[string]any{"a": 1}); err == nil {
		t.Fatal("writeSettings succeeded into a read-only directory")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if string(got) != string(original) {
		t.Fatalf("the original was damaged: %q", got)
	}
}

func TestWriteSettingsCreatesTheDirectoryOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude", "settings.json")
	if err := writeSettings(path, map[string]any{"a": 1}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Fatalf("dir mode = %o, want 700 — it holds transcripts and the hooks secret", perm)
	}
}

// CLAUDE_CONFIG_DIR relocates the whole config tree, so it has to win over the
// default path or the hook lands in a settings file nothing reads.
func TestResolveSettingsPathHonoursConfigDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)

	got, err := resolveSettingsPath("")
	if err != nil {
		t.Fatalf("resolveSettingsPath: %v", err)
	}
	if want := filepath.Join(dir, "settings.json"); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}

func TestResolveSettingsPathPrefersAnExplicitOverride(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	if got, _ := resolveSettingsPath("/tmp/explicit.json"); got != "/tmp/explicit.json" {
		t.Fatalf("path = %q, want the override", got)
	}
}

// The script must land on the user's machine from the binary alone: the release
// archive never carried it, so every install path except a git checkout failed.
func TestMaterialiseHookScriptWritesTheEmbeddedScript(t *testing.T) {
	dir := t.TempDir()

	path, err := materialiseHookScript("", dir)
	if err != nil {
		t.Fatalf("materialiseHookScript: %v", err)
	}
	if want := filepath.Join(dir, hookscript.Dir, hookscript.Name); path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Fatalf("mode = %o, want 700 — it runs as the user on every gated tool call", perm)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(body), "api/hooks/permission") {
		t.Fatalf("the written file is not the bridge script:\n%s", body)
	}
}

// An upgraded binary must replace a script an older one wrote.
func TestMaterialiseHookScriptOverwrites(t *testing.T) {
	dir := t.TempDir()
	path, err := materialiseHookScript("", dir)
	if err != nil {
		t.Fatalf("first install: %v", err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n# stale\n"), 0o700); err != nil {
		t.Fatalf("stale write: %v", err)
	}

	if _, err := materialiseHookScript("", dir); err != nil {
		t.Fatalf("second install: %v", err)
	}
	body, _ := os.ReadFile(path)
	if strings.Contains(string(body), "# stale") {
		t.Fatal("a stale script survived a re-install")
	}
}

// Round-trip through the real file so the two commands agree on the format.
func TestInstallThenUninstallRestoresTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	original := map[string]any{"permissions": map[string]any{"defaultMode": "auto"}}
	writeJSON(t, path, original)

	settings, err := readSettings(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	mustApply(t, settings, testScript)
	if err := writeSettings(path, settings); err != nil {
		t.Fatalf("write: %v", err)
	}

	settings, err = readSettings(path)
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	removePermissionHooks(settings)

	if _, ok := settings["hooks"]; ok {
		t.Fatalf("hooks key survived the uninstall: %v", settings["hooks"])
	}
	perms, _ := settings["permissions"].(map[string]any)
	if perms["defaultMode"] != "auto" {
		t.Fatalf("settings = %v, want the original content back", settings)
	}
}

// A hand-written entry running somebody's own copy of the script carries the
// same filename. Deleting it was the old behaviour, and it is routine in a repo
// that uses worktrees: the user's fork simply vanished on uninstall.
func TestUninstallLeavesAForeignCopyOfTheScript(t *testing.T) {
	foreignCmd := "/home/me/forks/dashboard-permission.sh"
	settings := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "Bash",
				"hooks":   []any{map[string]any{"type": "command", "command": foreignCmd}},
			}},
		},
	}

	removed, foreign := removePermissionHooks(settings)

	if removed {
		t.Fatal("uninstall claimed to remove an entry this command never installed")
	}
	if len(foreign) != 1 || foreign[0] != foreignCmd {
		t.Fatalf("foreign = %v, want the entry named so the user can act on it", foreign)
	}
	entries := settings["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(entries) != 1 {
		t.Fatalf("PreToolUse has %d entries, want the foreign one still there", len(entries))
	}
}

// Two registrations would both fire on every tool call, and silently replacing
// the user's is not this command's decision.
func TestInstallRefusesWhenAForeignCopyIsRegistered(t *testing.T) {
	settings := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "Bash",
				"hooks":   []any{map[string]any{"type": "command", "command": "/home/me/forks/dashboard-permission.sh"}},
			}},
		},
	}

	if _, err := applyPermissionHooks(settings, testScript); err == nil {
		t.Fatal("install silently replaced an entry pointing at somebody else's script")
	}
	entries := settings["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(entries) != 1 {
		t.Fatalf("PreToolUse has %d entries, want the foreign one untouched", len(entries))
	}
}

// An entry left by an older install still lives in the directory this command
// owns, so it stays repairable rather than being reported as somebody else's.
func TestAStaleEntryInTheOwnedDirectoryIsStillOurs(t *testing.T) {
	settings := map[string]any{}
	mustApply(t, settings, "/old/location/dashboard-hooks/dashboard-permission.sh")

	if _, err := applyPermissionHooks(settings, testScript); err != nil {
		t.Fatalf("re-install after a move: %v", err)
	}
	removed, foreign := removePermissionHooks(settings)
	if !removed || len(foreign) != 0 {
		t.Fatalf("uninstall = (%v, %v), want the repaired entry removed and nothing reported", removed, foreign)
	}
}

// An installation that ran a pre-rename binary has an entry pointing at the old
// directory and script name. The installer has to recognise it as its own and
// replace it; a matcher that only knows the current name appends a second entry
// and the permission hook then fires twice on every gated tool call.
func TestApplyPermissionHooksReplacesAPreRenameEntry(t *testing.T) {
	settings := map[string]any{}
	mustApply(t, settings, "/opt/dash/dashboard-hooks/dashboard-permission.sh")

	got, err := applyPermissionHooks(settings, testScript)
	if err != nil || got != hooksRepaired {
		t.Fatalf("install over a pre-rename entry = (%v, %v), want (repaired, nil)", got, err)
	}

	hooks := settings["hooks"].(map[string]any)
	for _, event := range []string{"PermissionRequest", "Notification"} {
		entries := hooks[event].([]any)
		if len(entries) != 1 {
			t.Fatalf("%s has %d entries — the pre-rename entry was not replaced", event, len(entries))
		}
		cmd, _ := entries[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
		if !strings.HasPrefix(cmd, shellQuote(testScript)) {
			t.Fatalf("%s points at %q, want the renamed script", event, cmd)
		}
	}
}

// runHooksCmd drives the real command against a temp CLAUDE_CONFIG_DIR, so the
// settings file, the materialised scripts and the printed messages are all the
// ones a user would get.
func runHooksCmd(t *testing.T, cmd *cobra.Command) (stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("hooks command: %v", err)
	}
	return out.String(), errOut.String()
}

func newConfigDir(t *testing.T, settings map[string]any) (dir, settingsPath string) {
	t.Helper()
	dir = t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	settingsPath = filepath.Join(dir, "settings.json")
	if settings != nil {
		writeJSON(t, settingsPath, settings)
	}
	return dir, settingsPath
}

func mustReadSettings(t *testing.T, path string) map[string]any {
	t.Helper()
	settings, err := readSettings(path)
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	return settings
}

func TestInstallWritesTheStatusLineWhenAbsent(t *testing.T) {
	dir, settingsPath := newConfigDir(t, nil)
	wantScript := filepath.Join(dir, hookscript.Dir, hookscript.StatuslineName)

	runHooksCmd(t, newHooksInstallCmd())

	got, _ := mustReadSettings(t, settingsPath)[statusLineKey].(map[string]any)
	if got["type"] != "command" || got["command"] != shellQuote(wantScript) {
		t.Fatalf("statusLine = %v, want a command entry for %s", got, shellQuote(wantScript))
	}
	if _, err := os.Stat(wantScript); err != nil {
		t.Fatalf("statusline script was not written: %v", err)
	}

	stdout, _ := runHooksCmd(t, newHooksInstallCmd())
	if !strings.Contains(stdout, "already installed") {
		t.Fatalf("second install printed %q, want it to report nothing changed", stdout)
	}
}

func TestInstallRepairsAnOwnedStatusLinePathAndKeepsItsOtherFields(t *testing.T) {
	dir, settingsPath := newConfigDir(t, map[string]any{statusLineKey: map[string]any{
		"type":    "command",
		"command": "/old/home/.claude/kontor-hooks/kontor-statusline.sh",
		"padding": 2,
	}})
	wantScript := filepath.Join(dir, hookscript.Dir, hookscript.StatuslineName)

	runHooksCmd(t, newHooksInstallCmd())

	got, _ := mustReadSettings(t, settingsPath)[statusLineKey].(map[string]any)
	if got["command"] != shellQuote(wantScript) || got["padding"] != float64(2) {
		t.Fatalf("statusLine = %v, want the path repaired and padding kept", got)
	}
}

// The chaining instruction the install prints puts a KONTOR_STATUSLINE_CMD prefix
// in front of the script; re-running install must not turn that back into a bare
// path and drop the user's own statusline.
func TestInstallKeepsTheChainPrefixWhenRepairingTheStatusLinePath(t *testing.T) {
	dir, settingsPath := newConfigDir(t, map[string]any{statusLineKey: map[string]any{
		"type":    "command",
		"command": "KONTOR_STATUSLINE_CMD='my status' /old/.claude/kontor-hooks/kontor-statusline.sh",
	}})
	wantScript := filepath.Join(dir, hookscript.Dir, hookscript.StatuslineName)

	runHooksCmd(t, newHooksInstallCmd())

	got, _ := mustReadSettings(t, settingsPath)[statusLineKey].(map[string]any)
	if want := "KONTOR_STATUSLINE_CMD='my status' " + shellQuote(wantScript); got["command"] != want {
		t.Fatalf("command = %q, want %q", got["command"], want)
	}
}

func TestInstallLeavesAForeignStatusLineAloneAndSaysHowToChainIt(t *testing.T) {
	foreign := map[string]any{"type": "command", "command": "~/bin/my-status.sh --fancy"}
	dir, settingsPath := newConfigDir(t, map[string]any{statusLineKey: foreign})
	wantScript := filepath.Join(dir, hookscript.Dir, hookscript.StatuslineName)

	_, stderr := runHooksCmd(t, newHooksInstallCmd())

	settings := mustReadSettings(t, settingsPath)
	if got, _ := settings[statusLineKey].(map[string]any); got["command"] != foreign["command"] || got["type"] != "command" {
		t.Fatalf("statusLine = %v, want the foreign entry untouched", got)
	}
	if _, ok := settings["hooks"]; !ok {
		t.Fatal("a foreign statusLine stopped the permission hooks from being installed")
	}
	for _, want := range []string{
		"~/bin/my-status.sh --fancy",
		"KONTOR_STATUSLINE_CMD='~/bin/my-status.sh --fancy' " + shellQuote(wantScript),
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("notice %q does not contain %q", stderr, want)
		}
	}
}

func TestShellQuoteEscapesSingleQuotes(t *testing.T) {
	if got, want := shellQuote(`echo 'hi'`), `'echo '\''hi'\'''`; got != want {
		t.Fatalf("shellQuote = %s, want %s", got, want)
	}
}

func TestUninstallRemovesAnOwnedStatusLine(t *testing.T) {
	_, settingsPath := newConfigDir(t, map[string]any{"permissions": map[string]any{"defaultMode": "auto"}})
	runHooksCmd(t, newHooksInstallCmd())

	runHooksCmd(t, newHooksUninstallCmd())

	settings := mustReadSettings(t, settingsPath)
	if _, ok := settings[statusLineKey]; ok {
		t.Fatalf("statusLine survived the uninstall: %v", settings[statusLineKey])
	}
	if _, ok := settings["hooks"]; ok {
		t.Fatalf("hooks survived the uninstall: %v", settings["hooks"])
	}
	if _, ok := settings["permissions"]; !ok {
		t.Fatal("uninstall removed settings it does not own")
	}
}

func TestUninstallLeavesAForeignStatusLine(t *testing.T) {
	foreign := map[string]any{"type": "command", "command": "~/bin/my-status.sh"}
	_, settingsPath := newConfigDir(t, map[string]any{statusLineKey: foreign})

	stdout, _ := runHooksCmd(t, newHooksUninstallCmd())

	got, _ := mustReadSettings(t, settingsPath)[statusLineKey].(map[string]any)
	if got["command"] != foreign["command"] {
		t.Fatalf("statusLine = %v, want the foreign entry untouched", got)
	}
	if !strings.Contains(stdout, "nothing to remove") {
		t.Fatalf("uninstall printed %q, want it to report nothing removed", stdout)
	}
}

// Deleting a chained statusLine would take the user's own status bar with it, so
// uninstall hands their command back. The originals cover the quoting that
// shellQuote has to survive: a single quote, shell operators and double quotes.
func TestUninstallRestoresTheChainedStatusLineCommand(t *testing.T) {
	for _, original := range []string{"~/bin/my-status.sh --fancy", `echo 'hi'`, `a && b | c "d"`} {
		_, settingsPath := newConfigDir(t, map[string]any{statusLineKey: map[string]any{
			"type":    "command",
			"command": statusLineChainEnv + "=" + shellQuote(original) + " /home/me/.claude/kontor-hooks/kontor-statusline.sh",
			"padding": 2,
		}})

		_, stderr := runHooksCmd(t, newHooksUninstallCmd())

		got, _ := mustReadSettings(t, settingsPath)[statusLineKey].(map[string]any)
		if got["command"] != original || got["type"] != "command" || got["padding"] != float64(2) {
			t.Fatalf("statusLine = %v, want command %q restored with the other fields kept", got, original)
		}
		if stderr != "" {
			t.Fatalf("restoring %q printed %q, want no notice", original, stderr)
		}
	}
}

func TestUninstallLeavesAChainItCannotUnpack(t *testing.T) {
	unpackable := []string{
		statusLineChainEnv + "=my-status /home/me/.claude/kontor-hooks/kontor-statusline.sh",
		statusLineChainEnv + `="my status" /home/me/.claude/kontor-hooks/kontor-statusline.sh`,
		statusLineChainEnv + "='my status /home/me/.claude/kontor-hooks/kontor-statusline.sh",
		"FOO=1 " + statusLineChainEnv + "='x' /home/me/.claude/kontor-hooks/kontor-statusline.sh",
	}
	for _, command := range unpackable {
		entry := map[string]any{"type": "command", "command": command}
		_, settingsPath := newConfigDir(t, map[string]any{statusLineKey: entry})

		stdout, stderr := runHooksCmd(t, newHooksUninstallCmd())

		got, _ := mustReadSettings(t, settingsPath)[statusLineKey].(map[string]any)
		if got["command"] != command {
			t.Fatalf("statusLine = %v, want %q untouched", got, command)
		}
		if !strings.Contains(stderr, command) || !strings.Contains(stdout, "nothing to remove") {
			t.Fatalf("stdout %q, stderr %q: want a notice naming %q and nothing removed", stdout, stderr, command)
		}
	}
}

const (
	oldStatusLineScript = "/old/.claude/" + hookscript.Dir + "/" + hookscript.StatuslineName
	homeStatusLineDir   = "/home/me/.claude/" + hookscript.Dir + "/"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func statusLineCommandOf(t *testing.T, settingsPath string) string {
	t.Helper()
	got, _ := mustReadSettings(t, settingsPath)[statusLineKey].(map[string]any)
	command, _ := got["command"].(string)
	return command
}

// A quoted owned path used to lose its opening quote and keep the closing one,
// which broke the status bar while the install reported success.
func TestInstallRepointsAQuotedOwnedStatusLineAndIsStableAfterwards(t *testing.T) {
	cases := map[string]struct{ before, prefix string }{
		"single quotes":         {"'" + oldStatusLineScript + "'", ""},
		"double quotes":         {`"` + oldStatusLineScript + `"`, ""},
		"chained, quoted path":  {"KONTOR_STATUSLINE_CMD='x' '" + oldStatusLineScript + "'", "KONTOR_STATUSLINE_CMD='x' "},
		"chained, dquoted path": {`KONTOR_STATUSLINE_CMD='my status' "` + oldStatusLineScript + `"`, "KONTOR_STATUSLINE_CMD='my status' "},
		"chained, bare path":    {"KONTOR_STATUSLINE_CMD='x' " + oldStatusLineScript, "KONTOR_STATUSLINE_CMD='x' "},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir, settingsPath := newConfigDir(t, map[string]any{statusLineKey: map[string]any{
				"type": "command", "command": tc.before, "padding": 2,
			}})
			want := tc.prefix + shellQuote(filepath.Join(dir, hookscript.Dir, hookscript.StatuslineName))

			runHooksCmd(t, newHooksInstallCmd())

			if got := statusLineCommandOf(t, settingsPath); got != want {
				t.Fatalf("command = %q, want %q", got, want)
			}
			first := readFile(t, settingsPath)

			stdout, _ := runHooksCmd(t, newHooksInstallCmd())

			if !strings.Contains(stdout, "already installed") {
				t.Fatalf("second install printed %q, want it to report nothing changed", stdout)
			}
			if second := readFile(t, settingsPath); second != first {
				t.Fatalf("second install rewrote the settings:\nfirst:  %s\nsecond: %s", first, second)
			}
		})
	}
}

// Claude runs the command through a shell, so an unquoted path with a space ran
// as two words, and each later install mangled it further.
func TestInstallQuotesTheStatusLineScriptSoASpaceInTheConfigDirSurvives(t *testing.T) {
	for name, before := range map[string]map[string]any{
		"fresh":   nil,
		"chained": {statusLineKey: map[string]any{"type": "command", "command": "KONTOR_STATUSLINE_CMD='x' " + oldStatusLineScript}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "John Doe", ".claude")
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			settingsPath := filepath.Join(dir, "settings.json")
			if before != nil {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				writeJSON(t, settingsPath, before)
			}
			t.Setenv("KONTOR_STATUSLINE_CMD", "")
			script := filepath.Join(dir, hookscript.Dir, hookscript.StatuslineName)

			runHooksCmd(t, newHooksInstallCmd())

			command := statusLineCommandOf(t, settingsPath)
			if !strings.HasSuffix(command, shellQuote(script)) {
				t.Fatalf("command = %q, want it to end with the quoted script %s", command, shellQuote(script))
			}
			stub := "#!/bin/sh\nprintf 'ran:%s:%s' \"$#\" \"$KONTOR_STATUSLINE_CMD\"\n"
			if err := os.WriteFile(script, []byte(stub), 0o700); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("sh", "-c", command).Output()
			if err != nil {
				t.Fatalf("sh -c %q: %v", command, err)
			}
			wantChain := ""
			if before != nil {
				wantChain = "x"
			}
			if want := "ran:0:" + wantChain; string(out) != want {
				t.Fatalf("shell ran the command as %q, want %q (one script word, no arguments)", out, want)
			}

			first := readFile(t, settingsPath)
			for range 2 {
				runHooksCmd(t, newHooksInstallCmd())
			}
			if after := readFile(t, settingsPath); after != first {
				t.Fatalf("repeated installs changed the settings:\nfirst: %s\nafter: %s", first, after)
			}
		})
	}
}

// A command that is ours but not a prefix plus one path word cannot be repaired
// without guessing, so it stays as written and the user is told what to set.
func TestInstallLeavesAnOwnedStatusLineItCannotParseAndSaysSo(t *testing.T) {
	unparseable := []string{
		"KONTOR_STATUSLINE_CMD='x' /Users/John Doe/.claude/kontor-hooks/kontor-statusline.sh",
		"/Users/John /Users/John Doe/.claude/kontor-hooks/kontor-statusline.sh",
		"FOO=1 '" + oldStatusLineScript + "'",
		"'" + oldStatusLineScript + "' --extra",
		"KONTOR_STATUSLINE_CMD=my-status " + oldStatusLineScript,
		"KONTOR_STATUSLINE_CMD='x' '" + oldStatusLineScript,
	}
	for _, command := range unparseable {
		dir, settingsPath := newConfigDir(t, map[string]any{statusLineKey: map[string]any{"type": "command", "command": command}})
		script := filepath.Join(dir, hookscript.Dir, hookscript.StatuslineName)

		stdout, stderr := runHooksCmd(t, newHooksInstallCmd())

		if got := statusLineCommandOf(t, settingsPath); got != command {
			t.Fatalf("command = %q, want %q untouched", got, command)
		}
		for _, want := range []string{command, shellQuote(script)} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("notice %q does not contain %q", stderr, want)
			}
		}
		if _, ok := mustReadSettings(t, settingsPath)["hooks"]; !ok {
			t.Fatal("an unparseable statusLine stopped the permission hooks from being installed")
		}
		if strings.Contains(stdout, "updated") {
			t.Fatalf("install printed %q for a statusLine it left untouched", stdout)
		}
	}
}

func TestInstallDoesNotClaimAlreadyInstalledWhileTheStatusLineIsForeign(t *testing.T) {
	foreign := map[string]any{"type": "command", "command": "~/bin/my-status.sh --fancy"}
	_, settingsPath := newConfigDir(t, map[string]any{statusLineKey: foreign})
	runHooksCmd(t, newHooksInstallCmd())

	stdout, stderr := runHooksCmd(t, newHooksInstallCmd())

	if strings.Contains(stdout, "already installed") {
		t.Fatalf("second install printed %q although the statusLine was never installed", stdout)
	}
	if !strings.Contains(stderr, "~/bin/my-status.sh --fancy") {
		t.Fatalf("notice %q no longer explains the foreign statusLine", stderr)
	}
	if got := statusLineCommandOf(t, settingsPath); got != foreign["command"] {
		t.Fatalf("command = %q, want the foreign entry untouched", got)
	}
}

func TestUninstallHandlesQuotedStatusLinePaths(t *testing.T) {
	removed := []string{
		"'" + homeStatusLineDir + hookscript.StatuslineName + "'",
		`"` + homeStatusLineDir + hookscript.StatuslineName + `"`,
	}
	for _, command := range removed {
		_, settingsPath := newConfigDir(t, map[string]any{statusLineKey: map[string]any{"type": "command", "command": command}})

		runHooksCmd(t, newHooksUninstallCmd())

		if _, ok := mustReadSettings(t, settingsPath)[statusLineKey]; ok {
			t.Fatalf("statusLine %q survived the uninstall", command)
		}
	}

	for _, path := range []string{
		"'" + homeStatusLineDir + hookscript.StatuslineName + "'",
		`"` + homeStatusLineDir + hookscript.StatuslineName + `"`,
	} {
		_, settingsPath := newConfigDir(t, map[string]any{statusLineKey: map[string]any{
			"type": "command", "command": "KONTOR_STATUSLINE_CMD='my status' " + path, "padding": 2,
		}})

		_, stderr := runHooksCmd(t, newHooksUninstallCmd())

		got, _ := mustReadSettings(t, settingsPath)[statusLineKey].(map[string]any)
		if got["command"] != "my status" || got["padding"] != float64(2) || stderr != "" {
			t.Fatalf("statusLine = %v, stderr %q, want the chained command restored for %s", got, stderr, path)
		}
	}
}

func TestUninstallRemovesTheStatusLineWhenTheChainedCommandWasEmpty(t *testing.T) {
	for _, chain := range []string{"KONTOR_STATUSLINE_CMD='' ", "KONTOR_STATUSLINE_CMD= "} {
		_, settingsPath := newConfigDir(t, map[string]any{statusLineKey: map[string]any{
			"type": "command", "command": chain + homeStatusLineDir + hookscript.StatuslineName, "padding": 2,
		}})

		stdout, _ := runHooksCmd(t, newHooksUninstallCmd())

		if got, ok := mustReadSettings(t, settingsPath)[statusLineKey]; ok {
			t.Fatalf("statusLine = %v after restoring an empty chained command, want the key removed", got)
		}
		if !strings.Contains(stdout, "removed") {
			t.Fatalf("uninstall printed %q, want it to report the removal", stdout)
		}
	}
}

const (
	spacedScript   = "/Users/John Doe/.claude/kontor-hooks/kontor-permission.sh"
	overrideScript = "/dev/checkout/my hooks/kontor-permission.sh"
)

var foreignPreToolUse = map[string]any{
	"matcher": "Bash",
	"hooks":   []any{map[string]any{"type": "command", "command": "/usr/local/bin/my-guard.sh"}},
}

func hookEntry(command string) map[string]any {
	return map[string]any{
		"matcher": "Bash",
		"hooks":   []any{map[string]any{"type": "command", "command": command}},
	}
}

// legacyPermissionSettings is what older versions wrote: the script path raw,
// with the foreign hook the user registered next to it.
func legacyPermissionSettings(script string) map[string]any {
	return map[string]any{"hooks": map[string]any{
		"PreToolUse":   []any{foreignPreToolUse, hookEntry(script)},
		"Notification": []any{hookEntry(script + " " + notificationArg)},
	}}
}

func hookCommands(t *testing.T, settings map[string]any, event string) []string {
	t.Helper()
	var out []string
	for _, e := range settings["hooks"].(map[string]any)[event].([]any) {
		for _, h := range e.(map[string]any)["hooks"].([]any) {
			out = append(out, h.(map[string]any)["command"].(string))
		}
	}
	return out
}

func TestInstallQuotesThePermissionHookScriptSoASpaceInTheConfigDirSurvives(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "John Doe", ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	settingsPath := filepath.Join(dir, "settings.json")
	script := filepath.Join(dir, hookscript.Dir, hookscript.Name)

	runHooksCmd(t, newHooksInstallCmd())

	settings := mustReadSettings(t, settingsPath)
	stub := "#!/bin/sh\nprintf 'ran:%s:%s' \"$#\" \"$1\"\n"
	if err := os.WriteFile(script, []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}
	for event, want := range map[string]string{
		"PermissionRequest": "ran:0:",
		"Notification":      "ran:1:" + notificationArg,
	} {
		commands := hookCommands(t, settings, event)
		if len(commands) != 1 || !strings.HasPrefix(commands[0], shellQuote(script)) {
			t.Fatalf("%s commands = %q, want one starting with the quoted script %s", event, commands, shellQuote(script))
		}
		out, err := exec.Command("sh", "-c", commands[0]).Output()
		if err != nil {
			t.Fatalf("sh -c %q: %v", commands[0], err)
		}
		if string(out) != want {
			t.Fatalf("%s: shell ran %q as %q, want %q", event, commands[0], out, want)
		}
	}

	first := readFile(t, settingsPath)
	stdout, _ := runHooksCmd(t, newHooksInstallCmd())
	if after := readFile(t, settingsPath); after != first {
		t.Fatalf("second install changed the settings:\nfirst: %s\nafter: %s", first, after)
	}
	if !strings.Contains(stdout, "already installed") {
		t.Fatalf("second install said %q, want \"already installed\"", stdout)
	}
}

func TestInstallMigratesALegacyRawPermissionHookInPlace(t *testing.T) {
	for name, tc := range map[string]struct{ legacy, install string }{
		"owned dir, broken unquoted space": {spacedScript, spacedScript},
		"owned dir, plain path":            {testScript, testScript},
		"--script override":                {overrideScript, overrideScript},
	} {
		t.Run(name, func(t *testing.T) {
			settings := legacyPermissionSettings(tc.legacy)

			got, err := applyPermissionHooks(settings, tc.install)
			if err != nil || got != hooksRepaired {
				t.Fatalf("install over a legacy entry = (%v, %v), want (repaired, nil)", got, err)
			}

			// Both registered would run one after the other on every prompt.
			pre := hookCommands(t, settings, "PreToolUse")
			if want := []string{"/usr/local/bin/my-guard.sh"}; !slicesEqual(pre, want) {
				t.Fatalf("PreToolUse = %q, want %q (foreign untouched, ours gone)", pre, want)
			}
			permission := hookCommands(t, settings, "PermissionRequest")
			if want := []string{shellQuote(tc.install)}; !slicesEqual(permission, want) {
				t.Fatalf("PermissionRequest = %q, want %q", permission, want)
			}
			notify := hookCommands(t, settings, "Notification")
			if want := []string{shellQuote(tc.install) + " " + notificationArg}; !slicesEqual(notify, want) {
				t.Fatalf("Notification = %q, want %q", notify, want)
			}
			if got, err := applyPermissionHooks(settings, tc.install); err != nil || got != hooksUnchanged {
				t.Fatalf("second install = (%v, %v), want (unchanged, nil)", got, err)
			}
		})
	}
}

func TestUninstallRemovesLegacyAndQuotedPermissionHooks(t *testing.T) {
	quoted := map[string]any{}
	mustApply(t, quoted, spacedScript)
	quoted["hooks"].(map[string]any)["PreToolUse"] = []any{foreignPreToolUse}

	for name, settings := range map[string]map[string]any{
		"legacy raw":               legacyPermissionSettings(testScript),
		"legacy raw, broken space": legacyPermissionSettings(spacedScript),
		"quoted":                   quoted,
	} {
		t.Run(name, func(t *testing.T) {
			removed, foreign := removePermissionHooks(settings)

			if !removed || len(foreign) != 0 {
				t.Fatalf("uninstall = (%v, %v), want ours removed and nothing reported", removed, foreign)
			}
			pre := hookCommands(t, settings, "PreToolUse")
			if !slicesEqual(pre, []string{"/usr/local/bin/my-guard.sh"}) {
				t.Fatalf("PreToolUse = %q, want only the foreign hook left", pre)
			}
			for _, event := range []string{"PermissionRequest", "Notification"} {
				if _, present := settings["hooks"].(map[string]any)[event]; present {
					t.Fatalf("%s entry survived uninstall", event)
				}
			}
		})
	}
}

func slicesEqual(a, b []string) bool {
	return len(a) == len(b) && (len(a) == 0 || strings.Join(a, "\x00") == strings.Join(b, "\x00"))
}

func TestCheckFollowsInstallFromMissingToInstalledToOutdated(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)

	state, path, err := Check()
	if err != nil || state != StateMissing || path != filepath.Join(dir, "settings.json") {
		t.Fatalf("before install: %s %s %v", state, path, err)
	}
	res, err := Install()
	if err != nil || !res.Changed {
		t.Fatalf("install: %+v %v", res, err)
	}
	if state, _, err = Check(); err != nil || state != StateInstalled {
		t.Fatalf("after install: %s %v", state, err)
	}
	if res, err = Install(); err != nil || res.Changed {
		t.Fatalf("second install must change nothing: %+v %v", res, err)
	}
	// A script left behind by an older binary.
	if err := os.WriteFile(filepath.Join(dir, hookscript.Dir, hookscript.Name), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if state, _, err = Check(); err != nil || state != StateOutdated {
		t.Fatalf("stale script: %s %v", state, err)
	}
}

// What `kontor hooks install` wrote up to 0.4.0-rc.3. Settings › Hooks offers the
// update for a State of "outdated".
func TestCheckReportsThePreToolUseInstallAsOutdatedUntilItIsReplaced(t *testing.T) {
	dir, settingsPath := newConfigDir(t, nil)
	script := shellQuote(filepath.Join(dir, hookscript.Dir, hookscript.Name))
	writeJSON(t, settingsPath, map[string]any{"hooks": map[string]any{
		"PreToolUse": []any{foreignPreToolUse, map[string]any{
			"matcher": "Bash|Write|Edit|MultiEdit|NotebookEdit|WebFetch|AskUserQuestion",
			"hooks":   []any{map[string]any{"type": "command", "command": script, "timeout": 600}},
		}},
		"Notification": []any{map[string]any{
			"matcher": "permission_prompt",
			"hooks":   []any{map[string]any{"type": "command", "command": script + " notification", "timeout": 5}},
		}},
	}})

	if state, _, err := Check(); err != nil || state != StateOutdated {
		t.Fatalf("before the update: %s %v", state, err)
	}
	if _, err := Install(); err != nil {
		t.Fatal(err)
	}
	if state, _, err := Check(); err != nil || state != StateInstalled {
		t.Fatalf("after the update: %s %v", state, err)
	}
	settings := mustReadSettings(t, settingsPath)
	if pre := hookCommands(t, settings, "PreToolUse"); !slicesEqual(pre, []string{"/usr/local/bin/my-guard.sh"}) {
		t.Fatalf("PreToolUse = %q, want only the user's own hook", pre)
	}
}

// A user can put a hook of their own next to ours in one entry. It may be what
// blocks a dangerous call, so neither install nor uninstall may drop it.
func TestAUsersHookSharingOurEntryIsKept(t *testing.T) {
	const guard = "/home/me/my-guard.sh"
	entry := func(matcher string, commands ...string) map[string]any {
		var inner []any
		for _, c := range commands {
			inner = append(inner, map[string]any{"type": "command", "command": c})
		}
		return map[string]any{"matcher": matcher, "hooks": inner}
	}
	guards := func(settings map[string]any, event, matcher string) int {
		n := 0
		hooks, _ := settings["hooks"].(map[string]any)
		entries, _ := hooks[event].([]any)
		for _, e := range entries {
			m := e.(map[string]any)
			for _, h := range m["hooks"].([]any) {
				if h.(map[string]any)["command"] == guard && m["matcher"] == matcher {
					n++
				}
			}
		}
		return n
	}
	for _, event := range []string{replacedEvent, permissionEvent, "Notification"} {
		t.Run(event, func(t *testing.T) {
			settings := map[string]any{"hooks": map[string]any{
				event: []any{entry("Bash|Write", testScript, guard)},
			}}
			mustApply(t, settings, testScript)
			if guards(settings, event, "Bash|Write") != 1 {
				t.Fatalf("install dropped the user's hook: %v", settings)
			}
			if got, err := applyPermissionHooks(settings, testScript); err != nil || got != hooksUnchanged {
				t.Fatalf("second install = (%v, %v), want unchanged", got, err)
			}
			if removed, foreign := removePermissionHooks(settings); !removed || len(foreign) != 0 {
				t.Fatalf("uninstall = (%v, %v)", removed, foreign)
			}
			if guards(settings, event, "Bash|Write") != 1 || len(settings["hooks"].(map[string]any)) != 1 {
				t.Fatalf("uninstall left %v, want only the user's hook", settings)
			}
		})
	}
}
