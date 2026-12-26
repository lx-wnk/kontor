package agentbroadcast

import (
	"context"
	"log/slog"

	sdk "github.com/lx-wnk/kontor/sdk"
	"github.com/lx-wnk/kontor/server/internal/merger"
)

// NewKontorSessionEnricher returns a merger.Enricher that marks the Kontor
// session, which has its own control to end it. current reports the session's
// pid; an error leaves the agents as they are.
func NewKontorSessionEnricher(current func(context.Context) (pid int, ok bool, err error)) merger.Enricher {
	return func(ctx context.Context, agents []sdk.Agent) {
		pid, ok, err := current(ctx)
		if err != nil {
			slog.Debug("kontor session enricher: lookup failed", "err", err)
			return
		}
		if !ok || pid == 0 {
			return
		}
		for i := range agents {
			if agents[i].PID == pid {
				agents[i].ManagedBy = sdk.ManagedByKontor
			}
		}
	}
}
