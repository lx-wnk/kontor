package pipeline_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// stubGit puts a git in PATH that runs script before the real one. $GIT is the real one.
func stubGit(t *testing.T, script string) {
	t.Helper()
	real, err := exec.LookPath("git")
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "git"), []byte(fmt.Sprintf("#!/bin/sh\nGIT=%s\n%s\nexec $GIT \"$@\"\n", real, script)), 0o755))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	pipeline.UseGitFromPathForTest(t)
}

func (l *landingLab) read(dir, name string) string {
	l.t.Helper()
	got, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(l.t, err)
	return string(got)
}

// runNamed runs the command a refusal names after intro, as the user would.
func (l *landingLab) runNamed(refusal *taskwork.Refusal, intro string) {
	l.t.Helper()
	_, command, ok := strings.Cut(refusal.Message, intro)
	require.True(l.t, ok, refusal.Message)
	command, _, ok = strings.Cut(command, " there.")
	require.True(l.t, ok, refusal.Message)
	for part := range strings.SplitSeq(command, ", then ") {
		cmd := exec.Command("sh", "-c", part)
		cmd.Dir = l.repoDir
		out, err := cmd.CombinedOutput()
		require.NoError(l.t, err, "%s: %s", part, out)
	}
}

// requireNotLanded checks that the task can still be landed later.
func (l *landingLab) requireNotLanded(task *ent.Task) {
	l.t.Helper()
	require.Nil(l.t, taskwork.LandingOf(l.reload(task)))
	require.DirExists(l.t, *task.WorktreePath)
	require.True(l.t, l.hasBranch("feat/task"))
}

// Git protects untracked files from a merge, but silently replaces ignored ones.
func TestMergeTask_KeepsIgnoredFilesInTheWay(t *testing.T) {
	env := func(l *landingLab, wt string) {
		l.write(l.repoDir, ".env", "USER SECRET")
		l.write(wt, ".env", "agent")
	}
	for name, tc := range map[string]struct {
		arrange    func(l *landingLab, wt string)
		code       string
		file, want string // in the project folder
		named      []string
	}{
		"merge would succeed": {env, "dirty_checkout", ".env", "USER SECRET", []string{".env"}},
		"hook would fail": {func(l *landingLab, wt string) {
			env(l, wt)
			l.hook("pre-merge-commit", "exit 1")
		}, "dirty_checkout", ".env", "USER SECRET", []string{".env"}},
		"conflict elsewhere": {func(l *landingLab, wt string) {
			env(l, wt)
			l.write(wt, "shared.txt", "task\n")
			l.commit(l.repoDir, "shared.txt", "main\n")
		}, "conflict", ".env", "USER SECRET", []string{"shared.txt"}},
		"ignored folder where the branch has a file": {func(l *landingLab, wt string) {
			l.write(l.repoDir, "build/out.js", "built")
			l.write(wt, "build", "agent")
		}, "dirty_checkout", "build/out.js", "built", []string{"build/"}},
		"ignored file where the branch has a folder": {func(l *landingLab, wt string) {
			l.write(l.repoDir, "build", "built")
			l.write(wt, "build/deep/out.js", "agent")
		}, "dirty_checkout", "build", "built", []string{"build"}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			l.commit(l.repoDir, ".gitignore", ".env\nbuild\n")
			task := l.task("task")
			tc.arrange(l, *task.WorktreePath)
			l.git(*task.WorktreePath, "add", "-A", "-f")
			l.git(*task.WorktreePath, "commit", "-q", "-m", "ignored files")
			before := l.state(task)

			_, err := l.merge(task)
			refusal := requireRefusal(t, err, tc.code, "")
			require.Equal(t, tc.want, l.read(l.repoDir, tc.file))
			require.Equal(t, before, l.state(task))
			require.Equal(t, tc.named, refusal.Files)
		})
	}
	t.Run("a tracked folder may become a file", func(t *testing.T) {
		l := newLandingLab(t)
		l.commit(l.repoDir, "lib/a.txt", "a")
		task := l.task("task")
		require.NoError(t, os.RemoveAll(filepath.Join(*task.WorktreePath, "lib")))
		l.commit(*task.WorktreePath, "lib", "now a file")
		_, err := l.merge(task)
		require.NoError(t, err)
		require.Equal(t, "now a file", l.read(l.repoDir, "lib"))
	})
}

