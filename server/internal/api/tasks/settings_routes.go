package tasks

import (
	"fmt"
	"net/http"
	"strconv"
)

// listGlobalAudit handles GET /api/audit. Admin only in TypeScript; Go skips the
// admin check since roles are optional in this build.
func (h *Handler) listGlobalAudit(w http.ResponseWriter, r *http.Request) error {
	limit := 100
	offset := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			if n > 500 {
				n = 500
			}
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	logs, err := h.auditRepo.ListAll(r.Context(), limit, offset)
	if err != nil {
		return fmt.Errorf("global_audit.list: %w", err)
	}
	return jsonReply(w, http.StatusOK, toAuditEntryResponses(logs))
}
