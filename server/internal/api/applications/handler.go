package applications

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/apierr"
	"github.com/lx-wnk/kontor/server/internal/appsetup"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/capability"
	"github.com/lx-wnk/kontor/server/internal/channelconfig"
	"github.com/lx-wnk/kontor/server/internal/claudeconfig"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
	"github.com/lx-wnk/kontor/server/internal/pairing"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/validation"
)

var envNameRE = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

const presetUnconfirmedMessage = "is not confirmed against a live tool catalogue; its deny list cannot be applied"

type Handler struct {
	apps         repo.MCPApplicationRepo
	secrets      repo.ApplicationSecretRepo
	refresher    mcpapps.Refresher
	grants       repo.GrantRepo
	resources    repo.ResourceRepo
	schedules    repo.TaskScheduleRepo
	tasks        repo.TaskRepo
	setup        SetupRunner
	tools        ToolCaller
	capabilities repo.CapabilityRepo
	findPreset   mcpapps.PresetFinder
	spawners     repo.SpawnerRepo
	projects     repo.ProjectRepo
	homeRoot     string
	patchMu      sync.Mutex
}

// ToolCaller runs one tool on an application's own MCP server. It is an
// interface so a route can be tested without launching a server, and because
// the handler has no business knowing how a transport is built.
type ToolCaller interface {
	Call(ctx context.Context, entry mcpapps.ServerEntry, env map[string]string, tool string, args map[string]any) (json.RawMessage, error)
}

// StdioToolCaller is the production ToolCaller: it starts the application's
// own server over stdio and calls the tool there.
type StdioToolCaller struct{}

func (StdioToolCaller) Call(ctx context.Context, entry mcpapps.ServerEntry, env map[string]string, tool string, args map[string]any) (json.RawMessage, error) {
	transport, err := mcpapps.StdioTransport(entry, env)
	if err != nil {
		return nil, err
	}
	return mcpapps.CallTool(ctx, transport, tool, args)
}

// SetupRunner is the part of appsetup.Manager these routes use. It is an
// interface so a test can drive the routes without starting a real process —
// the manager's own behaviour is covered by its package's tests.
type SetupRunner interface {
	Start(ctx context.Context, resourceID string, setup mcpapps.PresetSetup, env map[string]string) (appsetup.Session, error)
	Stop(resourceID string) error
	Get(resourceID string) (appsetup.Session, bool)
}

func NewHandler(apps repo.MCPApplicationRepo, secrets repo.ApplicationSecretRepo, refresher mcpapps.Refresher, grants repo.GrantRepo, resources repo.ResourceRepo, schedules repo.TaskScheduleRepo, tasks repo.TaskRepo, setup SetupRunner, tools ToolCaller, capabilities repo.CapabilityRepo, spawners repo.SpawnerRepo, projects repo.ProjectRepo) *Handler {
	if tools == nil {
		tools = StdioToolCaller{}
	}
	return &Handler{apps: apps, secrets: secrets, refresher: refresher, grants: grants, resources: resources, schedules: schedules, tasks: tasks, setup: setup, tools: tools, capabilities: capabilities, findPreset: mcpapps.FindPreset, spawners: spawners, projects: projects}
}

// WithPresetLookup replaces the preset lookup every route in this handler uses.
// It exists so a test can supply a preset the embedded catalogue does not
// contain; production keeps mcpapps.FindPreset.
func (h *Handler) WithPresetLookup(find mcpapps.PresetFinder) *Handler {
	h.findPreset = find
	return h
}

// WithHomeRoot sets the directory holding each isolated application's HOME.
func (h *Handler) WithHomeRoot(root string) *Handler {
	h.homeRoot = root
	return h
}

