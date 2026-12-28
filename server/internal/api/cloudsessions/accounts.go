package cloudsessions

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/cloud"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
)

type accountSpawner struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type accountView struct {
	ConfigDir string            `json:"configDir"`
	Spawners  []accountSpawner  `json:"spawners"`
	Auth      *cloud.AuthStatus `json:"auth"`
	Ready     bool              `json:"ready"`
	LoginHint string            `json:"loginHint"`
	Error     string            `json:"error,omitempty"`
	ErrorCode string            `json:"errorCode,omitempty"`
}

// errorCodeClaudeNotFound marks an account error that is cloud.ErrClaudeNotFound,
// so the client can say what to do without matching the message.
const errorCodeClaudeNotFound = "claude_not_found"

func errorCode(err error) string {
	if errors.Is(err, cloud.ErrClaudeNotFound) {
		return errorCodeClaudeNotFound
	}
	return ""
}

// claudeAccount is one CLAUDE_CONFIG_DIR value and the claude spawners that use it.
type claudeAccount struct {
	dir      string
	spawners []*ent.Spawner
}

// claudeAccounts groups the claude spawners by account dir, sorted by dir; the
// spawners of one account are sorted by name.
func (h *Handler) claudeAccounts(ctx context.Context) ([]*claudeAccount, error) {
	spawners, err := h.spawners.List(ctx)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(spawners, func(a, b *ent.Spawner) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	byDir := map[string]*claudeAccount{}
	accounts := []*claudeAccount{}
	for _, sp := range spawners {
		if !RunsClaude(sp) {
			continue
		}
		dir := cloud.AccountDir(sp)
		account, ok := byDir[dir]
		if !ok {
			account = &claudeAccount{dir: dir}
			byDir[dir] = account
			accounts = append(accounts, account)
		}
		account.spawners = append(account.spawners, sp)
	}
	slices.SortFunc(accounts, func(a, b *claudeAccount) int { return cmp.Compare(a.dir, b.dir) })
	return accounts, nil
}

func refusedCrossSite(r *http.Request) error {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return apierr.NewAppError(http.StatusForbidden, "cross-site request refused")
	}
	return nil
}

// Accounts lists one row per CLAUDE_CONFIG_DIR value, with whether it can run
// cloud sessions. A symlink and its target are separate rows: the CLI's sign-in
// depends on the literal value. A failing lookup becomes that row's error, never a failed response.
// GET /api/cloud-accounts
func (h *Handler) Accounts(w http.ResponseWriter, r *http.Request) error {
	if err := refusedCrossSite(r); err != nil {
		return err
	}
	accounts, err := h.claudeAccounts(r.Context())
	if err != nil {
		return err
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	rows := make([]accountView, len(accounts))
	// shortcut: sequential, so the response takes up to rows x cloud.DefaultAuthTimeout; look rows up in parallel if accounts grow.
	for i, account := range accounts {
		first := account.spawners[0]
		row := accountView{ConfigDir: account.dir, LoginHint: cloud.LoginHint(first)}
		for _, sp := range account.spawners {
			row.Spawners = append(row.Spawners, accountSpawner{ID: sp.ID, Name: sp.Name})
		}
		if st, err := h.auth.Get(r.Context(), first, refresh); err != nil {
			row.Error, row.ErrorCode = err.Error(), errorCode(err)
		} else {
			row.Auth = &st
			row.Ready = st.CloudReady()
		}
		rows[i] = row
	}
	apierr.WriteJSON(w, http.StatusOK, rows)
	return nil
}

type remoteAccountView struct {
	ConfigDir string              `json:"configDir"`
	Sessions  []remoteSessionView `json:"sessions"`
	More      bool                `json:"more"`
	Error     string              `json:"error,omitempty"`
	ErrorCode string              `json:"errorCode,omitempty"`
}

const archivedLifecycle = "archived"

// RemoteSessions lists, per claude account, every cloud session claude.ai
// serves it: started on the web, from the CLI or another app, and Remote
// Control sessions on any computer. Archived sessions only with ?archived=1.
// A failing account becomes that row's error, never a failed response.
// GET /api/cloud-accounts/sessions
func (h *Handler) RemoteSessions(w http.ResponseWriter, r *http.Request) error {
	if err := refusedCrossSite(r); err != nil {
		return err
	}
	accounts, err := h.claudeAccounts(r.Context())
	if err != nil {
		return err
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	archived := r.URL.Query().Get("archived") == "1"
	rows := make([]remoteAccountView, len(accounts))
	// shortcut: sequential, so the response takes up to rows x cloud.DefaultListTimeout; list in parallel if accounts grow.
	for i, account := range accounts {
		first := account.spawners[0]
		row := remoteAccountView{ConfigDir: account.dir, Sessions: []remoteSessionView{}}
		rows[i] = row
		st, err := h.auth.Get(r.Context(), first, false)
		if err != nil {
			rows[i].Error, rows[i].ErrorCode = err.Error(), errorCode(err)
			continue
		}
		if !st.CloudReady() {
			rows[i].Error = "not signed in with claude.ai"
			continue
		}
		list, err := h.lists.Get(r.Context(), first, refresh)
		if err != nil {
			rows[i].Error, rows[i].ErrorCode = err.Error(), errorCode(err)
			continue
		}
		rows[i].More = list.More
		for _, s := range list.Sessions {
			if archived || s.LifecycleStatus != archivedLifecycle {
				rows[i].Sessions = append(rows[i].Sessions, remoteSessionView{RemoteSession: s})
			}
		}
	}
	if err := h.setProjects(r.Context(), rows); err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, rows)
	return nil
}
