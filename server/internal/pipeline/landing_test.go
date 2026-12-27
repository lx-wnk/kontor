package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/services"
	"github.com/lx-wnk/kontor/server/internal/taskwork"
)

// landingLab is one real repository on main with a bare origin, and finished
// tasks whose worktrees Kontor's own code made.
type landingLab struct {
	t       *testing.T
	orch    *pipeline.PipelineOrchestrator
	tasks   repo.TaskRepo
	runs    repo.StageRunRepo
	audit   repo.AuditEventRepo
	repoDir string
	origin  string
	wtRoot  string
	stopped []string // tasks whose checkpointer was stopped
}

func newLandingLab(t *testing.T) *landingLab {
	t.Helper()
	// The developer's own hooks, signing and identity must not reach these repositories.
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "T")
		t.Setenv("GIT_"+who+"_EMAIL", "t@example.com")
	}

	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	l := &landingLab{t: t, tasks: repo.NewTaskRepo(bundle.Client), runs: repo.NewStageRunRepo(bundle.Client),
		audit: repo.NewAuditEventRepo(bundle.Client), wtRoot: filepath.Join(t.TempDir(), "worktrees")}
	worktrees := services.NewWorktreeManager(l.tasks)
	l.orch, err = pipeline.NewOrchestrator(pipeline.OrchestratorOptions{
		TaskRepo: l.tasks, StageRunRepo: l.runs, AuditRepo: l.audit,
		PermissionRepo: repo.NewPermissionRepo(bundle.Client),
		ConfigRepo:     repo.NewPipelineConfigRepo(bundle.Client),
		RemoveWorktreeFn: func(ctx context.Context, task *ent.Task, force bool) error {
			return worktrees.RemoveWorktree(ctx, task.ID, force)
		},
		HasUnpushedWorkFn:  worktrees.HasUnpushedWork,
		CheckpointerStopFn: func(id string) { l.stopped = append(l.stopped, id) },
	})
	require.NoError(t, err)

	l.repoDir = filepath.Join(t.TempDir(), "repo")
	l.origin = filepath.Join(t.TempDir(), "origin.git")
	require.NoError(t, os.Mkdir(l.repoDir, 0o755))
	l.git(l.repoDir, "init", "-q", "-b", "main")
	l.commit(l.repoDir, "shared.txt", "one\n")
	l.git(l.repoDir, "init", "-q", "--bare", "-b", "main", l.origin)
	l.git(l.repoDir, "remote", "add", "origin", l.origin)
	l.git(l.repoDir, "push", "-q", "origin", "main")
	return l
}

func (l *landingLab) git(dir string, args ...string) string {
	l.t.Helper()
	out, err := l.tryGit(dir, args...)
	require.NoError(l.t, err, "git %v: %s", args, out)
	return out
}

