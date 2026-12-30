package auth

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
)

// AdminRequired is what a request without the admin role is answered with.
const AdminRequired = "this needs the admin role — ask an admin, or run `kontor users grant-admin <login>` on the machine Kontor runs on"

// AdminCheck reports whether the caller of a request holds the admin role.
type AdminCheck func(ctx context.Context) (bool, error)

// NewAdminCheck returns the one rule for who is an admin. Without a login
// (bypass) there is a single local user, who owns the machine, so everyone is;
// this is a decision, not a fallback — see docs/guides/security.md. With a login
// the role is read by isAdmin on every request, so a revoked role ends at once
// and not when the token expires. A nil isAdmin admits nobody.
func NewAdminCheck(bypass bool, isAdmin func(ctx context.Context, userID string) (bool, error)) AdminCheck {
	return func(ctx context.Context) (bool, error) {
		if bypass {
			return true, nil
		}
		payload, ok := PayloadFromContext(ctx)
		if !ok || isAdmin == nil {
			return false, nil
		}
		return isAdmin(ctx, payload.Sub)
	}
}

// RequireAdmin lets a request through only from an admin. It must be mounted
// behind RequireAuth.
func RequireAdmin(check AdminCheck) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, err := check(r.Context())
			if err != nil {
				slog.Error("admin check failed", "error", err)
				writeError(w, http.StatusInternalServerError, "could not check the admin role")
				return
			}
			if !ok {
				writeError(w, http.StatusForbidden, AdminRequired)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAdminForWrites is RequireAdmin for a route group whose reads stay open
// to every signed-in user.
func RequireAdminForWrites(check AdminCheck) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		gated := RequireAdmin(check)(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			gated.ServeHTTP(w, r)
		})
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
