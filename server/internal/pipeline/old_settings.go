package pipeline

import (
	"context"
	"encoding/json"
	"errors"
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
// So does a settings.json with anything in it that Kontor didn't write.
//
// shortcut: an allow rule the user added to such a settings.json can't be told from
// Kontor's, so the removed lists go to the log.
//
// shortcut: deny rules merged into settings.local.json stay, because they carry no
// mark; remove them by hand if a task that may push is refused.
func removeOldSettings(ctx context.Context, dir string) {
	if path, settings := oldSettings(ctx, dir, "settings.json", oldSettingsMark); settings != nil {
		if perms, ok := settings["permissions"].(map[string]any); ok && settings[oldSettingsMark] == true && len(settings) == 2 && onlyKontorsRules(perms) {
			slog.Info("removing the permission lists of an older version", "path", path, "permissions", perms)
			logOldSettings(path, os.Remove(path))
		}
	}

	path, settings := oldSettings(ctx, dir, "settings.local.json", oldLocalSettingsMark)
	marked, _ := settings[oldLocalSettingsMark].([]any)
	if len(marked) == 0 {
		return
	}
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

// removeOldSettingsOfTasks runs removeOldSettings once at the start: in the worktree of a
// finished task the file counts as uncommitted work and turns the landing buttons off.
func (o *PipelineOrchestrator) removeOldSettingsOfTasks(ctx context.Context) {
	tasks, err := o.opts.TaskRepo.ListForUser(ctx, "", true)
	if err != nil {
		slog.Warn("looking for permission lists of an older version failed", "err", err)
		return
	}
	for _, task := range tasks {
		dir := strOrEmpty(task.WorktreePath)
		if dir == "" {
			continue
		}
		// An agent that outlived the older version may still read the file.
		if busy, err := o.hasWriter(ctx, task.ID); err == nil && !busy {
			removeOldSettings(ctx, dir)
		}
	}
}

func onlyKontorsRules(perms map[string]any) bool {
	for key, rules := range perms {
		if key != "allow" && key != "deny" {
			return false
		}
		list, _ := rules.([]any)
		if key == "deny" && slices.ContainsFunc(list, func(e any) bool {
			rule, _ := e.(string)
			return rule != "Bash(git push:*)" && !strings.HasPrefix(rule, "mcp__")
		}) {
			return false
		}
	}
	return true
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
	if !inRepository(dir) {
		return path, settings
	}
	tracked, err := gitRunner.Output(ctx, dir, "ls-files", "--", ".claude/"+name)
	if err == nil && tracked != "" {
		tracked, err = gitRunner.Output(ctx, dir, "cat-file", "blob", ":./.claude/"+name)
	}
	if err != nil || strings.Contains(tracked, `"`+mark+`"`) {
		return path, nil
	}
	return path, settings
}

// inRepository doesn't ask git, which fails the same way when it can't read the repository.
func inRepository(dir string) bool {
	for ; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, os.ErrNotExist) {
			return true
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

func logOldSettings(path string, err error) {
	if err != nil {
		slog.Warn("removing the permission lists of an older version failed", "path", path, "err", err)
	}
}