func (h *Handler) Mount(r chi.Router) {
	r.Get("/api/applications", apierr.ErrorMiddleware(h.list))
	r.Post("/api/applications", apierr.ErrorMiddleware(h.create))
	r.Get("/api/applications/drift", apierr.ErrorMiddleware(h.drift))
	r.Post("/api/applications/import", apierr.ErrorMiddleware(h.importApplication))
	r.Patch("/api/applications/{resourceId}", apierr.ErrorMiddleware(h.patch))
	r.Put("/api/applications/{resourceId}/secrets/{envName}", apierr.ErrorMiddleware(h.putSecret))
	r.Delete("/api/applications/{resourceId}/secrets/{envName}", apierr.ErrorMiddleware(h.deleteSecret))
	r.Post("/api/applications/{resourceId}/refresh", apierr.ErrorMiddleware(h.refresh))
	r.Post("/api/applications/{resourceId}/denies", apierr.ErrorMiddleware(h.denies))
	r.Post("/api/applications/{resourceId}/setup", apierr.ErrorMiddleware(h.startSetup))
	r.Delete("/api/applications/{resourceId}/setup", apierr.ErrorMiddleware(h.stopSetup))
	r.Get("/api/applications/{resourceId}/setup", apierr.ErrorMiddleware(h.getSetup))
	r.Post("/api/applications/{resourceId}/accounts", apierr.ErrorMiddleware(h.accounts))
	r.Delete("/api/applications/{resourceId}", apierr.ErrorMiddleware(h.delete))
}

