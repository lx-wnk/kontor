package pipeline_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// stubGH puts a gh in PATH that runs script and returns the file it logs its arguments to.
func stubGH(t *testing.T, script string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho \"$(pwd): $*\" >> "+log+"\n"+script+"\n"), 0o755))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return log
}

const (
	ghCreates = `case "$2" in list) echo '[]' ;; create) echo https://github.com/o/r/pull/12 ;; esac`
	ghReuses  = `case "$2" in list) echo '[{"number":7,"url":"https://github.com/o/r/pull/7"}]' ;; *) echo unexpected >&2; exit 1 ;; esac`
)

func requireRemoteError(t *testing.T, err error, message string) {
	t.Helper()
	var remote *pipeline.RemoteError
	require.ErrorAs(t, err, &remote)
	require.Contains(t, remote.Message, message)
}

// The lab leaves AllowGitPush off, so every case here also shows that git.allowPush does not govern the button.
func TestOpenPullRequest(t *testing.T) {
	l := newLandingLab(t)
	log := stubGH(t, ghCreates)
	task := l.task("task")
	ctx := context.Background()
	for stage, output := range map[string]map[string]any{
		"finalization": {"summary": "What it does."},
		"self_review":  {"findings": []any{map[string]any{"severity": "high", "description": "no validation"}}},
	} {
		run, err := l.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: stage, SessionName: stage})
		require.NoError(t, err)
		_, err = l.runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: ptr("done"), Output: output})
		require.NoError(t, err)
	}
	_, err := l.tasks.Update(ctx, task.ID, repo.UpdateTaskInput{Metadata: map[string]any{"pr_error": "old", "other": "stays"}})
	require.NoError(t, err)
	head := l.work(task).HeadSHA

	require.NoError(t, l.orch.OpenPullRequest(ctx, task.ID, head))
	require.Equal(t, head, l.git(l.origin, "rev-parse", "refs/heads/feat/task"))
	fresh := l.reload(task)
	require.InDelta(t, 12, fresh.Metadata["pr_number"], 0)
	require.Equal(t, "https://github.com/o/r/pull/12", fresh.Metadata["pr_url"])
	require.NotContains(t, fresh.Metadata, "pr_error")
	require.Equal(t, "stays", fresh.Metadata["other"])
	require.NoDirExists(t, *task.WorktreePath, "nothing in it is unpushed")
	require.Nil(t, fresh.WorktreePath)
	require.True(t, l.hasBranch("feat/task"), "a follow-up needs the branch")

	calls, err := os.ReadFile(log)
	require.NoError(t, err)
	require.Contains(t, string(calls), "pr create --title feat: add task")
	require.Contains(t, string(calls), "--draft")
	require.Contains(t, string(calls), "What it does.")
	require.Contains(t, string(calls), "[high] no validation")
	require.Contains(t, string(calls), "--base main")
	require.NotContains(t, strings.Split(string(calls), "pr create")[1], "--head")

	requireRefusal(t, l.orch.OpenPullRequest(ctx, task.ID, head), "unavailable", "already has the latest commit")
	_, err = l.orch.MergeTask(ctx, task.ID, head)
	requireRefusal(t, err, "unavailable", "Merge it on GitHub")
}

// Ready for review only when the agent's own review passed and nothing changed after it.
func TestOpenPullRequest_DraftOrReady(t *testing.T) {
	for name, tc := range map[string]struct {
		runs  []string
		draft bool
	}{
		"review passed":              {[]string{"implementation", "passed"}, false},
		"review failed":              {[]string{"implementation", "failed"}, true},
		"no review":                  {[]string{"implementation"}, true},
		"changed after the review":   {[]string{"implementation", "passed", "implementation"}, true},
		"reviewed again and passed":  {[]string{"implementation", "failed", "implementation", "passed"}, false},
		"review of no known changes": {[]string{"passed"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			log := stubGH(t, ghCreates)
			task := l.task("task")
			ctx := context.Background()
			for i, stage := range tc.runs {
				output := map[string]any{}
				if stage != "implementation" {
					output["passed"], stage = stage == "passed", "self_review"
				}
				run, err := l.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: stage, Iteration: i, SessionName: stage})
				require.NoError(t, err)
				_, err = l.runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: ptr("done"), Output: output})
				require.NoError(t, err)
			}
			require.NoError(t, l.orch.OpenPullRequest(ctx, task.ID, l.work(task).HeadSHA))
			calls, err := os.ReadFile(log)
			require.NoError(t, err)
			require.Contains(t, string(calls), "pr create")
			require.Equal(t, tc.draft, strings.Contains(string(calls), " --draft"))
		})
	}
}

