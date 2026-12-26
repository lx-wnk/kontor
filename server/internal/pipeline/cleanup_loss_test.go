package pipeline_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

// Everything is pushed in each case, so only what is in the folder decides.
func TestTerminalCleanup_KeepsAWorktreeWithFilesThatAreNowhereElse(t *testing.T) {
	write := func(t *testing.T, path, content string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	nested := func(t *testing.T, dir string) {
		t.Helper()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "nested"), 0o750))
		initRepo(t, filepath.Join(dir, "nested"))
		commitFile(t, filepath.Join(dir, "nested"), "only-here.txt")
	}
	cases := map[string]struct {
		arrange func(t *testing.T, repoDir, dir string)
		file    string // must survive; "" = the worktree goes
	}{
		"nothing but pushed commits": {func(*testing.T, string, string) {}, ""},
		"ignored file": {func(t *testing.T, _, dir string) {
			write(t, filepath.Join(dir, ".gitignore"), "*.log\n")
			runGit(t, dir, "add", ".gitignore")
			runGit(t, dir, "commit", "-m", "ignore")
			write(t, filepath.Join(dir, "build.log"), "x")
		}, ""},
		"uncommitted file": {func(t *testing.T, _, dir string) { write(t, filepath.Join(dir, "new.txt"), "x") }, "new.txt"},
		"nested repository committed as a pointer": {func(t *testing.T, _, dir string) {
			nested(t, dir)
			runGit(t, dir, "add", "nested")
			runGit(t, dir, "commit", "-m", "pointer")
		}, "nested/only-here.txt"},
		"untracked files hidden by the user's settings": {func(t *testing.T, repoDir, dir string) {
			runGit(t, repoDir, "config", "status.showUntrackedFiles", "no")
			write(t, filepath.Join(dir, "new.txt"), "x")
		}, "new.txt"},
		"change to a file git was told to overlook": {func(t *testing.T, _, dir string) {
			runGit(t, dir, "update-index", "--assume-unchanged", "work.txt")
			write(t, filepath.Join(dir, "work.txt"), "edited")
		}, "work.txt"},
		"git status fails": {func(t *testing.T, _, dir string) {
			write(t, filepath.Join(dir, "new.txt"), "x")
			write(t, gitOutput(t, dir, "rev-parse", "--path-format=absolute", "--git-path", "index"), "broken")
		}, "new.txt"},
	}
	ends := map[string]func(t *testing.T, f *followUpFixture, task *ent.Task){
		"last run ends": func(t *testing.T, f *followUpFixture, task *ent.Task) {
			setStage(t, f.tasks, task.ID, "finalization")
			run, err := f.runs.Create(context.Background(), repo.CreateStageRunInput{TaskID: task.ID, Stage: "finalization", Iteration: 1})
			require.NoError(t, err)
			setRunStatus(t, f.runs, run.ID, "running")
			_, err = f.orch.ApplyTransitionForTest(context.Background(), f.task(t, task.ID), mustRun(t, f.runs, run.ID), pipeline.DoneTransition{})
			require.NoError(t, err)
			require.Equal(t, "done", f.task(t, task.ID).CurrentStage)
		},
		"completed by hand": func(_ *testing.T, f *followUpFixture, task *ent.Task) {
			f.orch.NotifyTaskTerminated(context.Background(), task.ID, "done")
		},
	}
	for name, tc := range cases {
		for end, finish := range ends {
			t.Run(name+"/"+end, func(t *testing.T) {
				f := newFollowUpFixture(t, nil)
				task := f.finishedTask(t, "loss", nil)
				dir := *task.WorktreePath
				tc.arrange(t, f.repoDir, dir)
				origin := filepath.Join(t.TempDir(), "origin.git")
				runGit(t, t.TempDir(), "init", "--bare", origin)
				runGit(t, f.repoDir, "remote", "add", "origin", origin)
				runGit(t, f.repoDir, "push", "origin", "feat/loss")

				finish(t, f, task)

				if tc.file == "" {
					require.NoDirExists(t, dir)
					require.Nil(t, f.task(t, task.ID).WorktreePath)
					return
				}
				require.FileExists(t, filepath.Join(dir, tc.file))
				require.Equal(t, dir, *f.task(t, task.ID).WorktreePath)
				events, err := repo.NewAuditEventRepo(f.bundle.Client).ListForTask(context.Background(), task.ID)
				require.NoError(t, err)
				require.True(t, hasAction(events, "worktree_retained_unpushed"))
			})
		}
	}
}
