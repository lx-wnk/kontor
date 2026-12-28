package update

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	// ErrNotApplicable means this install cannot replace itself.
	ErrNotApplicable = errors.New("update: this install is not updated in place")
	// ErrRunning means an update already runs.
	ErrRunning = errors.New("update: an update is already running")
)

// Start updates to the latest release in the background, so it does not depend
// on the request that asked for it, and calls restart once the new version is
// in place. Status reports how far it is.
func (c *Checker) Start(restart func(context.Context) error) error {
	release, err := c.target()
	if err != nil {
		return err
	}
	c.progressMu.Lock()
	defer c.progressMu.Unlock()
	if c.progress != nil && c.progress.State != StateFailed {
		return ErrRunning
	}
	ctx, cancel := context.WithTimeout(context.Background(), applyTimeout)
	c.cancel, c.finished = cancel, make(chan struct{})
	c.progress = &Progress{State: StateDownloading, Version: release.Version}
	go func() {
		defer close(c.finished)
		defer cancel()
		err := c.apply(ctx, release)
		if err == nil {
			slog.Info("installed the update, restarting", "version", release.Version)
			c.report(func(p *Progress) { p.State = StateRestarting })
			if rerr := restart(context.Background()); rerr != nil {
				// The new version is in place and runs at the next start.
				err = fmt.Errorf("installed %s, but restart refused: %w", release.Version, rerr)
			}
		}
		c.progressMu.Lock()
		defer c.progressMu.Unlock()
		switch {
		case err == nil:
		case errors.Is(ctx.Err(), context.Canceled):
			c.progress = nil
		default:
			slog.Warn("update failed", "error", err)
			c.progress.State, c.progress.Error = StateFailed, strings.TrimPrefix(err.Error(), "update: ")
		}
	}()
	return nil
}

// Cancel stops a running update and waits until its files are gone. It reports
// false when none runs or when installing has begun.
func (c *Checker) Cancel() bool {
	c.progressMu.Lock()
	if c.progress == nil || (c.progress.State != StateDownloading && c.progress.State != StateChecking) {
		c.progressMu.Unlock()
		return false
	}
	c.cancel()
	finished := c.finished
	c.progressMu.Unlock()
	<-finished
	return true
}

func (c *Checker) currentProgress() *Progress {
	c.progressMu.Lock()
	defer c.progressMu.Unlock()
	if c.progress == nil {
		return nil
	}
	p := *c.progress
	return &p
}

func (c *Checker) report(change func(*Progress)) {
	c.progressMu.Lock()
	defer c.progressMu.Unlock()
	change(c.progress)
}

// beginInstall is the point of no return: under the lock Cancel takes, so an
// update is either cancelled or installed.
func (c *Checker) beginInstall(ctx context.Context) error {
	c.progressMu.Lock()
	defer c.progressMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	c.progress.State = StateInstalling
	return nil
}

// target is the release an update would install.
func (c *Checker) target() (*Release, error) {
	beta := c.betaOn()
	c.mu.Lock()
	defer c.mu.Unlock()
	latest := c.latest
	if c.beta != beta { // fetched for the other channel; Status has not seen the switch yet
		latest = nil
	}
	if method, _ := c.method(latest); method != MethodSelf {
		return nil, ErrNotApplicable
	}
	if latest == nil || !newer(latest.Version, c.current) {
		return nil, errors.New("update: no newer release known; check first")
	}
	return latest, nil
}

// apply downloads the release for this install, checks it against the
// release's checksums.txt, and replaces the running copy.
func (c *Checker) apply(ctx context.Context, release *Release) error {
	bundle := c.App()
	name := fmt.Sprintf("kontor_%s_%s_%s.tar.gz", release.Version, runtime.GOOS, runtime.GOARCH)
	if bundle != "" {
		name = fmt.Sprintf("Kontor_%s_macos.zip", release.Version)
	}
	archiveURL, sumsURL := release.assets[name], release.assets["checksums.txt"]
	if archiveURL == "" || sumsURL == "" {
		return fmt.Errorf("update: release %s has no %s or checksums.txt", release.Version, name)
	}
	want, err := c.checksum(ctx, sumsURL, name)
	if err != nil {
		return err
	}
	archive, err := os.CreateTemp("", "kontor-archive-*")
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	defer func() { _ = archive.Close(); _ = os.Remove(archive.Name()) }()
	if err := c.download(ctx, archiveURL, want, archive); err != nil {
		return err
	}
	if bundle != "" {
		return c.installApp(ctx, archive.Name(), bundle, release.Version)
	}
	return c.installBinary(ctx, archive)
}

func (c *Checker) checksum(ctx context.Context, url, name string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	resp, err := c.get(ctx, url)
	if err != nil {
		return "", fmt.Errorf("update: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && f[1] == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("update: checksums.txt has no entry for %s", name)
}

// download writes the archive to dst and verifies its sha256 over the whole stream.
func (c *Checker) download(ctx context.Context, url, want string, dst *os.File) error {
	resp, err := c.get(ctx, url)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	c.report(func(p *Progress) { p.Total = max(resp.ContentLength, 0) })
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h, progressWriter{c}), io.LimitReader(resp.Body, maxDownloadBytes+1))
	if err != nil {
		return fmt.Errorf("update: download: %w", err)
	}
	if n > maxDownloadBytes {
		return fmt.Errorf("update: archive is over %d bytes", maxDownloadBytes)
	}
	c.report(func(p *Progress) { p.State = StateChecking })
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("update: archive sha256 %s, checksums.txt says %s", got, want)
	}
	return nil
}

// progressWriter counts downloaded bytes into the progress.
type progressWriter struct{ c *Checker }

func (w progressWriter) Write(b []byte) (int, error) {
	w.c.report(func(p *Progress) { p.Done += int64(len(b)) })
	return len(b), nil
}

// installBinary replaces the running binary with the one in the verified archive.
func (c *Checker) installBinary(ctx context.Context, archive *os.File) error {
	tmp, err := os.CreateTemp(filepath.Dir(c.exe), ".kontor-update-*")
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := unpackBinary(archive, tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil { // #nosec G302 -- an executable on PATH
		return fmt.Errorf("update: %w", err)
	}
	if err := c.beginInstall(ctx); err != nil {
		return err
	}
	// Rename over the running file: the process keeps its open inode, and the
	// re-exec that follows starts the new one.
	if err := os.Rename(tmp.Name(), c.exe); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

func unpackBinary(archive, dst *os.File) error {
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("update: archive has no kontor binary")
		}
		if err != nil {
			return fmt.Errorf("update: %w", err)
		}
		if hdr.Typeflag == tar.TypeReg && strings.TrimPrefix(hdr.Name, "./") == "kontor" {
			if _, err := io.Copy(dst, io.LimitReader(tr, maxDownloadBytes)); err != nil {
				return fmt.Errorf("update: %w", err)
			}
			return nil
		}
	}
}
