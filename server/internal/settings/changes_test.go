package settings

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newChanges(t *testing.T) (*Changes, *Service, *fakeRepo, *[]Change) {
	t.Helper()
	r := newFakeRepo()
	svc := New(r, nil)
	require.NoError(t, svc.Load(t.Context()))
	var seen []Change
	return NewChanges(svc, func(c Change) { seen = append(seen, c) }), svc, r, &seen
}

func TestChanges_SetThenUndoBringsTheOldValueBack(t *testing.T) {
	c, svc, r, seen := newChanges(t)
	ctx := t.Context()

	ch, err := c.Set(ctx, "appearance.mode", "dark")
	require.NoError(t, err)
	assert.Equal(t, "dark", svc.String("appearance.mode"))

	// The way back survives a restart.
	svc2 := New(r, nil)
	require.NoError(t, svc2.Load(ctx))
	back, err := NewChanges(svc2, nil).Undo(ctx, ch.ID, ByUser)
	require.NoError(t, err)
	assert.Empty(t, svc2.String("appearance.mode"))
	assert.Equal(t, ch.ID, back.Undoes)
	assert.Len(t, *seen, 1)
}

func TestChanges_UndoWithoutIDGoesBackStepByStep(t *testing.T) {
	c, svc, _, _ := newChanges(t)
	ctx := t.Context()
	for _, v := range []string{"dark", "light"} {
		_, err := c.Set(ctx, "appearance.mode", v)
		require.NoError(t, err)
	}
	for _, want := range []string{"dark", ""} {
		_, err := c.Undo(ctx, "", BySession)
		require.NoError(t, err)
		assert.Equal(t, want, svc.String("appearance.mode"))
	}
	_, err := c.Undo(ctx, "", BySession)
	assert.ErrorIs(t, err, ErrChangeNotFound)
}

func TestChanges_UndoKeepsAManualEditRestorable(t *testing.T) {
	c, svc, _, _ := newChanges(t)
	ctx := t.Context()
	ch, err := c.Set(ctx, "appearance.palette", "plum")
	require.NoError(t, err)
	require.NoError(t, svc.Set(ctx, "appearance.palette", "forest")) // by hand

	list, err := c.List(ctx)
	require.NoError(t, err)
	assert.Equal(t, StateReplaced, list[0].State)

	undo, err := c.Undo(ctx, ch.ID, ByUser)
	require.NoError(t, err)
	assert.Empty(t, svc.String("appearance.palette"))
	_, err = c.Undo(ctx, undo.ID, ByUser)
	require.NoError(t, err)
	assert.Equal(t, "forest", svc.String("appearance.palette"))
}

func TestChanges_RefusesWhatTheSessionMayNotTouch(t *testing.T) {
	c, _, r, seen := newChanges(t)
	for key, value := range map[string]string{
		"git.allowPush":         "true",
		"auth.mode":             "plugin",
		"obsidian.apiKey":       "x",
		"spawn.allowedCommands": "sh",
		"notify.webhookUrl":     "https://example.com",
		"settings.changes":      "[]",
		"appearance.mode":       "sepia",
		LayoutKey:               `{"version":1,"pages":[{"id":"zentrale","title":"Z","tiles":[{"widget":"nope","col":1,"row":1,"colSpan":3,"rowSpan":3}]}]}`,
		"usage.budget.weekly":   "-1",
	} {
		_, err := c.Set(t.Context(), key, value)
		var verr *ValidationError
		assert.ErrorAs(t, err, &verr, key)
	}
	_, err := c.Set(t.Context(), LayoutKey, `{"version":1,"pages":[{"id":"zentrale","title":"Z","tiles":[{"widget":"hub","col":1,"row":1,"colSpan":2,"rowSpan":2}]}]}`)
	assert.ErrorContains(t, err, "hub needs at least 6 columns")
	assert.Empty(t, r.values)
	assert.Empty(t, *seen)
}

func TestChanges_SameValueIsNoChange(t *testing.T) {
	c, _, r, seen := newChanges(t)
	ch, err := c.Set(t.Context(), "notify.needsYou", "false")
	require.NoError(t, err)
	assert.Nil(t, ch)
	assert.Empty(t, r.values)
	assert.Empty(t, *seen)
}

func TestChanges_KeepsTheNewestFifty(t *testing.T) {
	c, _, _, _ := newChanges(t)
	for i := range maxChanges + 5 {
		_, err := c.Set(t.Context(), "usage.budget.weekly", fmt.Sprint(i+1))
		require.NoError(t, err)
	}
	list, err := c.List(t.Context())
	require.NoError(t, err)
	assert.Len(t, list, maxChanges)
	assert.Equal(t, "55", list[0].After)
}

type failingRepo struct {
	*fakeRepo
	failKey string
}

func (f failingRepo) Set(ctx context.Context, k, v string) error {
	if k == f.failKey {
		return errors.New("disk full")
	}
	return f.fakeRepo.Set(ctx, k, v)
}

func TestChanges_NeverChangesWithoutARecord(t *testing.T) {
	for _, failKey := range []string{changesKey, "appearance.mode"} {
		r := failingRepo{newFakeRepo(), failKey}
		svc := New(r, nil)
		c := NewChanges(svc, nil)
		_, err := c.Set(t.Context(), "appearance.mode", "dark")
		require.Error(t, err)
		assert.Empty(t, svc.String("appearance.mode"))
		list, err := c.List(t.Context())
		require.NoError(t, err)
		assert.Empty(t, list, failKey)
	}
}

// A setting that grants access, holds a secret or needs a restart must not become adjustable by accident.
func TestAdjustables_AreHarmless(t *testing.T) {
	var keys []string
	for _, d := range Adjustables() {
		keys = append(keys, d.Key)
		assert.False(t, d.Secret, d.Key)
		assert.Equal(t, ApplyLive, d.Apply, d.Key)
	}
	assert.Equal(t, []string{
		"appearance.mode", "appearance.palette",
		"notify.needsYou", "notify.taskFailed", "notify.taskFinished",
		"usage.budget.session", "usage.budget.weekly", LayoutKey,
	}, keys)
}
