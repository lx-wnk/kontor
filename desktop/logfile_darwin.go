package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// maxLogSize is checked at launch only.
const maxLogSize = 5 << 20

// keepLog writes the app's output to ~/Library/Logs/Kontor/kontor.log when it
// would be discarded: macOS gives an app opened from Finder /dev/null.
func keepLog() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return logToFile(filepath.Join(home, "Library", "Logs", "Kontor", "kontor.log"), os.Stdout, os.Stderr)
}

// logToFile points every stream that is /dev/null at the file. It replaces the
// descriptor itself, so a panic and the output of child processes arrive too.
func logToFile(path string, streams ...*os.File) error {
	null, err := os.Stat(os.DevNull)
	if err != nil {
		return err
	}
	var discarded []*os.File
	for _, stream := range streams {
		if info, err := stream.Stat(); err == nil && os.SameFile(info, null) {
			discarded = append(discarded, stream)
		}
	}
	if len(discarded) == 0 {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	moveErr := moveLargeLogAside(path) // a log that grows on is better than none
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	for _, stream := range discarded {
		if err := syscall.Dup2(int(file.Fd()), int(stream.Fd())); err != nil {
			return fmt.Errorf("redirect %s: %w", stream.Name(), err)
		}
	}
	return moveErr
}

// moveLargeLogAside copies and truncates instead of renaming: an app that is
// already running keeps the file open and would go on writing to the old one.
func moveLargeLogAside(path string) error {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || info.Size() <= maxLogSize {
		return err
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".1", content, 0o600); err != nil {
		return err
	}
	return os.Truncate(path, 0)
}
