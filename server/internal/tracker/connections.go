package tracker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lx-wnk/kontor/server/internal/connection"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
)

const (
	// jiraSecretName is the one application_secret row of a connection. It holds
	// all of jiraSettings, so address, token and limits always change together.
	jiraSecretName = "JIRA_CONNECTION"
	importedSlug   = "jira"
	maxNameRunes   = 80
)

var (
	ErrInvalidConnection  = errors.New("invalid Jira connection")
	ErrConnectionNotFound = errors.New("jira connection not found")
)

// JiraConnection is one Jira account. ID is its resource row.
type JiraConnection struct {
	ID   string
	Name string
	jiraSettings
}

type jiraSettings struct {
	BaseURL         string   `json:"baseUrl"`
	Email           string   `json:"email"`
	Token           string   `json:"token"`
	AllowedProjects []string `json:"allowedProjects,omitempty"`
	// StartStatus and DoneStatus name the statuses a ticket gets when Kontor starts
	// on it and after the merge. Empty: the only one that fits.
	StartStatus string `json:"startStatus,omitempty"`
	DoneStatus  string `json:"doneStatus,omitempty"`
}

// NewJiraConnection builds a connection that is not stored yet.
func NewJiraConnection(name, baseURL, email, token string, allowedProjects []string) JiraConnection {
	return JiraConnection{Name: name, jiraSettings: jiraSettings{
		BaseURL: baseURL, Email: email, Token: token, AllowedProjects: allowedProjects,
	}}
}

// Limits has no spawners: tickets are read by the user and written by Kontor
// itself, in its own words, never by a run.
func (c JiraConnection) Limits() connection.Limits {
	return connection.Limits{Projects: c.AllowedProjects}
}

// JiraConnections stores the Jira connections (ADR-0034).
type JiraConnections struct {
	Resources repo.ResourceRepo
	Secrets   repo.ApplicationSecretRepo
}

