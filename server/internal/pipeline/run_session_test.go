package pipeline_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

// writeRunSession writes a session JSONL for cwd whose last assistant text is text.
func writeRunSession(t *testing.T, cwd, sessionID, text string, modified time.Time) {
	t.Helper()
	dir, err := pipeline.ResolvedProjectDir(cwd)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	path := filepath.Join(dir, sessionID+".jsonl")
	line := `{"type":"assistant","message":{"role":"assistant","model":"claude-opus-4-7","content":[{"type":"text","text":"` + text + `"}],"usage":{"input_tokens":100,"output_tokens":20}}}`
	require.NoError(t, os.WriteFile(path, []byte(line+"\n"), 0o600))
	require.NoError(t, os.Chtimes(path, modified, modified))
}

func seedJob(t *testing.T, taskRepo repo.TaskRepo, slug, cwd string) string {
	t.Helper()
	task, err := taskRepo.Create(context.Background(), repo.CreateTaskInput{
		Slug: slug, Title: slug, Cwd: cwd, Kind: pipeline.TaskKindJob, CurrentStage: pipeline.StageJob, Priority: "medium", MaxIterations: 5,
	})
	require.NoError(t, err)
	return task.ID
}

// K-022: a job runs in the project folder itself, next to the user's own
// sessions. The newest file there is not necessarily the job's.
func TestJob_NeverTouchesTheUsersOwnSession(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	capture := &captureSpawnFn{}
	orch, taskRepo, srRepo, _ := makeOrchWithCaptureSpawn(t, capture)
	taskID := seedJob(t, taskRepo, "job-foreign-session", cwd)

	run, err := orch.ProgressTask(ctx, taskID, nil)
	require.NoError(t, err)
	require.NotNil(t, run.SessionID, "the session must be known the moment the agent starts")
	require.Equal(t, run.ID, *run.SessionID)

	// The user starts their own session in the same folder; the agent dies without a word.
	writeRunSession(t, cwd, "users-own-session", "private chat", time.Now().Add(time.Second))
	require.NoError(t, orch.TickForTest(ctx))

	run, err = srRepo.GetByID(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, run.ID, *run.SessionID)
	require.NotContains(t, run.Output, "agentMessage", "the user's conversation must not become job output")

	// The retry must start over, not continue the user's conversation.
	pending := "pending"
	_, err = srRepo.Update(ctx, run.ID, repo.UpdateStageRunInput{Status: &pending, PIDClear: true})
	require.NoError(t, err)
	_, err = orch.ProgressTask(ctx, taskID, nil)
	require.NoError(t, err)
	require.Empty(t, capture.capturedOpts().ResumeSessionID)
}

// A guess recorded before runs had their own session id may be the user's.
func TestSpawnPath_DoesNotResumeAGuessedSession(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	capture := &captureSpawnFn{}
	orch, taskRepo, srRepo, _ := makeOrchWithCaptureSpawn(t, capture)
	taskID := seedJob(t, taskRepo, "job-guessed-session", cwd)
	old, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: taskID, Stage: pipeline.StageJob})
	require.NoError(t, err)
	_, err = srRepo.Update(ctx, old.ID, repo.UpdateStageRunInput{Status: ptr("failed"), SessionID: ptr("guessed")})
	require.NoError(t, err)
	writeRunSession(t, cwd, "guessed", "private chat", time.Now())
	_, err = srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: taskID, Stage: pipeline.StageJob, Iteration: 1})
	require.NoError(t, err)

	run, err := orch.ProgressTask(ctx, taskID, nil)

	require.NoError(t, err)
	require.Empty(t, capture.capturedOpts().ResumeSessionID)
	require.Equal(t, run.ID, *run.SessionID)
}