func (l *landingLab) tryGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (l *landingLab) write(dir, name, content string) {
	l.t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(l.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(l.t, os.WriteFile(path, []byte(content), 0o644))
}

func (l *landingLab) commit(dir, name, content string) string {
	l.t.Helper()
	l.write(dir, name, content)
	l.git(dir, "add", "-A")
	l.git(dir, "commit", "-q", "-m", name)
	return l.git(dir, "rev-parse", "HEAD")
}

func (l *landingLab) hook(name, script string) {
	l.t.Helper()
	path := filepath.Join(l.repoDir, ".git", "hooks", name)
	require.NoError(l.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(l.t, os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755))
}

// nestedRepo makes a repository with one commit inside dir.
func (l *landingLab) nestedRepo(dir string) {
	l.t.Helper()
	require.NoError(l.t, os.MkdirAll(dir, 0o755))
	l.git(dir, "init", "-q")
	l.commit(dir, "inner.txt", "inner")
}

// task is a finished task with one commit, work-<slug>.txt.
func (l *landingLab) task(slug string) *ent.Task {
	l.t.Helper()
	ctx := context.Background()
	task, err := l.tasks.Create(ctx, repo.CreateTaskInput{Slug: slug, Title: "add " + slug, Cwd: l.repoDir,
		CurrentStage: "done", Priority: "medium", MaxIterations: 3})
	require.NoError(l.t, err)
	path, branch, err := pipeline.EnsureTaskWorktree(ctx, task, l.wtRoot)
	require.NoError(l.t, err)
	task, err = l.tasks.Update(ctx, task.ID, repo.UpdateTaskInput{WorktreePath: &path, SourceBranch: &branch})
	require.NoError(l.t, err)
	l.commit(path, "work-"+slug+".txt", slug)
	return task
}

func (l *landingLab) reload(task *ent.Task) *ent.Task {
	l.t.Helper()
	fresh, err := l.tasks.GetByID(context.Background(), task.ID)
	require.NoError(l.t, err)
	return fresh
}

func (l *landingLab) work(task *ent.Task) *taskwork.Work {
	l.t.Helper()
	work, err := taskwork.Resolve(context.Background(), l.reload(task))
	require.NoError(l.t, err)
	return work
}

func (l *landingLab) merge(task *ent.Task) (*pipeline.LandingResult, error) {
	l.t.Helper()
	return l.orch.MergeTask(context.Background(), task.ID, l.work(task).HeadSHA)
}

func (l *landingLab) discard(task *ent.Task) (*pipeline.LandingResult, error) {
	l.t.Helper()
	work := l.work(task)
	return l.orch.DiscardTask(context.Background(), task.ID, work.HeadSHA, work.Revision)
}

func (l *landingLab) hasBranch(name string) bool {
	_, err := l.tryGit(l.repoDir, "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
	return err == nil
}

// state is everything a refused action must leave alone.
func (l *landingLab) state(task *ent.Task) string {
	l.t.Helper()
	var b strings.Builder
	dirs := []string{l.repoDir}
	if task.WorktreePath != nil {
		dirs = append(dirs, *task.WorktreePath)
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err != nil {
			fmt.Fprintf(&b, "%s is gone\n", dir)
			continue
		}
		head, _ := l.tryGit(dir, "symbolic-ref", "HEAD")
		mergeHead, _ := l.tryGit(dir, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
		fmt.Fprintf(&b, "%s\n%s\n%s\n%s\n%s\n", dir, head, l.git(dir, "rev-parse", "HEAD"), mergeHead,
			l.git(dir, "status", "--porcelain", "--untracked-files=all"))
	}
	fmt.Fprintf(&b, "%s\norigin: %s\n", l.git(l.repoDir, "for-each-ref"), l.git(l.origin, "for-each-ref"))
	fresh := l.reload(task)
	fmt.Fprintf(&b, "%v %v", fresh.WorktreePath != nil, taskwork.LandingOf(fresh))
	return b.String()
}

func requireRefusal(t *testing.T, err error, code, message string) *taskwork.Refusal {
	t.Helper()
	var refusal *taskwork.Refusal
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, code, refusal.Code, refusal.Message)
	require.Contains(t, refusal.Message, message)
	return refusal
}

// The refusals of plan section 3, one row per case and one column per action.
// An empty code means the action goes through there and has a test of its own.
func TestLanding_RefusalsChangeNothing(t *testing.T) {
	startRun := func(status string) func(*landingLab, *ent.Task) {
		return func(l *landingLab, task *ent.Task) {
			_, err := l.runs.Create(context.Background(), repo.CreateStageRunInput{TaskID: task.ID, Stage: "finalization", SessionName: "s"})
			require.NoError(l.t, err)
			run, err := l.runs.GetLatestByTaskAndStage(context.Background(), task.ID, "finalization")
			require.NoError(l.t, err)
			_, err = l.runs.Update(context.Background(), run.ID, repo.UpdateStageRunInput{Status: &status})
			require.NoError(l.t, err)
		}
	}
	tests := []struct {
		name                        string
		arrange                     func(l *landingLab, task *ent.Task)
		merge, pullRequest, discard string
		message                     string
		files                       []string
	}{
		{"agent running", startRun("running"), "busy", "busy", "busy", "Stop it or wait", nil},
		{"run pending", startRun("pending"), "busy", "busy", "busy", "Stop it or wait", nil},
		{"final push under way", func(l *landingLab, task *ent.Task) { l.orch.MarkFinalizationPushForTest(task.ID) },
			"busy", "busy", "busy", "Stop it or wait", nil},
		{"uncommitted change", func(l *landingLab, task *ent.Task) { l.write(*task.WorktreePath, "shared.txt", "changed") },
			"dirty_worktree", "dirty_worktree", "", "1 uncommitted file", []string{"shared.txt"}},
		{"untracked file", func(l *landingLab, task *ent.Task) { l.write(*task.WorktreePath, "new.txt", "new") },
			"dirty_worktree", "dirty_worktree", "", "1 uncommitted file", []string{"new.txt"}},
		{"nested repository", func(l *landingLab, task *ent.Task) { l.nestedRepo(filepath.Join(*task.WorktreePath, "nested")) },
			"dirty_worktree", "dirty_worktree", "nested_repo", "", nil},
		{"nested repository without a commit", func(l *landingLab, task *ent.Task) {
			l.git(*task.WorktreePath, "init", "-q", "nested")
			l.write(*task.WorktreePath, "nested/inner.txt", "inner")
		}, "dirty_worktree", "dirty_worktree", "nested_repo", "", nil},
		{"nested repository committed as a pointer", func(l *landingLab, task *ent.Task) {
			l.nestedRepo(filepath.Join(*task.WorktreePath, "nested"))
			l.git(*task.WorktreePath, "add", "-A")
			l.git(*task.WorktreePath, "commit", "-q", "-m", "pointer")
		}, "nested_repo", "nested_repo", "nested_repo", "another git repository in nested", []string{"nested"}},
		{"project folder on another branch", func(l *landingLab, _ *ent.Task) { l.git(l.repoDir, "checkout", "-q", "-b", "mine") },
			"wrong_branch", "", "", "to main first", nil},
		{"project folder detached", func(l *landingLab, _ *ent.Task) { l.git(l.repoDir, "checkout", "-q", "--detach") },
			"wrong_branch", "", "", "to main first", nil},
		{"changed file in the project folder", func(l *landingLab, _ *ent.Task) { l.write(l.repoDir, "shared.txt", "mine") },
			"dirty_checkout", "", "", "1 uncommitted change", []string{"shared.txt"}},
		{"staged file in the project folder", func(l *landingLab, _ *ent.Task) {
			l.write(l.repoDir, "mine.txt", "mine")
			l.git(l.repoDir, "add", "mine.txt")
		}, "dirty_checkout", "", "", "1 uncommitted change", []string{"mine.txt"}},
		{"the user's own merge is open", func(l *landingLab, _ *ent.Task) {
			l.git(l.repoDir, "checkout", "-q", "-b", "mine")
			l.commit(l.repoDir, "mine.txt", "mine")
			l.git(l.repoDir, "checkout", "-q", "main")
			l.git(l.repoDir, "merge", "-q", "--no-ff", "--no-commit", "mine")
		}, "dirty_checkout", "", "", "A merge is in progress", nil},
		{"the user's own rebase is open", func(l *landingLab, _ *ent.Task) {
			l.git(l.repoDir, "checkout", "-q", "-b", "mine", "HEAD")
			l.commit(l.repoDir, "shared.txt", "mine\n")
			l.git(l.repoDir, "checkout", "-q", "main")
			l.commit(l.repoDir, "shared.txt", "theirs\n")
			_, err := l.tryGit(l.repoDir, "rebase", "mine")
			require.Error(l.t, err)
		}, "dirty_checkout", "", "", "A rebase is in progress", nil},
		{"changes git was told to overlook", func(l *landingLab, task *ent.Task) {
			l.git(*task.WorktreePath, "update-index", "--assume-unchanged", "shared.txt")
			l.git(*task.WorktreePath, "update-index", "--skip-worktree", "work-task.txt")
			l.write(*task.WorktreePath, "shared.txt", "edited")
			l.write(*task.WorktreePath, "work-task.txt", "edited")
		}, "unavailable", "unavailable", "unavailable", "would be lost unseen", []string{"shared.txt", "work-task.txt"}},
		{"conflict", func(l *landingLab, task *ent.Task) {
			l.commit(*task.WorktreePath, "shared.txt", "task\n")
			l.commit(l.repoDir, "shared.txt", "main\n")
		}, "conflict", "", "", "feat/task and main conflict. Kontor did not start the merge.", []string{"shared.txt"}},
		{"untracked file in the way", func(l *landingLab, _ *ent.Task) { l.write(l.repoDir, "work-task.txt", "the user's own") },
			"dirty_checkout", "", "", "that git does not track", []string{"work-task.txt"}},
		{"worktree on another branch", func(l *landingLab, task *ent.Task) {
			l.git(*task.WorktreePath, "checkout", "-q", "-b", "other")
		}, "wrong_branch", "wrong_branch", "wrong_branch", "on other, not on the task's branch feat/task", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l := newLandingLab(t)
			task := l.task("task")
			tc.arrange(l, task)
			work := l.work(task)
			before := l.state(task)
			ctx := context.Background()

			for _, action := range []struct {
				name, code string
				run        func() error
			}{
				{"merge", tc.merge, func() error { _, err := l.orch.MergeTask(ctx, task.ID, work.HeadSHA); return err }},
				{"pull request", tc.pullRequest, func() error { return l.orch.OpenPullRequest(ctx, task.ID, work.HeadSHA) }},
				{"discard", tc.discard, func() error {
					_, err := l.orch.DiscardTask(ctx, task.ID, work.HeadSHA, work.Revision)
					return err
				}},
			} {
				if action.code == "" {
					continue
				}
				refusal := requireRefusal(t, action.run(), action.code, tc.message)
				if tc.files != nil {
					require.Equal(t, tc.files, refusal.Files, action.name)
				}
				require.Equal(t, before, l.state(task), action.name)
			}
			require.Empty(t, l.stopped, "the checkpointer must go on after a refusal")
		})
	}
}

func TestLanding_StaleViewIsRefused(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	ctx := context.Background()
	seen := l.work(task)

	t.Run("new working state", func(t *testing.T) {
		l.write(*task.WorktreePath, "new.txt", "new")
		before := l.state(task)
		_, err := l.orch.DiscardTask(ctx, task.ID, seen.HeadSHA, seen.Revision)
		requireRefusal(t, err, "stale", "changed since you looked")
		_, err = l.orch.DiscardTask(ctx, task.ID, seen.HeadSHA, "")
		requireRefusal(t, err, "stale", "changed since you looked")
		require.Equal(t, before, l.state(task))
	})
	t.Run("new commit", func(t *testing.T) {
		l.git(*task.WorktreePath, "add", "-A")
		l.git(*task.WorktreePath, "commit", "-q", "-m", "more")
		before := l.state(task)
		_, err := l.orch.MergeTask(ctx, task.ID, seen.HeadSHA)
		requireRefusal(t, err, "stale", "changed since you looked")
		requireRefusal(t, l.orch.OpenPullRequest(ctx, task.ID, seen.HeadSHA), "stale", "changed since you looked")
		_, err = l.orch.DiscardTask(ctx, task.ID, seen.HeadSHA, l.work(task).Revision)
		requireRefusal(t, err, "stale", "changed since you looked")
		_, err = l.orch.MergeTask(ctx, task.ID, "")
		requireRefusal(t, err, "stale", "changed since you looked")
		require.Equal(t, before, l.state(task))
	})
	t.Run("audit", func(t *testing.T) {
		events, err := l.audit.ListForTask(ctx, task.ID)
		require.NoError(t, err)
		require.Len(t, events, 6)
		require.Equal(t, "stale", events[0].Metadata["code"])
	})
}

func TestMergeTask(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	l.git(l.repoDir, "tag", "feat/task", "main") // a tag of the same name must not be merged instead
	l.write(l.repoDir, "untracked.txt", "the user's own")
	mainBefore, head := l.git(l.repoDir, "rev-parse", "HEAD"), l.work(task).HeadSHA
	pushed := l.git(l.origin, "for-each-ref")

	result, err := l.merge(task)
	require.NoError(t, err)
	require.Empty(t, result.Kept)
	require.Equal(t, mainBefore+" "+head, l.git(l.repoDir, "log", "-1", "--format=%P"), "a merge commit, never a fast-forward")
	require.Equal(t, result.MergeSHA, l.git(l.repoDir, "rev-parse", "main"))
	require.Equal(t, "Merge branch 'feat/task' into main", l.git(l.repoDir, "log", "-1", "--format=%s"))
	require.Equal(t, "?? untracked.txt", l.git(l.repoDir, "status", "--porcelain"))
	require.NoDirExists(t, *task.WorktreePath)
	require.False(t, l.hasBranch("feat/task"))
	require.Equal(t, pushed, l.git(l.origin, "for-each-ref"), "a merge never pushes")
	require.Equal(t, []string{task.ID}, l.stopped)

	fresh := l.reload(task)
	require.Nil(t, fresh.WorktreePath)
	require.Equal(t, "done", fresh.CurrentStage)
	landing := taskwork.LandingOf(fresh)
	require.NotNil(t, landing)
	require.Equal(t, []string{"merged", "feat/task", "main", mainBefore, head, result.MergeSHA},
		[]string{landing.Kind, landing.Branch, landing.Target, landing.BaseSHA, landing.HeadSHA, landing.MergeSHA})
	events, err := l.audit.ListForTask(context.Background(), task.ID)
	require.NoError(t, err)
	require.Equal(t, result.MergeSHA, events[len(events)-1].Metadata["merge"])

	_, err = l.orch.MergeTask(context.Background(), task.ID, head)
	requireRefusal(t, err, "unavailable", "already merged into main")
}

func TestMergeTask_AlreadyContained(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	l.git(l.repoDir, "merge", "-q", "--ff-only", "feat/task")
	head := l.git(l.repoDir, "rev-parse", "HEAD")

	result, err := l.merge(task)
	require.NoError(t, err)
	require.Empty(t, result.MergeSHA)
	require.Equal(t, head, l.git(l.repoDir, "rev-parse", "HEAD"))
	require.NoDirExists(t, *task.WorktreePath)
	require.False(t, l.hasBranch("feat/task"))
	require.Equal(t, "merged", taskwork.LandingOf(l.reload(task)).Kind)
}

func TestMergeTask_GitFailureIsUndone(t *testing.T) {
	tests := []struct {
		name          string
		arrange       func(l *landingLab, task *ent.Task)
		code, message string
		files         []string
	}{
		{"failing hook", func(l *landingLab, _ *ent.Task) { l.hook("pre-merge-commit", "echo tests are red >&2; exit 1") },
			"unavailable", "tests are red", nil},
		{"failing signature", func(l *landingLab, _ *ent.Task) {
			l.git(l.repoDir, "config", "commit.gpgsign", "true")
			l.git(l.repoDir, "config", "gpg.program", "false")
		}, "unavailable", "gpg failed to sign", nil},
		{"the user's config stops before the commit", func(l *landingLab, _ *ent.Task) {
			l.git(l.repoDir, "config", "branch.main.mergeOptions", "--no-commit")
		}, "unavailable", "Git did not merge feat/task into main", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l := newLandingLab(t)
			task := l.task("task")
			tc.arrange(l, task)
			before := l.state(task)

			_, err := l.merge(task)
			refusal := requireRefusal(t, err, tc.code, tc.message)
			require.Contains(t, refusal.Message, "is as before")
			require.Equal(t, tc.files, refusal.Files)
			require.Equal(t, before, l.state(task))
		})
	}
	t.Run("the untracked file keeps its content", func(t *testing.T) {
		l := newLandingLab(t)
		task := l.task("task")
		l.write(l.repoDir, "work-task.txt", "the user's own")
		_, err := l.merge(task)
		require.Error(t, err)
		got, err := os.ReadFile(filepath.Join(l.repoDir, "work-task.txt"))
		require.NoError(t, err)
		require.Equal(t, "the user's own", string(got))
	})
}

