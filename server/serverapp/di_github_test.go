package serverapp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuildGitHubClient_UnconfiguredIsNotAnError: an absent GitHub
// configuration must leave the rest of the server running, exactly as an
// absent Obsidian vault does.
func TestBuildGitHubClient_UnconfiguredIsNotAnError(t *testing.T) {
	svc := newSettingsServiceForTest(t) // nothing set
	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err)
	assert.Nil(t, client, "an unconfigured GitHub must disable the feature, not fail the boot")
}

// A token is all it takes: GitHub then tracks every repository the token can
// see. github.repos and github.exclude only shape that, so neither is half of
// anything, and github.repos without a token is the same as not configured.

func TestBuildGitHubClient_TokenAloneBuildsAClient(t *testing.T) {
	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.token", "ghp_x"))
	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Empty(t, client.Watched())
}

func TestBuildGitHubClient_ReposWithoutTokenStaysDisabled(t *testing.T) {
	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.repos", "lx-wnk/kontor"))
	require.NoError(t, svc.Set(t.Context(), "github.exclude", "noisy/*"))
	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err, "nothing to track without a token is not a boot error")
	assert.Nil(t, client)
}

// TestBuildGitHubClient_BaseURLAloneStaysDisabled: github.baseURL carries a
// registry default, so it is never unset and says nothing about being asked.
func TestBuildGitHubClient_BaseURLAloneStaysDisabled(t *testing.T) {
	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.baseURL", "https://api.github.com"))
	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err)
	assert.Nil(t, client)
}

func TestBuildGitHubClient_ExcludeIsApplied(t *testing.T) {
	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.token", "ghp_x"))
	require.NoError(t, svc.Set(t.Context(), "github.exclude", "Noisy/*, lx-wnk/archive"))
	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err)
	require.NotNil(t, client)
	_, err = client.CanonicalRepo("noisy/anything")
	require.Error(t, err)
	_, err = client.CanonicalRepo("lx-wnk/Archive")
	require.Error(t, err)
	_, err = client.CanonicalRepo("lx-wnk/kontor")
	require.NoError(t, err)
}

// github.exclude is ApplyLive: a saved change reaches the client already built.
func TestBuildGitHubClient_ExcludeChangeAppliesWithoutRebuild(t *testing.T) {
	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.token", "ghp_x"))
	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err)
	_, err = client.CanonicalRepo("noisy/app")
	require.NoError(t, err)

	require.NoError(t, svc.Set(t.Context(), "github.exclude", "noisy/*"))
	_, err = client.CanonicalRepo("noisy/app")
	require.Error(t, err)

	require.NoError(t, svc.Set(t.Context(), "github.exclude", ""))
	_, err = client.CanonicalRepo("noisy/app")
	require.NoError(t, err, "restoring the previous value restores tracking")
}

// TestBuildGitHubClient_ErrorsNeverCarryTheToken: this function reads the
// decrypted secret, so it is the one place a boot error could leak it.
func TestBuildGitHubClient_ErrorsNeverCarryTheToken(t *testing.T) {
	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.token", "ghp_supersecret"))
	for key, value := range map[string]string{"github.repos": "not-an-owner-name-pair", "github.exclude": "owner/a*"} {
		require.NoError(t, svc.Set(t.Context(), key, value))
		_, err := buildGitHubClient(t.Context(), svc)
		require.Errorf(t, err, "a malformed %s must refuse the client, not skip the entry", key)
		assert.False(t, strings.Contains(err.Error(), "ghp_supersecret"), "boot error carries the token: %v", err)
		require.NoError(t, svc.Set(t.Context(), key, ""))
	}
}

func TestBuildGitHubClient_FullyConfiguredBuildsAClient(t *testing.T) {
	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.token", "ghp_x"))
	require.NoError(t, svc.Set(t.Context(), "github.repos", "lx-wnk/kontor, golang/go"))
	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Equal(t, []string{"lx-wnk/kontor", "golang/go"}, client.Watched(),
		"github.repos must keep its configured order — the summary panel lists repositories in it")
}

// With github.tokenSource = gh-cli the token is not a setting at all: choosing
// the source is what asks for GitHub, and github.token is never read.

func TestBuildGitHubClient_DefaultSourceNeverRunsGh(t *testing.T) {
	restore := stubGhToken(func(context.Context) (string, error) {
		t.Fatal("an install that never asked for GitHub must boot without consulting gh")
		return "", nil
	})
	defer restore()

	client, err := buildGitHubClient(t.Context(), newSettingsServiceForTest(t))
	require.NoError(t, err)
	assert.Nil(t, client)
}

func TestBuildGitHubClient_GhCLIProvidesTheToken(t *testing.T) {
	restore := stubGhToken(func(context.Context) (string, error) { return "gho_from_cli", nil })
	defer restore()

	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.tokenSource", "gh-cli"))

	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err)
	require.NotNil(t, client, "a gh token is a complete configuration")
}

// A logged-out or absent gh must fail the boot loudly rather than start a
// server whose GitHub calls will all answer 401.
func TestBuildGitHubClient_GhCLIFailureNamesTheSource(t *testing.T) {
	restore := stubGhToken(func(context.Context) (string, error) {
		return "", errors.New("gh auth token failed: To get started with GitHub CLI, please run: gh auth login")
	})
	defer restore()

	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.tokenSource", "gh-cli"))
	require.NoError(t, svc.Set(t.Context(), "github.repos", "lx-wnk/Agent-Dashboard"))

	_, err := buildGitHubClient(t.Context(), svc)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gh-cli", "the error must name the source that was configured")
	assert.Contains(t, err.Error(), "gh auth login", "gh's own advice is the useful half")
}

// The default source is unchanged: a stored token still works exactly as before.
func TestBuildGitHubClient_DefaultSourceStillUsesTheStoredToken(t *testing.T) {
	restore := stubGhToken(func(context.Context) (string, error) {
		t.Fatal("gh must not be consulted when tokenSource is the default")
		return "", nil
	})
	defer restore()

	svc := newSettingsServiceForTest(t)
	require.NoError(t, svc.Set(t.Context(), "github.token", "ghp_x"))

	client, err := buildGitHubClient(t.Context(), svc)
	require.NoError(t, err)
	require.NotNil(t, client)
}

func stubGhToken(fn func(context.Context) (string, error)) func() {
	prev := ghTokenFn
	ghTokenFn = fn
	return func() { ghTokenFn = prev }
}
