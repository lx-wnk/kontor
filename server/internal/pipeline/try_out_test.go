package pipeline_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/projectcheck"
)

// serveCommand is an app that answers on $PORT with the files of its folder.
func serveCommand(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("needs python3")
	}
	return "echo $$ > pid; echo started; exec python3 -m http.server $PORT --bind 127.0.0.1"
}

func readPage(url string) ([]byte, error) {
	res, err := http.Get(url) // #nosec G107 -- the app of the test
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(res.Body)
}

func TestRunTryOut(t *testing.T) {
	pipeline.FakePictureForTest(t, readPage)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "page.html"), []byte("the page"), 0o600))
	result := projectcheck.Result{Path: "/page.html"}
	picture := pipeline.RunTryOutForTest(t.Context(), dir, serveCommand(t), 20*time.Second, &result)
	require.Equal(t, projectcheck.StatusPassed, result.Status, result.Detail)
	require.Equal(t, "the page", string(picture))
	require.Contains(t, result.Output, "started")
	requireGone(t, filepath.Join(dir, "pid"))
}

func TestRunTryOut_NoPicture(t *testing.T) {
	pipeline.FakePictureForTest(t, func(string) ([]byte, error) { return nil, errors.New("the browser ended early") })
	for _, tc := range []struct{ name, command, status, detail string }{
		{"the app fails", "echo no database >&2; exit 3", projectcheck.StatusFailed, "exit code 3"},
		{"it goes to the background", "true", projectcheck.StatusFailed, "stay in the foreground"},
		{"it cannot be found", "no-such-command-here", projectcheck.StatusError, "exit code 127"},
		{"it ignores the port", "exec sleep 60", projectcheck.StatusFailed, "no answer on the port in $PORT"},
		{"the browser fails", serveCommand(t), projectcheck.StatusError, "The app runs, but there is no picture: the browser ended early"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := projectcheck.Result{Path: "/"}
			limit := 20 * time.Second
			if tc.command == "exec sleep 60" {
				limit = 300 * time.Millisecond
			}
			require.Nil(t, pipeline.RunTryOutForTest(t.Context(), t.TempDir(), tc.command, limit, &result))
			require.Equal(t, tc.status, result.Status)
			require.Contains(t, result.Detail, tc.detail)
		})
	}
}

func TestPreviewPath(t *testing.T) {
	for in, want := range map[string]string{
		"/settings?tab=users#x": "/settings?tab=users#x",
		"":                      "/",
		"settings":              "/",
		"//example.com/x":       "/",
		"https://example.com":   "/",
		"@example.com":          "/",
		"/a\nb":                 "/",
	} {
		require.Equal(t, want, pipeline.PreviewPathForTest(map[string]any{"previewPath": in}), in)
	}
	require.Equal(t, "/", pipeline.PreviewPathForTest(nil))
}

func TestTryOut_KeepsThePictureAndGoesOn(t *testing.T) {
	pipeline.FakePictureForTest(t, func(string) ([]byte, error) { return []byte("picture"), nil })
	f := newCheckFixture(t, "true")
	f.start = serveCommand(t)
	run := f.finish(t)
	require.Equal(t, projectcheck.StatusPassed, run.CheckResult.Status)
	require.Equal(t, projectcheck.StatusPassed, run.TryResult.Status, run.TryResult.Detail)
	require.NotNil(t, run.TryResult.EndedAt)
	picture, err := f.pictures.Get(t.Context(), f.task.ID)
	require.NoError(t, err)
	require.Equal(t, "picture", string(picture))
	require.Equal(t, "self_review", f.stage(t))
}

func TestTryOut_DecidesNothing(t *testing.T) {
	pipeline.FakePictureForTest(t, readPage)
	f := newCheckFixture(t, "")
	f.start = "exit 1"
	run := f.finish(t)
	require.Nil(t, run.CheckResult)
	require.Equal(t, projectcheck.StatusFailed, run.TryResult.Status)
	require.Equal(t, "self_review", f.stage(t))
	_, err := f.pictures.Get(t.Context(), f.task.ID)
	require.True(t, ent.IsNotFound(err))

	f = newCheckFixture(t, "exit 1")
	f.start = "true"
	require.Nil(t, f.finish(t).TryResult, "work that fails its check goes back first")
}

func TestTryOut_IsStoppedWithTheTask(t *testing.T) {
	pipeline.FakePictureForTest(t, readPage)
	f := newCheckFixture(t, "")
	f.start = "echo $$ > pid; sleep 60; true"
	run := f.latest(t)
	require.NoError(t, f.orch.FinalizeCompletedAsyncRunsForTest(t.Context(), []*ent.StageRun{run}))
	pidFile := filepath.Join(f.dir, "pid")
	require.Eventually(t, func() bool { raw, _ := os.ReadFile(pidFile); return len(raw) > 1 }, 5*time.Second, 5*time.Millisecond)
	require.Equal(t, projectcheck.StatusRunning, f.latest(t).TryResult.Status)
	require.NoError(t, f.orch.StopTask(context.Background(), f.task.ID))
	requireGone(t, pidFile)
	require.Equal(t, "cancelled", f.latest(t).Status)
}
