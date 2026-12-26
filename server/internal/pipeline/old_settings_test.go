package pipeline_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

// spawnIn runs a stage agent that executes script in dir and waits for its end.
func spawnIn(t *testing.T, dir, script string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "agent.sh")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\ntouch "+bin+".done\n"), 0o700))
	result, err := pipeline.SpawnStageAgent(pipeline.SpawnAgentOptions{
		Task: &ent.Task{ID: "t-dir", Cwd: dir, Autonomy: "full"}, StageRun: &ent.StageRun{ID: "r-dir"},
		EnableChannel: true, Spawner: &ent.Spawner{Command: bin},
	})
	require.NoError(t, err)
	t.Cleanup(result.Cleanup)
	if p, err := os.FindProcess(result.PID); err == nil {
		_, _ = p.Wait()
	}
	require.Eventually(t, func() bool { _, err := os.Stat(bin + ".done"); return err == nil }, 5*time.Second, 20*time.Millisecond)
	result.Cleanup()
}

func TestSpawnStageAgent_AnAgentThatCommitsEverythingCommitsNothingOfKontor(t *testing.T) {
	for name, existing := range map[string]string{"no settings": "", "the project's own settings": `{"model":"opus"}`} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			initRepo(t, dir)
			if existing != "" {
				writeClaudeFile(t, dir, "settings.json", existing)
				runGit(t, dir, "add", ".")
				runGit(t, dir, "commit", "-m", "settings")
			}
			spawnIn(t, dir, "echo x > work.txt; git add -A -f . && git commit -q -m work")

			require.Equal(t, "work.txt", gitOutput(t, dir, "show", "--format=", "--name-only", "HEAD"))
			require.Empty(t, gitOutput(t, dir, "status", "--porcelain"))
		})
	}
}

func writeClaudeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, ".claude", name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestSpawnStageAgent_CleansUpWhatOlderVersionsLeftBehind(t *testing.T) {
	const (
		own   = `{"_dashboardManaged":true,"permissions":{"allow":["Bash"],"deny":["Bash(git push:*)"]}}`
		local = `{"_dashboardManagedAllows":["Bash"],"permissions":{"allow":["Bash","Read"]}}`
	)
	for name, tc := range map[string]struct {
		file, content string
		git           []string // run after writing the file
		want          string   // "" = the file is gone
	}{
		"Kontor's file":                        {file: "settings.json", content: own},
		"Kontor's file, extended by a user":    {file: "settings.json", content: `{"_dashboardManaged":true,"model":"opus","permissions":{}}`, want: `{"_dashboardManaged":true,"model":"opus","permissions":{}}`},
		"a deny rule of the user":              {file: "settings.json", content: `{"_dashboardManaged":true,"permissions":{"allow":["Bash"],"deny":["Bash(git push:*)","Read(./secrets/**)"]}}`, want: `{"_dashboardManaged":true,"permissions":{"allow":["Bash"],"deny":["Bash(git push:*)","Read(./secrets/**)"]}}`},
		"a mode set by the user":               {file: "settings.json", content: `{"_dashboardManaged":true,"permissions":{"allow":["Bash"],"defaultMode":"plan"}}`, want: `{"_dashboardManaged":true,"permissions":{"allow":["Bash"],"defaultMode":"plan"}}`},
		"the mark is false":                    {file: "settings.json", content: `{"_dashboardManaged":false,"permissions":{"allow":["Bash"]}}`, want: `{"_dashboardManaged":false,"permissions":{"allow":["Bash"]}}`},
		"Kontor's file with application rules": {file: "settings.json", content: `{"_dashboardManaged":true,"permissions":{"allow":["mcp__mail__search"],"deny":["mcp__mail__send"]}}`},
		"a user's file":                        {file: "settings.json", content: `{"permissions":{"allow":["Read"]}}`, want: `{"permissions":{"allow":["Read"]}}`},
		"Kontor's file, committed":             {file: "settings.json", content: own, git: []string{"commit", "-m", "all"}, want: own},
		"Kontor's entries in a user's file":    {file: "settings.local.json", content: local, want: `{"permissions":{"allow":["Read"]}}`},
		"entries that are no rules":            {file: "settings.local.json", content: `{"_dashboardManagedAllows":[{}],"permissions":{"allow":[{}]}}`, want: `{"permissions":{"allow":[{}]}}`},
		"only Kontor's entries":                {file: "settings.local.json", content: `{"_dashboardManagedAllows":["Bash"],"permissions":{"allow":["Bash"]}}`},
		"Kontor's entries, committed":          {file: "settings.local.json", content: local, git: []string{"commit", "-m", "all"}, want: local},
		"a user's local file without a mark":   {file: "settings.local.json", content: `{"permissions":{"allow":["Bash"]}}`, want: `{"permissions":{"allow":["Bash"]}}`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			initRepo(t, dir)
			path := writeClaudeFile(t, dir, tc.file, tc.content)
			if tc.git != nil {
				runGit(t, dir, "add", "-f", ".")
				runGit(t, dir, tc.git...)
			}
			spawnIn(t, dir, "")

			data, err := os.ReadFile(path)
			if tc.want == "" {
				require.ErrorIs(t, err, os.ErrNotExist)
				return
			}
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(data))
			if tc.git != nil {
				require.Empty(t, gitOutput(t, dir, "status", "--porcelain"))
			}
		})
	}
}

func TestSpawnStageAgent_KeepsSettingsWhenGitCannotAnswer(t *testing.T) {
	const (
		own   = `{"_dashboardManaged":true,"permissions":{"allow":["Bash"]}}`
		local = `{"_dashboardManagedAllows":["Bash"],"permissions":{"allow":["Bash"]}}`
	)
	for name, breakGit := range map[string]func(t *testing.T, repoDir string){
		"unreadable config": func(t *testing.T, repoDir string) {
			require.NoError(t, os.WriteFile(filepath.Join(repoDir, ".git", "config"), []byte("[broken"), 0o600))
		},
		"the repository of the worktree is gone": func(t *testing.T, repoDir string) {
			require.NoError(t, os.RemoveAll(repoDir))
		},
	} {
		t.Run(name, func(t *testing.T) {
			repoDir, dir := t.TempDir(), filepath.Join(t.TempDir(), "wt")
			initRepo(t, repoDir)
			runGit(t, repoDir, "worktree", "add", dir)
			paths := []string{writeClaudeFile(t, dir, "settings.json", own), writeClaudeFile(t, dir, "settings.local.json", local)}
			runGit(t, dir, "add", "-f", ".")
			runGit(t, dir, "commit", "-m", "all")
			breakGit(t, repoDir)
			spawnIn(t, dir, "")
			for i, want := range []string{own, local} {
				data, err := os.ReadFile(paths[i])
				require.NoError(t, err)
				require.Equal(t, want, string(data))
			}
		})
	}
}

func TestSpawnStageAgent_CleansUpInAFolderWithoutGit(t *testing.T) {
	dir := t.TempDir()
	if exec.Command("git", "-C", dir, "rev-parse").Run() == nil {
		t.Skip("the temp folder lies in a repository")
	}
	path := writeClaudeFile(t, dir, "settings.json", `{"_dashboardManaged":true,"permissions":{"allow":[]}}`)
	spawnIn(t, dir, "")
	require.NoFileExists(t, path)
}
