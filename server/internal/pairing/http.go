package pairing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

// maxBodyBytes is above what the respond handlers themselves accept.
const maxBodyBytes = 128 * 1024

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
		if h.login {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if !h.pairer.Paired(r, body) {
			// 401, not 403: the respond route answers 403 for the user's own deny rules.
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": Unpaired})
			return
		}
		next.ServeHTTP(w, r)
	})
}

type confirmedKey struct{}

// WithConfirmed marks ctx as coming from a logged-in or paired browser.
func WithConfirmed(ctx context.Context) context.Context {
	return context.WithValue(ctx, confirmedKey{}, true)
}

// Confirmed reports whether Recognize let the request through as one from a
// logged-in or paired browser. Without Recognize it is false.
func Confirmed(ctx context.Context) bool {
	ok, _ := ctx.Value(confirmedKey{}).(bool)
	return ok
}

// Unpaired is what a request that needs a paired browser is told.
const Unpaired = "this browser is not paired with Kontor — run `kontor open` in a terminal"

// Recognize lets every request through and marks those of a logged-in or paired
// browser, for routes where only some changes need one; the handler asks
// Confirmed. Like Require, it belongs behind the login and same-origin checks.
func (h *Handler) Recognize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.login {
			if r.Header.Get(ProofHeader) == "" {
				next.ServeHTTP(w, r)
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			if !h.pairer.Paired(r, body) {
				next.ServeHTTP(w, r)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(WithConfirmed(r.Context())))
	})
}

// Status handles GET /api/pairing: whether this browser may answer permission
// prompts, the nonce its proofs must cover, and with ?nonce= whether that code
// was redeemed, which is how `kontor open` knows the page arrived.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"paired":   h.login || h.pairer.Paired(r, nil),
		"redeemed": h.pairer.Redeemed(r.URL.Query().Get("nonce")),
		"nonce":    h.pairer.Nonce(),
	})
}

// Pair handles POST /api/pairing: it swaps a code for a pairing and its key,
// the only time the key travels.
func (h *Handler) Pair(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	pairing, key, err := h.pairer.pair(r, body.Code)
	if errors.Is(err, ErrCode) || errors.Is(err, ErrPort) || errors.Is(err, ErrLocalhost) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		slog.Error("pairing failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "pairing failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"pairing": pairing, "key": key})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