func TestOpenPullRequest_UpdatesTheOpenOne(t *testing.T) {
	l := newLandingLab(t)
	log := stubGH(t, ghReuses)
	task := l.task("task")
	l.git(*task.WorktreePath, "push", "-q", "-u", "origin", "feat/task")
	_, err := l.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{Metadata: map[string]any{"pr_number": 7, "pr_url": "https://github.com/o/r/pull/7"}})
	require.NoError(t, err)
	head := l.commit(*task.WorktreePath, "more.txt", "more")

	require.NoError(t, l.orch.OpenPullRequest(context.Background(), task.ID, head))
	require.Equal(t, head, l.git(l.origin, "rev-parse", "refs/heads/feat/task"))
	require.InDelta(t, 7, l.reload(task).Metadata["pr_number"], 0)
	calls, err := os.ReadFile(log)
	require.NoError(t, err)
	require.NotContains(t, string(calls), "pr create")
}

func TestOpenPullRequest_WorktreeGone(t *testing.T) {
	for name, deleted := range map[string]func(l *landingLab, path string){
		"removed":         func(l *landingLab, path string) { l.git(l.repoDir, "worktree", "remove", path) },
		"deleted by hand": func(l *landingLab, path string) { require.NoError(l.t, os.RemoveAll(path)) },
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			log := stubGH(t, ghCreates)
			task := l.task("task")
			deleted(l, *task.WorktreePath)
			head := l.work(task).HeadSHA

			require.NoError(t, l.orch.OpenPullRequest(context.Background(), task.ID, head))
			require.Equal(t, head, l.git(l.origin, "rev-parse", "refs/heads/feat/task"))
			require.Equal(t, "refs/heads/main", l.git(l.repoDir, "symbolic-ref", "HEAD"))
			calls, err := os.ReadFile(log)
			require.NoError(t, err)
			require.Contains(t, string(calls), l.repoDir+": pr create")
			require.Contains(t, string(calls), "--head feat/task")
		})
	}
}

func TestOpenPullRequest_GHFails(t *testing.T) {
	for name, tc := range map[string]struct {
		gh      func(t *testing.T)
		message string
	}{
		"not logged in": {func(t *testing.T) { stubGH(t, "echo 'run gh auth login first' >&2; exit 4") }, "gh auth login"},
		"not installed": {func(t *testing.T) {
			// A PATH with git and the shell but without gh.
			dir := t.TempDir()
			for _, tool := range []string{"git", "sh"} {
				path, err := exec.LookPath(tool)
				require.NoError(t, err)
				require.NoError(t, os.Symlink(path, filepath.Join(dir, tool)))
			}
			t.Setenv("PATH", dir)
		}, "executable file not found"},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			task := l.task("task")
			head := l.work(task).HeadSHA
			tc.gh(t)

			err := l.orch.OpenPullRequest(context.Background(), task.ID, head)
			requireRemoteError(t, err, tc.message)
			require.Equal(t, head, l.git(l.origin, "rev-parse", "refs/heads/feat/task"), "the push stays")
			fresh := l.reload(task)
			require.Contains(t, fresh.Metadata["pr_error"], tc.message)
			require.NotContains(t, fresh.Metadata, "pr_number")
			require.DirExists(t, *task.WorktreePath)

			// The button stays, and works once gh does.
			stubGH(t, ghCreates)
			require.NoError(t, l.orch.OpenPullRequest(context.Background(), task.ID, head))
			require.NotContains(t, l.reload(task).Metadata, "pr_error")
		})
	}
}

