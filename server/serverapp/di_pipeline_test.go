package serverapp

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/config"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
	"github.com/lx-wnk/kontor/server/internal/planusage"
	"github.com/lx-wnk/kontor/server/internal/secretbox"
	"github.com/lx-wnk/kontor/server/internal/settings"
	"github.com/lx-wnk/kontor/server/internal/sse"
)

func TestAppHomeRoot(t *testing.T) {
	absHome := t.TempDir()

	cases := []struct {
		name string
		home string
		want string
	}{
		{name: "absolute home", home: absHome, want: filepath.Join(absHome, ".claude", "kontor", "apps")},
		{name: "relative home", home: "relative/home", want: ""},
		{name: "empty home", home: "", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", tc.home)
			require.Equal(t, tc.want, appHomeRoot())
		})
	}
}

// The event is all an open page and the notification sender learn about the
// waiting task, so it has to say that the task cannot start any more.
func TestCancellingATaskReportsItsDependentAsUnableToStart(t *testing.T) {
	ctx := t.Context()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	box, err := secretbox.New(make([]byte, 32))
	require.NoError(t, err)
	svc := settings.New(settingsRepoAdapter{inner: repo.NewAppSettingRepo(bundle.Client)}, box)
	require.NoError(t, svc.Load(ctx))
	events := sse.NewTaskBroadcaster(sse.NewBroadcaster())
	pct := func() int { return 0 }
	orch, err := provideOrchestrator(config.Config{}, svc, bundle.Client, bundle.WriteClient, events, nil, nil, nil, nil, repo.NewMemoryRepo(bundle.Client, bundle.WriteClient), nil, nil,
		repo.NewApplicationSecretRepo(bundle.Client, box), planusage.NewStore(), pct, pct, heldquestion.New(nil), nil)
	require.NoError(t, err)

	tasks := repo.NewTaskRepo(bundle.Client)
	first, err := tasks.Create(ctx, repo.CreateTaskInput{Slug: "first", Title: "First", Cwd: "/tmp"})
	require.NoError(t, err)
	second, err := tasks.Create(ctx, repo.CreateTaskInput{Slug: "second", Title: "Second", Cwd: "/tmp"})
	require.NoError(t, err)
	_, err = repo.NewDependencyRepo(bundle.Client).Add(ctx, second.ID, first.ID, "done", "on_hold")
	require.NoError(t, err)
	cancelled := "cancelled"
	_, err = tasks.Update(ctx, first.ID, repo.UpdateTaskInput{CurrentStage: &cancelled})
	require.NoError(t, err)

	frames := events.Subscribe()
	defer events.Unsubscribe(frames)
	orch.NotifyTaskTerminated(ctx, first.ID, "cancelled")
	for {
		select {
		case frame := <-frames:
			if strings.Contains(string(frame), `"taskId":"`+second.ID) {
				require.Contains(t, string(frame), `"isUnsatisfiable":true`)
				return
			}
		default:
			t.Fatal("no event for the dependent task")
		}
	}
}
