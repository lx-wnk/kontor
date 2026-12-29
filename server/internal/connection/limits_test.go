package connection_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/connection"
)

func TestLimits(t *testing.T) {
	id := func(s string) *string { return &s }

	open := connection.Limits{}
	require.False(t, open.Any())
	require.True(t, open.AllowsSpawner(""))
	require.True(t, open.AllowsProject(nil))

	limited := connection.Limits{Spawners: []string{"s1"}, Projects: []string{"p1"}}
	require.True(t, limited.Any())
	require.True(t, limited.AllowsSpawner("s1"))
	require.False(t, limited.AllowsSpawner("s2"))
	require.False(t, limited.AllowsSpawner(""))
	require.True(t, limited.AllowsProject(id("p1")))
	require.False(t, limited.AllowsProject(id("p2")))
	require.False(t, limited.AllowsProject(nil))

	// A stored empty ID must not open the connection to runs that have none.
	require.False(t, connection.Limits{Projects: []string{""}}.AllowsProject(nil))
}
