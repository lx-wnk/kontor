package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeShell writes an executable sh script standing in for the user's login shell.
func fakeShell(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fakeshell")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseMarkedPathIgnoresRcNoise(t *testing.T) {
	out := "Last login: today\nwelcome " + pathMarker + "/a/bin:/b/bin" + pathMarker + "bye\n" + pathMarker + "/later" + pathMarker
	got, err := parseMarkedPath(out)
	if err != nil || got != "/a/bin:/b/bin" {
		t.Fatalf("parseMarkedPath = %q, %v", got, err)
	}
	for _, bad := range []string{"no markers here", pathMarker + "/unterminated", pathMarker + pathMarker, pathMarker + "$PATH" + pathMarker} {
		if _, err := parseMarkedPath(bad); err == nil {
			t.Errorf("parseMarkedPath(%q) = nil error", bad)
		}
	}
}

func TestMergePathKeepsOrderAndDropsDuplicatesEmptyAndRelative(t *testing.T) {
	got := mergePath("/shell/bin::/usr/bin:./rel:bin", "/usr/bin:/bin::/shell/bin")
	if want := "/shell/bin:/usr/bin:/bin"; got != want {
		t.Fatalf("mergePath = %q, want %q", got, want)
	}
}

func TestResolvePathPutsTheLoginShellPathFirst(t *testing.T) {
	// $4 is the -c command: -l -i -c CMD.
	shell := fakeShell(t, "echo 'rc noise'\nPATH=/shell/bin:/usr/bin\neval \"$4\"\necho 'more noise'\n")
	got := resolvePath(shell, "/usr/bin:/bin", t.TempDir(), 5*time.Second)
	if want := "/shell/bin:/usr/bin:/bin"; got != want {
		t.Fatalf("resolvePath = %q, want %q", got, want)
	}
}

func TestResolvePathKeepsTheShellPathWhenAnRcJobHoldsStdout(t *testing.T) {
	shell := fakeShell(t, "(sleep 2) &\nPATH=/shell/bin\neval \"$4\"\n")
	got := resolvePath(shell, "/usr/bin:/bin", t.TempDir(), 5*time.Second)
	if want := "/shell/bin:/usr/bin:/bin"; got != want {
		t.Fatalf("resolvePath = %q, want %q", got, want)
	}
}

func TestLoginShellIgnoresARelativeShell(t *testing.T) {
	for env, want := range map[string]string{"": "/bin/zsh", "zsh": "/bin/zsh", "bin/zsh": "/bin/zsh", "/opt/fish": "/opt/fish"} {
		t.Setenv("SHELL", env)
		if got := loginShell(); got != want {
			t.Errorf("SHELL=%q: loginShell = %q, want %q", env, got, want)
		}
	}
}

// alive reports whether pid is a running, non-zombie process.
func alive(pid int) bool {
	out, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	stat := strings.TrimSpace(string(out))
	return stat != "" && !strings.HasPrefix(stat, "Z")
}

func TestResolvePathFallsBackToExistingWellKnownDirs(t *testing.T) {
	home := t.TempDir()
	local := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(t.TempDir(), "sleep.pid")
	for name, shell := range map[string]string{
		"missing shell":     filepath.Join(t.TempDir(), "nope"),
		"no markers":        fakeShell(t, "echo hello\n"),
		"no absolute entry": fakeShell(t, "printf '%s' '"+pathMarker+"$PATH"+pathMarker+"'\n"),
		"timeout":           fakeShell(t, "sleep 30 &\necho $! > '"+pidFile+"'\nwait\n"),
	} {
		t.Run(name, func(t *testing.T) {
			// 1 s, so even a loaded machine writes the pidfile before the timeout fires.
			got := resolvePath(shell, "/usr/bin:/bin", home, time.Second)
			if !strings.HasPrefix(got, "/usr/bin:/bin:"+local) {
				t.Fatalf("resolvePath = %q, want the current PATH then %s", got, local)
			}
			if strings.Contains(got, filepath.Join(home, ".claude", "local")) {
				t.Fatalf("resolvePath = %q added a dir that does not exist", got)
			}
		})
	}

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the timed-out shell left sleep (pid %d) running", pid)
		}
	}
}
