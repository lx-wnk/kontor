package pipeline

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Up to 0.4.0-rc.4 a run wrote its permission lists into .claude of the folder it
// worked in, marked with one of these keys. They only travel as flags now.
const (
	oldSettingsMark      = "_dashboardManaged"
	oldLocalSettingsMark = "_dashboardManagedAllows"
)

// removeOldSettings takes away what a run of an older version left in dir when the
// server stopped before the run did. A file that is part of a commit, or staged for
// one, stays as it is: it is a change of the branch, and the changes view shows it.
//
// shortcut: deny rules merged into settings.local.json stay, because they carry no
// mark; remove them by hand if a task that may push is refused.
func removeOldSettings(ctx context.Context, dir string) {
	if path, settings := oldSettings(ctx, dir, "settings.json", oldSettingsMark); settings != nil {
		// Any further key is the user's.
		if _, ok := settings["permissions"]; ok && len(settings) == 2 {
			logOldSettings(path, os.Remove(path))
		}
	}

	path, settings := oldSettings(ctx, dir, "settings.local.json", oldLocalSettingsMark)
	if settings == nil {
		return
	}
	marked, _ := settings[oldLocalSettingsMark].([]any)
	delete(settings, oldLocalSettingsMark)
	if perms, ok := settings["permissions"].(map[string]any); ok {
		if allow, ok := perms["allow"].([]any); ok {
			allow = slices.DeleteFunc(allow, func(e any) bool {
				_, isString := e.(string) // comparing two maps would panic
				return isString && slices.Contains(marked, e)
			})
			perms["allow"] = allow
			if len(allow) == 0 {
				delete(perms, "allow")
			}
		}
		if len(perms) == 0 {
			delete(settings, "permissions")
		}
	}
	if len(settings) == 0 {
		logOldSettings(path, os.Remove(path))
		return
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err == nil {
		err = os.WriteFile(path, data, 0o600)
	}
	logOldSettings(path, err)
}

// oldSettings reads a settings file that carries mark; nil when there is none to clean up.
func oldSettings(ctx context.Context, dir, name, mark string) (string, map[string]any) {
	path := filepath.Join(dir, ".claude", name)
	data, err := os.ReadFile(path)
	if err != nil {
		return path, nil
	}
	var settings map[string]any
	if json.Unmarshal(data, &settings) != nil {
		return path, nil
	}
	if _, marked := settings[mark]; !marked {
		return path, nil
	}
	if staged, err := gitRunner.Output(ctx, dir, "cat-file", "blob", ":./.claude/"+name); err == nil && strings.Contains(staged, `"`+mark+`"`) {
		return path, nil
	}
	return path, settings
}

func logOldSettings(path string, err error) {
	if err != nil {
		slog.Warn("removing the permission lists of an older version failed", "path", path, "err", err)
	}
}
