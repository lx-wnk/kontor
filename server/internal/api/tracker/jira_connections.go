package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/plugin"
	"github.com/lx-wnk/kontor/server/internal/tracker"
)

// jiraView never carries the token.
type jiraView struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	BaseURL         string   `json:"baseUrl"`
	Email           string   `json:"email"`
	AllowedProjects []string `json:"allowedProjects"`
	StartStatus     string   `json:"startStatus"`
	DoneStatus      string   `json:"doneStatus"`
}

func jiraViewOf(c tracker.JiraConnection) jiraView {
	v := jiraView{ID: c.ID, Name: c.Name, BaseURL: c.BaseURL, Email: c.Email, AllowedProjects: c.AllowedProjects,
		StartStatus: c.StartStatus, DoneStatus: c.DoneStatus}
	if v.AllowedProjects == nil {
		v.AllowedProjects = []string{}
	}
	return v
}

func jiraViews(conns []tracker.JiraConnection) []jiraView {
	out := make([]jiraView, 0, len(conns))
	for _, c := range conns {
		out = append(out, jiraViewOf(c))
	}
	return out
}

func (h *Handler) listJira(w http.ResponseWriter, r *http.Request) error {
	conns, err := h.jira.List(r.Context())
	if err != nil {
		return err
	}
	apierr.WriteJSON(w, http.StatusOK, jiraViews(conns))
	return nil
}

func (h *Handler) createJira(w http.ResponseWriter, r *http.Request) error {
	in, err := decodeJira(r)
	if err != nil {
		return err
	}
	conn, err := h.jira.Create(r.Context(), in)
	if err != nil {
		return jiraError(err)
	}
	apierr.WriteJSON(w, http.StatusCreated, jiraViewOf(conn))
	return nil
}

func (h *Handler) updateJira(w http.ResponseWriter, r *http.Request) error {
	in, err := decodeJira(r)
	if err != nil {
		return err
	}
	conn, err := h.jira.Update(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		return jiraError(err)
	}
	apierr.WriteJSON(w, http.StatusOK, jiraViewOf(conn))
	return nil
}

func (h *Handler) deleteJira(w http.ResponseWriter, r *http.Request) error {
	if err := h.jira.Delete(r.Context(), chi.URLParam(r, "id")); err != nil {
		return jiraError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func decodeJira(r *http.Request) (tracker.JiraConnection, error) {
	var body struct {
		Name            string   `json:"name"`
		BaseURL         string   `json:"baseUrl"`
		Email           string   `json:"email"`
		Token           string   `json:"token"`
		AllowedProjects []string `json:"allowedProjects"`
		StartStatus     string   `json:"startStatus"`
		DoneStatus      string   `json:"doneStatus"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return tracker.JiraConnection{}, apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	conn := tracker.NewJiraConnection(body.Name, body.BaseURL, body.Email, body.Token, body.AllowedProjects)
	conn.StartStatus, conn.DoneStatus = body.StartStatus, body.DoneStatus
	return conn, nil
}

func jiraError(err error) error {
	switch {
	case errors.Is(err, tracker.ErrInvalidConnection):
		return apierr.NewAppError(http.StatusBadRequest, err.Error())
	case errors.Is(err, tracker.ErrConnectionNotFound):
		return apierr.NewAppError(http.StatusNotFound, err.Error())
	default:
		return err
	}
}

// oldJiraSchema are the settings Jira had while there was only one account.
// All are typed string so that they can be emptied.
var oldJiraSchema = []plugin.SettingField{
	{Key: "tracker.jira.baseUrl", Type: "string"},
	{Key: "tracker.jira.email", Type: "string"},
	{Key: "tracker.jira.token", Type: "string", Secret: true},
}

// ImportJiraSettings turns the old Jira settings into the first connection and
// empties them, so that a connection the user deletes stays deleted.
func ImportJiraSettings(ctx context.Context, settings *plugin.Service, jira tracker.JiraConnections) error {
	old, err := settings.Decrypted(ctx, settingsPluginID, oldJiraSchema)
	if err != nil {
		return fmt.Errorf("tracker.ImportJiraSettings: %w", err)
	}
	baseURL, email, token := old["tracker.jira.baseUrl"], old["tracker.jira.email"], old["tracker.jira.token"]
	if baseURL == "" || token == "" {
		return nil
	}
	if err := jira.Import(ctx, tracker.NewJiraConnection("Jira", baseURL, email, token, nil)); err != nil {
		return err
	}
	empty := map[string]string{}
	for _, f := range oldJiraSchema {
		empty[f.Key] = ""
	}
	return settings.Put(ctx, settingsPluginID, oldJiraSchema, empty)
}
