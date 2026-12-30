package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/server/internal/appshot"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/parser"
	"github.com/lx-wnk/kontor/server/internal/projectcheck"
)

const (
	// appStartLimit includes a build that the start command runs first.
	appStartLimit = 3 * time.Minute
	appPollEvery  = 250 * time.Millisecond
	// previewPathKey is the field of an implementation's result that names the page to open.
	previewPathKey = "previewPath"
)

// Tests replace these.
var (
	findBrowser = appshot.FindBrowser
	takePicture = appshot.Take
)

// tryOut starts the app of the task's project and keeps a picture of it. What
// it gives is for the user only and decides nothing: an app that does not start
// here may lack a database or an account, which no agent can fix. It returns
// false when the task, or the server, was stopped meanwhile.
func (o *PipelineOrchestrator) tryOut(ctx, tryCtx context.Context, task *ent.Task, run *ent.StageRun, command string, output map[string]any) bool {
	result := projectcheck.Result{Status: projectcheck.StatusRunning, Command: parser.ScrubKnownSecrets(command), Path: previewPath(output), StartedAt: time.Now().UTC()}
	if !o.recordCheck(ctx, run, repo.UpdateStageRunInput{TryResult: &result}) {
		return false
	}
	picture := runTryOut(tryCtx, workDir(task), command, appStartLimit, &result)
	if tryCtx.Err() != nil {
		return false
	}
	if picture != nil {
		if err := o.opts.Screenshots.Save(ctx, task.ID, picture); err != nil {
			slog.Error("try-out: storing the picture failed", "taskID", task.ID, "err", err)
			result.Status, result.Detail = projectcheck.StatusError, "Kontor could not store the picture"
		}
	}
	ended := time.Now().UTC()
	result.EndedAt = &ended
	return o.recordCheck(ctx, run, repo.UpdateStageRunInput{TryResult: &result})
}

// runTryOut starts command in dir with a free port in PORT, waits until the app
// answers there, and returns a picture of result.Path. The app is stopped again.
// It fills in the status, why there is no picture, and the end of the app's output.
func runTryOut(ctx context.Context, dir, command string, limit time.Duration, result *projectcheck.Result) []byte {
	result.Status = projectcheck.StatusError
	browser, err := findBrowser()
	if err != nil {
		result.Detail = err.Error()
		return nil
	}
	port, err := freePort()
	if err != nil {
		result.Detail = err.Error()
		return nil
	}

	appCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd, log := projectShell(appCtx, dir, command)
	cmd.Env = append(cmd.Env, "PORT="+strconv.Itoa(port))
	if err := cmd.Start(); err != nil {
		result.Detail = err.Error()
		return nil
	}
	var exit error
	ended := make(chan struct{})
	go func() { exit = cmd.Wait(); close(ended) }()

	// previewPath starts with a single slash, so this names no other host.
	page := "http://localhost:" + strconv.Itoa(port) + result.Path
	var picture []byte
	if problem := waitForApp(ctx, page, limit, ended); problem != "" {
		result.Status, result.Detail = projectcheck.StatusFailed, problem
	} else if picture, err = takePicture(ctx, browser, checkEnv(), page); err != nil {
		result.Detail = "The app runs, but there is no picture: " + err.Error()
	} else {
		result.Status = projectcheck.StatusPassed
	}

	select {
	case <-ended:
		if picture == nil {
			result.Status, result.Detail = exitResult(exit)
			result.Detail = strings.TrimSpace("The app ended before there was a picture. " + result.Detail)
			if result.Status == projectcheck.StatusPassed {
				result.Status = projectcheck.StatusFailed
				result.Detail += " The start command has to stay in the foreground."
			}
		}
	default:
		stop()
		<-ended
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // what the app left running
	result.Output = log.text()
	return picture
}

// waitForApp waits until page answers without a server error and returns "", or
// why it does not. It returns early when the app has ended.
func waitForApp(ctx context.Context, page string, limit time.Duration, ended <-chan struct{}) string {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	client := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true}, // and no proxy
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	last := "no answer on the port in $PORT"
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
		if err != nil {
			return err.Error()
		}
		if res, err := client.Do(req); err == nil {
			_ = res.Body.Close()
			if res.StatusCode < http.StatusInternalServerError {
				return ""
			}
			last = "the page answers with " + res.Status
		}
		select {
		case <-ended:
			return "the app ended"
		case <-ctx.Done():
			return fmt.Sprintf("Gave up after %s: %s", limit, last)
		case <-time.After(appPollEvery):
		}
	}
}

// freePort returns a port nobody listens on right now.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// previewPath is the page of the app the agent names in its result, "/" when it
// names none or something that is not a path of the app.
func previewPath(output map[string]any) string {
	path, _ := output[previewPathKey].(string)
	u, err := url.Parse(path)
	if err != nil || u.Host != "" || u.Scheme != "" || !strings.HasPrefix(path, "/") {
		return "/"
	}
	return u.String()
}

// withTryOut asks an implementation agent which page shows its change, because
// Kontor starts the app after it and takes a picture of that page.
func withTryOut(ctx *StageContext, bundle PromptBundle) PromptBundle {
	if ctx.StartCommand == "" {
		return bundle
	}
	bundle.UserPrompt += fmt.Sprintf("\n\n## Picture of the Result\nWhen you are done, Kontor starts the app itself with the command below and a free port in PORT, and shows the user a picture of one page. "+
		"Add the field %q to your result: the path of the page that shows your change best, with its query and fragment, such as \"/settings?tab=users\". Leave it out if your change is not visible in the app.\n%s", previewPathKey, ctx.StartCommand)
	return bundle
}
