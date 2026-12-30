// Package tracker provides the /api/tracker/* HTTP handler for issue fetching
// and encrypted token settings management.
package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/plugin"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

const settingsPluginID = "tracker"

// trackerSchema is the canonical settings schema for tracker credentials.
// The token is encrypted at rest via plugin.Service. Jira has connections of its
// own (jira_connections.go).
var trackerSchema = []plugin.SettingField{
	{Key: "tracker.github.token", Type: "string", Label: "GitHub personal access token", Secret: true},
	{Key: "tracker.github.defaultRepo", Type: "string", Label: "GitHub default repo (owner/repo)", Secret: false},
}

// ResolverFn is the tracker.Resolve signature; injectable for tests.
type ResolverFn func(ref string, cfg tracker.Config, client *http.Client) (tracker.Tracker, error)

// Handler serves /api/tracker/* endpoints.
type Handler struct {
	settings *plugin.Service
	jira     tracker.JiraConnections
	httpCli  *http.Client
	resolver ResolverFn
	links    Links
}

// NewHandler builds a Handler. resolver defaults to tracker.Resolve if nil;
// httpCli defaults to a 30-second client if nil.
func NewHandler(settings *plugin.Service, jira tracker.JiraConnections, httpCli *http.Client, resolver ResolverFn) *Handler {
	if resolver == nil {
		resolver = tracker.Resolve
	}
	if httpCli == nil {
		httpCli = &http.Client{Timeout: 30 * time.Second}
	}
	return &Handler{settings: settings, jira: jira, httpCli: httpCli, resolver: resolver}
}

// Mount registers the tracker routes. Callers must apply JWT + same-origin middleware.
// The accounts go to admin: with them Kontor also writes into tickets.
func (h *Handler) Mount(r, admin chi.Router) {
	r.Get("/api/tracker/settings", apierr.ErrorMiddleware(h.getSettings))
	admin.Put("/api/tracker/settings", apierr.ErrorMiddleware(h.putSettings))
	r.Post("/api/tracker/fetch", apierr.ErrorMiddleware(h.fetch))
	r.Get("/api/tracker/jira-connections", apierr.ErrorMiddleware(h.listJira))
	admin.Post("/api/tracker/jira-connections", apierr.ErrorMiddleware(h.createJira))
	admin.Put("/api/tracker/jira-connections/{id}", apierr.ErrorMiddleware(h.updateJira))
	admin.Delete("/api/tracker/jira-connections/{id}", apierr.ErrorMiddleware(h.deleteJira))
	r.Get("/api/tracker/jira-tickets", apierr.ErrorMiddleware(h.listTickets))
	if h.links.Tasks != nil {
		r.Put("/api/tasks/{id}/ticket", apierr.ErrorMiddleware(h.linkTask))
	}
}

type settingView struct {
	Key    string   `json:"key"`
	Label  string   `json:"label"`
	Type   string   `json:"type"`
	Secret bool     `json:"secret"`
	Enum   []string `json:"enum,omitempty"`
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) error {
	values, err := h.settings.Get(r.Context(), settingsPluginID, trackerSchema)
	if err != nil {
		return fmt.Errorf("tracker.settings.get: %w", err)
	}
	schema := make([]settingView, len(trackerSchema))
	for i, f := range trackerSchema {
		schema[i] = settingView{Key: f.Key, Label: f.Label, Type: f.Type, Secret: f.Secret}
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]any{"schema": schema, "values": values})
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return fmt.Errorf("%w: invalid JSON", apierr.ErrBadRequest)
	}
	if err := h.settings.Put(r.Context(), settingsPluginID, trackerSchema, body.Values); err != nil {
		if errors.Is(err, plugin.ErrUnknownKey) || errors.Is(err, plugin.ErrInvalidValue) {
			return apierr.NewAppError(http.StatusBadRequest, err.Error())
		}
		return fmt.Errorf("tracker.settings.put: %w", err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) fetch(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Ref string `json:"ref"`
		// Both only matter for Jira: the project the task is for, and the
		// connection the user chose after a 409.
		ProjectID    *string `json:"projectId"`
		ConnectionID string  `json:"connectionId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Ref == "" {
		return apierr.NewAppError(http.StatusBadRequest, "ref is required")
	}
	iss, err := h.fetchIssue(r.Context(), body.Ref, body.ProjectID, body.ConnectionID)
	if err != nil {
		return fetchError(w, err)
	}
	apierr.WriteJSON(w, http.StatusOK, iss)
	return nil
}

// fetchError answers with the connections to choose from when several fit.
func fetchError(w http.ResponseWriter, err error) error {
	var ambiguous *tracker.AmbiguousJiraError
	if errors.As(err, &ambiguous) {
		apierr.WriteJSON(w, http.StatusConflict, map[string]any{
			"error": ambiguous.Error(), "connections": jiraViews(ambiguous.Choices),
		})
		return nil
	}
	return err
}

// fetchIssue reads ref with the credentials that fit it. Its errors are
// *apierr.AppError where the caller can do something, or *tracker.AmbiguousJiraError.
func (h *Handler) fetchIssue(ctx context.Context, ref string, projectID *string, connectionID string) (tracker.Issue, error) {
	cfg, err := h.loadConfig(ctx)
	if err != nil {
		return tracker.Issue{}, fmt.Errorf("tracker.fetch.loadConfig: %w", err)
	}
	var usedConnection string
	if tracker.IsJiraRef(ref) {
		all, err := h.jira.List(ctx)
		if err != nil {
			return tracker.Issue{}, fmt.Errorf("tracker.fetch: %w", err)
		}
		conn, err := tracker.PickJira(ref, all, projectID, connectionID)
		var ambiguous *tracker.AmbiguousJiraError
		if errors.As(err, &ambiguous) {
			return tracker.Issue{}, err
		}
		if err != nil {
			return tracker.Issue{}, apierr.NewAppError(http.StatusBadRequest, err.Error())
		}
		cfg.JiraBaseURL, cfg.JiraEmail, cfg.JiraToken = conn.BaseURL, conn.Email, conn.Token
		usedConnection = conn.ID
	}
	t, err := h.resolver(ref, cfg, h.httpCli)
	if err != nil {
		// Bad ref shape and missing-config both surface as 400 to the caller.
		return tracker.Issue{}, apierr.NewAppError(http.StatusBadRequest, err.Error())
	}
	iss, err := t.FetchIssue(ctx, ref)
	if err != nil {
		switch {
		case errors.Is(err, tracker.ErrBadRef):
			return iss, apierr.NewAppError(http.StatusBadRequest, err.Error())
		case errors.Is(err, tracker.ErrTrackerAuth):
			return iss, apierr.NewAppError(http.StatusUnauthorized, "tracker rejected the token")
		case errors.Is(err, tracker.ErrIssueNotFound):
			return iss, apierr.NewAppError(http.StatusNotFound, "issue not found")
		default:
			return iss, apierr.NewAppError(http.StatusBadGateway, "upstream error fetching issue")
		}
	}
	iss.ConnectionID = usedConnection
	return iss, nil
}

func (h *Handler) loadConfig(ctx context.Context) (tracker.Config, error) {
	vals, err := h.settings.Decrypted(ctx, settingsPluginID, trackerSchema)
	if err != nil {
		return tracker.Config{}, err
	}
	return tracker.Config{
		GitHubToken:   vals["tracker.github.token"],
		GitHubDefRepo: vals["tracker.github.defaultRepo"],
	}, nil
}
