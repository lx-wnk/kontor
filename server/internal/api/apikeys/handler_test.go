package apikeys_test

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/apikeys"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

func setupHandler(t *testing.T) (*apikeys.Handler, *chi.Mux) {
	t.Helper()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	r := repo.NewApiKeyRepo(bundle.Client)
	h := apikeys.NewHandler(r)

	mux := chi.NewRouter()
	mux.Get("/api/settings/api-keys", apikeys.Wrap(h.List))
	mux.Post("/api/settings/api-keys", apikeys.Wrap(h.Create))
	mux.Delete("/api/settings/api-keys/{id}", apikeys.Wrap(h.Delete))
	return h, mux
}

func TestApiKeyHandler_CreateAndList(t *testing.T) {
	_, mux := setupHandler(t)

	body, _ := json.Marshal(map[string]any{"name": "my-key", "scopes": []string{"tasks:read"}})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/settings/api-keys", bytes.NewReader(body)))
	require.Equal(t, http.StatusCreated, w.Code)

	var created map[string]any
	require.NoError(t, json.NewDecoder(w.Body).Decode(&created))
	require.Contains(t, created, "token") // raw token shown once
	require.Contains(t, created, "key")
	key, ok := created["key"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, key, "id")
	token, ok := created["token"].(string)
	require.True(t, ok)
	require.True(t, len(token) > 10) // non-empty token

	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/api/settings/api-keys", nil))
	require.Equal(t, http.StatusOK, w2.Code)

	var list []map[string]any
	require.NoError(t, json.NewDecoder(w2.Body).Decode(&list))
	require.Len(t, list, 1)
	require.NotContains(t, list[0], "key_hash") // hash must never be returned
	require.NotContains(t, list[0], "token")    // raw token only at creation
}

func TestApiKeyHandler_Delete(t *testing.T) {
	_, mux := setupHandler(t)

	body, _ := json.Marshal(map[string]any{"name": "to-delete", "scopes": []string{}})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/settings/api-keys", bytes.NewReader(body)))
	require.Equal(t, http.StatusCreated, w.Code)

	var created map[string]any
	require.NoError(t, json.NewDecoder(w.Body).Decode(&created))
	key := created["key"].(map[string]any)
	id := key["id"].(string)

	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, httptest.NewRequest(http.MethodDelete, "/api/settings/api-keys/"+id, nil))
	require.Equal(t, http.StatusNoContent, w2.Code)

	// After delete, list should be empty
	w3 := httptest.NewRecorder()
	mux.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/api/settings/api-keys", nil))
	var list []map[string]any
	require.NoError(t, json.NewDecoder(w3.Body).Decode(&list))
	require.Empty(t, list)
}

func TestApiKeyHandler_Create_EmptyName(t *testing.T) {
	_, mux := setupHandler(t)

	body, _ := json.Marshal(map[string]any{"name": "", "scopes": []string{}})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/settings/api-keys", bytes.NewReader(body)))
	require.Equal(t, http.StatusBadRequest, w.Code)
}

// localTimeKeys returns times in the host zone, as a key created in this
// process carries them.
type localTimeKeys struct{ repo.ApiKeyRepo }

func localTimeKey() *ent.ApiKey {
	at := time.Date(2026, 12, 26, 10, 47, 0, 0, time.FixedZone("CET", 3600))
	used := at.Add(time.Hour)
	return &ent.ApiKey{ID: "k", CreatedAt: at, LastUsedAt: &used}
}

func (localTimeKeys) List(context.Context) ([]*ent.ApiKey, error) {
	return []*ent.ApiKey{localTimeKey()}, nil
}

func (localTimeKeys) Create(context.Context, repo.CreateApiKeyInput) (*ent.ApiKey, error) {
	return localTimeKey(), nil
}

func (localTimeKeys) Rotate(context.Context, string, string) (*ent.ApiKey, error) {
	return localTimeKey(), nil
}

func TestApiKeyHandler_TimesAreUTC(t *testing.T) {
	h := apikeys.NewHandler(localTimeKeys{})
	mux := chi.NewRouter()
	mux.Get("/keys", apikeys.Wrap(h.List))
	mux.Post("/keys", apikeys.Wrap(h.Create))
	mux.Post("/keys/{id}/regenerate", apikeys.Wrap(h.Regenerate))

	get := func(method, path string) string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(`{"name":"k"}`)))
		return w.Body.String()
	}
	list := get(http.MethodGet, "/keys")
	require.Contains(t, list, `"createdAt":"2026-12-26T09:47:00Z"`)
	require.Contains(t, list, `"lastUsedAt":"2026-12-26T10:47:00Z"`)
	require.Contains(t, get(http.MethodPost, "/keys"), `"createdAt":"2026-12-26T09:47:00Z"`)
	require.Contains(t, get(http.MethodPost, "/keys/k/regenerate"), `"createdAt":"2026-12-26T09:47:00Z"`)
}