func TestOpenPullRequest_RejectedPushIsNotForced(t *testing.T) {
	l := newLandingLab(t)
	log := stubGH(t, ghCreates)
	task := l.task("task")
	// Someone else pushed to the branch, and this repository has not fetched it.
	other := filepath.Join(t.TempDir(), "other")
	l.git(l.repoDir, "clone", "-q", l.origin, other)
	theirs := l.commit(other, "theirs.txt", "theirs")
	l.git(other, "push", "-q", "origin", "HEAD:refs/heads/feat/task")
	before := l.state(task)

	err := l.orch.OpenPullRequest(context.Background(), task.ID, l.work(task).HeadSHA)
	requireRemoteError(t, err, "rejected")
	require.Equal(t, theirs, l.git(l.origin, "rev-parse", "refs/heads/feat/task"))
	require.Equal(t, before, l.state(task))
	require.NoFileExists(t, log, "no pull request without the push")
}

func TestOpenPullRequest_KeepsAWorktreeWithInstalledPackages(t *testing.T) {
	l := newLandingLab(t)
	stubGH(t, ghCreates)
	task := l.task("task")
	l.write(*task.WorktreePath, "node_modules/pkg/index.js", "patched")

	require.NoError(t, l.orch.OpenPullRequest(context.Background(), task.ID, l.work(task).HeadSHA))
	require.FileExists(t, filepath.Join(*task.WorktreePath, "node_modules/pkg/index.js"))
	require.NotNil(t, l.reload(task).WorktreePath)
}

// The click asks for a draft; it must never move the default branch.
func TestOpenPullRequest_NeverPushesTheDefaultBranch(t *testing.T) {
	for name, tc := range map[string]struct {
		arrange func(l *landingLab)
		message string
	}{
		"no other branch known":               {func(*landingLab) {}, "no other branch to open a pull request against"},
		"default branch only known to origin": {func(*landingLab) {}, "main is the default branch of origin"},
		"default branch, origin fails": {func(l *landingLab) {
			stubGit(l.t, `[ "$1" = ls-remote ] && echo "no route to host" >&2 && exit 128`)
		}, "no route to host"},
		"default branch, origin names none": {func(l *landingLab) {
			l.git(l.origin, "symbolic-ref", "HEAD", "refs/heads/gone")
		}, "which branch is the default of origin: origin named none"},
		"default branch known": {func(l *landingLab) {
			l.git(l.repoDir, "remote", "set-head", "origin", "main")
		}, "main is the default branch of origin"},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			stubGH(t, ghCreates)
			l.git(l.repoDir, "checkout", "-q", "-b", "dev")
			tc.arrange(l)
			in := repo.CreateTaskInput{Slug: "task", Title: "t", Cwd: l.repoDir, CurrentStage: "done", Priority: "medium", SourceBranch: ptr("main")}
			if strings.HasPrefix(name, "default") {
				in.TargetBranch = ptr("dev")
			}
			task, err := l.tasks.Create(context.Background(), in)
			require.NoError(t, err)
			path, _, err := pipeline.EnsureTaskWorktree(context.Background(), task, l.wtRoot)
			require.NoError(t, err)
			task, err = l.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{WorktreePath: &path})
			require.NoError(t, err)
			l.commit(path, "work.txt", "work")
			before := l.git(l.origin, "for-each-ref")

			err = l.orch.OpenPullRequest(context.Background(), task.ID, l.work(task).HeadSHA)
			requireRefusal(t, err, "unavailable", tc.message)
			require.Equal(t, before, l.git(l.origin, "for-each-ref"))
		})
	}
}

