package agentbroadcast

import (
	"context"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
	"github.com/lx-wnk/kontor/server/internal/merger"
)

// NewHeldQuestionEnricher attaches the AskUserQuestion call each session is
// holding open for an answer. The ACP adapter reuses the Claude session ID as
// its ACP session ID, so one key serves both callers. A nil broker returns a
// nil enricher, which merger.ChainEnrichers skips.
func NewHeldQuestionEnricher(b *heldquestion.Broker) merger.Enricher {
	if b == nil {
		return nil
	}
	return func(_ context.Context, agents []sdk.Agent) {
		for i := range agents {
			agents[i].HeldQuestion = b.ForSession(agents[i].SessionID)
		}
	}
}
