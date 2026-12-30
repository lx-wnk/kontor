package cli

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func TestSetAdminByLogin(t *testing.T) {
	store, err := openDBStore(t.TempDir() + "/test.db")
	require.NoError(t, err)
	defer func() { _ = store.Close() }()
	_, err = store.users.Upsert(t.Context(), repo.ProviderUserInfo{ID: "42", Login: "octocat"})
	require.NoError(t, err)

	_, err = setAdminByLogin(t.Context(), store, "nobody", true)
	require.ErrorContains(t, err, "nobody")

	u, err := setAdminByLogin(t.Context(), store, "octocat", true)
	require.NoError(t, err)
	require.True(t, u.IsAdmin)

	_, err = setAdminByLogin(t.Context(), store, "octocat", false)
	require.ErrorIs(t, err, repo.ErrLastAdmin)
}