// An ignored clone is a repository of its own, and git does not list its files.
func TestMergeTask_KeepsFilesInAnIgnoredClone(t *testing.T) {
	for name, tc := range map[string]struct{ clone, file, hook string }{
		"merge would succeed":     {"vendor/lib", "vendor/lib/inner.txt", ""},
		"hook would fail":         {"vendor/lib", "vendor/lib/inner.txt", "exit 1"},
		"file deep in the clone":  {"vendor/lib", "vendor/lib/a/b/inner.txt", ""},
		"clone in another clone":  {"vendor/a/b/lib", "vendor/a/b/lib/inner.txt", "exit 1"},
		"file becomes a folder":   {"vendor/lib", "vendor/lib/inner.txt/deep.txt", ""},
		"clone directly in a top": {"vendor", "vendor/inner.txt", "exit 1"},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			l.commit(l.repoDir, ".gitignore", "vendor\n")
			task := l.task("task")
			l.nestedRepo(filepath.Join(l.repoDir, tc.clone))
			if strings.HasPrefix(tc.clone, "vendor/a") {
				l.git(filepath.Join(l.repoDir, "vendor/a"), "init", "-q")
			}
			edited := strings.TrimSuffix(tc.file, "/deep.txt")
			l.write(l.repoDir, edited, "USER EDIT")
			l.write(*task.WorktreePath, tc.file, "agent")
			l.git(*task.WorktreePath, "add", "-f", tc.file)
			l.git(*task.WorktreePath, "commit", "-q", "-m", "vendored")
			if tc.hook != "" {
				l.hook("pre-merge-commit", tc.hook)
			}
			before := l.state(task)

			_, err := l.merge(task)
			require.Equal(t, "USER EDIT", l.read(l.repoDir, edited))
			refusal := requireRefusal(t, err, "dirty_checkout", "does not track")
			require.Equal(t, []string{edited}, refusal.Files)
			require.Equal(t, before, l.state(task))
		})
	}
	t.Run("nothing in the way", func(t *testing.T) {
		l := newLandingLab(t)
		l.commit(l.repoDir, ".gitignore", "vendor\n")
		task := l.task("task")
		l.nestedRepo(filepath.Join(l.repoDir, "vendor/lib"))
		l.write(*task.WorktreePath, "vendor/lib/new.txt", "agent")
		l.git(*task.WorktreePath, "add", "-f", "vendor/lib/new.txt")
		l.git(*task.WorktreePath, "commit", "-q", "-m", "vendored")
		_, err := l.merge(task)
		require.NoError(t, err)
		require.Equal(t, "agent", l.read(l.repoDir, "vendor/lib/new.txt"))
	})
}

// With assume-unchanged, a refused git merge resets the file it complains about.
func TestMergeTask_KeepsEditsGitWasToldToOverlook(t *testing.T) {
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		t.Run(flag, func(t *testing.T) {
			l := newLandingLab(t)
			l.commit(l.repoDir, "local.cfg", "shipped")
			task := l.task("task")
			l.git(l.repoDir, "update-index", flag, "shared.txt", "local.cfg")
			l.write(l.repoDir, "shared.txt", "USER LOCAL")
			l.write(l.repoDir, "local.cfg", "USER LOCAL")
			l.commit(*task.WorktreePath, "shared.txt", "task\n")

			_, err := l.merge(task)
			refusal := requireRefusal(t, err, "dirty_checkout", "git update-index --no-assume-unchanged and git update-index --no-skip-worktree")
			require.Equal(t, "USER LOCAL", l.read(l.repoDir, "shared.txt"))
			require.Equal(t, []string{"shared.txt"}, refusal.Files)
			l.requireNotLanded(task)

			// Only local.cfg is still marked, and the merge does not touch it.
			l.git(l.repoDir, "update-index", "--no-assume-unchanged", "shared.txt")
			l.git(l.repoDir, "update-index", "--no-skip-worktree", "shared.txt") // git ignores the second of two such flags
			l.git(l.repoDir, "checkout", "-q", "--", "shared.txt")
			_, err = l.merge(task)
			require.NoError(t, err)
			require.Equal(t, "USER LOCAL", l.read(l.repoDir, "local.cfg"))
		})
	}
}

