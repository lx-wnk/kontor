package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/lx-wnk/kontor/server/internal/pairing"
)

func newOpenCmd(cfg *CLIConfig) *cobra.Command {
	var printOnly bool
	cmd := &cobra.Command{
		Use:   "open",
		Short: "Open Kontor in your browser and let it answer permission prompts",
		Long: `Open Kontor in your browser and pair that browser, so that it may answer
permission prompts. The pairing lasts a year; deleting
~/.claude/kontor-pairing-secret ends every pairing at once.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := pairing.SecretPath()
			if err != nil {
				return err
			}
			o := opener{base: noLocalhost(strings.TrimRight(cfg.Host, "/")), secret: path, launch: launchBrowser}
			if printOnly {
				link, err := o.link()
				if err == nil {
					fmt.Fprintln(cmd.OutOrStdout(), link)
				}
				return err
			}
			// Ctrl-C while waiting must still remove the page that holds the code.
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return o.open(ctx)
		},
	}
	cmd.Flags().BoolVar(&printOnly, "print", false, "print the link instead of opening it; it works once, for one minute")
	return cmd
}

// OpenCommand is what a user types to open the Kontor listening on addr.
func OpenCommand(addr string) string {
	for _, any := range []string{"0.0.0.0:", "[::]:"} {
		if port, ok := strings.CutPrefix(addr, any); ok {
			addr = "127.0.0.1:" + port
		}
	}
	if base := noLocalhost("http://" + addr); base != defaultHost {
		return "kontor open --url " + base
	}
	return "kontor open"
}

// noLocalhost names 127.0.0.1 where base says localhost. Kontor listens on
// 127.0.0.1 only, and a browser that tries [::1] first would hand the code to
// whatever program listens there. The server refuses a pairing under localhost.
func noLocalhost(base string) string {
	u, err := url.Parse(base)
	if err != nil || !strings.EqualFold(u.Hostname(), "localhost") {
		return base
	}
	u.Host = "127.0.0.1" + u.Host[len("localhost"):]
	return u.String()
}

type opener struct {
	base   string
	secret string
	launch func(target string) error
}

type pairingStatus struct {
	Redeemed *bool `json:"redeemed"`
}

var openClient = &http.Client{Timeout: 5 * time.Second}

func (o opener) status(ctx context.Context, nonce string) (code int, redeemed bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.base+"/api/pairing?nonce="+url.QueryEscape(nonce), nil)
	if err != nil {
		return 0, false, err
	}
	resp, err := openClient.Do(req)
	if err != nil {
		return 0, false, fmt.Errorf("Kontor does not answer at %s — start it with `kontor serve`, or name its address with --url", o.base) //nolint:staticcheck // ST1005: a product name
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return resp.StatusCode, false, nil
	}
	// A Kontor without this route answers with its page.
	var s pairingStatus
	if json.NewDecoder(resp.Body).Decode(&s) != nil || s.Redeemed == nil {
		return resp.StatusCode, false, fmt.Errorf("what runs at %s is not this version of Kontor — restart it", o.base)
	}
	return resp.StatusCode, *s.Redeemed, nil
}

func (o opener) code() (link, nonce string, err error) {
	u, err := url.Parse(o.base)
	if err != nil || u.Host == "" {
		return "", "", fmt.Errorf("%q is not a URL such as %s", o.base, defaultHost)
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	code, nonce, err := pairing.NewCode(o.secret, port)
	if err != nil {
		return "", "", err
	}
	return o.base + "/#" + pairing.FragmentKey + "=" + code, nonce, nil
}

// link returns the pairing link, without asking whether Kontor is there: --print
// also serves whoever reaches it through a tunnel from another machine.
func (o opener) link() (string, error) {
	link, _, err := o.code()
	return link, err
}

func (o opener) open(ctx context.Context) error {
	status, _, err := o.status(ctx, "")
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized {
		// Kontor asks for a login, which is all a browser needs.
		return o.launch(o.base)
	}
	link, nonce, err := o.code()
	if err != nil {
		return err
	}
	page, err := redirectPage(link)
	if err != nil {
		return err
	}
	defer os.Remove(page)
	if err := o.launch(page); err != nil {
		return fmt.Errorf("could not open a browser (%w) — `kontor open --print` gives you the link", err)
	}

	ctx, cancel := context.WithTimeout(ctx, pairing.CodeTTL)
	defer cancel()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil
			}
			return errors.New("the browser did not open Kontor within a minute — `kontor open --print` gives you a new link")
		case <-tick.C:
			if _, redeemed, err := o.status(ctx, nonce); err == nil && redeemed {
				return nil
			}
		}
	}
}

// redirectPage writes a page that forwards to link and returns its path. Every
// local process can read the arguments of another, so the code must not be on
// the browser's command line; this file only its owner can read. It lies visibly
// in the home directory because a sandboxed browser (snap, flatpak) can open
// neither /tmp nor hidden files there.
func redirectPage(link string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(home, "kontor-open-*.html")
	if err != nil {
		return "", err
	}
	target, _ := json.Marshal(link) // escapes <, > and & as well
	_, err = fmt.Fprintf(f, "<!DOCTYPE html><meta charset=\"utf-8\"><title>Kontor</title><script>window.location.replace(%s)</script>\n", target)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func launchBrowser(target string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	return exec.Command(name, target).Run() // #nosec G204 -- a path or URL built here
}
