package settings

import (
	"testing"

	"github.com/lx-wnk/kontor/server/internal/apps/obsidian"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegistry_GitHubExcludeAppliesLive(t *testing.T) {
	d, ok := Lookup("github.exclude")
	require.True(t, ok)
	assert.Equal(t, ApplyLive, d.Apply)
}

func TestRegistry_DefaultsAndValidation(t *testing.T) {
	d, ok := Lookup("spawn.rateLimit")
	require.True(t, ok)
	assert.Equal(t, TypeInt, d.Type)
	assert.Equal(t, ApplyRestart, d.Apply)
	assert.Equal(t, "5", d.Default)

	// validator rejects non-int
	require.Error(t, d.Validate("abc"))
	require.NoError(t, d.Validate("10"))

	wt, ok := Lookup("worktree.force")
	require.True(t, ok)
	assert.Equal(t, TypeBool, wt.Type)
	assert.Equal(t, "true", wt.Default)

	// enum auth.mode
	a, _ := Lookup("auth.mode")
	require.NoError(t, a.Validate("none"))
	require.NoError(t, a.Validate("plugin"))
	require.Error(t, a.Validate("github"))

	// positive-int constraint
	h, _ := Lookup("hooks.eventsPerSession")
	require.Error(t, h.Validate("0"))
	require.NoError(t, h.Validate("1"))

	// claude.configDir: unset, absolute or ~-rooted only
	c, _ := Lookup("claude.configDir")
	require.NoError(t, c.Validate(""))
	require.NoError(t, c.Validate("/Users/me/.claude-personal"))
	require.NoError(t, c.Validate("~/.claude-personal"))
	require.Error(t, c.Validate(".claude-personal"))
	require.Error(t, c.Validate(" /Users/me/.claude"))

	_, ok = Lookup("nope")
	assert.False(t, ok)
}

func TestRegistry_PreviewFeaturesSwitch(t *testing.T) {
	d, ok := Lookup("features.preview")
	require.True(t, ok)
	assert.Equal(t, TypeBool, d.Type)
	assert.Equal(t, "false", d.Default)
	assert.Equal(t, ApplyLive, d.Apply)
	assert.Equal(t, "features", d.Category)

	svc := New(newFakeRepo(), nil)
	require.NoError(t, svc.Load(t.Context()))
	assert.False(t, svc.Bool("features.preview"))
	require.NoError(t, svc.Set(t.Context(), "features.preview", "true"))
	assert.True(t, svc.Bool("features.preview"))
}

func TestValidateDefinitions_RejectsSecretWithDefault(t *testing.T) {
	bad := map[string]Definition{
		"bad.secret": {Key: "bad.secret", Type: TypeString, Secret: true, Default: "leaked"},
	}
	err := validateDefinitions(bad)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bad.secret")
}

func TestValidateDefinitions_AcceptsTheRegisteredDefinitions(t *testing.T) {
	require.NoError(t, validateDefinitions(definitions))
}

func TestObsidianTLSModeEnum_MatchesClientConstants(t *testing.T) {
	d, ok := Lookup("obsidian.tlsMode")
	require.True(t, ok)
	assert.Equal(t, []string{obsidian.TLSVerify, obsidian.TLSPinned, obsidian.TLSInsecureLoopback}, d.Enum)
}