type toolView struct {
	Capability      string `json:"capability"`
	Name            string `json:"name"`
	Description     string `json:"description,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	// State is what happens when an agent reaches for this tool with nothing
	// but the global context to go on: "denied", "asks" or "allowed". It is
	// resolved with the same capability.Decide a run's allow list uses.
	State string `json:"state"`
	// AllowedIn names the contexts that carry a live allow grant, so a tool
	// that is denied by default but allowed for one routine says so instead of
	// looking simply forbidden.
	AllowedIn []string `json:"allowedIn"`
}

type secretView struct {
	EnvName   string `json:"envName"`
	UpdatedAt string `json:"updatedAt"`
}

type applicationView struct {
	ResourceID           string              `json:"resourceId"`
	ServerName           string              `json:"serverName"`
	AttachAll            bool                `json:"attachAll"`
	RequiredEnv          []string            `json:"requiredEnv"`
	Entry                mcpapps.ServerEntry `json:"entry"`
	ExportToClaude       bool                `json:"exportToClaude"`
	Secrets              []secretView        `json:"secrets"`
	Tools                []toolView          `json:"tools"`
	CatalogueError       string              `json:"catalogueError,omitempty"`
	CatalogueRefreshedAt *string             `json:"catalogueRefreshedAt,omitempty"`
	AllowedSpawners      []string            `json:"allowedSpawners"`
	AllowedProjects      []string            `json:"allowedProjects"`
	// "" when no preset matches.
	Preset       string `json:"preset"`
	IsolatedHome bool   `json:"isolatedHome"`
}

func (h *Handler) view(r *http.Request, app *ent.MCPApplication) (applicationView, error) {
	meta, err := h.secrets.List(r.Context(), app.ResourceID)
	if err != nil {
		return applicationView{}, err
	}
	v := applicationView{
		ResourceID:      app.ResourceID,
		ServerName:      app.ServerName,
		AttachAll:       app.AttachAll,
		RequiredEnv:     app.RequiredEnv,
		ExportToClaude:  app.ExportToClaude,
		Secrets:         make([]secretView, 0, len(meta)),
		Tools:           make([]toolView, 0, len(app.Catalogue)),
		CatalogueError:  app.CatalogueError,
		AllowedSpawners: app.AllowedSpawners,
		AllowedProjects: app.AllowedProjects,
	}
	if v.RequiredEnv == nil {
		v.RequiredEnv = []string{}
	}
	if v.AllowedSpawners == nil {
		v.AllowedSpawners = []string{}
	}
	if v.AllowedProjects == nil {
		v.AllowedProjects = []string{}
	}
	if !mcpapps.IsEmptyEntry(app.Entry) {
		entry, err := mcpapps.ParseEntry(app.Entry)
		if err != nil {
			return applicationView{}, err
		}
		v.Entry = entry.MaskHeaders()
		if preset, ok := h.findPreset(entry); ok {
			v.Preset = preset.Server
			v.IsolatedHome = preset.IsolateHome
		}
	}
	for _, m := range meta {
		v.Secrets = append(v.Secrets, secretView{EnvName: m.EnvName, UpdatedAt: m.UpdatedAt.UTC().Format(time.RFC3339)})
	}
	for _, t := range app.Catalogue {
		capName := mcpapps.CapabilityName(app.ServerName, t.Name)
		state, allowedIn := h.toolState(r.Context(), capName)
		v.Tools = append(v.Tools, toolView{
			State:           state,
			AllowedIn:       allowedIn,
			Capability:      capName,
			Name:            t.Name,
			Description:     t.Description,
			ReadOnlyHint:    t.ReadOnlyHint,
			DestructiveHint: t.DestructiveHint,
		})
	}
	if app.CatalogueRefreshedAt != nil {
		s := app.CatalogueRefreshedAt.UTC().Format(time.RFC3339)
		v.CatalogueRefreshedAt = &s
	}
	return v, nil
}

func (h *Handler) load(r *http.Request) (*ent.MCPApplication, error) {
	app, err := h.apps.GetByResourceID(r.Context(), chi.URLParam(r, "resourceId"))
	if ent.IsNotFound(err) {
		return nil, apierr.ErrNotFound
	}
	return app, err
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	apps, err := h.apps.List(r.Context())
	if err != nil {
		return err
	}
	out := make([]applicationView, 0, len(apps))
	for _, app := range apps {
		v, err := h.view(r, app)
		if err != nil {
			return err
		}
		out = append(out, v)
	}
	return writeJSON(w, http.StatusOK, out)
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request) error {
	h.patchMu.Lock()
	defer h.patchMu.Unlock()
	app, err := h.load(r)
	if err != nil {
		return err
	}
	var body struct {
		AttachAll      *bool                `json:"attachAll"`
		RequiredEnv    *[]string            `json:"requiredEnv"`
		Entry          *mcpapps.ServerEntry `json:"entry"`
		ExportToClaude *bool                `json:"exportToClaude"`

		AllowedSpawners *[]string `json:"allowedSpawners"`
		AllowedProjects *[]string `json:"allowedProjects"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	// Every run would get it, an agent's own included.
	if body.AttachAll != nil && *body.AttachAll && !app.AttachAll && !pairing.Confirmed(r.Context()) {
		return apierr.NewAppError(http.StatusUnauthorized, pairing.Unpaired)
	}
	allowedSpawners := app.AllowedSpawners
	if body.AllowedSpawners != nil {
		if allowedSpawners, err = h.validSpawnerIDs(r.Context(), *body.AllowedSpawners, app.AllowedSpawners); err != nil {
			return err
		}
	}
	allowedProjects := app.AllowedProjects
	if body.AllowedProjects != nil {
		if allowedProjects, err = h.validProjectIDs(r.Context(), *body.AllowedProjects, app.AllowedProjects); err != nil {
			return err
		}
	}
	exporting := app.ExportToClaude
	if body.ExportToClaude != nil {
		exporting = *body.ExportToClaude
	}
	if len(allowedSpawners) > 0 && exporting {
		return apierr.NewAppError(http.StatusBadRequest, "exportToClaude: not allowed while allowedSpawners is set")
	}
	if len(allowedProjects) > 0 && exporting {
		return apierr.NewAppError(http.StatusBadRequest, "exportToClaude: not allowed while allowedProjects is set")
	}
	var entry json.RawMessage
	var headerSecrets []string
	if body.Entry != nil {
		next, err := checkedEntry(*body.Entry, app.Entry)
		if err != nil {
			return err
		}
		if entry, err = mcpapps.MergeEntry(app.Entry, next); err != nil {
			return err
		}
		merged, err := mcpapps.ParseEntry(entry)
		if err != nil {
			return err
		}
		if err := h.refuseUnconfirmedPreset(merged); err != nil {
			return err
		}
		headerSecrets = merged.HeaderSecrets()
	}
	if exporting && (!app.ExportToClaude || body.Entry != nil) {
		target := app.Entry
		if body.Entry != nil {
			target = entry
		}
		isolated, err := h.isolatesHome(target)
		if err != nil {
			return err
		}
		if isolated {
			return apierr.NewAppError(http.StatusBadRequest, "exportToClaude: not available for applications with their own home")
		}
	}
	if body.RequiredEnv != nil {
		for _, name := range *body.RequiredEnv {
			if !envNameRE.MatchString(name) {
				return apierr.NewAppError(http.StatusBadRequest, "requiredEnv: "+name+" is not an environment variable name")
			}
		}
	}
	requiredEnv := app.RequiredEnv
	if body.RequiredEnv != nil {
		requiredEnv = *body.RequiredEnv
	}
	requiredEnv = withNames(requiredEnv, headerSecrets)
	// Removing the export before storing a non-empty list means a failed
	// config write never leaves the application restricted and still exported.
	unexportFirst := body.ExportToClaude != nil && !exporting && len(allowedSpawners)+len(allowedProjects) > 0
	if unexportFirst {
		if app, err = h.applyExport(r, app, false); err != nil {
			return err
		}
	}
	if !slices.Equal(requiredEnv, app.RequiredEnv) {
		if app, err = h.apps.SetRequiredEnv(r.Context(), app.ResourceID, requiredEnv); err != nil {
			return err
		}
	}
	if body.AttachAll != nil {
		if app, err = h.apps.SetAttachAll(r.Context(), app.ResourceID, *body.AttachAll); err != nil {
			return err
		}
	}
	if body.AllowedSpawners != nil {
		if app, err = h.apps.SetAllowedSpawners(r.Context(), app.ResourceID, allowedSpawners); err != nil {
			return err
		}
	}
	if body.AllowedProjects != nil {
		if app, err = h.apps.SetAllowedProjects(r.Context(), app.ResourceID, allowedProjects); err != nil {
			return err
		}
	}
	if body.Entry != nil {
		if app, err = h.apps.SetEntry(r.Context(), app.ResourceID, entry); err != nil {
			return err
		}
		if _, err := h.applyDenies(r, app); err != nil {
			return err
		}
	}
	// Export runs after the entry write above so a PATCH carrying both entry
	// and exportToClaude mirrors the new entry into Claude's config, not the
	// stale one.
	if !unexportFirst && (body.ExportToClaude != nil || (exporting && body.Entry != nil)) {
		if app, err = h.applyExport(r, app, exporting); err != nil {
			return err
		}
	}
	v, err := h.view(r, app)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

// checkedEntry is a definition from a request, ready to store: header values the
// API had masked are the stored ones again, and an address is one Kontor can use.
func checkedEntry(entry mcpapps.ServerEntry, stored json.RawMessage) (mcpapps.ServerEntry, error) {
	if entry.URL != "" && entry.Type == "" {
		entry.Type = "http" // Claude Code reads an entry without a type as a command
	}
	var old mcpapps.ServerEntry
	if !mcpapps.IsEmptyEntry(stored) {
		var err error
		if old, err = mcpapps.ParseEntry(stored); err != nil {
			return entry, err
		}
	}
	entry, err := entry.UnmaskHeaders(old)
	if err == nil && entry.IsRemote() {
		err = entry.CheckRemote()
	}
	if err != nil {
		return entry, apierr.NewAppError(http.StatusBadRequest, err.Error())
	}
	return entry, nil
}

// withNames returns names plus those of more it does not hold yet.
func withNames(names, more []string) []string {
	out := slices.Clone(names)
	for _, name := range more {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// An ID already stored passes even when its spawner is gone or no longer runs Claude.
func (h *Handler) validSpawnerIDs(ctx context.Context, ids, stored []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if slices.Contains(out, id) {
			continue
		}
		if slices.Contains(stored, id) {
			out = append(out, id)
			continue
		}
		spawner, err := h.spawners.GetByID(ctx, id)
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, apierr.NewAppError(http.StatusBadRequest, "allowedSpawners: unknown spawner "+id)
			}
			return nil, err
		}
		if spawner.AdapterType != "" && spawner.AdapterType != "claude" {
			return nil, apierr.NewAppError(http.StatusBadRequest, "allowedSpawners: spawner "+id+" does not run Claude")
		}
		out = append(out, id)
	}
	return out, nil
}

