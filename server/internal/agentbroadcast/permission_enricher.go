package agentbroadcast

import (
	"context"
	"time"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/merger"
)

// PermissionBridgeReader is the read side of the hook permission bridge.
type PermissionBridgeReader interface {
	// tool and argument name the call the terminal prompt is about, empty when unknown.
	StateForSession(sessionID string) (held []sdk.PendingPermission, atTerminal time.Time, tool, argument string)
	// SweepExpired drops notices that have aged out. Expiry is
	// driven from this tick rather than from the read, so it does not depend on
	// someone happening to look at a session.
	SweepExpired()
}

// NewPermissionBridgeEnricher annotates each agent with the permission prompts
// the bridge knows about.
//
// Unlike the pipeline enricher next to it, this is positive evidence rather than
// inference: the request came from the session itself, through its
// PermissionRequest hook, carrying the tool and the exact argument it is asking about. Nothing is
// reconstructed from the transcript, where a tool call blocked on approval and
// one merely still running leave the same trace.
//
// A nil reader returns a nil enricher, which merger.ChainEnrichers skips.
func NewPermissionBridgeEnricher(bridge PermissionBridgeReader) merger.Enricher {
	if bridge == nil {
		return nil
	}
	return func(_ context.Context, agents []sdk.Agent) {
		bridge.SweepExpired()
		for i := range agents {
			sid := agents[i].SessionID
			if sid == "" {
				continue
			}
			held, atTerminal, tool, argument := bridge.StateForSession(sid)
			// A held hook call goes in its own field, never into
			// PendingPermissions: that one carries pipeline stage-run rows,
			// which are database-backed and resolve through a different
			// endpoint. Sharing the slice let a hook UUID ride along in the
			// pipeline's bulk-resolve payload.
			agents[i].HeldPermissions = held
			agents[i].TerminalPermissionToolUseID = ""
			if agents[i].StatusReported {
				// The session says itself whether it stands at a prompt. The notice only adds
				// which call that is, and only when it came after this prompt opened.
				opened, err := time.Parse(time.RFC3339, agents[i].TerminalPermissionAt)
				if err != nil || atTerminal.Before(opened) {
					continue
				}
			} else {
				agents[i].AwaitingTerminalPermission = !atTerminal.IsZero()
				agents[i].TerminalPermissionAt = ""
				if !atTerminal.IsZero() {
					agents[i].TerminalPermissionAt = atTerminal.UTC().Format(time.RFC3339)
				}
			}
			// The prompt carries no tool id, so the call is recognised by its content.
			if p := agents[i].PendingToolUse; p != nil && tool != "" && p.Tool == tool && p.Pattern == argument {
				agents[i].TerminalPermissionToolUseID = p.ID
			}
		}
	}
}
