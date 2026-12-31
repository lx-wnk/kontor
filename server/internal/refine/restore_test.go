package refine_test

import (
	"context"
	"testing"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/refine"
	"github.com/stretchr/testify/require"
)

func TestRunner_Restore_KnowsWhatWaitedBeforeTheRestart(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	ctx := context.Background()
	tasks, turns := repo.NewTaskRepo(bundle.Client), repo.NewRefinementTurnRepo(bundle.Client)

	type turn struct{ role, phase string }
	cases := []struct {
		slug, stage string
		turns       []turn
		want        string
	}{
		{"answered", "backlog", []turn{{"user", ""}, {"assistant", ""}}, refine.StatusDraftReady},
		{"draft", "backlog", []turn{{"user", ""}, {"assistant", "approval"}}, refine.StatusDraftReady},
		{"interrupted", "backlog", []turn{{"assistant", ""}, {"user", ""}}, refine.StatusFailed},
		{"confirmed", "backlog", []turn{{"assistant", "approval"}, {"assistant", "confirmed"}}, refine.StatusNone},
		{"no-chat", "backlog", nil, refine.StatusNone},
		{"plan-approved", "done", []turn{{"assistant", "confirmed"}, {"assistant", "plan_approved"}}, refine.StatusNone},
		{"plan-rejected", "cancelled", []turn{{"assistant", "confirmed"}, {"user", "plan_rejected"}}, refine.StatusNone},
	}
	ids := make(map[string]string)
	for _, c := range cases {
		task, err := tasks.Create(ctx, repo.CreateTaskInput{
			Slug: c.slug, Title: c.slug, Cwd: "/work", MaxIterations: 1, Priority: "low", CurrentStage: c.stage,
		})
		require.NoError(t, err)
		ids[c.slug] = task.ID
		for _, tn := range c.turns {
			in := repo.CreateTurnInput{TaskID: task.ID, Role: tn.role, Content: "text"}
			if tn.phase != "" {
				in.Phase = &tn.phase
			}
			_, err := turns.Create(ctx, in)
			require.NoError(t, err)
		}
	}

	r := refine.NewRunner(turns, nil)
	require.NoError(t, r.Restore(ctx))

	for _, c := range cases {
		t.Run(c.slug, func(t *testing.T) {
			status, errMsg := r.State(ids[c.slug])
			require.Equal(t, c.want, status)
			require.Equal(t, c.want == refine.StatusFailed, errMsg != "")
		})
	}
	stored, err := turns.ListForTaskNewest(ctx, ids["answered"], 1)
	require.NoError(t, err)
	require.True(t, stored[0].CreatedAt.Equal(r.ChangedAt(ids["answered"])), "waits since the answer, not since the start of Kontor")
}