// Nothing in Kontor sets the target of a finished task, so the refusal has to name what does.
func TestLanding_UnknownTargetNamesWhatHelps(t *testing.T) {
	follow := func(l *landingLab, refusal *taskwork.Refusal) {
		_, command, ok := strings.Cut(refusal.Message, " run ")
		require.True(l.t, ok, refusal.Message)
		command, dir, ok := strings.Cut(strings.TrimSuffix(command, "."), " in ")
		require.True(l.t, ok, refusal.Message)
		require.Equal(l.t, l.repoDir, dir)
		out, err := exec.Command("sh", "-c", "cd "+dir+" && "+strings.ReplaceAll(command, "<branch>", "main")).CombinedOutput()
		require.NoError(l.t, err, string(out))
	}
	lab := func(t *testing.T) (*landingLab, *ent.Task) {
		l := newLandingLab(t)
		task := l.task("task")
		l.git(l.repoDir, "config", "--unset", "branch.feat/task.gh-merge-base")
		return l, task
	}
	t.Run("merge", func(t *testing.T) {
		l, task := lab(t)
		l.git(l.repoDir, "remote", "remove", "origin") // a merge needs none
		_, err := l.merge(task)
		follow(l, requireRefusal(t, err, "unavailable", "does not know which branch"))
		_, err = l.merge(task)
		require.NoError(t, err)
	})
	t.Run("pull request", func(t *testing.T) {
		l, task := lab(t)
		stubGH(t, ghCreates)
		l.git(l.repoDir, "update-ref", "-d", "refs/remotes/origin/main") // never fetched
		head := l.work(task).HeadSHA
		err := l.orch.OpenPullRequest(context.Background(), task.ID, head)
		follow(l, requireRefusal(t, err, "unavailable", "no other branch"))
		require.NoError(t, l.orch.OpenPullRequest(context.Background(), task.ID, head))
	})
}

// Neither the button nor the pipeline's own push sends tags along: a tag can start a release.
func TestPush_NoTags(t *testing.T) {
	for name, push := range pushes {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			stubGH(t, ghCreates)
			task := l.task("task")
			l.git(l.repoDir, "config", "push.followTags", "true")
			l.git(*task.WorktreePath, "tag", "-a", "v9.9.9", "-m", "x")
			require.NoError(t, push(l, task))
			require.NotContains(t, l.git(l.origin, "for-each-ref"), "refs/tags")
			l.git(l.origin, "rev-parse", "--verify", "refs/heads/feat/task")
		})
	}
}

var pushes = map[string]func(l *landingLab, task *ent.Task) error{
	"open pull request": func(l *landingLab, task *ent.Task) error {
		return l.orch.OpenPullRequest(context.Background(), task.ID, l.work(task).HeadSHA)
	},
	"pipeline": func(_ *landingLab, task *ent.Task) error {
		return pipeline.ProductionPushFn(context.Background(), task)
	},
}

// A branch that points to a submodule commit nobody else can get is broken for
// everyone. The button always checks that; the pipeline does what the user set.
func TestPush_SubmoduleCommitOnNoRemote(t *testing.T) {
	for name, tc := range map[string]struct {
		push, setting string
		refused       bool
	}{
		"button":                    {"open pull request", "", true},
		"button, set to push it":    {"open pull request", "on-demand", true},
		"pipeline":                  {"pipeline", "", false},
		"pipeline, set to check it": {"pipeline", "check", true},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			stubGH(t, ghCreates)
			task := l.task("task")
			lib, libOrigin := filepath.Join(*task.WorktreePath, "lib"), filepath.Join(t.TempDir(), "lib.git")
			l.git(l.repoDir, "init", "-q", "--bare", "-b", "main", libOrigin)
			l.nestedRepo(lib)
			l.git(lib, "remote", "add", "origin", libOrigin)
			l.git(lib, "push", "-q", "-u", "origin", "HEAD:main") // git looks only at submodules with a remote branch
			pushed := l.git(libOrigin, "for-each-ref")
			l.commit(lib, "new.txt", "new")
			l.commit(*task.WorktreePath, ".gitmodules", "[submodule \"lib\"]\n\tpath = lib\n\turl = "+libOrigin+"\n")
			if tc.setting != "" {
				l.git(l.repoDir, "config", "push.recurseSubmodules", tc.setting)
			}

			err := pushes[tc.push](l, task)
			require.Equal(t, pushed, l.git(libOrigin, "for-each-ref"))
			if tc.refused {
				require.ErrorContains(t, err, "not be found on any remote")
				require.NotContains(t, l.git(l.origin, "for-each-ref"), "feat/task")
				return
			}
			require.NoError(t, err)
			l.git(l.origin, "rev-parse", "--verify", "refs/heads/feat/task")
		})
	}
}
