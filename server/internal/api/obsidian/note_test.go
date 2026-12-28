package obsidian_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/lx-wnk/kontor/sdk"
	apiobsidian "github.com/lx-wnk/kontor/server/internal/api/obsidian"
	obsidianapp "github.com/lx-wnk/kontor/server/internal/apps/obsidian"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/merger"
)

func noteURL(p string) string { return "/api/obsidian/note?path=" + url.QueryEscape(p) }

func vaultReads(requests []string) []string {
	var out []string
	for _, r := range requests {
		if strings.HasPrefix(r, "GET /vault/") {
			out = append(out, r)
		}
	}
	return out
}

func grantedGraphHandler(t *testing.T) (*apiobsidian.Handler, *graphVault) {
	t.Helper()
	mem, gate, spaceID := testDeps(t)
	grantCapability(t, gate.Grants, repo.CapabilityMemoryRead)
	vault := newGraphVault(t, http.StatusOK)
	return apiobsidian.NewHandler(obsidianapp.NewClientHolder(newTestClient(t, vault.Server)), mem, gate, spaceID), vault
}

func TestNoteAndReferences_UnconfiguredVault(t *testing.T) {
	mem, gate, spaceID := testDeps(t)
	grantCapability(t, gate.Grants, repo.CapabilityMemoryRead)
	h := apiobsidian.NewHandler(obsidianapp.NewClientHolder(nil), mem, gate, spaceID)

	refs := serve(h, http.MethodGet, "/api/obsidian/references", "")
	assert.Equal(t, http.StatusOK, refs.Code)
	assert.JSONEq(t, `{"configured":false,"refs":[]}`, refs.Body.String())

	assert.Equal(t, http.StatusServiceUnavailable, serve(h, http.MethodGet, noteURL("a.md"), "").Code)
}

func TestNoteAndReferences_MissingMemoryReadIsForbiddenAndNeverReachesTheVault(t *testing.T) {
	mem, gate, spaceID := testDeps(t)
	vault := newGraphVault(t, http.StatusOK)
	h := apiobsidian.NewHandler(obsidianapp.NewClientHolder(newTestClient(t, vault.Server)), mem, gate, spaceID)
	h.SetNoteRefs(func(context.Context) ([]merger.NoteRef, error) { t.Fatal("refs read before the gate"); return nil, nil })

	assert.Equal(t, http.StatusForbidden, serve(h, http.MethodGet, noteURL("a.md"), "").Code)
	assert.Equal(t, http.StatusForbidden, serve(h, http.MethodGet, "/api/obsidian/references", "").Code)
	assert.Empty(t, vault.requests(), "the vault must never be contacted before memory.read is granted")
}