// A hook may leave files behind. Kontor names them and removes nothing.
func TestMergeTask_SaysWhenTheFolderIsNotAsBefore(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	l.hook("pre-merge-commit", "echo x > report.txt; exit 1")

	_, err := l.merge(task)
	refusal := requireRefusal(t, err, "dirty_checkout", "is not as it was before")
	require.Equal(t, []string{"report.txt"}, refusal.Files)
	require.NotContains(t, refusal.Message, "--abort", "there is no merge left to abort")
	require.FileExists(t, filepath.Join(l.repoDir, "report.txt"))
	require.DirExists(t, *task.WorktreePath)
	require.Nil(t, taskwork.LandingOf(l.reload(task)))
}

func TestMergeTask_HangingHookIsStopped(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	l.hook("pre-merge-commit", "sleep 60")
	head, before := l.work(task).HeadSHA, l.state(task)
	pipeline.SetHookTimeoutForTest(t, 2*time.Second)

	_, err := l.orch.MergeTask(context.Background(), task.ID, head)
	refusal := requireRefusal(t, err, "dirty_checkout", "Kontor stopped git after 2s")
	require.Contains(t, refusal.Message, "To undo it, run git -c submodule.recurse=false reset --merge there.")
	l.git(l.repoDir, "reset", "--merge")
	require.Equal(t, before, l.state(task), "the named command must undo it")
}