// A hook can take minutes, and the user goes on working in the project folder.
func TestMergeTask_LeavesTheMergeOpenWhenUndoingWouldTakeMore(t *testing.T) {
	for name, tc := range map[string]struct {
		during string
		kept   map[string]string
	}{
		"staged files": {"echo mine > mine.txt; echo edit > other.txt; git add mine.txt other.txt",
			map[string]string{"mine.txt": "mine\n", "other.txt": "edit\n"}},
		"staged edit of a merged file": {"echo edit > work-task.txt; git add work-task.txt",
			map[string]string{"work-task.txt": "edit\n"}},
		"ignored file where the merge removed one": {"echo mine > gone.ign", map[string]string{"gone.ign": "mine\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			l.commit(l.repoDir, "gone.ign", "tracked")
			l.commit(l.repoDir, ".gitignore", "*.ign\n")
			l.commit(l.repoDir, "other.txt", "other")
			task := l.task("task")
			l.git(*task.WorktreePath, "rm", "-q", "gone.ign")
			l.git(*task.WorktreePath, "commit", "-q", "-m", "rm")
			l.hook("pre-merge-commit", tc.during+"; exit 1")
			before := l.state(task)

			_, err := l.merge(task)
			refusal := requireRefusal(t, err, "dirty_checkout", "run git -c submodule.recurse=false merge --abort")
			require.NotContains(t, refusal.Message, "is as before")
			var names []string
			for file, want := range tc.kept {
				names = append(names, file)
				require.Equal(t, want, l.read(l.repoDir, file))
			}
			require.ElementsMatch(t, names, refusal.Files)
			l.requireNotLanded(task)

			l.git(l.repoDir, "merge", "--abort")
			require.Equal(t, before, l.state(task), "the named command must undo it")
		})
	}
}

// Build output in a submodule can't be committed from the project folder.
func TestMergeTask_ChangesInsideASubmodule(t *testing.T) {
	l := newLandingLab(t)
	lib := filepath.Join(l.repoDir, "lib")
	l.nestedRepo(lib)
	l.write(l.repoDir, ".gitmodules", "[submodule \"lib\"]\n\tpath = lib\n\turl = ../lib\n\tignore = dirty\n")
	l.commit(l.repoDir, "with-lib.txt", "x")
	l.write(lib, "build.out", "built")
	l.write(lib, "inner.txt", "USER EDIT")
	task := l.task("task")
	before := l.state(task)

	l.hook("pre-merge-commit", "exit 1")
	_, err := l.merge(task)
	requireRefusal(t, err, "unavailable", "is as before")
	require.Equal(t, before, l.state(task))

	l.hook("pre-merge-commit", "exit 0")
	_, err = l.merge(task)
	require.NoError(t, err)
	require.Equal(t, "built", l.read(lib, "build.out"))
	require.Equal(t, "USER EDIT", l.read(lib, "inner.txt"))
}

