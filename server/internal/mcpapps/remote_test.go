package mcpapps_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
)

const wikiHeaders = `"headers":{"Authorization":"Bearer ${WIKI_TOKEN}"}`

// remoteServer answers only requests that carry the token.
func remoteServer(t *testing.T, kind string) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "wiki", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "search"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{}, nil, nil
	})
	get := func(*http.Request) *mcp.Server { return server }
	var handler http.Handler = mcp.NewStreamableHTTPHandler(get, nil)
	if kind == "sse" {
		handler = mcp.NewSSEHandler(get, nil)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
	})
	return srv
}

func listRemote(t *testing.T, entry mcpapps.ServerEntry, secrets map[string]string) ([]string, error) {
	t.Helper()
	transport, err := mcpapps.Transport(entry, secrets)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tools, err := mcpapps.ListTools(ctx, transport)
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names, err
}

func TestTransport_ReadsToolsOfARemoteServerWithItsSecret(t *testing.T) {
	for _, kind := range []string{"http", "streamable-http", "sse"} {
		t.Run(kind, func(t *testing.T) {
			entry := mcpapps.ServerEntry{Type: kind, URL: remoteServer(t, kind).URL, Headers: map[string]string{"Authorization": "Bearer ${WIKI_TOKEN}"}}

			names, err := listRemote(t, entry, map[string]string{"WIKI_TOKEN": "s3cret"})
			require.NoError(t, err)
			require.Equal(t, []string{"search"}, names)

			_, err = listRemote(t, entry, map[string]string{"WIKI_TOKEN": "wrong"})
			require.ErrorContains(t, err, "refused the credentials (401)")
			require.NotContains(t, err.Error(), "wrong")

			_, err = listRemote(t, entry, nil)
			require.ErrorContains(t, err, "needs the secret WIKI_TOKEN")
		})
	}
}

func TestTransport_KeepsHeadersOnTheServersOwnOrigin(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "" {
			leaked.Store(true)
		}
	}))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	t.Cleanup(srv.Close)

	_, err := listRemote(t, mcpapps.ServerEntry{Type: "http", URL: srv.URL, Headers: map[string]string{"X-Api-Key": "${KEY}"}}, map[string]string{"KEY": "k"})
	require.Error(t, err)
	require.False(t, leaked.Load())
}

func TestCheckRemote(t *testing.T) {
	for name, entry := range map[string]mcpapps.ServerEntry{
		"scheme":      {Type: "http", URL: "file:///etc/passwd"},
		"no host":     {Type: "http", URL: "https://"},
		"empty":       {Type: "http"},
		"credentials": {Type: "http", URL: "https://me:pw@example.com"},
		"command too": {Type: "http", URL: "https://example.com", Command: "npx"},
		"header name": {Type: "http", URL: "https://example.com", Headers: map[string]string{"Bad Name": "x"}},
	} {
		require.Error(t, entry.CheckRemote(), name)
	}
	require.NoError(t, mcpapps.ServerEntry{Type: "http", URL: "http://127.0.0.1:3845/mcp"}.CheckRemote())
}

func TestResolveRun_RemoteServerGetsItsSecretInTheHeader(t *testing.T) {
	f := newResolveFixture(t)
	f.addApp(t, "res-wiki", "wiki", false, json.RawMessage(`{"type":"http","url":"https://wiki.example/mcp","timeout":5,`+wikiHeaders+`}`))
	require.NoError(t, f.secrets.Set(f.ctx, "res-wiki", "WIKI_TOKEN", "s3cret"))
	task := &ent.Task{ID: "t1", Cwd: "/repo", Applications: []string{"res-wiki"}}

	run, err := f.resolver.ResolveRun(f.ctx, task, nil, "implementation")
	require.NoError(t, err)
	require.JSONEq(t, `{"type":"http","url":"https://wiki.example/mcp","timeout":5,"headers":{"Authorization":"Bearer s3cret"}}`, string(run.Servers["wiki"]))

	// Claude Code may know the variable itself, as for a server imported from its config.
	require.NoError(t, f.secrets.Delete(f.ctx, "res-wiki", "WIKI_TOKEN"))
	run, err = f.resolver.ResolveRun(f.ctx, task, nil, "implementation")
	require.NoError(t, err)
	require.Contains(t, string(run.Servers["wiki"]), "${WIKI_TOKEN}")
}
