package pipeline

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/proc"
)

type RecoveryDecision struct {
	Kind   string
	Reason string
}

// stageRunPid returns the PID recorded on the stage_run, or 0 when none was.
// proc.IsPidAlive(0) is false, so an absent PID reads as "not alive" — correct
// only where a PID-less run really is a zombie. It is not correct for an
// HTTP-adapter stage, which runs with no local process at all; see the
// process-lifetime guard in sweepOrphanRuns case 4.
func stageRunPid(sr *ent.StageRun) int {
	if sr.Pid == nil {
		return 0
	}
	return *sr.Pid
}

// agentFinished reports whether Kontor had begun to check or try out the work of
// a run. Its agent had ended with a result then, and none must start in its place.
func agentFinished(sr *ent.StageRun) bool { return sr.CheckResult != nil || sr.TryResult != nil }

func DecideRecovery(sr *ent.StageRun) RecoveryDecision {
	pid := stageRunPid(sr)
	if proc.IsPidAlive(pid) {
		return RecoveryDecision{Kind: "alive", Reason: fmt.Sprintf("PID %d still running", pid)}
	}
	if agentFinished(sr) {
		// The next tick reads the agent's result again and repeats the project check.
		return RecoveryDecision{Kind: "alive", Reason: "the agent had finished, the project check starts again"}
	}
	if sr.SessionID != nil && *sr.SessionID != "" {
		return RecoveryDecision{Kind: "resume", Reason: fmt.Sprintf("session %s available for --resume", *sr.SessionID)}
	}
	return RecoveryDecision{Kind: "restart", Reason: "no live PID and no session — must start fresh"}
}

// newSessionID names the session of a run that has nothing to resume: the run's
// own id, or a new one derived from the last if the run was started before —
// claude refuses an id that is already in use, even if Kontor cannot see the file.
func newSessionID(run *ent.StageRun) string {
	if run.SessionID == nil {
		return run.ID
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(run.ID+*run.SessionID)).String()
}

// isRespawnSessionID tells an id derived by newSessionID (UUID version 5) from
// one claude picked itself (version 4).
func isRespawnSessionID(sessionID string) bool {
	id, err := uuid.Parse(sessionID)
	return err == nil && id.Version() == 5
}

func BuildSessionName(taskSlug, stage string, iteration int) string {
	return fmt.Sprintf("%s-%s-iter-%d", taskSlug, stage, iteration)
}

func AttachSessionID(ctx context.Context, stageRunID, sessionID string, srRepo repo.StageRunRepo) error {
	existing, err := srRepo.GetBySessionID(ctx, sessionID)
	if err == nil && existing != nil {
		return nil
	}
	sid := sessionID
	_, err = srRepo.Update(ctx, stageRunID, repo.UpdateStageRunInput{SessionID: &sid})
	if err != nil {
		return fmt.Errorf("AttachSessionID: %w", err)
	}
	return nil
}
