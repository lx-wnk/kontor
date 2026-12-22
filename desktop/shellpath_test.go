package main

import (
	"os"
	"path/filepath"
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
	for _, bad := range []string{"no markers here", pathMarker + "/unterminated", pathMarker + pathMarker} {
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

func TestResolvePathFallsBackToExistingWellKnownDirs(t *testing.T) {
	home := t.TempDir()
	local := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, shell := range map[string]string{
		"missing shell": filepath.Join(t.TempDir(), "nope"),
		"no markers":    fakeShell(t, "echo hello\n"),
		"timeout":       fakeShell(t, "sleep 5\n"),
	} {
		t.Run(name, func(t *testing.T) {
			got := resolvePath(shell, "/usr/bin:/bin", home, 200*time.Millisecond)
			if !strings.HasPrefix(got, "/usr/bin:/bin:"+local) {
				t.Fatalf("resolvePath = %q, want the current PATH then %s", got, local)
			}
			if strings.Contains(got, filepath.Join(home, ".claude", "local")) {
				t.Fatalf("resolvePath = %q added a dir that does not exist", got)
			}
		})
	}
}