// The user starts a merge of their own after Kontor's checks and before its merge.
func TestMergeTask_LeavesAMergeStartedMeanwhileOpen(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	l.git(l.repoDir, "checkout", "-q", "-b", "mine")
	mine := l.commit(l.repoDir, "mine.txt", "mine")
	l.git(l.repoDir, "checkout", "-q", "main")
	// git runs the first program named git in PATH: this one starts the user's merge right before Kontor's.
	real, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(fmt.Sprintf(
		"#!/bin/sh\ncase \"$*\" in *'merge --no-ff'*) %[1]s merge -q --no-ff --no-commit mine ;; esac\nexec %[1]s \"$@\"\n", real)), 0o755))
	head := l.work(task).HeadSHA
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	_, err = l.orch.MergeTask(context.Background(), task.ID, head)
	requireRefusal(t, err, "dirty_checkout", "is not as it was before")
	require.Contains(t, err.Error(), "Another merge is open there")
	require.Equal(t, mine, l.git(l.repoDir, "rev-parse", "MERGE_HEAD"))
	require.FileExists(t, filepath.Join(l.repoDir, "mine.txt"))
	require.DirExists(t, *task.WorktreePath)
}

func TestLanding_KeepsABranchKontorDidNotCreate(t *testing.T) {
	existing := func(l *landingLab) *ent.Task {
		l.git(l.repoDir, "branch", "feat/task")
		// gh and the user write this record too: it must not make the branch Kontor's.
		l.git(l.repoDir, "config", "branch.feat/task.gh-merge-base", "main")
		return l.task("task")
	}
	t.Run("merge", func(t *testing.T) {
		l := newLandingLab(t)
		task := existing(l)
		result, err := l.merge(task)
		require.NoError(t, err)
		require.Empty(t, result.Kept)
		require.NoDirExists(t, *task.WorktreePath)
		require.True(t, l.hasBranch("feat/task"))
	})
	t.Run("discard", func(t *testing.T) {
		l := newLandingLab(t)
		task := existing(l)
		head := l.work(task).HeadSHA
		result, err := l.discard(task)
		require.NoError(t, err)
		require.Empty(t, result.Kept)
		require.NoDirExists(t, *task.WorktreePath)
		require.Equal(t, head, l.git(l.repoDir, "rev-parse", "feat/task"), "with the agent's commits")
	})
}