// With submodule.recurse, a plain git merge --abort throws away edits in a submodule.
func TestMergeTask_KeepsEditsInASubmoduleWithRecurse(t *testing.T) {
	for _, moved := range []bool{false, true} {
		for name, tc := range map[string]struct{ hook, code string }{
			"undone":    {"exit 1", "unavailable"},
			"left open": {"echo mine > mine.txt; git add mine.txt; exit 1", "dirty_checkout"},
			"merged":    {"exit 0", ""},
		} {
			t.Run(fmt.Sprintf("%s, moved %v", name, moved), func(t *testing.T) {
				l := newLandingLab(t)
				source, lib := filepath.Join(t.TempDir(), "source"), filepath.Join(l.repoDir, "lib")
				l.nestedRepo(source)
				l.git(l.repoDir, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", source, "lib")
				l.git(l.repoDir, "commit", "-q", "-m", "submodule")
				l.git(l.repoDir, "config", "submodule.recurse", "true")
				next := l.commit(lib, "next.txt", "next")
				l.git(lib, "checkout", "-q", "HEAD~1")
				task := l.task("task")
				if moved {
					l.git(*task.WorktreePath, "update-index", "--cacheinfo", "160000,"+next+",lib")
					l.git(*task.WorktreePath, "commit", "-q", "-m", "move")
				}
				l.write(lib, "inner.txt", "USER EDIT")
				l.write(lib, "build.out", "built")
				l.hook("pre-merge-commit", tc.hook)
				before := l.state(task)

				_, err := l.merge(task)
				require.Equal(t, "USER EDIT", l.read(lib, "inner.txt"))
				require.Equal(t, "built", l.read(lib, "build.out"))
				if tc.code == "" {
					require.NoError(t, err)
					return
				}
				refusal := requireRefusal(t, err, tc.code, "")
				if tc.code == "dirty_checkout" {
					require.Equal(t, []string{"mine.txt"}, refusal.Files)
					l.runNamed(refusal, ", then run ")
				}
				require.Equal(t, before, l.state(task))
				require.Equal(t, "USER EDIT", l.read(lib, "inner.txt"))
			})
		}
	}
}

// Git undoes no merge while one of its files has changes that are not staged.
func TestMergeTask_NamesFilesToRestoreBeforeUndoing(t *testing.T) {
	const odd = "it's; touch pwned.txt"
	for name, tc := range map[string]struct {
		during string
		files  []string
	}{
		"edited":                 {"", []string{odd, "work-task.txt"}},
		"edited, another staged": {"echo mine > mine.txt; git add mine.txt; ", []string{odd, "mine.txt", "work-task.txt"}},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			task := l.task("task")
			l.commit(*task.WorktreePath, odd, "task")
			l.hook("pre-merge-commit", tc.during+`for f in it* work-task.txt; do echo edit > "$f"; done; exit 1`)
			before := l.state(task)

			_, err := l.merge(task)
			refusal := requireRefusal(t, err, "dirty_checkout", "is not as it was before")
			require.Equal(t, tc.files, refusal.Files)
			require.Equal(t, "edit\n", l.read(l.repoDir, "work-task.txt"))
			l.requireNotLanded(task)

			l.runNamed(refusal, "elsewhere, run ")
			require.Equal(t, before, l.state(task), "the named commands must undo it")
			require.NoFileExists(t, filepath.Join(l.repoDir, "pwned.txt"))
		})
	}
}

// Git refuses to start while something is staged; there is nothing to undo then.
func TestMergeTask_StagedJustBeforeTheMerge(t *testing.T) {
	for _, file := range []string{"mine.txt", "work-task.txt"} {
		t.Run(file, func(t *testing.T) {
			l := newLandingLab(t)
			task := l.task("task")
			head := l.work(task).HeadSHA
			stubGit(t, `case "$*" in *"merge --no-ff"*) echo mine > `+file+`; $GIT add `+file+` ;; esac`)

			_, err := l.orch.MergeTask(context.Background(), task.ID, head)
			refusal := requireRefusal(t, err, "dirty_checkout", "is not as it was before")
			require.Equal(t, []string{file}, refusal.Files)
			require.NotContains(t, refusal.Message, "reset")
			require.NotContains(t, refusal.Message, "--abort")
			require.Equal(t, "mine\n", l.read(l.repoDir, file))
			l.requireNotLanded(task)
		})
	}
}

// The user switches branches while the hook runs.
func TestMergeTask_FolderSwitchedDuringTheMerge(t *testing.T) {
	t.Run("merged into the other branch", func(t *testing.T) {
		l := newLandingLab(t)
		task := l.task("task")
		main := l.git(l.repoDir, "rev-parse", "main")
		l.hook("pre-merge-commit", "git checkout -q -b other")

		_, err := l.merge(task)
		refusal := requireRefusal(t, err, "wrong_branch", "other has feat/task now, and main does not")
		require.Equal(t, main, l.git(l.repoDir, "rev-parse", "main"))
		l.requireNotLanded(task)

		_, command, ok := strings.Cut(refusal.Message, "takes it back there: git ")
		require.True(t, ok, refusal.Message)
		l.git(l.repoDir, strings.Fields(command)...)
		require.Equal(t, main, l.git(l.repoDir, "rev-parse", "other"), "the named command must undo it")
	})
	t.Run("hook fails", func(t *testing.T) {
		l := newLandingLab(t)
		task := l.task("task")
		l.hook("pre-merge-commit", "git checkout -q -b other; exit 1")
		_, err := l.merge(task)
		requireRefusal(t, err, "dirty_checkout", "is on other now")
		l.requireNotLanded(task)
	})
	t.Run("to a branch that had the work already", func(t *testing.T) {
		l := newLandingLab(t)
		task := l.task("task")
		l.git(l.repoDir, "checkout", "-q", "-b", "other")
		l.git(l.repoDir, "merge", "-q", "--no-ff", "--no-edit", "feat/task")
		l.git(l.repoDir, "checkout", "-q", "main")
		l.hook("pre-merge-commit", "git checkout -q other")
		_, err := l.merge(task)
		refusal := requireRefusal(t, err, "wrong_branch", "main does not")
		require.NotContains(t, refusal.Message, "git reset", "the merge on other is the user's own")
		l.requireNotLanded(task)
	})
	t.Run("before the merge starts", func(t *testing.T) {
		l := newLandingLab(t)
		task := l.task("task")
		head := l.work(task).HeadSHA
		stubGit(t, `[ "$1" = merge-tree ] && $GIT checkout -q -b other`)
		_, err := l.orch.MergeTask(context.Background(), task.ID, head)
		requireRefusal(t, err, "wrong_branch", "to main first")
		require.Equal(t, l.git(l.repoDir, "rev-parse", "main"), l.git(l.repoDir, "rev-parse", "other"))
		l.requireNotLanded(task)
	})
}