// An ID already stored passes even when its project is gone.
func (h *Handler) validProjectIDs(ctx context.Context, ids, stored []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if slices.Contains(out, id) {
			continue
		}
		if !slices.Contains(stored, id) {
			if _, err := h.projects.GetByID(ctx, id); ent.IsNotFound(err) {
				return nil, apierr.NewAppError(http.StatusBadRequest, "allowedProjects: unknown project "+id)
			} else if err != nil {
				return nil, err
			}
		}
		out = append(out, id)
	}
	return out, nil
}

// applyExport mirrors app's entry into Claude's own config, or removes it, and
// records the outcome on the row. A write failure answers 502 and leaves the
// database untouched — the flag and hash must not move ahead of the file.
func (h *Handler) applyExport(r *http.Request, app *ent.MCPApplication, export bool) (*ent.MCPApplication, error) {
	if export {
		if err := claudeconfig.WriteServerEntry(app.ServerName, app.Entry); err != nil {
			return nil, apierr.NewAppError(http.StatusBadGateway, "write Claude config: "+err.Error())
		}
		return h.apps.SetExport(r.Context(), app.ResourceID, true, mcpapps.EntryHash(app.Entry))
	}
	if err := claudeconfig.RemoveServerEntry(app.ServerName); err != nil {
		return nil, apierr.NewAppError(http.StatusBadGateway, "write Claude config: "+err.Error())
	}
	return h.apps.SetExport(r.Context(), app.ResourceID, false, "")
}

