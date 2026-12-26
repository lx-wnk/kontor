package pairing

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

// Handler serves /api/pairing.
type Handler struct {
	pairer *Pairer
	// login: a session cookie already proves a human signed in, so no pairing is needed.
	login bool
}

// NewHandler returns the /api/pairing handler and gate. login is true when the
// API requires a login.
func NewHandler(p *Pairer, login bool) *Handler { return &Handler{pairer: p, login: login} }

// Require lets a request through only from a logged-in or paired browser. It
// must be mounted behind the login and same-origin checks.
func (h *Handler) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.login && !h.pairer.Paired(r) {
			// 401, not 403: the respond route answers 403 for the user's own deny rules.
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "this browser is not paired with Kontor — run `kontor open` in a terminal",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Status handles GET /api/pairing: whether this browser may answer permission
// prompts, and with ?nonce= whether that code was redeemed, which is how
// `kontor open` knows the page arrived.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{
		"paired":   h.login || h.pairer.Paired(r),
		"redeemed": h.pairer.Redeemed(r.URL.Query().Get("nonce")),
	})
}

// Pair handles POST /api/pairing: it swaps a code for the pairing cookie and
// the page token.
func (h *Handler) Pair(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	cookie, token, err := h.pairer.pair(r, body.Code)
	if errors.Is(err, ErrCode) || errors.Is(err, ErrPort) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		slog.Error("pairing failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "pairing failed"})
		return
	}
	http.SetCookie(w, cookie)
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