func TestNote_ServesTheBodyOfANoteTheGraphLists(t *testing.T) {
	h, _ := grantedGraphHandler(t)

	rec := serve(h, http.MethodGet, noteURL("a.md"), "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"path":"a.md","body":"# A\n\nhello","mtimeMs":1700000001000}`, rec.Body.String())
}

// Review Focus 4: a path the graph does not list is never read.
func TestNote_RefusesANoteOutsideTheGraph(t *testing.T) {
	h, vault := grantedGraphHandler(t)

	for _, p := range []string{"nope.md", "other/x.md", "pic.png"} {
		assert.Equal(t, http.StatusNotFound, serve(h, http.MethodGet, noteURL(p), "").Code, p)
	}
	assert.Empty(t, vaultReads(vault.requests()), "a path the graph does not list must never be read")
}

// Review Focus 4: traversal and absolute paths are refused before the gate, the graph or the vault.
func TestNote_RefusesTraversalAndAbsolutePaths(t *testing.T) {
	h, vault := grantedGraphHandler(t)

	for _, p := range []string{"", "../root/a.md", "x/../a.md", "..", "/a.md", "/root/a.md", "//a.md"} {
		assert.Equal(t, http.StatusBadRequest, serve(h, http.MethodGet, noteURL(p), "").Code, "%q", p)
	}
	assert.Equal(t, http.StatusBadRequest, serve(h, http.MethodGet, "/api/obsidian/note", "").Code, "a missing path")
	assert.Empty(t, vault.requests(), "a refused path must not reach the vault at all")
}

// Encoded traversal, a backslash path and a case variant of a graph path never reach a read.
func TestNote_RefusesEncodedTraversalBackslashesAndCaseVariants(t *testing.T) {
	h, vault := grantedGraphHandler(t)

	// The query decodes once: %2e%2e%2F arrives as "../", %252e as a literal "%2e".
	assert.Equal(t, http.StatusBadRequest, serve(h, http.MethodGet, "/api/obsidian/note?path=%2e%2e%2Froot%2Fa.md", "").Code)
	assert.Empty(t, vault.requests(), "a decoded traversal is refused before the gate, the graph or the vault")

	for _, p := range []string{"%2e%2e/a.md", "%2e%2e%2fa.md", `..\a.md`, `..\root\a.md`, "A.md", "a.MD"} {
		assert.Equal(t, http.StatusNotFound, serve(h, http.MethodGet, noteURL(p), "").Code, "%q", p)
	}
	assert.Empty(t, vaultReads(vault.requests()), "only the graph search reaches the vault; no note is read")
}

func TestNote_ANoteGoneFromTheVaultIsNotFound(t *testing.T) {
	h, _ := grantedGraphHandler(t)
	assert.Equal(t, http.StatusNotFound, serve(h, http.MethodGet, noteURL("b.md"), "").Code)
}

func TestReferences_ListsOnlyNotesTheGraphLists(t *testing.T) {
	h, _ := grantedGraphHandler(t)
	at := time.UnixMilli(1700000005000)
	h.SetNoteRefs(func(context.Context) ([]merger.NoteRef, error) {
		return []merger.NoteRef{
			{SessionID: "s1", Path: "b.md", Kind: sdk.NoteTouchKindWrite, At: at},
			{SessionID: "s2", Path: "a.md", Kind: sdk.NoteTouchKindRead, At: at.Add(-time.Second)},
			{SessionID: "s1", Path: "not-in-vault.md", Kind: sdk.NoteTouchKindRead, At: at},
		}, nil
	})

	rec := serve(h, http.MethodGet, "/api/obsidian/references", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"configured":true,"refs":[
		{"path":"b.md","sessionId":"s1","kind":"wrote","atMs":1700000005000},
		{"path":"a.md","sessionId":"s2","kind":"read","atMs":1700000004000}]}`, rec.Body.String())
}

func TestReferences_WithoutATrackerListsNone(t *testing.T) {
	h, _ := grantedGraphHandler(t)
	rec := serve(h, http.MethodGet, "/api/obsidian/references", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"configured":true,"refs":[]}`, rec.Body.String())
}

func TestReferences_TrackerFailureIsAServerError(t *testing.T) {
	h, _ := grantedGraphHandler(t)
	h.SetNoteRefs(func(context.Context) ([]merger.NoteRef, error) { return nil, errors.New("scan failed") })
	assert.Equal(t, http.StatusInternalServerError, serve(h, http.MethodGet, "/api/obsidian/references", "").Code)
}

func TestSearch_NamesOnlyNotesTheGraphListsWithThePassage(t *testing.T) {
	h, _ := grantedGraphHandler(t)
	rec := serve(h, http.MethodGet, "/api/obsidian/search?q=hello", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"hits":[{"path":"a.md","snippet":"# A hello"},{"path":"b.md","snippet":""}]}`, rec.Body.String())
}

func TestSearch_RefusesBeforeTheVaultIsAsked(t *testing.T) {
	h, vault := grantedGraphHandler(t)
	for _, q := range []string{"", "%20", strings.Repeat("a", 201)} {
		assert.Equal(t, http.StatusBadRequest, serve(h, http.MethodGet, "/api/obsidian/search?q="+q, "").Code, "%q", q)
	}
	mem, gate, spaceID := testDeps(t)
	denied := apiobsidian.NewHandler(obsidianapp.NewClientHolder(newTestClient(t, vault.Server)), mem, gate, spaceID)
	assert.Equal(t, http.StatusForbidden, serve(denied, http.MethodGet, "/api/obsidian/search?q=hello", "").Code)
	assert.Empty(t, vault.requests())
}