// Installed packages do not keep the work from being merged, but nobody agreed to lose them.
func TestMergeTask_NamesWhatStayed(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	l.write(*task.WorktreePath, "node_modules/pkg/index.js", "patched")

	result, err := l.merge(task)
	require.NoError(t, err)
	require.Equal(t, []string{fmt.Sprintf("The worktree %s and the branch feat/task are still there, because it has files that are not in git: node_modules/", *task.WorktreePath)}, result.Kept)
	require.FileExists(t, filepath.Join(*task.WorktreePath, "node_modules/pkg/index.js"))
	require.True(t, l.hasBranch("feat/task"))
	require.Equal(t, "merged", taskwork.LandingOf(l.reload(task)).Kind)
}

func TestMergeTask_WorktreeFolderDeletedByHand(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	require.NoError(t, os.RemoveAll(*task.WorktreePath))

	result, err := l.merge(task)
	require.NoError(t, err)
	require.Empty(t, result.Kept)
	require.False(t, l.hasBranch("feat/task"))
	require.Nil(t, l.reload(task).WorktreePath)
	require.FileExists(t, filepath.Join(l.repoDir, "work-task.txt"))
}

func TestLanding_GoesOnWhenTheClientLeaves(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	started := filepath.Join(t.TempDir(), "started")
	l.hook("pre-merge-commit", "touch "+started+"; sleep 0.5")
	head := l.work(task).HeadSHA
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()

	result, err := l.orch.MergeTask(ctx, task.ID, head)
	require.NoError(t, err)
	require.Error(t, ctx.Err(), "the client must have left during the merge")
	require.Empty(t, result.Kept)
	require.False(t, l.hasBranch("feat/task"))
	require.Equal(t, "merged", taskwork.LandingOf(l.reload(task)).Kind)
}

