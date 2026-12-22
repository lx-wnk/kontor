//go:build unix

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// Started from a terminal, the login shell must not stop on SIGTTIN: this test
// re-runs itself with a pty as its controlling terminal, and the fake shell
// reads /dev/tty, which only a shell still attached to that terminal can open.
func TestLoginShellPathDoesNotStopUnderATerminal(t *testing.T) {
	if os.Getenv("KONTOR_PTY_HELPER") == "1" {
		start := time.Now()
		got, err := loginShellPath(os.Getenv("KONTOR_PTY_SHELL"), 3*time.Second)
		fmt.Printf("RESULT %q %v %s\n", got, err, time.Since(start))
		return
	}
	shell := fakeShell(t, "read x < /dev/tty\nPATH=/shell/bin\neval \"$4\"\n")
	cmd := exec.Command(os.Args[0], "-test.run=^TestLoginShellPathDoesNotStopUnderATerminal$", "-test.count=1")
	// atexit_sleep_ms=0: a -race helper otherwise lingers 1 s on exit.
	cmd.Env = append(os.Environ(), "KONTOR_PTY_HELPER=1", "KONTOR_PTY_SHELL="+shell, "GORACE=atexit_sleep_ms=0")
	ptmx, err := pty.Start(cmd) // the helper gets the pty as its controlling terminal
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	defer ptmx.Close()         //nolint:errcheck
	out, _ := io.ReadAll(ptmx) // ends with EIO once the helper exits
	_ = cmd.Wait()
	if !strings.Contains(string(out), `RESULT "/shell/bin" <nil>`) {
		t.Fatalf("login shell under a terminal did not print its PATH:\n%s", out)
	}
}
