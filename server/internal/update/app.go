package update

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// appName is the bundle in Kontor_<version>_macos.zip (Taskfile desktop:release).
const appName = "Kontor.app"

// maxAppBytes caps what the app archive may unpack to; the app is ~150 MB.
const maxAppBytes = 1 << 30

// runFunc runs a macOS tool and returns its standard output.
type runFunc func(ctx context.Context, name string, args ...string) (string, error)

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output() // #nosec G204 -- absolute paths of system tools, paths only in argv, no shell
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		err = fmt.Errorf("%s: %w: %s", path.Base(name), err, strings.TrimSpace(string(exit.Stderr)))
	}
	return string(out), err
}

// App is the macOS app bundle the running binary is part of, or "".
func (c *Checker) App() string {
	if i := strings.Index(c.exe, ".app/Contents/MacOS/"); i >= 0 {
		return c.exe[:i+len(".app")]
	}
	return ""
}

// caskOwnsApp: Homebrew moves an app to /Applications and leaves a link to it
// in the Caskroom.
func (c *Checker) caskOwnsApp() bool {
	bundle := c.App()
	if bundle == "" {
		return false
	}
	for _, room := range c.caskrooms {
		links, _ := filepath.Glob(filepath.Join(room, "*", "*", "*.app"))
		for _, link := range links {
			if target, err := filepath.EvalSymlinks(link); err == nil && target == bundle {
				return true
			}
		}
	}
	return false
}

// appBlocked says why the app cannot replace itself, or "" when it can.
func (c *Checker) appBlocked(bundle string) string {
	canWrite := writable(bundle) && writable(filepath.Dir(bundle))
	switch {
	case strings.Contains(bundle, "/AppTranslocation/"):
		return "macOS runs this copy from a temporary place. Move Kontor to the Applications folder and open it from there."
	case !canWrite && strings.HasPrefix(bundle, "/Volumes/"):
		return "Kontor runs from a disk image. Drag it to the Applications folder and open it from there."
	case !canWrite:
		return "Kontor may not replace " + bundle + "."
	}
	if _, err := c.appSigner(bundle); err != nil {
		return "This copy is not signed by a developer, so Kontor cannot tell whether an update comes from the same one."
	}
	return ""
}

// signedByRE matches a requirement that names one certificate or its owner. An
// ad-hoc signature has only a cdhash, which no other build can meet.
var signedByRE = regexp.MustCompile(`certificate (leaf|root)(\[subject\.[A-Za-z]+\])? = `)

// appSigner returns the designated requirement of the running app, which an
// update must meet. It is read once: a signature does not change while it runs.
func (c *Checker) appSigner(bundle string) (string, error) {
	c.signerOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		out, err := c.run(ctx, "/usr/bin/codesign", "-d", "-r-", bundle)
		if err != nil {
			c.signerErr = err
			return
		}
		for line := range strings.Lines(out) {
			// "# " marks a requirement codesign derived itself.
			req, ok := strings.CutPrefix(strings.TrimPrefix(line, "# "), "designated => ")
			if ok && signedByRE.MatchString(req) {
				c.signer = strings.TrimSpace(req)
				return
			}
		}
		c.signerErr = errors.New("no certificate in the app's signature")
	})
	return c.signer, c.signerErr
}

// installApp replaces bundle with the app in the archive, once that proves to
// be the expected version from the same developer.
func (c *Checker) installApp(ctx context.Context, archive, bundle, version string) error {
	signer, err := c.appSigner(bundle)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if err := checkAppArchive(archive); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	// Beside the app, so both are on one volume and the swap is two renames.
	dir, err := os.MkdirTemp(filepath.Dir(bundle), ".kontor-update-*")
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	if _, err := c.run(ctx, "/usr/bin/ditto", "-x", "-k", archive, dir); err != nil {
		return fmt.Errorf("update: unpack: %w", err)
	}
	fresh, old := filepath.Join(dir, appName), filepath.Join(dir, "old.app")
	if _, err := c.run(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", "-R", "="+signer, fresh); err != nil {
		return fmt.Errorf("update: the new app is not signed by the same developer: %w", err)
	}
	got, err := c.run(ctx, "/usr/libexec/PlistBuddy", "-c", "Print :CFBundleShortVersionString", filepath.Join(fresh, "Contents", "Info.plist"))
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	// A bundle version holds integers only: 0.4.0-rc.1 is packaged as 0.4.0 (Taskfile desktop:dist).
	if core, _, _ := strings.Cut(version, "-"); strings.TrimSpace(got) != core {
		return fmt.Errorf("update: the new app says it is version %s, not %s", strings.TrimSpace(got), core)
	}
	if err := c.beginInstall(ctx); err != nil {
		return err
	}
	if err := os.Rename(bundle, old); err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if err := os.Rename(fresh, bundle); err != nil {
		if back := os.Rename(old, bundle); back != nil {
			keep = true
			return fmt.Errorf("update: could not put the new app in place (%w); the old one is now %s", err, old)
		}
		return fmt.Errorf("update: %w", err)
	}
	return nil
}

// checkAppArchive refuses an archive that could unpack to anywhere but the app
// bundle: ditto has no documented protection against that.
func checkAppArchive(archive string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	var size uint64
	for _, f := range zr.File {
		top, _, _ := strings.Cut(f.Name, "/")
		// ditto keeps extended attributes in files named "._" plus the original name.
		if !filepath.IsLocal(f.Name) || (top != appName && top != "._"+appName && top != "__MACOSX") {
			return fmt.Errorf("the archive holds an unexpected file %q", f.Name)
		}
		if f.UncompressedSize64 > maxAppBytes-size {
			return fmt.Errorf("the archive unpacks to over %d bytes", maxAppBytes)
		}
		size += f.UncompressedSize64
		if f.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		target, err := readLink(f)
		if err != nil {
			return err
		}
		// No ".." at all: a chain of links could otherwise climb out step by step.
		if !filepath.IsLocal(target) || strings.Contains(target, "..") {
			return fmt.Errorf("the archive links %q to %q", f.Name, target)
		}
	}
	return nil
}

func readLink(f *zip.File) (string, error) {
	r, err := f.Open()
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, 4096))
	return string(b), err
}