func TestLanding_OneAfterTheOther(t *testing.T) {
	l := newLandingLab(t)
	// Fails if a second merge runs at the same time.
	lock := filepath.Join(t.TempDir(), "lock")
	l.hook("pre-merge-commit", "mkdir "+lock+" || exit 1; sleep 0.3; rmdir "+lock)
	tasks := []*ent.Task{l.task("first"), l.task("second")}
	again := tasks[0]
	heads := []string{l.work(tasks[0]).HeadSHA, l.work(tasks[1]).HeadSHA}

	errs := make([]error, 3)
	var wg sync.WaitGroup
	for i, task := range append(tasks, again) {
		wg.Go(func() { _, errs[i] = l.orch.MergeTask(context.Background(), task.ID, heads[i%2]) })
	}
	wg.Wait()

	require.NoError(t, errs[1])
	refused := errors.Join(errs[0], errs[2])
	require.True(t, (errs[0] == nil) != (errs[2] == nil), "the same task merges once: %v", refused)
	requireRefusal(t, refused, "unavailable", "already merged")
	require.FileExists(t, filepath.Join(l.repoDir, "work-first.txt"))
	require.FileExists(t, filepath.Join(l.repoDir, "work-second.txt"))
	require.Equal(t, "2", l.git(l.repoDir, "rev-list", "--count", "--merges", "HEAD"))
}

func TestDiscardTask_BringsEverythingBack(t *testing.T) {
	l := newLandingLab(t)
	l.commit(l.repoDir, ".gitignore", "*.secret\n")
	l.commit(l.repoDir, "gone.txt", "gone")
	task := l.task("task")
	wt := *task.WorktreePath
	head := l.work(task).HeadSHA
	l.write(wt, "shared.txt", "uncommitted")
	l.write(wt, "ü -x/new.txt", "untracked")
	// Not ignored here, so the user was told that they are in the copy.
	l.write(wt, "node_modules/pkg/index.js", "patched")
	l.write(wt, "dist/app.js", "built")
	l.write(wt, "token.secret", "ignored")
	require.NoError(t, os.Remove(filepath.Join(wt, "gone.txt")))
	// No identity: the recovery copy must not depend on the user's configuration.
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		require.NoError(t, os.Unsetenv("GIT_"+who+"_NAME"))
		require.NoError(t, os.Unsetenv("GIT_"+who+"_EMAIL"))
	}

	result, err := l.discard(task)
	require.NoError(t, err)
	require.Empty(t, result.Kept)
	require.Regexp(t, `^refs/kontor/discarded/task-\d+$`, result.RecoveryRef)
	require.NoDirExists(t, wt)
	require.False(t, l.hasBranch("feat/task"))
	fresh := l.reload(task)
	require.Equal(t, "done", fresh.CurrentStage)
	require.Equal(t, result.RecoveryRef, taskwork.LandingOf(fresh).RecoveryRef)

	l.git(l.repoDir, "reflog", "expire", "--expire=now", "--all")
	l.git(l.repoDir, "gc", "-q", "--prune=now")
	l.git(l.repoDir, "push", "-q", "origin", "main")
	l.git(l.repoDir, "push", "-q", "--all", "origin")
	require.NotContains(t, l.git(l.origin, "for-each-ref"), "kontor")

	l.git(l.repoDir, "branch", "feat/task", result.RecoveryRef)
	l.git(l.repoDir, "worktree", "add", "-q", wt, "feat/task")
	for name, want := range map[string]string{"work-task.txt": "task", "shared.txt": "uncommitted", "ü -x/new.txt": "untracked",
		"node_modules/pkg/index.js": "patched", "dist/app.js": "built"} {
		got, err := os.ReadFile(filepath.Join(wt, name))
		require.NoError(t, err)
		require.Equal(t, want, string(got), name)
	}
	require.NoFileExists(t, filepath.Join(wt, "gone.txt"))
	require.NoFileExists(t, filepath.Join(wt, "token.secret"))
	require.Equal(t, head, l.git(wt, "rev-parse", "HEAD~1"), "the commits keep their IDs")

	_, err = l.orch.DiscardTask(context.Background(), task.ID, head, "")
	requireRefusal(t, err, "unavailable", "git branch feat/task-restored "+result.RecoveryRef)
}

// Git speaks the user's language, and "is not a working tree" is read from its output.
func TestDiscardTask_WorktreeRemovedWithATranslatedGit(t *testing.T) {
	seen := filepath.Join(t.TempDir(), "removed")
	stubGit(t, `if [ "$1 $2" = "worktree remove" ] && [ -e `+seen+` ] && [ "$LC_ALL" != C ]; then echo "fatal: kein Arbeitsverzeichnis" >&2; exit 128; fi`)
	l := newLandingLab(t)
	task := l.task("task")
	l.git(l.repoDir, "worktree", "remove", *task.WorktreePath)
	require.NoError(t, os.WriteFile(seen, nil, 0o600))

	result, err := l.discard(task)
	require.NoError(t, err)
	require.Empty(t, result.Kept)
	require.Nil(t, l.reload(task).WorktreePath)
	require.False(t, l.hasBranch("feat/task"))
}

