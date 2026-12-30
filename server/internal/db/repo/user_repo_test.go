package repo_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func TestUserRepo_UpsertAndGet(t *testing.T) {
	client := openTestDB(t) // defined in api_key_repo_test.go
	r := repo.NewUserRepo(client)

	user, err := r.Upsert(t.Context(), repo.ProviderUserInfo{
		ID:          "123456",
		Login:       "octocat",
		DisplayName: "The Octocat",
		AvatarURL:   "https://example.com/avatar.png",
	})
	require.NoError(t, err)
	require.Equal(t, "123456", user.ID)
	require.Equal(t, "octocat", user.ProviderLogin)

	got, err := r.GetByID(t.Context(), "123456")
	require.NoError(t, err)
	require.Equal(t, user.ID, got.ID)
}

func TestUserRepo_Upsert_UpdatesLogin(t *testing.T) {
	client := openTestDB(t)
	r := repo.NewUserRepo(client)

	_, err := r.Upsert(t.Context(), repo.ProviderUserInfo{ID: "7", Login: "oldname"})
	require.NoError(t, err)

	updated, err := r.Upsert(t.Context(), repo.ProviderUserInfo{ID: "7", Login: "newname"})
	require.NoError(t, err)
	require.Equal(t, "newname", updated.ProviderLogin)
}

func TestUserRepo_GetByID_NotFound(t *testing.T) {
	client := openTestDB(t)
	r := repo.NewUserRepo(client)

	_, err := r.GetByID(t.Context(), "nonexistent")
	require.Error(t, err)
}

func TestUserRepo_EnsureAdmin(t *testing.T) {
	r := repo.NewUserRepo(openTestDB(t))
	require.NoError(t, r.EnsureAdmin(t.Context()), "nobody has signed in yet")

	// "z" is first by time and last by ID: time decides.
	for _, id := range []string{"z", "a"} {
		_, err := r.Upsert(t.Context(), repo.ProviderUserInfo{ID: id, Login: id})
		require.NoError(t, err)
	}
	admins := func() (out []string) {
		rows, err := r.List(t.Context())
		require.NoError(t, err)
		for _, u := range rows {
			if u.IsAdmin {
				out = append(out, u.ID)
			}
		}
		return out
	}
	require.NoError(t, r.EnsureAdmin(t.Context()))
	require.Equal(t, []string{"z"}, admins())

	_, err := r.SetAdmin(t.Context(), "z", false)
	require.ErrorIs(t, err, repo.ErrLastAdmin)

	_, err = r.SetAdmin(t.Context(), "a", true)
	require.NoError(t, err)
	_, err = r.SetAdmin(t.Context(), "z", false)
	require.NoError(t, err)
	require.NoError(t, r.EnsureAdmin(t.Context()))
	require.Equal(t, []string{"a"}, admins(), "an existing admin is left alone")

	// A sign-in must not reset the role, and a deleted account must not keep it.
	_, err = r.Upsert(t.Context(), repo.ProviderUserInfo{ID: "a", Login: "renamed"})
	require.NoError(t, err)
	require.Equal(t, []string{"a"}, admins())
	require.NoError(t, r.Delete(t.Context(), "a"))
	ok, err := r.IsAdmin(t.Context(), "a")
	require.NoError(t, err)
	require.False(t, ok)
}
