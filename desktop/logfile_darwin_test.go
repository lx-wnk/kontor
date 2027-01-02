package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openStream(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func writeLine(t *testing.T, f *os.File, line string) {
	t.Helper()
	if _, err := f.WriteString(line); err != nil {
		t.Fatal(err)
	}
}

func wantContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s holds %q, want %q", filepath.Base(path), got, want)
	}
}

func TestLogToFile_KeepsWhatWouldBeDiscarded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Kontor", "kontor.log")
	for _, line := range []string{"first start\n", "second start\n"} {
		stream := openStream(t, os.DevNull)
		if err := logToFile(path, stream); err != nil {
			t.Fatal(err)
		}
		writeLine(t, stream, line)
	}
	wantContent(t, path, "first start\nsecond start\n")

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("log mode is %o, want 600", info.Mode().Perm())
	}
}

func TestLogToFile_LeavesATerminalOrPipeAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kontor.log")
	elsewhere := filepath.Join(dir, "elsewhere")
	stream := openStream(t, elsewhere)
	if err := logToFile(path, stream); err != nil {
		t.Fatal(err)
	}
	writeLine(t, stream, "visible\n")
	wantContent(t, elsewhere, "visible\n")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a log file was created although nothing goes to it: %v", err)
	}
}

// A second launch runs this while the first app still writes to the same file.
func TestLogToFile_MovesALargeLogAsideUnderARunningApp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.log")
	running := openStream(t, os.DevNull)
	if err := logToFile(path, running); err != nil {
		t.Fatal(err)
	}
	large := strings.Repeat("x", maxLogSize+1)
	writeLine(t, running, large)

	second := openStream(t, os.DevNull)
	if err := logToFile(path, second); err != nil {
		t.Fatal(err)
	}
	writeLine(t, second, "second\n")
	writeLine(t, running, "running\n")

	wantContent(t, path, "second\nrunning\n")
	wantContent(t, path+".1", large)
}

func TestLogToFile_LogsEvenWhenALargeLogCannotBeMoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.log")
	large := strings.Repeat("x", maxLogSize+1)
	if err := os.WriteFile(path, []byte(large), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".1", 0o700); err != nil {
		t.Fatal(err)
	}
	stream := openStream(t, os.DevNull)
	if err := logToFile(path, stream); err == nil {
		t.Fatal("the failed move was not reported")
	}
	writeLine(t, stream, "still logged\n")
	wantContent(t, path, large+"still logged\n")
}
