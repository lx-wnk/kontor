//go:build unix

package main

import (
	"os/exec"
	"syscall"
)

// killGroupOnCancel starts cmd in a new session and makes cancelling it kill
// the session's process group (a session leader leads its own group, so -pid
// reaches it). A new session, not just a new group (Setpgid): started from a
// terminal, an interactive shell in a background group of that terminal gets
// SIGTTIN and stops until the timeout; in its own session it has no terminal.
func killGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
