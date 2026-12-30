// Package appshot takes a picture of a page of a locally running app with a
// headless browser of the Chrome family that is installed on this machine.
package appshot

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

const (
	width, height = 1280, 800
	// loadLimit is how long the page may take to load; what is there by then is the picture.
	loadLimit = 15 * time.Second
	// settle is for what a page draws only after it has loaded.
	settle = 2 * time.Second
	// shotLimit bounds everything: a page can keep the browser from ever answering.
	shotLimit = 45 * time.Second
	stopGrace = 2 * time.Second
)

// ErrNoBrowser means that this machine has none of the browsers FindBrowser knows.
var ErrNoBrowser = errors.New("no Chrome, Chromium, Edge or Brave was found on this machine")

// FindBrowser returns the path of an installed browser that Take can drive.
func FindBrowser() (string, error) {
	names := []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser"}
	if runtime.GOOS == "darwin" {
		names = nil
		home, _ := os.UserHomeDir()
		for _, app := range []string{"Google Chrome", "Chromium", "Microsoft Edge", "Brave Browser"} {
			for _, root := range []string{"/", home} {
				names = append(names, filepath.Join(root, "Applications", app+".app", "Contents", "MacOS", app))
			}
		}
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", ErrNoBrowser
}

// Take opens url in browser, with a profile of its own that is deleted
// afterwards, and returns a WebP picture of the window.
func Take(ctx context.Context, browser string, env []string, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, shotLimit)
	defer cancel()
	profile, err := os.MkdirTemp("", "kontor-appshot-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(profile)

	args := []string{
		"--headless=new", "--remote-debugging-pipe", "--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check",
		"--disable-extensions", "--disable-background-networking", "--disable-component-update", "--hide-scrollbars", "--mute-audio", "--password-store=basic", "--use-mock-keychain",
	}
	if os.Geteuid() == 0 {
		args = append(args, "--no-sandbox") // Chrome refuses to start as root with it
	}
	// #nosec G204 -- browser is one of FindBrowser's fixed names.
	cmd := exec.CommandContext(ctx, browser, append(args, "about:blank")...)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace

	// The browser reads commands from descriptor 3 and answers on 4. A pipe, unlike
	// a debugging port, is reachable for nobody else.
	theirIn, ourOut, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer ourOut.Close()
	ourIn, theirOut, err := os.Pipe()
	if err != nil {
		theirIn.Close()
		return nil, err
	}
	defer ourIn.Close()
	cmd.ExtraFiles = []*os.File{theirIn, theirOut}
	err = cmd.Start()
	theirIn.Close()
	theirOut.Close()
	if err != nil {
		return nil, fmt.Errorf("start the browser: %w", err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}()
	// A read of a pipe knows no context. Closing it ends one that is still waiting.
	defer context.AfterFunc(ctx, func() { ourIn.Close() })()

	image, err := shoot(&session{in: bufio.NewReader(ourIn), out: ourOut}, url)
	if err != nil && ctx.Err() != nil {
		return nil, fmt.Errorf("the browser gave no picture: %w", ctx.Err())
	}
	return image, err
}

func shoot(s *session, url string) ([]byte, error) {
	var target struct{ TargetID string }
	if err := s.call("Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		return nil, err
	}
	var attached struct{ SessionID string }
	if err := s.call("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
		return nil, err
	}
	s.id = attached.SessionID
	if err := s.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 2, "mobile": false}, nil); err != nil {
		return nil, err
	}
	// Runs in the page until it has loaded, which needs no events of the protocol.
	wait := fmt.Sprintf(`new Promise(done => {
		setTimeout(done, %d)
		const drawn = () => setTimeout(done, %d)
		document.readyState === 'complete' ? drawn() : addEventListener('load', drawn)
	})`, loadLimit.Milliseconds(), settle.Milliseconds())
	var nav struct{ ErrorText string }
	if err := s.call("Page.navigate", map[string]any{"url": url}, &nav); err != nil {
		return nil, err
	}
	if nav.ErrorText != "" {
		return nil, fmt.Errorf("the browser could not open the page: %s", nav.ErrorText)
	}
	// A page that navigates on, to its login for example, ends the first wait.
	for range 3 {
		if err := s.call("Runtime.evaluate", map[string]any{"expression": wait, "awaitPromise": true}, nil); err == nil {
			break
		} else if !errors.As(err, new(protocolError)) {
			return nil, err
		}
	}
	var shot struct{ Data string }
	if err := s.call("Page.captureScreenshot", map[string]any{"format": "webp", "quality": 90}, &shot); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(shot.Data)
}

// protocolError is what the browser answered instead of a result.
type protocolError string

func (e protocolError) Error() string { return "the browser refused: " + string(e) }

// session speaks the Chrome DevTools Protocol: JSON messages, each ended by a zero byte.
type session struct {
	in   *bufio.Reader
	out  io.Writer
	id   string // "" talks to the browser, not to a page
	last int
}

func (s *session) call(method string, params map[string]any, result any) error {
	s.last++
	req := map[string]any{"id": s.last, "method": method, "params": params}
	if s.id != "" {
		req["sessionId"] = s.id
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if _, err := s.out.Write(append(raw, 0)); err != nil {
		return fmt.Errorf("the browser ended early: %w", err)
	}
	for {
		raw, err := s.in.ReadBytes(0)
		if err != nil {
			return fmt.Errorf("the browser ended early: %w", err)
		}
		var reply struct {
			ID     int
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if err := json.Unmarshal(bytes.TrimSuffix(raw, []byte{0}), &reply); err != nil {
			return err
		}
		if reply.ID != s.last {
			continue // an event
		}
		if reply.Error != nil {
			return protocolError(reply.Error.Message)
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(reply.Result, result)
	}
}