// git before 2.38 can't predict a merge.
func TestMergeTask_OldGit(t *testing.T) {
	const old = `[ "$1" = merge-tree ] && exit 129`
	merge := func(l *landingLab, task *ent.Task) error {
		head := l.work(task).HeadSHA
		stubGit(l.t, old)
		_, err := l.orch.MergeTask(context.Background(), task.ID, head)
		return err
	}
	t.Run("merge", func(t *testing.T) {
		l := newLandingLab(t)
		require.NoError(t, merge(l, l.task("task")))
	})
	t.Run("conflict is undone", func(t *testing.T) {
		l := newLandingLab(t)
		task := l.task("task")
		l.commit(*task.WorktreePath, "shared.txt", "task\n")
		l.commit(l.repoDir, "shared.txt", "main\n")
		before := l.state(task)
		refusal := requireRefusal(t, merge(l, task), "conflict", "is as before")
		require.Equal(t, []string{"shared.txt"}, refusal.Files)
		require.Equal(t, before, l.state(task))
	})
	t.Run("ignored file in the way", func(t *testing.T) {
		l := newLandingLab(t)
		l.commit(l.repoDir, ".gitignore", ".env\n")
		task := l.task("task")
		l.write(l.repoDir, ".env", "USER SECRET")
		l.write(*task.WorktreePath, ".env", "agent")
		l.git(*task.WorktreePath, "add", "-f", ".env")
		l.git(*task.WorktreePath, "commit", "-q", "-m", "env")
		requireRefusal(t, merge(l, task), "dirty_checkout", "does not track")
		require.Equal(t, "USER SECRET", l.read(l.repoDir, ".env"))
	})
	t.Run("staged meanwhile", func(t *testing.T) {
		l := newLandingLab(t)
		task := l.task("task")
		l.hook("pre-merge-commit", "echo mine > mine.txt; git add mine.txt; exit 1")
		refusal := requireRefusal(t, merge(l, task), "dirty_checkout", "run git -c submodule.recurse=false merge --abort")
		require.Equal(t, []string{"mine.txt"}, refusal.Files)
		require.Equal(t, "mine\n", l.read(l.repoDir, "mine.txt"))
	})
}

// A check that could not run says nothing about the merge, and the next click finishes.
func TestMergeTask_FinishesWhenTriedAgain(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	base := l.git(l.repoDir, "rev-parse", "main")
	head := l.work(task).HeadSHA
	started := filepath.Join(t.TempDir(), "merged")
	t.Run("check fails after the merge", func(t *testing.T) {
		stubGit(t, `case "$*" in *"merge --no-ff"*) touch `+started+` ;; esac; [ "$1" = merge-base ] && [ -e `+started+` ] && exit 128`)
		_, err := l.orch.MergeTask(context.Background(), task.ID, head)
		refusal := requireRefusal(t, err, "unavailable", "could not check whether feat/task is merged into main")
		require.NotContains(t, refusal.Message, "failed")
		l.requireNotLanded(task)
	})
	result, err := l.merge(task)
	require.NoError(t, err)
	require.Equal(t, l.git(l.repoDir, "rev-parse", "main"), result.MergeSHA)
	require.Equal(t, base, result.BaseSHA, "else the task seems to have changed nothing")
}