func (h *Handler) drift(w http.ResponseWriter, r *http.Request) error {
	servers, readErr := claudeconfig.UserMCPServers()
	if readErr != nil {
		// An unreadable config is not "every exported server changed" — it is
		// no information at all, and the panel must not accuse the operator of
		// edits they did not make.
		slog.Warn("applications: Claude config unreadable — drift not reported", "err", readErr)
		return writeJSON(w, http.StatusOK, mcpapps.Drift{Found: []string{}, Changed: []string{}})
	}
	apps, err := h.apps.List(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, mcpapps.DetectDrift(servers, apps))
}

func (h *Handler) importApplication(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	if channelconfig.IsReservedServerName(body.Name) {
		return apierr.NewAppError(http.StatusBadRequest, body.Name+" is a reserved server name")
	}
	servers, err := claudeconfig.UserMCPServers()
	if err != nil {
		return err
	}
	entry, ok := servers[body.Name]
	if !ok {
		return apierr.NewAppError(http.StatusNotFound, "no server named \""+body.Name+"\" in Claude's config")
	}

	existing, err := h.apps.List(r.Context())
	if err != nil {
		return err
	}
	for _, app := range existing {
		if app.ServerName == body.Name {
			return apierr.NewAppError(http.StatusConflict, body.Name+" already exists")
		}
	}

	parsed, err := mcpapps.ParseEntry(entry)
	if err != nil {
		return err
	}
	if err := h.refuseUnconfirmedPreset(parsed); err != nil {
		return err
	}

	res, err := mcpapps.EnsureResource(r.Context(), h.resources, body.Name)
	if err != nil {
		return err
	}
	app, err := h.apps.Upsert(r.Context(), repo.UpsertMCPApplicationInput{
		ResourceID: res.ID,
		ServerName: body.Name,
		Entry:      entry,
	})
	if err != nil {
		return err
	}
	// A server whose dangerous tools are not denied yet is the state this
	// exists to prevent, so a failure here fails the request.
	if _, err := h.applyDenies(r, app); err != nil {
		return err
	}
	v, err := h.view(r, app)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, v)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name string `json:"name"`
		mcpapps.ServerEntry
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return apierr.NewAppError(http.StatusBadRequest, "invalid JSON body")
	}
	if !validation.IsValidSlug(body.Name) {
		return apierr.NewAppError(http.StatusBadRequest, validation.SlugPatternMessage)
	}
	if channelconfig.IsReservedServerName(body.Name) {
		return apierr.NewAppError(http.StatusBadRequest, body.Name+" is a reserved server name")
	}
	serverEntry, err := checkedEntry(body.ServerEntry, nil)
	if err != nil {
		return err
	}
	if !serverEntry.IsRemote() && serverEntry.Command == "" {
		return apierr.NewAppError(http.StatusBadRequest, "command is required")
	}
	for name := range body.Env {
		if !envNameRE.MatchString(name) {
			return apierr.NewAppError(http.StatusBadRequest, "env: "+name+" is not an environment variable name")
		}
	}

	existing, err := h.apps.List(r.Context())
	if err != nil {
		return err
	}
	for _, app := range existing {
		if app.ServerName == body.Name {
			return apierr.NewAppError(http.StatusConflict, body.Name+" already exists")
		}
	}

	if err := h.refuseUnconfirmedPreset(serverEntry); err != nil {
		return err
	}

	res, err := mcpapps.EnsureResource(r.Context(), h.resources, body.Name)
	if err != nil {
		return err
	}
	entry, err := json.Marshal(serverEntry)
	if err != nil {
		return err
	}
	app, err := h.apps.Upsert(r.Context(), repo.UpsertMCPApplicationInput{
		ResourceID: res.ID,
		ServerName: body.Name,
		Entry:      entry,
	})
	if err != nil {
		return err
	}
	if names := serverEntry.HeaderSecrets(); len(names) > 0 {
		if app, err = h.apps.SetRequiredEnv(r.Context(), app.ResourceID, names); err != nil {
			return err
		}
	}
	// A server whose dangerous tools are not denied yet is the state this
	// exists to prevent, so a failure here fails the request.
	if _, err := h.applyDenies(r, app); err != nil {
		return err
	}
	v, err := h.view(r, app)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, v)
}

