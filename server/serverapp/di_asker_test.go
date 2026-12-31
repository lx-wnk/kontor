package serverapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/capability"
)

type allowingAsker struct{}

func (allowingAsker) Ask(context.Context, capability.Request, capability.Decision) (bool, error) {
	return true, nil
}

// Without a login and without a paired browser nobody can answer. The ask must
// fail closed at once, with the error the HTTP handlers turn into a 403, not
// after holding an agent for the full timeout.
func TestAnAskNobodyCanAnswerIsRefusedAtOnce(t *testing.T) {
	paired := false
	enforcer := capability.ServerEnforcer{Asker: pairedAsker{asker: allowingAsker{}, canAnswer: func() bool { return paired }}}
	ask := func() error {
		return enforcer.Enforce(context.Background(), capability.Request{Capability: "memory.read"}, capability.Decision{Effect: capability.EffectAsk}, capability.GrantView{}, 0)
	}

	err := ask()
	if !errors.Is(err, capability.ErrAskRequired) {
		t.Fatalf("unpaired: %v, want ErrAskRequired", err)
	}
	// The user reads it on the Memory tile.
	if !strings.HasPrefix(err.Error(), "memory.read: needs your approval") {
		t.Fatalf("unpaired: %q does not name what needs approval", err)
	}
	paired = true
	if err := ask(); err != nil {
		t.Fatalf("paired: %v, want the human's answer", err)
	}
}
