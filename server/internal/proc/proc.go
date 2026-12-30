// Package proc provides a stdlib-only process-liveness probe. It has no
// dependency on the pipeline orchestration core so it can be imported from
// any layer (infra, edge, or pipeline) without inverting the layer direction.
package proc

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/server/internal/platform"
)

func isPidZombie(pid int) bool {
	if platform.IsLinux {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			return false
		}
		s := string(data)
		return strings.Contains(s, "State:\tZ") || strings.Contains(s, "State: Z") ||
			strings.Contains(s, "State:\tX") // being reaped right now
	}
	cmd := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "stat=") //nolint:gosec
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

func IsPidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	if err == nil {
		// Reaped before its state could be read, it does not look like a zombie either.
		return !isPidZombie(pid) && proc.Signal(syscall.Signal(0)) == nil
	}
	if err == syscall.EPERM {
		return true
	}
	return false
}

// StartToken identifies the process behind pid by when it started, so a pid the
// system has handed to another process is not taken for the first one. Opaque:
// compare tokens for equality only. "" when there is no such process.
func StartToken(pid int) string {
	if !platform.IsLinux {
		started, err := StartTime(pid)
		if err != nil {
			return ""
		}
		return started.UTC().Format(time.RFC3339)
	}
	ticks := StartTicks(pid)
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || ticks == "" {
		return ""
	}
	return strings.TrimSpace(string(boot)) + ":" + ticks
}

// StartTicks returns when pid's process started in clock ticks since boot, which
// no clock correction changes. Linux only, "" elsewhere or without the process.
func StartTicks(pid int) string {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ""
	}
	// Field 22 is the start time in clock ticks since boot. Field 2, the command
	// name, may itself hold spaces and parentheses, so count from its closing one.
	fields := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	if len(fields) < 20 {
		return ""
	}
	return fields[19]
}

// StartTime returns when pid's process started, to the second.
func StartTime(pid int) (time.Time, error) {
	cmd := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid)) //nolint:gosec
	cmd.Env = append(os.Environ(), "LC_ALL=C", "TZ=UTC")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}, fmt.Errorf("proc: StartTime(%d): %w", pid, err)
	}
	started, err := time.Parse(time.ANSIC, strings.TrimSpace(string(out)))
	if err != nil {
		return time.Time{}, fmt.Errorf("proc: StartTime(%d): %w", pid, err)
	}
	return started, nil
}

// ParentPID returns pid's parent process id via `ps -o ppid=`, which BSD
// (macOS) and Linux ps both support with the same flags — one implementation
// instead of a platform-specific /proc/<pid>/stat parse.
func ParentPID(pid int) (int, error) {
	out, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output() //nolint:gosec
	if err != nil {
		return 0, fmt.Errorf("proc: ParentPID(%d): %w", pid, err)
	}
	ppid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("proc: ParentPID(%d): parse %q: %w", pid, out, err)
	}
	return ppid, nil
}

// Args returns pid's command line as one string, "" when it cannot be read.
func Args(pid int) string {
	out, err := exec.Command("ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output() //nolint:gosec
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
