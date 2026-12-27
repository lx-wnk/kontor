package hooks

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/lx-wnk/kontor/server/internal/hookinstall"
)

type bridgeView struct {
	Hooks        hookinstall.State `json:"hooks,omitempty"`
	SettingsPath string            `json:"settingsPath,omitempty"`
	Error        string            `json:"error,omitempty"`
}

// Bridge handles GET /api/hooks/bridge: whether the hooks are installed, so the
// UI can offer the install button.
func (h *Handler) Bridge(w http.ResponseWriter, _ *http.Request) {
	state, path, err := hookinstall.Check()
	v := bridgeView{Hooks: state, SettingsPath: path}
	if err != nil {
		v.Error = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// InstallHooks handles POST /api/hooks/install, the dashboard's
// `kontor hooks install` for people who never open a terminal.
func (h *Handler) InstallHooks(w http.ResponseWriter, _ *http.Request) {
	res, err := hookinstall.Install()
	if err != nil {
		// The message names the settings file and what to fix in it, and the
		// file is the caller's own; nothing here is secret.
		slog.Warn("hooks install from the dashboard failed", "error", err)
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}