func TestDiscardTask_CommittedWork(t *testing.T) {
	arrange := map[string]func(l *landingLab, task *ent.Task){
		"clean worktree":           func(*landingLab, *ent.Task) {},
		"worktree gone":            func(l *landingLab, task *ent.Task) { l.git(l.repoDir, "worktree", "remove", *task.WorktreePath) },
		"worktree deleted by hand": func(l *landingLab, task *ent.Task) { require.NoError(l.t, os.RemoveAll(*task.WorktreePath)) },
		"sparse checkout": func(l *landingLab, task *ent.Task) {
			l.git(*task.WorktreePath, "sparse-checkout", "set", "--no-cone", "/work-task.txt")
			require.NoFileExists(l.t, filepath.Join(*task.WorktreePath, "shared.txt"))
		},
		"cancelled task": func(l *landingLab, task *ent.Task) { l.setStage(task, "cancelled") },
		"remote and pull request stay": func(l *landingLab, task *ent.Task) {
			l.git(*task.WorktreePath, "push", "-q", "-u", "origin", "feat/task")
			_, err := l.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{Metadata: map[string]any{"pr_number": 3, "pr_url": "https://example.com/pull/3"}})
			require.NoError(l.t, err)
		},
	}
	for name, prepare := range arrange {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			task := l.task("task")
			prepare(l, task)
			stage, head, remote := l.reload(task).CurrentStage, l.work(task).HeadSHA, l.git(l.origin, "for-each-ref")

			result, err := l.discard(task)
			require.NoError(t, err)
			require.Empty(t, result.Kept)
			require.Equal(t, head, l.git(l.repoDir, "rev-parse", result.RecoveryRef), "nothing uncommitted: the head itself is the copy")
			require.NoDirExists(t, *task.WorktreePath)
			require.False(t, l.hasBranch("feat/task"))
			require.Equal(t, remote, l.git(l.origin, "for-each-ref"))
			fresh := l.reload(task)
			require.Equal(t, stage, fresh.CurrentStage)
			if strings.HasPrefix(name, "remote") {
				require.InDelta(t, 3, fresh.Metadata["pr_number"], 0, "the other metadata must survive")
			}
		})
	}
}

func (l *landingLab) setStage(task *ent.Task, stage string) {
	l.t.Helper()
	_, err := l.tasks.Update(context.Background(), task.ID, repo.UpdateTaskInput{CurrentStage: &stage})
	require.NoError(l.t, err)
}

// What is written while the copy is made would be in neither place.
func TestDiscardTask_FileWrittenMeanwhile(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	l.write(*task.WorktreePath, "new.txt", "new")
	work := l.work(task)
	late := filepath.Join(*task.WorktreePath, "late.txt")
	stubGit(t, `case "$*" in *commit-tree*) echo late > `+late+`;; esac`)

	_, err := l.orch.DiscardTask(context.Background(), task.ID, work.HeadSHA, work.Revision)
	requireRefusal(t, err, "stale", "changed since you looked")
	require.FileExists(t, late)
	require.NotContains(t, l.git(l.repoDir, "for-each-ref"), "refs/kontor")
	l.requireNotLanded(task)
}

// Kontor offers no second click for what stayed; the guide names these steps.
func TestDiscardTask_LockedWorktreeCanBeRemovedLater(t *testing.T) {
	l := newLandingLab(t)
	task := l.task("task")
	l.write(*task.WorktreePath, "new.txt", "new")
	l.git(l.repoDir, "worktree", "lock", *task.WorktreePath)

	result, err := l.discard(task)
	require.NoError(t, err)
	require.Len(t, result.Kept, 1)
	require.Contains(t, result.Kept[0], "locked")
	require.DirExists(t, *task.WorktreePath)

	// The Worktree panel's Remove: refused while there are changes, then confirmed.
	worktrees := services.NewWorktreeManager(l.tasks)
	l.git(l.repoDir, "worktree", "unlock", *task.WorktreePath)
	require.ErrorIs(t, worktrees.RemoveWorktree(context.Background(), task.ID, false), services.ErrWorktreeDirty)
	require.NoError(t, worktrees.RemoveWorktree(context.Background(), task.ID, true))
	require.NoDirExists(t, *task.WorktreePath)
	require.Nil(t, l.reload(task).WorktreePath)
	l.git(l.repoDir, "branch", "-D", "feat/task")
}

// Without a recovery copy nothing may go.
func TestDiscardTask_FailedCopyRemovesNothing(t *testing.T) {
	for name, block := range map[string]func(l *landingLab, task *ent.Task){
		// A file where git needs a folder: the ref can't be written.
		"ref": func(l *landingLab, _ *ent.Task) { l.write(l.repoDir, ".git/refs/kontor", "") },
		// A clean filter that fails. The revision shown leaves node_modules out, so only the copy meets it.
		"tree": func(l *landingLab, task *ent.Task) {
			l.git(l.repoDir, "config", "filter.broken.clean", "false")
			l.git(l.repoDir, "config", "filter.broken.required", "true")
			l.write(l.repoDir, ".git/info/attributes", "*.bad filter=broken\n")
			l.write(*task.WorktreePath, "node_modules/x.bad", "x")
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			task := l.task("task")
			l.write(*task.WorktreePath, "new.txt", "new")
			block(l, task)
			before := l.state(task)
			_, err := l.discard(task)
			requireRefusal(t, err, "unavailable", "Nothing was discarded")
			require.Equal(t, before, l.state(task))
			require.Empty(t, l.stopped)
		})
	}
}