func (h *Handler) putSecret(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}
	name := chi.URLParam(r, "envName")
	if !envNameRE.MatchString(name) {
		return apierr.NewAppError(http.StatusBadRequest, name+" is not an environment variable name")
	}
	var body struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Value == "" {
		return apierr.NewAppError(http.StatusBadRequest, "value is required")
	}
	if err := h.secrets.Set(r.Context(), app.ResourceID, name, body.Value); err != nil {
		if errors.Is(err, repo.ErrSecretsUnavailable) {
			return apierr.NewAppError(http.StatusServiceUnavailable, err.Error())
		}
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) deleteSecret(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}
	if err := h.secrets.Delete(r.Context(), app.ResourceID, chi.URLParam(r, "envName")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}
	if _, err := h.refresher.Refresh(r.Context(), app.ResourceID); err != nil {
		return apierr.NewAppError(http.StatusBadGateway, "tool catalogue: "+err.Error())
	}
	app, err = h.apps.GetByResourceID(r.Context(), app.ResourceID)
	if err != nil {
		return err
	}
	if _, err := h.applyDenies(r, app); err != nil {
		return err
	}
	v, err := h.view(r, app)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

// refuseUnconfirmedPreset fails before anything is persisted when entry matches
// a preset whose deny list is unverified. applyDenies refuses such a preset too,
// but only after the row exists, which would leave an application with no denies.
func (h *Handler) refuseUnconfirmedPreset(entry mcpapps.ServerEntry) error {
	p, ok := h.findPreset(entry)
	if !ok {
		return nil
	}
	if err := p.CheckConfirmed(); err != nil {
		return apierr.NewAppError(http.StatusUnprocessableEntity, "preset "+p.Server+" "+presetUnconfirmedMessage)
	}
	return nil
}

// applyDenies writes the preset's default denies for app. It runs wherever an
// application's definition appears or changes, and is idempotent, so the
// window between adding a server and reading its tool list is never open.
func (h *Handler) applyDenies(r *http.Request, app *ent.MCPApplication) (mcpapps.DenyResult, error) {
	payload, ok := auth.PayloadFromContext(r.Context())
	if !ok {
		// Missing payload ⟹ bypass mode (DASHBOARD_AUTH=none); act as local admin.
		payload = auth.BypassPayload()
	}
	res, err := mcpapps.ApplyDefaultDeniesWith(r.Context(), h.grants, h.findPreset, app, payload.Sub)
	if errors.Is(err, mcpapps.ErrPresetUnconfirmed) {
		return mcpapps.DenyResult{}, apierr.NewAppError(http.StatusUnprocessableEntity, "the application's preset "+presetUnconfirmedMessage)
	}
	return res, err
}