// The next run of a stage continues the conversation of the previous one.
func TestSpawnPath_ResumedRunRecordsTheResumedSession(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	capture := &captureSpawnFn{}
	orch, taskRepo, srRepo, _ := makeOrchWithCaptureSpawn(t, capture)
	taskID := seedJob(t, taskRepo, "job-resume", cwd)
	first, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: taskID, Stage: pipeline.StageJob})
	require.NoError(t, err)
	_, err = srRepo.Update(ctx, first.ID, repo.UpdateStageRunInput{Status: ptr("failed"), SessionID: &first.ID})
	require.NoError(t, err)
	writeRunSession(t, cwd, first.ID, "first answer", time.Now())
	_, err = srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: taskID, Stage: pipeline.StageJob, Iteration: 1})
	require.NoError(t, err)

	run, err := orch.ProgressTask(ctx, taskID, nil)

	require.NoError(t, err)
	require.Equal(t, first.ID, capture.capturedOpts().ResumeSessionID)
	require.Equal(t, first.ID, *run.SessionID)
}

func TestBuildSpawnArgs_PinsTheRunsOwnSession(t *testing.T) {
	run := &ent.StageRun{ID: "7d4b3c1e-1111-4222-8333-444455556666"}
	fresh := pipeline.BuildSpawnArgs(pipeline.SpawnAgentOptions{Task: &ent.Task{}, StageRun: run, Prompt: "p", SessionID: run.ID})
	require.Equal(t, []string{"--session-id", run.ID}, fresh[:2])

	resumed := pipeline.BuildSpawnArgs(pipeline.SpawnAgentOptions{Task: &ent.Task{}, StageRun: run, Prompt: "p", SessionID: run.ID, ResumeSessionID: "abc"})
	require.Equal(t, []string{"--resume", "abc"}, resumed[:2])
	require.NotContains(t, resumed, "--session-id", "claude refuses both together")
}

// A resumed agent that dies before it writes must not pass off the previous
// run's answer as its own.
func TestDetectCompletion_IgnoresASessionUntouchedSinceTheStart(t *testing.T) {
	cwd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	started := time.Now()
	run := &ent.StageRun{ID: "r2", Stage: pipeline.StageJob, SessionID: ptr("r1"), StartedAt: &started}

	writeRunSession(t, cwd, "r1", "old answer", started.Add(-time.Minute))
	stale, err := pipeline.DetectCompletion(run, cwd, pipeline.CompletionDeps{})
	require.NoError(t, err)
	require.True(t, stale.Infra, "got %+v", stale)
	require.NotContains(t, stale.Output, "agentMessage")

	writeRunSession(t, cwd, "r1", "new answer", started.Add(time.Second))
	fresh, err := pipeline.DetectCompletion(run, cwd, pipeline.CompletionDeps{})
	require.NoError(t, err)
	require.False(t, fresh.Infra, "got %+v", fresh)
}

// A resumed run shares its session file with the run it continues; the file's
// total must not be charged to both.
func TestTokenUsage_ChargesAResumedRunOnlyForItsOwnShare(t *testing.T) {
	ctx := context.Background()
	cwd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	orch, taskRepo, srRepo, _ := makeOrchWithCaptureSpawn(t, &captureSpawnFn{})
	taskID := seedJob(t, taskRepo, "job-tokens", cwd)
	first, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: taskID, Stage: pipeline.StageJob})
	require.NoError(t, err)
	_, err = srRepo.Update(ctx, first.ID, repo.UpdateStageRunInput{Status: ptr("failed"), SessionID: &first.ID, TokensUsed: ptr(50)})
	require.NoError(t, err)
	second, err := srRepo.Create(ctx, repo.CreateStageRunInput{TaskID: taskID, Stage: pipeline.StageJob, Iteration: 1})
	require.NoError(t, err)
	_, err = srRepo.Update(ctx, second.ID, repo.UpdateStageRunInput{SessionID: &first.ID})
	require.NoError(t, err)
	writeRunSession(t, cwd, first.ID, "answer", time.Now()) // 120 tokens in all

	orch.UpdateTokenUsageForTest(ctx, second.ID, cwd, first.ID)

	run, err := srRepo.GetByID(ctx, second.ID)
	require.NoError(t, err)
	require.Equal(t, 70, run.TokensUsed)
}
