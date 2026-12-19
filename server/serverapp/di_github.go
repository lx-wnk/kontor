package serverapp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"

	"github.com/lx-wnk/kontor/server/internal/apps/github"
	"github.com/lx-wnk/kontor/server/internal/settings"
)

// buildGitHubClient returns nil, nil when GitHub is unconfigured: the
// application is optional, and an absent configuration must leave the rest of
// the server running.
//
// A token is all it takes to switch on: the stored github.token, or
// github.tokenSource = gh-cli. github.repos and github.exclude only shape what
// is tracked, so neither can be the missing half of anything, and github.repos
// without a token is the same as not configured. github.baseURL carries a
// Default ("https://api.github.com"), and a Secret definition may not carry a
// Default at all (settings.Definition's own doc comment), which is why the
// token has none.
//
// Nothing in this function may put the token in an error or a log line: it is
// the one place that holds the decrypted value.
//
// ghTokenFn is TokenFromGhCLI behind a package var so tests can stub it. The
// cases that matter -- gh missing, gh logged out, gh never consulted because
// the integration was not asked for -- cannot be produced by a test that has
// to shell out to a real gh.
var ghTokenFn = github.TokenFromGhCLI

func buildGitHubClient(ctx context.Context, settingsSvc *settings.Service) (*github.Client, error) {
	fromGhCLI := settingsSvc.String("github.tokenSource") == "gh-cli"

	var token string
	if !fromGhCLI {
		stored, err := settingsSvc.Secret(ctx, "github.token")
		if err != nil {
			return nil, fmt.Errorf("read github.token: %w", err)
		}
		token = strings.TrimSpace(stored)
		if token == "" {
			slog.Info("github: not configured, integration disabled")
			return nil, nil
		}
	} else {
		// Read only once GitHub is asked for: an install that never asked must
		// not fail to boot because gh is absent or logged out.
		ghToken, err := ghTokenFn(ctx)
		if err != nil {
			return nil, fmt.Errorf("github.tokenSource is gh-cli: %w", err)
		}
		token = ghToken
	}

	watch, err := github.ParseRepos(settingsSvc.String("github.repos"))
	if err != nil {
		return nil, err
	}
	exclude, err := github.ParseExclude(settingsSvc.String("github.exclude"))
	if err != nil {
		return nil, err
	}
	// github.exclude is read per check, so a saved change applies to the next
	// request. A value that no longer parses keeps the last good list: failing
	// open would show repositories the user excluded.
	var lastExclude atomic.Pointer[[]string]
	lastExclude.Store(&exclude)
	excludeFunc := func() []string {
		if parsed, err := github.ParseExclude(settingsSvc.String("github.exclude")); err == nil {
			lastExclude.Store(&parsed)
			return parsed
		}
		return *lastExclude.Load()
	}

	client, err := github.NewClient(github.Config{
		Token:       token,
		BaseURL:     settingsSvc.String("github.baseURL"),
		Watch:       watch,
		ExcludeFunc: excludeFunc,
	})
	if err != nil {
		return nil, err
	}
	slog.Info("github: integration enabled", "watched", len(watch), "excluded", len(exclude), "tokenSource", settingsSvc.String("github.tokenSource"))
	return client, nil
}
