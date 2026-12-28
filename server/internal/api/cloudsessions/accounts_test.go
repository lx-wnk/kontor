package cloudsessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/cloud"
)

type accountRow struct {
	ConfigDir string `json:"configDir"`
	Spawners  []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"spawners"`
	Auth      *cloud.AuthStatus `json:"auth"`
	Ready     bool              `json:"ready"`
	LoginHint string            `json:"loginHint"`
	Error     string            `json:"error"`
	ErrorCode string            `json:"errorCode"`
}

func (f *fixture) accounts(t *testing.T, query string) []accountRow {
	t.Helper()
	rr := f.do("GET", "/api/cloud-accounts"+query, "")
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var rows []accountRow
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows), rr.Body.String())
	return rows
}

func (f *fixture) addSpawner(t *testing.T, name, slug, adapter, dir string) {
	t.Helper()
	_, err := f.h.spawners.Create(t.Context(), name, slug, "claude", nil,
		map[string]string{"CLAUDE_CONFIG_DIR": dir}, nil, nil, adapter, nil, false)
	require.NoError(t, err)
}

func TestCloudAccounts_SymlinkAndTargetAreSeparateAccounts(t *testing.T) {
	f := newFixture(t)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(f.dir, link))
	f.addSpawner(t, "Alias", "alias", "claude", link)

	rows := f.accounts(t, "")

	require.Len(t, rows, 2)
	byDir := map[string]accountRow{}
	for _, row := range rows {
		byDir[row.ConfigDir] = row
	}
	require.Len(t, byDir[f.dir].Spawners, 1)
	require.Equal(t, "Work", byDir[f.dir].Spawners[0].Name)
	require.Len(t, byDir[link].Spawners, 1)
	require.Equal(t, "Alias", byDir[link].Spawners[0].Name)
	for _, row := range rows {
		require.NotNil(t, row.Auth)
		require.True(t, row.Ready)
		require.Contains(t, row.LoginHint, "claude auth login")
		require.Contains(t, row.LoginHint, row.ConfigDir)
	}
	require.Equal(t, 2, f.cli.authCount())
}

func TestCloudAccounts_UnsetConfigDirIsItsOwnAccountWithPlainLoginHint(t *testing.T) {
	f := newFixture(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	_, err := f.h.spawners.Create(t.Context(), "Default", "default", "claude", nil,
		nil, nil, nil, "claude", nil, false)
	require.NoError(t, err)

	rows := f.accounts(t, "")

	require.Len(t, rows, 2)
	require.Equal(t, "", rows[0].ConfigDir)
	require.Equal(t, "Default", rows[0].Spawners[0].Name)
	require.Equal(t, "claude auth login", rows[0].LoginHint)
	require.True(t, rows[0].Ready)
	require.Equal(t, f.dir, rows[1].ConfigDir)
}

func TestCloudAccounts_ExcludesNonClaudeSpawners(t *testing.T) {
	f := newFixture(t)
	f.addSpawner(t, "Local", "local", "ollama", t.TempDir())

	rows := f.accounts(t, "")

	require.Len(t, rows, 1)
	require.Len(t, rows[0].Spawners, 1)
	require.Equal(t, "Work", rows[0].Spawners[0].Name)
}

func TestCloudAccounts_RowsSortedByConfigDir(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	f.addSpawner(t, "Other", "other", "claude", other)

	rows := f.accounts(t, "")

	require.Len(t, rows, 2)
	require.Less(t, rows[0].ConfigDir, rows[1].ConfigDir)
}

func TestCloudAccounts_FailingLookupGivesNullAuthAndStill200(t *testing.T) {
	f := newFixture(t)
	f.cli.authErr = errors.New("claude auth status exploded")

	rr := f.do("GET", "/api/cloud-accounts", "")
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var raw []map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &raw))

	require.Len(t, raw, 1)
	require.Contains(t, raw[0], "auth")
	require.Nil(t, raw[0]["auth"])
	require.Equal(t, "claude auth status exploded", raw[0]["error"])
	require.Equal(t, false, raw[0]["ready"])
	require.NotEmpty(t, raw[0]["loginHint"])
	require.NotContains(t, raw[0], "errorCode", "only a known error carries a code")
}

func TestCloudAccounts_MissingClaudeCarriesAnErrorCodeOnBothRoutes(t *testing.T) {
	f := newFixture(t)
	f.cli.authErr = fmt.Errorf("auth: %w", cloud.ErrClaudeNotFound)

	rows := f.accounts(t, "")
	require.Len(t, rows, 1)
	require.Equal(t, "claude_not_found", rows[0].ErrorCode)
	remote := f.remoteSessions(t, "")
	require.Len(t, remote, 1)
	require.Equal(t, "claude_not_found", remote[0].ErrorCode)

	f.cli.authErr = nil
	f.cli.auth = cloud.AuthStatus{LoggedIn: true, AuthMethod: "claude.ai"}
	f.cli.listErr = cloud.ErrClaudeNotFound
	remote = f.remoteSessions(t, "")
	require.Equal(t, "claude_not_found", remote[0].ErrorCode)
}

func TestCloudAccounts_ReusesReadyResultWithoutRefresh(t *testing.T) {
	f := newFixture(t)

	f.accounts(t, "")
	f.accounts(t, "")

	require.Equal(t, 1, f.cli.authCount())
}

func TestCloudAccounts_RefreshBypassesCache(t *testing.T) {
	f := newFixture(t)
	f.accounts(t, "")

	f.accounts(t, "?refresh=1")

	require.Equal(t, 2, f.cli.authCount())
}

func TestCloudAccounts_SecFetchSite(t *testing.T) {
	tests := []struct {
		name       string
		header     string
		wantStatus int
		wantCalls  int
	}{
		{"cross-site is refused", "cross-site", http.StatusForbidden, 0},
		{"same-origin passes", "same-origin", http.StatusOK, 1},
		{"none passes", "none", http.StatusOK, 1},
		{"absent passes", "", http.StatusOK, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			req := httptest.NewRequest("GET", "/api/cloud-accounts?refresh=1", nil)
			if tt.header != "" {
				req.Header.Set("Sec-Fetch-Site", tt.header)
			}
			rr := httptest.NewRecorder()

			f.router.ServeHTTP(rr, req)

			require.Equal(t, tt.wantStatus, rr.Code, rr.Body.String())
			if tt.wantStatus == http.StatusForbidden {
				require.JSONEq(t, `{"error":"cross-site request refused"}`, rr.Body.String())
			}
			require.Equal(t, tt.wantCalls, f.cli.authCount())
		})
	}
}

type remoteRow struct {
	ConfigDir string              `json:"configDir"`
	Sessions  []remoteSessionView `json:"sessions"`
	More      bool                `json:"more"`
	Error     string              `json:"error"`
	ErrorCode string              `json:"errorCode"`
}

func (f *fixture) remoteSessions(t *testing.T, query string) []remoteRow {
	t.Helper()
	rr := f.do("GET", "/api/cloud-accounts/sessions"+query, "")
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var rows []remoteRow
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &rows), rr.Body.String())
	return rows
}

func TestRemoteSessions_HidesArchivedUnlessAskedAndCaches(t *testing.T) {
	f := newFixture(t)
	f.cli.list = cloud.SessionList{More: true, Sessions: []cloud.RemoteSession{
		{ID: "session_live0001", EnvironmentKind: "bridge", LifecycleStatus: "active"},
		{ID: "session_gone0001", EnvironmentKind: "anthropic_cloud", LifecycleStatus: "archived"},
	}}

	rows := f.remoteSessions(t, "")
	require.Len(t, rows, 1)
	require.Equal(t, f.dir, rows[0].ConfigDir)
	require.Empty(t, rows[0].Error)
	require.True(t, rows[0].More)
	require.Len(t, rows[0].Sessions, 1)
	require.Equal(t, "session_live0001", rows[0].Sessions[0].ID)

	rows = f.remoteSessions(t, "?archived=1")
	require.Len(t, rows[0].Sessions, 2)
	require.Equal(t, 1, f.cli.listCount(), "a second request within the TTL reuses the list")

	f.remoteSessions(t, "?refresh=1")
	require.Equal(t, 2, f.cli.listCount())
}

func TestRemoteSessions_AccountErrorsStayInTheirRow(t *testing.T) {
	f := newFixture(t)
	f.cli.auth = cloud.AuthStatus{LoggedIn: true, AuthMethod: "console"}

	rows := f.remoteSessions(t, "")
	require.Len(t, rows, 1)
	require.Equal(t, "not signed in with claude.ai", rows[0].Error)
	require.Equal(t, 0, f.cli.listCount())
	require.NotNil(t, rows[0].Sessions)

	f.cli.auth = cloud.AuthStatus{LoggedIn: true, AuthMethod: "claude.ai"}
	f.cli.listErr = errors.New("Cloud sessions cannot be used from a program that was started inside a Claude Code session.")
	rows = f.remoteSessions(t, "")
	require.Contains(t, rows[0].Error, "started inside a Claude Code session")
	require.Equal(t, 1, f.cli.listCount())
	rows = f.remoteSessions(t, "")
	require.Equal(t, 2, f.cli.listCount(), "a failed list is not cached")
	require.NotEmpty(t, rows[0].Error)
}

func TestRemoteSessions_RefusesCrossSite(t *testing.T) {
	f := newFixture(t)
	req := httptest.NewRequest("GET", "/api/cloud-accounts/sessions", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rr := httptest.NewRecorder()
	f.router.ServeHTTP(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code)
	require.Equal(t, 0, f.cli.listCount())
}

func TestRemoteSessions_NameTheProject(t *testing.T) {
	f := newFixture(t)
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("DASHBOARD_CLAUDE_CONFIG_DIRS", root)
	transcripts := filepath.Join(root, "projects", "p")
	require.NoError(t, os.MkdirAll(transcripts, 0o755))
	for i, line := range []string{
		`{"type":"bridge-session","cwd":"` + filepath.Join(f.folder.Path, "sub") + `","bridgeSessionId":"cse_inProject1"}`,
		`{"type":"bridge-session","cwd":"/gone/tool","bridgeSessionId":"cse_elsewhere1"}`,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(transcripts, fmt.Sprintf("aaaaaaaa-0000-4000-8000-00000000000%d.jsonl", i)), []byte(line+"\n"), 0o600))
	}
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "git@github.com:Acme/App.git"}} {
		require.NoError(t, exec.Command("git", append([]string{"-C", f.folder.Path}, args...)...).Run())
	}
	f.cli.list = cloud.SessionList{Sessions: []cloud.RemoteSession{
		{ID: "session_inProject1", EnvironmentKind: "bridge"},
		{ID: "session_elsewhere1", EnvironmentKind: "bridge"},
		{ID: "session_otherMac01", EnvironmentKind: "bridge"},
		{ID: "session_cloud0001", EnvironmentKind: "anthropic_cloud", Repository: "acme/app"},
		{ID: "session_cloud0002", EnvironmentKind: "anthropic_cloud", Repository: "acme/other"},
	}}

	got := [][2]string{}
	for _, s := range f.remoteSessions(t, "")[0].Sessions {
		got = append(got, [2]string{s.ProjectID, s.ProjectName})
	}

	require.Equal(t, [][2]string{{f.project.ID, "Work"}, {"", "tool"}, {}, {f.project.ID, "Work"}, {}}, got)
}
