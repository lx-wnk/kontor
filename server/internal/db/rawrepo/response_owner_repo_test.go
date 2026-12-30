package rawrepo_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/rawrepo"
)

func TestResponseOwnerRepo_TheFirstSessionKeepsAResponse(t *testing.T) {
	r := rawrepo.NewResponseOwnerRepo(openTestDB(t).DB)
	claim := func(session string, ids ...string) map[string]bool {
		copied, err := r.Claim(t.Context(), session, ids)
		require.NoError(t, err)
		return copied
	}
	require.Empty(t, claim("original", "a", "b"))
	require.Equal(t, map[string]bool{"a": true, "b": true}, claim("fork", "a", "b", "c"))
	require.Equal(t, map[string]bool{"c": true}, claim("original", "a", "b", "c", "d"))
	require.Empty(t, claim("original"))
}