func (h *Handler) denies(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}
	res, err := h.applyDenies(r, app)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, res)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}

	schedules, err := h.schedules.ListForUser(r.Context(), "", true)
	if err != nil {
		return err
	}
	var attachedTo []string
	for _, s := range schedules {
		if slices.Contains(s.Applications, app.ResourceID) {
			attachedTo = append(attachedTo, s.Name)
		}
	}
	tasks, err := h.tasks.ListForUser(r.Context(), "", true)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		// A routine's leftover failed runs are not on the board and must not block this.
		if t.RoutineID == nil && !pipeline.IsTerminalStage(t.CurrentStage) && slices.Contains(t.Applications, app.ResourceID) {
			attachedTo = append(attachedTo, "task "+t.Slug)
		}
	}
	if len(attachedTo) > 0 {
		return apierr.NewAppError(http.StatusConflict, "still attached to: "+strings.Join(attachedTo, ", "))
	}

	payload, ok := auth.PayloadFromContext(r.Context())
	if !ok {
		// Missing payload ⟹ bypass mode (DASHBOARD_AUTH=none); act as local admin.
		payload = auth.BypassPayload()
	}
	for _, t := range app.Catalogue {
		capName := mcpapps.CapabilityName(app.ServerName, t.Name)
		grants, err := h.grants.ListForCapability(r.Context(), capName)
		if err != nil {
			return err
		}
		for _, g := range grants {
			if g.RevokedAt != nil {
				continue
			}
			if err := h.grants.Revoke(r.Context(), g.ID, payload.Sub); err != nil {
				return err
			}
		}
	}

	secretMeta, err := h.secrets.List(r.Context(), app.ResourceID)
	if err != nil {
		return err
	}
	for _, m := range secretMeta {
		if err := h.secrets.Delete(r.Context(), app.ResourceID, m.EnvName); err != nil {
			return err
		}
	}

	// Only a mirror the app itself wrote is taken back out of Claude's config;
	// a server the operator registered there stays, and the panel then offers
	// it as found rather than silently losing it.
	if app.ExportToClaude {
		if err := claudeconfig.RemoveServerEntry(app.ServerName); err != nil {
			return apierr.NewAppError(http.StatusBadGateway, "write Claude config: "+err.Error())
		}
	}
	if err := h.apps.Delete(r.Context(), app.ResourceID); err != nil {
		return err
	}
	if err := h.setup.Stop(app.ResourceID); err != nil {
		slog.Warn("setup session not stopped before delete", "resourceId", app.ResourceID, "err", err)
	}
	h.removeIsolatedHome(app)
	if _, err := h.resources.SetState(r.Context(), app.ResourceID, repo.ResourceStateOrphaned); err != nil {
		return err
	}

	w.WriteHeader(http.StatusNoContent)
	return nil
}

// removeIsolatedHome deletes the HOME an isolated application kept its accounts in.
// The row is already gone, so a failure is logged and never fails the delete.
func (h *Handler) removeIsolatedHome(app *ent.MCPApplication) {
	isolated, err := h.isolatesHome(app.Entry)
	if err != nil {
		slog.Warn("application home not removed, entry unreadable", "resourceId", app.ResourceID, "err", err)
		return
	}
	if !isolated {
		return
	}
	if err := mcpapps.RemoveIsolatedHome(h.homeRoot, app.ResourceID); err != nil {
		slog.Warn("application home not removed", "resourceId", app.ResourceID, "err", err)
	}
}

func (h *Handler) isolatesHome(raw json.RawMessage) (bool, error) {
	if mcpapps.IsEmptyEntry(raw) {
		return false, nil
	}
	entry, err := mcpapps.ParseEntry(raw)
	if err != nil {
		return false, err
	}
	preset, ok := h.findPreset(entry)
	return ok && preset.IsolateHome, nil
}

