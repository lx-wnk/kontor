package serverapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/plugin"
)

// Discovery runs whenever the plugin settings open, so it must not settle an
// update by itself: only the update action moves an installed plugin's version
// and manifest hash.
func TestDiscover_KeepsAnUpdateOfAnInstalledPluginOnOffer(t *testing.T) {
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })
	plugins := repo.NewPluginRepo(bundle.Client)
	dir := t.TempDir()
	d := plugin.NewDiscoverer(dir, pluginDiscoverRepoAdapter{inner: plugins, settings: repo.NewPluginSettingRepo(bundle.Client)})
	write := func(id, version string) {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, id), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, id, "plugin.json"),
			[]byte(`{"contract":1,"id":"`+id+`","name":"P","version":"`+version+`"}`), 0o600))
	}
	discover := func() plugin.Result {
		res, err := d.Discover(t.Context())
		require.NoError(t, err)
		return res
	}

	write("installed", "1.0.0")
	write("waiting", "1.0.0")
	assert.Empty(t, discover().UpdatesAvailable, "a new plugin is not an update")
	now := time.Now()
	require.NoError(t, plugins.SetInstalledAt(t.Context(), "installed", &now))
	before, err := plugins.Get(t.Context(), "installed")
	require.NoError(t, err)

	write("installed", "2.0.0")
	write("waiting", "2.0.0")
	for range 2 {
		assert.Equal(t, []string{"installed"}, discover().UpdatesAvailable)
	}

	after, err := plugins.Get(t.Context(), "installed")
	require.NoError(t, err)
	assert.Equal(t, before.ManifestHash, after.ManifestHash)
	assert.Equal(t, "1.0.0", after.Version)
	waiting, err := plugins.Get(t.Context(), "waiting")
	require.NoError(t, err)
	assert.Equal(t, "2.0.0", waiting.Version, "a plugin that is not installed follows its manifest")
}
