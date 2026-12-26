package pipeline_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

// endedRun records a run that ended with status and left its session on disk.
func endedRun(t *testing.T, runs repo.StageRunRepo, taskID, cwd, stage string, iteration int, status string, output map[string]any) *ent.StageRun {
	t.Helper()
	ctx := context.Background()
	run, err := runs.Create(ctx, repo.CreateStageRunInput{TaskID: taskID, Stage: stage, Iteration: iteration})
	require.NoError(t, err)
	now := time.Now()
	run, err = runs.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: &status, SessionID: &run.ID, Output: output, EndedAt: &now})
	require.NoError(t, err)
	writeRunSession(t, cwd, run.ID, stage, time.Now())
	return run
}

func seedStageTask(t *testing.T, tasks repo.TaskRepo, cwd, stage string, metadata map[string]any) *ent.Task {
	t.Helper()
	task, err := tasks.Create(context.Background(), repo.CreateTaskInput{
		Slug: "stage-task", Title: "Stage task", Description: ptr("every requirement of the task"), Cwd: cwd,
		CurrentStage: stage, Priority: "medium", MaxIterations: 20, Metadata: metadata,
	})
	require.NoError(t, err)
	return task
}

func TestResume_ImplementationGetsTheReviewFindings(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	capture := &captureSpawnFn{}
	orch, tasks, runs, _ := makeOrchWithCaptureSpawn(t, capture)
	task := seedStageTask(t, tasks, cwd, "self_review", nil)
	first := endedRun(t, runs, task.ID, cwd, "implementation", 0, "done", nil)
	review, err := runs.Create(ctx, repo.CreateStageRunInput{TaskID: task.ID, Stage: "self_review"})
	require.NoError(t, err)

	transition := orch.DecideCompletedTransitionForTest(ctx, task, review, map[string]any{
		"passed": false, "summary": "not yet", "findings": []any{map[string]any{"severity": "high", "description": "SQL injection in search"}},
	})
	_, err = orch.ApplyTransitionForTest(ctx, task, review, transition)
	require.NoError(t, err)
	_, err = orch.ProgressTask(ctx, task.ID, nil)
	require.NoError(t, err)

	opts := capture.capturedOpts()
	require.Equal(t, first.ID, opts.ResumeSessionID)
	require.Contains(t, opts.Prompt, "SQL injection in search")
	require.NotContains(t, opts.Prompt, "every requirement of the task")
}

func TestResume_ReviewStagesStartFreshAfterNewWork(t *testing.T) {
	type past struct {
		stage     string
		iteration int
		status    string
	}
	for _, stage := range []string{"self_review", "finalization"} {
		for name, tc := range map[string]struct {
			runs    []past
			resumes int // index into runs, -1 for a fresh start
		}{
			"finished before":                {[]past{{"implementation", 0, "done"}, {stage, 0, "done"}, {"implementation", 1, "done"}}, -1},
			"failed before the new work":     {[]past{{"implementation", 0, "done"}, {stage, 0, "failed"}, {"implementation", 1, "done"}}, -1},
			"finished in a resumed session":  {[]past{{"implementation", 0, "done"}, {stage, 0, "failed"}, {stage, 1, "done"}}, -1},
			"failed on the same work":        {[]past{{"implementation", 0, "done"}, {stage, 0, "failed"}}, 1},
			"failed again on the same work":  {[]past{{"implementation", 0, "done"}, {stage, 0, "done"}, {"implementation", 1, "done"}, {stage, 1, "failed"}}, 3},
			"cancelled while it was working": {[]past{{"implementation", 0, "done"}, {stage, 0, "cancelled"}}, 1},
		} {
			t.Run(stage+" "+name, func(t *testing.T) {
				ctx := context.Background()
				cwd := t.TempDir()
				t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
				capture := &captureSpawnFn{}
				orch, tasks, runs, _ := makeOrchWithCaptureSpawn(t, capture)
				task := seedStageTask(t, tasks, cwd, stage, nil)
				var ids []string
				for i, p := range tc.runs {
					summary := map[string]any{"summary": "work of run " + string(rune('A'+i))}
					ids = append(ids, endedRun(t, runs, task.ID, cwd, p.stage, p.iteration, p.status, summary).ID)
				}

				_, err := orch.ProgressTask(ctx, task.ID, nil)
				require.NoError(t, err)

				opts := capture.capturedOpts()
				if tc.resumes >= 0 {
					require.Equal(t, ids[tc.resumes], opts.ResumeSessionID)
					require.Contains(t, opts.Prompt, pipeline.ResumeContinueInstructionForTest)
					return
				}
				require.Empty(t, opts.ResumeSessionID)
				require.Contains(t, opts.Prompt, "every requirement of the task")
				if stage == "self_review" && tc.runs[len(tc.runs)-1].stage == "implementation" {
					require.Contains(t, opts.Prompt, "work of run C", "the review must see what the last implementation did")
				}
			})
		}
	}
}