// startSetup runs the application's preset setup wizard as a child process so
// an operator can complete first-time configuration, replacing any setup
// already running for this application.
func (h *Handler) startSetup(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}
	var entry mcpapps.ServerEntry
	if !mcpapps.IsEmptyEntry(app.Entry) {
		entry, err = mcpapps.ParseEntry(app.Entry)
		if err != nil {
			return err
		}
	}
	preset, ok := h.findPreset(entry)
	if !ok || preset.Setup == nil {
		return apierr.NewAppError(http.StatusConflict, "this server has no setup page")
	}
	secretValues, err := h.secrets.Values(r.Context(), app.ResourceID)
	if err != nil {
		return err
	}
	env := make(map[string]string, len(entry.Env)+len(secretValues))
	for k, v := range entry.Env {
		env[k] = v
	}
	for k, v := range secretValues {
		env[k] = v
	}
	env, err = mcpapps.WithIsolatedHome(env, preset, h.homeRoot, app.ResourceID)
	if err != nil {
		return apierr.NewAppError(http.StatusInternalServerError, err.Error())
	}
	sess, err := h.setup.Start(r.Context(), app.ResourceID, *preset.Setup, env)
	if err != nil {
		return apierr.NewAppError(http.StatusBadGateway, err.Error())
	}
	return writeJSON(w, http.StatusOK, sess)
}

func (h *Handler) stopSetup(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}
	if err := h.setup.Stop(app.ResourceID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) getSetup(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}
	sess, ok := h.setup.Get(app.ResourceID)
	if !ok {
		return apierr.ErrNotFound
	}
	return writeJSON(w, http.StatusOK, sess)
}

// accounts asks the application's own server which accounts it knows and
// answers with the secret names those accounts need — never the accounts
// themselves, and nothing is stored. The operator fills the names through the
// secrets route.
//
// The tool call is an operator action, so it consults no grant: a human
// clicked it, and no agent is involved.
func (h *Handler) accounts(w http.ResponseWriter, r *http.Request) error {
	app, err := h.load(r)
	if err != nil {
		return err
	}
	var entry mcpapps.ServerEntry
	if !mcpapps.IsEmptyEntry(app.Entry) {
		if entry, err = mcpapps.ParseEntry(app.Entry); err != nil {
			return err
		}
	}
	preset, ok := h.findPreset(entry)
	if !ok || len(preset.SecretTemplates) == 0 {
		return apierr.NewAppError(http.StatusConflict, "this server declares no per-account secrets")
	}
	values, err := h.secrets.Values(r.Context(), app.ResourceID)
	if err != nil {
		return err
	}
	env, err := mcpapps.WithIsolatedHome(values, preset, h.homeRoot, app.ResourceID)
	if err != nil {
		return apierr.NewAppError(http.StatusInternalServerError, err.Error())
	}
	raw, err := h.tools.Call(r.Context(), entry, env, "imap_list_accounts", nil)
	if err != nil {
		return apierr.NewAppError(http.StatusBadGateway, err.Error())
	}
	names, err := mcpapps.AccountNames(raw)
	if err != nil {
		return apierr.NewAppError(http.StatusBadGateway, err.Error())
	}
	return writeJSON(w, http.StatusOK, map[string]any{"names": mcpapps.SecretNamesForAccounts(preset.SecretTemplates, names)})
}

// toolState answers what a tool does today: its effect in the global context,
// and the contexts where a live allow grant exists. One capability.Decide per
// tool, the same resolution a run's allow list is built from — the panel must
// never describe a rule the spawner does not follow.
func (h *Handler) toolState(ctx context.Context, capName string) (state string, allowedIn []string) {
	allowedIn = []string{}
	if h.grants == nil || h.capabilities == nil {
		return "asks", allowedIn
	}
	decision, err := mcpapps.Decide(ctx, h.grants, h.capabilities, capName,
		[]capability.Context{{Kind: repo.GrantContextGlobal}})
	switch {
	case err != nil:
		state = "asks"
	case decision.Effect == capability.EffectDeny:
		state = "denied"
	case decision.Effect == capability.EffectAllow:
		state = "allowed"
	default:
		state = "asks"
	}

	rows, err := h.grants.ListForCapability(ctx, capName)
	if err != nil {
		return state, allowedIn
	}
	seen := map[string]bool{}
	for _, g := range rows {
		if g.RevokedAt != nil || g.Mode != repo.GrantModeAllow {
			continue
		}
		label := g.ContextKind
		if g.ContextRef != "" {
			label += ":" + g.ContextRef
		}
		if !seen[label] {
			seen[label] = true
			allowedIn = append(allowedIn, label)
		}
	}
	return state, allowedIn
}