// Its commits are half done, and a merge would record them as this task's.
func TestLanding_WhileAnotherTaskUsesTheBranch(t *testing.T) {
	ctx := context.Background()
	other := func(l *landingLab, task *ent.Task) *ent.Task {
		o, err := l.tasks.Create(ctx, repo.CreateTaskInput{Slug: "other", Title: "Other", Cwd: l.repoDir, CurrentStage: "implementation", SourceBranch: task.SourceBranch})
		require.NoError(t, err)
		return o
	}
	for name, detached := range map[string]bool{"holds it": false, "holds it in a rebase": true} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			task := l.task("shared")
			work, err := taskwork.Resolve(ctx, task)
			require.NoError(t, err)
			runGit(t, l.repoDir, "worktree", "remove", "--force", *task.WorktreePath)
			dir := filepath.Join(t.TempDir(), "other")
			runGit(t, l.repoDir, "worktree", "add", dir, work.Branch)
			if detached {
				runGit(t, dir, "checkout", "--detach")
			}
			_, err = l.tasks.Update(ctx, other(l, task).ID, repo.UpdateTaskInput{WorktreePath: &dir})
			require.NoError(t, err)

			_, mergeErr := l.orch.MergeTask(ctx, task.ID, work.HeadSHA)
			for name, err := range map[string]error{"merge": mergeErr, "pull request": l.orch.OpenPullRequest(ctx, task.ID, work.HeadSHA)} {
				var refusal *taskwork.Refusal
				require.ErrorAs(t, err, &refusal, name)
				require.Equal(t, `The task "Other" uses the branch `+work.Branch+` too. Wait until it has finished, or cancel it.`, refusal.Message, name)
			}
		})
	}
	// It can't start before this one's worktree is gone, so waiting for it would never end.
	t.Run("waits for it", func(t *testing.T) {
		l := newLandingLab(t)
		task := l.task("shared")
		work, err := taskwork.Resolve(ctx, task)
		require.NoError(t, err)
		other(l, task)
		_, err = l.orch.MergeTask(ctx, task.ID, work.HeadSHA)
		require.NoError(t, err)
	})
}

func TestLanding_EndsTheFailedPullRequest(t *testing.T) {
	ctx := context.Background()
	for name, land := range map[string]func(l *landingLab, task *ent.Task, work *taskwork.Work) error{
		"merge": func(l *landingLab, task *ent.Task, work *taskwork.Work) error {
			_, err := l.orch.MergeTask(ctx, task.ID, work.HeadSHA)
			return err
		},
		"discard": func(l *landingLab, task *ent.Task, work *taskwork.Work) error {
			_, err := l.orch.DiscardTask(ctx, task.ID, work.HeadSHA, work.Revision)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLandingLab(t)
			task, err := l.tasks.Update(ctx, l.task("noted").ID, repo.UpdateTaskInput{Metadata: map[string]any{"pr_error": "gh: not logged in"}})
			require.NoError(t, err)
			work, err := taskwork.Resolve(ctx, task)
			require.NoError(t, err)
			require.NoError(t, land(l, task, work))
			require.NotContains(t, l.reload(task).Metadata, "pr_error")
		})
	}
}

func TestLanding_RemovesTheSettingsFileOfAnOlderVersion(t *testing.T) {
	const own = `{"_dashboardManaged":true,"permissions":{"allow":["Bash(ls)"],"deny":["Bash(git push:*)"]}}`
	ctx := context.Background()
	l := newLandingLab(t)
	task := l.task("leftover")
	l.write(*task.WorktreePath, ".claude/settings.json", own)
	_, err := l.orch.MergeTask(ctx, task.ID, l.git(*task.WorktreePath, "rev-parse", "HEAD"))
	require.NoError(t, err)

	// The button is off while the worktree has an uncommitted file.
	task = l.task("start")
	l.write(*task.WorktreePath, ".claude/settings.json", own)
	l.orch.RemoveOldSettingsOfTasksForTest(ctx)
	work, err := taskwork.Resolve(ctx, task)
	require.NoError(t, err)
	require.Zero(t, work.DirtyCount)

	// An agent that outlived the older version may still read it.
	run, err := l.runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "implementation", Iteration: 1})
	require.NoError(t, err)
	require.Equal(t, "pending", run.Status)
	l.write(*task.WorktreePath, ".claude/settings.json", own)
	l.orch.RemoveOldSettingsOfTasksForTest(ctx)
	require.FileExists(t, filepath.Join(*task.WorktreePath, ".claude/settings.json"))
}

func TestRemoveWork_KeepsTheWorkOfAReopenedTask(t *testing.T) {
	ctx := context.Background()
	l := newLandingLab(t)
	task := l.task("reopened")
	work, err := taskwork.Resolve(ctx, task)
	require.NoError(t, err)
	stage := "implementation"
	_, err = l.tasks.Update(ctx, task.ID, repo.UpdateTaskInput{CurrentStage: &stage})
	require.NoError(t, err)

	kept := l.orch.RemoveWorkForTest(ctx, task, work, true)
	require.DirExists(t, *task.WorktreePath)
	require.Equal(t, work.HeadSHA, l.git(l.repoDir, "rev-parse", "refs/heads/"+work.Branch))
	require.Equal(t, []string{"The branch " + work.Branch + " and its worktree are still there, because the task was reopened."}, kept)
}
