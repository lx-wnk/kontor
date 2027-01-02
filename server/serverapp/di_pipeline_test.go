package serverapp

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/config"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/heldquestion"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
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

func TestRunSetupCommand_KeepsSecretsOutOfTheLog(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	const commit = "34d26ede0c1f4b6a8d2e9f70315c4b8a6d7e9f01"

	err := runSetupCommand(t.Context(), t.TempDir(),
		"echo installed "+commit+"; echo NPM_TOKEN=from-output; API_KEY=from-command false")

	require.Error(t, err)
	require.NotContains(t, err.Error(), "from-command")
	require.NotContains(t, logged.String(), "from-output")
	require.Contains(t, logged.String(), "installed "+commit)
}

// testOrchestrator is the orchestrator the server runs, on a database file: with
// one in memory, reads would wait for an open write.
func testOrchestrator(t *testing.T) (*db.DBBundle, *pipeline.PipelineOrchestrator, *sse.TaskBroadcaster) {
	t.Helper()
	bundle, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Close() })
	box, err := secretbox.New(make([]byte, 32))
	require.NoError(t, err)
	svc := settings.New(settingsRepoAdapter{inner: repo.NewAppSettingRepo(bundle.Client)}, box)
	require.NoError(t, svc.Load(t.Context()))
	events := sse.NewTaskBroadcaster(sse.NewBroadcaster())
	pct := func() int { return 0 }
	orch, err := provideOrchestrator(config.Config{}, svc, bundle.Client, bundle.WriteClient, events, nil, nil, nil, nil, repo.NewMemoryRepo(bundle.Client, bundle.WriteClient), nil, nil,
		repo.NewApplicationSecretRepo(bundle.Client, box), planusage.NewStore(), pct, pct, heldquestion.New(nil), nil)
	require.NoError(t, err)
	return bundle, orch, events
}

// The event is all an open page and the notification sender learn about the
// waiting task, so it has to say that the task cannot start any more.
func TestCancellingATaskReportsItsDependentAsUnableToStart(t *testing.T) {
	ctx := t.Context()
	bundle, orch, events := testOrchestrator(t)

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

// The last event of a run is what an open page keeps showing, so it must not
// carry the stage from before.
func TestATransitionReportsTheNewStage(t *testing.T) {
	ctx := t.Context()
	bundle, orch, events := testOrchestrator(t)
	task, err := repo.NewTaskRepo(bundle.Client).Create(ctx, repo.CreateTaskInput{Slug: "a", Title: "A", Cwd: t.TempDir(), CurrentStage: "ready"})
	require.NoError(t, err)

	frames := events.Subscribe()
	defer events.Unsubscribe(frames)
	_, err = orch.ProgressTask(ctx, task.ID, nil)
	require.NoError(t, err)
	last := ""
	for len(frames) > 0 {
		last = string(<-frames)
	}
	task, err = repo.NewTaskRepo(bundle.Client).GetByID(ctx, task.ID)
	require.NoError(t, err)
	require.NotEqual(t, "ready", task.CurrentStage)
	require.Contains(t, last, `"currentStage":"`+task.CurrentStage+`"`)
}