// List returns every connection, sorted by name.
func (s JiraConnections) List(ctx context.Context) ([]JiraConnection, error) {
	rows, err := s.Resources.ListForKind(ctx, repo.ResourceKindJira)
	if err != nil {
		return nil, fmt.Errorf("tracker.List: %w", err)
	}
	out := make([]JiraConnection, 0, len(rows))
	for _, row := range rows {
		conn, err := s.load(ctx, row)
		if err != nil {
			return nil, err
		}
		out = append(out, conn)
	}
	slices.SortFunc(out, func(a, b JiraConnection) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (s JiraConnections) load(ctx context.Context, row *ent.Resource) (JiraConnection, error) {
	conn := JiraConnection{ID: row.ID, Name: row.Name}
	values, err := s.Secrets.Values(ctx, row.ID)
	if err != nil {
		return conn, fmt.Errorf("tracker: connection %q: %w", row.Name, err)
	}
	if raw, ok := values[jiraSecretName]; ok {
		if err := json.Unmarshal([]byte(raw), &conn.jiraSettings); err != nil {
			return conn, fmt.Errorf("tracker: connection %q: %w", row.Name, err)
		}
	}
	return conn, nil
}

func (s JiraConnections) find(ctx context.Context, id string) (*ent.Resource, error) {
	rows, err := s.Resources.ListForKind(ctx, repo.ResourceKindJira)
	if err != nil {
		return nil, fmt.Errorf("tracker.find: %w", err)
	}
	for _, row := range rows {
		if row.ID == id {
			return row, nil
		}
	}
	return nil, ErrConnectionNotFound
}

// Create validates and stores a new connection.
func (s JiraConnections) Create(ctx context.Context, in JiraConnection) (JiraConnection, error) {
	if err := in.normalize(); err != nil {
		return JiraConnection{}, err
	}
	row, err := s.addRow(ctx, uuid.New().String(), in.Name)
	if err != nil {
		return JiraConnection{}, err
	}
	if err := s.write(ctx, row.ID, in.jiraSettings); err != nil {
		return JiraConnection{}, errors.Join(err, s.Resources.Delete(ctx, row.ID))
	}
	in.ID = row.ID
	return in, nil
}

// Update replaces a connection. An empty token keeps the stored one, but only
// for the same address: a kept token must never be sent to another server.
func (s JiraConnections) Update(ctx context.Context, id string, in JiraConnection) (JiraConnection, error) {
	row, err := s.find(ctx, id)
	if err != nil {
		return JiraConnection{}, err
	}
	in.BaseURL = trimBaseURL(in.BaseURL)
	if in.Token == "" {
		stored, err := s.load(ctx, row)
		if err != nil {
			return JiraConnection{}, err
		}
		if stored.BaseURL != in.BaseURL {
			return JiraConnection{}, fmt.Errorf("%w: enter the API token again, the address changed", ErrInvalidConnection)
		}
		in.Token = stored.Token
	}
	if err := in.normalize(); err != nil {
		return JiraConnection{}, err
	}
	if err := s.write(ctx, id, in.jiraSettings); err != nil {
		return JiraConnection{}, err
	}
	if _, err := s.addRow(ctx, row.Slug, in.Name); err != nil {
		return JiraConnection{}, err
	}
	in.ID = id
	return in, nil
}

// Delete removes the connection and its credentials.
func (s JiraConnections) Delete(ctx context.Context, id string) error {
	if _, err := s.find(ctx, id); err != nil {
		return err
	}
	if err := s.Secrets.Delete(ctx, id, jiraSecretName); err != nil {
		return fmt.Errorf("tracker.Delete: %w", err)
	}
	return s.Resources.Delete(ctx, id)
}

// Import stores the connection from the time when there was only one. Running it
// again changes nothing, so a start that failed halfway can repeat it.
func (s JiraConnections) Import(ctx context.Context, in JiraConnection) error {
	in.BaseURL = trimBaseURL(in.BaseURL)
	row, err := s.addRow(ctx, importedSlug, in.Name)
	if err != nil {
		return err
	}
	values, err := s.Secrets.Values(ctx, row.ID)
	if err != nil {
		return fmt.Errorf("tracker.Import: %w", err)
	}
	if _, done := values[jiraSecretName]; done {
		return nil
	}
	return s.write(ctx, row.ID, in.jiraSettings)
}

// addRow creates the resource, or renames it when the slug exists.
func (s JiraConnections) addRow(ctx context.Context, slug, name string) (*ent.Resource, error) {
	row, err := s.Resources.Upsert(ctx, repo.UpsertResourceInput{
		Kind:  repo.ResourceKindJira,
		Slug:  slug,
		Name:  name,
		Scope: repo.GlobalScope(),
		State: repo.ResourceStateEnabled,
	})
	if err != nil {
		return nil, fmt.Errorf("tracker: store connection: %w", err)
	}
	return row, nil
}

func (s JiraConnections) write(ctx context.Context, id string, settings jiraSettings) error {
	raw, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("tracker: store connection: %w", err)
	}
	if err := s.Secrets.Set(ctx, id, jiraSecretName, string(raw)); err != nil {
		return fmt.Errorf("tracker: store connection: %w", err)
	}
	return nil
}

func trimBaseURL(s string) string { return strings.TrimRight(strings.TrimSpace(s), "/") }

func (c *JiraConnection) normalize() error {
	c.Name = strings.TrimSpace(c.Name)
	c.Email = strings.TrimSpace(c.Email)
	c.Token = strings.TrimSpace(c.Token)
	c.BaseURL = trimBaseURL(c.BaseURL)
	c.StartStatus = strings.TrimSpace(c.StartStatus)
	c.DoneStatus = strings.TrimSpace(c.DoneStatus)
	if max(utf8.RuneCountInString(c.StartStatus), utf8.RuneCountInString(c.DoneStatus)) > maxNameRunes {
		return fmt.Errorf("%w: a status has at most %d characters", ErrInvalidConnection, maxNameRunes)
	}
	if c.Name == "" || utf8.RuneCountInString(c.Name) > maxNameRunes {
		return fmt.Errorf("%w: the name needs 1 to %d characters", ErrInvalidConnection, maxNameRunes)
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || strings.ContainsAny(c.BaseURL, "?#") {
		return fmt.Errorf("%w: the address must look like https://yourorg.atlassian.net", ErrInvalidConnection)
	}
	if c.Email == "" {
		return fmt.Errorf("%w: the account email is missing", ErrInvalidConnection)
	}
	if c.Token == "" {
		return fmt.Errorf("%w: the API token is missing", ErrInvalidConnection)
	}
	return nil
}

// AmbiguousJiraError means that only the user can say which connection is meant.
type AmbiguousJiraError struct{ Choices []JiraConnection }

func (e *AmbiguousJiraError) Error() string { return "several Jira connections fit, choose one" }

// IsJiraRef reports whether ref is a Jira key or browse URL.
func IsJiraRef(ref string) bool {
	return resolveJiraKey.MatchString(ref) || resolveJiraBrowse.MatchString(ref)
}

// PickJira returns the connection to read ref with. A browse URL is read only
// from its own site: the same key on another site is another ticket. id is the
// user's choice and may be empty.
func PickJira(ref string, all []JiraConnection, projectID *string, id string) (JiraConnection, error) {
	fits := slices.DeleteFunc(slices.Clone(all), func(c JiraConnection) bool { return c.Token == "" })
	if len(fits) == 0 {
		return JiraConnection{}, errors.New("add a Jira connection in Settings › Integrations › Tracker")
	}
	if site, _, isURL := strings.Cut(ref, "/browse/"); isURL {
		fits = slices.DeleteFunc(fits, func(c JiraConnection) bool { return siteOf(c.BaseURL) != siteOf(site) })
		if len(fits) == 0 {
			return JiraConnection{}, fmt.Errorf("no Jira connection for %s, add one in Settings › Integrations › Tracker", site)
		}
	}
	fits = slices.DeleteFunc(fits, func(c JiraConnection) bool { return !c.Limits().AllowsProject(projectID) })
	if len(fits) == 0 && projectID == nil {
		return JiraConnection{}, errors.New("choose a project first, the Jira connection is limited to projects")
	}
	if len(fits) == 0 {
		return JiraConnection{}, errors.New("no Jira connection is allowed for this project")
	}
	if id != "" {
		if i := slices.IndexFunc(fits, func(c JiraConnection) bool { return c.ID == id }); i >= 0 {
			return fits[i], nil
		}
		return JiraConnection{}, errors.New("the chosen Jira connection cannot be used for this issue")
	}
	if len(fits) > 1 {
		return JiraConnection{}, &AmbiguousJiraError{Choices: fits}
	}
	return fits[0], nil
}

func siteOf(address string) string {
	s := strings.ToLower(address)
	return strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
}
