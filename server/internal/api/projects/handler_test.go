package projects

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/sse"
	"github.com/lx-wnk/kontor/server/internal/validation"
)

const (
	testJWTSecret = "test-secret-projects"
	adminID       = "admin-1"
)

// authedRouter mounts h behind RequireAuth so PayloadFromContext is populated
// from the request's JWT cookie — matching production auth wiring.
func authedRouter(h *Handler) chi.Router {
	r := chi.NewRouter()
	r.Use(auth.RequireAuth(testJWTSecret))
	h.Mount(r)
	return r
}

// withJWT attaches a signed session cookie of an admin or of another user.
func withJWT(t *testing.T, req *http.Request, admin bool) *http.Request {
	t.Helper()
	sub := "u1"
	if admin {
		sub = adminID
	}
	token, err := auth.SignJWT(auth.JWTPayload{Sub: sub, Login: "tester"}, testJWTSecret, 3600)
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: "auth_token", Value: token})
	return req
}

// seedProject inserts a project directly via the repo and returns its id.
func seedProject(t *testing.T, h *Handler) string {
	t.Helper()
	p, err := h.projects.Create(context.Background(), "Proj", "proj", nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	return p.ID
}

func TestUpdate_JWTSetupCommand_Forbidden(t *testing.T) {
	h := newTestHandler(t, false)
	id := seedProject(t, h)
	req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(`{"setupCommand":"rm -rf /"}`))
	req.Header.Set("Content-Type", "application/json")
	req = withJWT(t, req, false)
	rr := httptest.NewRecorder()
	authedRouter(h).ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("authenticated setupCommand: got %d, want 403, body=%s", rr.Code, rr.Body.String())
	}
}

func TestUpdate_AdminJWTSetupCommand_Allowed(t *testing.T) {
	h := newTestHandler(t, false)
	id := seedProject(t, h)
	req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(`{"setupCommand":"echo hi"}`))
	req.Header.Set("Content-Type", "application/json")
	req = withJWT(t, req, true)
	rr := httptest.NewRecorder()
	authedRouter(h).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("admin JWT setupCommand: got %d, want 200, body=%s", rr.Code, rr.Body.String())
	}
}

func TestUpdate_BypassSetupCommand_Allowed(t *testing.T) {
	h := newTestHandler(t, true)
	id := seedProject(t, h)
	// Bypass mode skips RequireAuth, so mount directly without a JWT.
	r := chi.NewRouter()
	h.Mount(r)
	req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(`{"setupCommand":"echo hi"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("bypass setupCommand: got %d, want 200, body=%s", rr.Code, rr.Body.String())
	}
}

func TestUpdate_JWTWithoutSetupCommand_Allowed(t *testing.T) {
	h := newTestHandler(t, false)
	id := seedProject(t, h)
	req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(`{"name":"Renamed"}`))
	req.Header.Set("Content-Type", "application/json")
	req = withJWT(t, req, false)
	rr := httptest.NewRecorder()
	authedRouter(h).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("non-admin non-setupCommand update: got %d, want 200, body=%s", rr.Code, rr.Body.String())
	}
}

func TestCreate_JWTSetupCommand_Forbidden(t *testing.T) {
	h := newTestHandler(t, false)
	req := httptest.NewRequest("POST", "/api/projects", bytes.NewBufferString(`{"name":"P","slug":"p","setupCommand":"rm -rf /"}`))
	req.Header.Set("Content-Type", "application/json")
	req = withJWT(t, req, false)
	rr := httptest.NewRecorder()
	authedRouter(h).ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("non-admin create setupCommand: got %d, want 403, body=%s", rr.Code, rr.Body.String())
	}
}

func TestCheckAndStartCommand_OnlyAdmin(t *testing.T) {
	for _, admin := range []bool{false, true} {
		h := newTestHandler(t, false)
		id := seedProject(t, h)
		for _, call := range []struct{ method, path, body string }{
			{"PATCH", "/api/projects/" + id, `{"checkCommand":"make test"}`},
			{"PATCH", "/api/projects/" + id, `{"startCommand":"make test"}`},
			{"POST", "/api/projects", `{"name":"P","slug":"p","checkCommand":"make test"}`},
			{"POST", "/api/projects", `{"name":"P","slug":"q","startCommand":"make test"}`},
		} {
			req := httptest.NewRequest(call.method, call.path, bytes.NewBufferString(call.body))
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			authedRouter(h).ServeHTTP(rr, withJWT(t, req, admin))
			if admin != strings.Contains(rr.Body.String(), `Command":"make test"`) || !admin && rr.Code != http.StatusForbidden {
				t.Fatalf("%s admin=%v: got %d, body=%s", call.method, admin, rr.Code, rr.Body.String())
			}
		}
	}
}

func TestTicketUpdates_OnlyAdminAndKnownModes(t *testing.T) {
	for _, tc := range []struct {
		admin      bool
		mode, want string
		code       int
	}{
		{false, `"full"`, "ticketUpdates", http.StatusForbidden},
		{true, `"everything"`, "must be", http.StatusBadRequest},
		{true, `"full"`, `"ticketUpdates":"full"`, http.StatusOK},
		{true, `null`, `"ticketUpdates":""`, http.StatusOK},
	} {
		h := newTestHandler(t, false)
		req := httptest.NewRequest("PATCH", "/api/projects/"+seedProject(t, h), bytes.NewBufferString(`{"ticketUpdates":`+tc.mode+`}`))
		rr := httptest.NewRecorder()
		authedRouter(h).ServeHTTP(rr, withJWT(t, req, tc.admin))
		if rr.Code != tc.code || !strings.Contains(rr.Body.String(), tc.want) {
			t.Fatalf("%+v: got %d, body=%s", tc, rr.Code, rr.Body.String())
		}
	}
}

func TestPRMerge_OnlyAdminAndKnownMethods(t *testing.T) {
	for _, tc := range []struct {
		admin        bool
		method, want string
		code         int
	}{
		{false, `"squash"`, "prMerge", http.StatusForbidden},
		{false, `null`, "prMerge", http.StatusForbidden},
		{true, `"always"`, "must be", http.StatusBadRequest},
		{true, `true`, "must be", http.StatusBadRequest},
		{true, `"squash"`, `"prMerge":"squash"`, http.StatusOK},
		{true, `null`, `"prMerge":""`, http.StatusOK},
	} {
		h := newTestHandler(t, false)
		req := httptest.NewRequest("PATCH", "/api/projects/"+seedProject(t, h), bytes.NewBufferString(`{"prMerge":`+tc.method+`}`))
		rr := httptest.NewRecorder()
		authedRouter(h).ServeHTTP(rr, withJWT(t, req, tc.admin))
		if rr.Code != tc.code || !strings.Contains(rr.Body.String(), tc.want) {
			t.Fatalf("%+v: got %d, body=%s", tc, rr.Code, rr.Body.String())
		}
	}
}

func TestAllowPush(t *testing.T) {
	h := newTestHandler(t, false)
	id := seedProject(t, h)
	patch := func(body string, admin bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		authedRouter(h).ServeHTTP(rr, withJWT(t, req, admin))
		return rr
	}
	for _, step := range []struct {
		body  string
		admin bool
		code  int
		view  string
	}{
		{`{"allowPush":true}`, false, http.StatusForbidden, ""},
		{`{"allowPush":null}`, false, http.StatusForbidden, ""},
		{`{"allowPush":"true"}`, true, http.StatusBadRequest, ""},
		{`{"allowPush":false}`, true, http.StatusOK, `"allowPush":false`},
		{`{"name":"Other"}`, false, http.StatusOK, `"allowPush":false`},
		{`{"allowPush":true}`, true, http.StatusOK, `"allowPush":true`},
	} {
		rr := patch(step.body, step.admin)
		if rr.Code != step.code || !strings.Contains(rr.Body.String(), step.view) {
			t.Fatalf("%s admin=%v: got %d, body=%s", step.body, step.admin, rr.Code, rr.Body.String())
		}
	}
	if rr := patch(`{"allowPush":null}`, true); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "allowPush") {
		t.Fatalf("null must clear it: got %d, body=%s", rr.Code, rr.Body.String())
	}
}

// stripSSEFrame strips the "data: " prefix and "\n\n" suffix added by Broadcaster.
func stripSSEFrame(raw []byte) []byte {
	raw = bytes.TrimPrefix(raw, []byte("data: "))
	raw = bytes.TrimSuffix(raw, []byte("\n\n"))
	return raw
}

// newTestHandler creates a Handler backed by an in-memory SQLite DB with no
// TaskProjectOps. bypassAuth controls the per-field setup_command admin gate.
func newTestHandler(t *testing.T, bypassAuth bool) *Handler {
	t.Helper()
	bundle, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = bundle.Client.Close() })
	return NewHandler(repo.NewProjectRepo(bundle.Client), repo.NewProjectFolderRepo(bundle.Client), nil, nil, bypassAuth,
		auth.NewAdminCheck(bypassAuth, func(_ context.Context, id string) (bool, error) { return id == adminID, nil }), repo.NewAuditEventRepo(bundle.Client))
}

func TestCreate_BroadcastsProjectCreated(t *testing.T) {
	bc := sse.NewProjectBroadcaster(sse.NewBroadcaster())
	h := newTestHandler(t, true)
	h.broadcaster = bc
	ch := bc.Subscribe()
	defer bc.Unsubscribe(ch)

	r := chi.NewRouter()
	h.Mount(r)
	req := httptest.NewRequest("POST", "/api/projects", bytes.NewBufferString(`{"name":"Proj","slug":"proj"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	if rr.Code != 201 {
		t.Fatalf("create: got %d, body=%s", rr.Code, rr.Body.String())
	}

	select {
	case raw := <-ch:
		var ev map[string]any
		if err := json.Unmarshal(stripSSEFrame(raw), &ev); err != nil {
			t.Fatalf("frame not JSON: %v", err)
		}
		if ev["type"] != "project_created" {
			t.Errorf("event type: got %v, want project_created", ev["type"])
		}
		if ev["payload"] == nil {
			t.Error("project_created must carry the project payload")
		}
	case <-time.After(time.Second):
		t.Fatal("no project_created event broadcast")
	}
}

// The MCP writer bounds these; the HTTP writer must agree, or the same rule
// depends on which door the caller used.
func TestCreate_RejectsAnOverlongName(t *testing.T) {
	h := newTestHandler(t, true)
	body := `{"name":"` + strings.Repeat("n", validation.MaxProjectNameLen+1) + `","slug":"long-name"}`
	req := httptest.NewRequest("POST", "/api/projects", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r := chi.NewRouter()
	h.Mount(r)
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("overlong name: got %d, want 400, body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), validation.ProjectNameLengthMessage) {
		t.Fatalf("error must name the limit, body=%s", rr.Body.String())
	}
}

// A bound that only guards creation is no bound: the same project can be
// renamed past it a second later.
func TestUpdate_RejectsAnOverlongName(t *testing.T) {
	h := newTestHandler(t, true)
	id := seedProject(t, h)
	body := `{"name":"` + strings.Repeat("n", validation.MaxProjectNameLen+1) + `"}`
	req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r := chi.NewRouter()
	h.Mount(r)
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("overlong name: got %d, want 400, body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), validation.ProjectNameLengthMessage) {
		t.Fatalf("error must name the limit, body=%s", rr.Body.String())
	}
}

func TestUpdate_RejectsAnOverlongDescription(t *testing.T) {
	h := newTestHandler(t, true)
	id := seedProject(t, h)
	body := `{"description":"` + strings.Repeat("d", validation.MaxProjectDescriptionLen+1) + `"}`
	req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r := chi.NewRouter()
	h.Mount(r)
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("overlong description: got %d, want 400, body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), validation.ProjectDescriptionLengthMessage) {
		t.Fatalf("error must name the limit, body=%s", rr.Body.String())
	}
}

func TestUpdate_RejectsAnEmptyName(t *testing.T) {
	h := newTestHandler(t, true)
	id := seedProject(t, h)
	req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(`{"name":""}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r := chi.NewRouter()
	h.Mount(r)
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("empty name: got %d, want 400, body=%s", rr.Code, rr.Body.String())
	}
}

// A name at the limit must still pass, or the guard above would be indistinguishable
// from a broken one that rejects every rename.
func TestUpdate_AcceptsANameAtTheLimit(t *testing.T) {
	h := newTestHandler(t, true)
	id := seedProject(t, h)
	body := `{"name":"` + strings.Repeat("n", validation.MaxProjectNameLen) + `"}`
	req := httptest.NewRequest("PATCH", "/api/projects/"+id, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r := chi.NewRouter()
	h.Mount(r)
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("name at the limit: got %d, want 200, body=%s", rr.Code, rr.Body.String())
	}
}

func TestCreate_RejectsAnOverlongDescription(t *testing.T) {
	h := newTestHandler(t, true)
	body := `{"name":"Fine","slug":"long-description","description":"` + strings.Repeat("d", validation.MaxProjectDescriptionLen+1) + `"}`
	req := httptest.NewRequest("POST", "/api/projects", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r := chi.NewRouter()
	h.Mount(r)
	r.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("overlong description: got %d, want 400, body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), validation.ProjectDescriptionLengthMessage) {
		t.Fatalf("error must name the limit, body=%s", rr.Body.String())
	}
}

func serveProjects(t *testing.T, h *Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	r := chi.NewRouter()
	h.Mount(r)
	r.ServeHTTP(rr, req)
	return rr
}

func TestCreate_StoresTheVaultFolder(t *testing.T) {
	h := newTestHandler(t, true)
	rr := serveProjects(t, h, "POST", "/api/projects", `{"name":"Shop","slug":"shop","vaultFolder":"work/babyone-shop"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("got %d, want 201, body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"vaultFolder":"work/babyone-shop"`) {
		t.Fatalf("response must carry the vault folder, body=%s", rr.Body.String())
	}
}

func TestCreate_RejectsAVaultFolderThatIsNotAProjectFolder(t *testing.T) {
	h := newTestHandler(t, true)
	rr := serveProjects(t, h, "POST", "/api/projects", `{"name":"Shop","slug":"shop","vaultFolder":"../etc"}`)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), validation.VaultFolderMessage) {
		t.Fatalf("got %d, want 400 naming the rule, body=%s", rr.Code, rr.Body.String())
	}
}

func TestUpdate_SetsRejectsAndClearsTheVaultFolder(t *testing.T) {
	h := newTestHandler(t, true)
	id := seedProject(t, h)

	if rr := serveProjects(t, h, "PATCH", "/api/projects/"+id, `{"vaultFolder":"work/shop"}`); rr.Code != http.StatusOK ||
		!strings.Contains(rr.Body.String(), `"vaultFolder":"work/shop"`) {
		t.Fatalf("set: got %d, body=%s", rr.Code, rr.Body.String())
	}
	if rr := serveProjects(t, h, "PATCH", "/api/projects/"+id, `{"name":"Renamed"}`); rr.Code != http.StatusOK ||
		!strings.Contains(rr.Body.String(), `"vaultFolder":"work/shop"`) {
		t.Fatalf("absent key must keep the folder: got %d, body=%s", rr.Code, rr.Body.String())
	}
	if rr := serveProjects(t, h, "PATCH", "/api/projects/"+id, `{"vaultFolder":"work"}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid: got %d, want 400, body=%s", rr.Code, rr.Body.String())
	}
	if rr := serveProjects(t, h, "PATCH", "/api/projects/"+id, `{"vaultFolder":null}`); rr.Code != http.StatusOK ||
		strings.Contains(rr.Body.String(), "vaultFolder") {
		t.Fatalf("clear: got %d, body=%s", rr.Code, rr.Body.String())
	}
}

// The client replaces its cached project with each event payload, so a payload
// without folderCount reads as "no folders" until the next full refetch.
func TestProjectEvents_CarryTheFolderCount(t *testing.T) {
	bc := sse.NewProjectBroadcaster(sse.NewBroadcaster())
	h := newTestHandler(t, true)
	h.broadcaster = bc
	ch := bc.Subscribe()
	defer bc.Unsubscribe(ch)

	nextPayload := func(wantType string) map[string]any {
		t.Helper()
		select {
		case raw := <-ch:
			var ev map[string]any
			if err := json.Unmarshal(stripSSEFrame(raw), &ev); err != nil {
				t.Fatalf("frame not JSON: %v", err)
			}
			if ev["type"] != wantType {
				t.Fatalf("event type: got %v, want %s", ev["type"], wantType)
			}
			return ev["payload"].(map[string]any)
		case <-time.After(time.Second):
			t.Fatalf("no %s event broadcast", wantType)
		}
		return nil
	}

	rr := serveProjects(t, h, "POST", "/api/projects", `{"name":"Shop","slug":"shop"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: got %d, body=%s", rr.Code, rr.Body.String())
	}
	created := nextPayload("project_created")
	if created["folderCount"] != float64(0) {
		t.Errorf("project_created folderCount: got %v, want 0", created["folderCount"])
	}

	id := created["id"].(string)
	if _, err := h.folders.Create(context.Background(), id, "/code/shop", nil, true); err != nil {
		t.Fatalf("seed folder: %v", err)
	}
	rr = serveProjects(t, h, "PATCH", "/api/projects/"+id, `{"name":"Renamed"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("update: got %d, body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"folderCount":1`) {
		t.Errorf("update response must carry the folder count, body=%s", rr.Body.String())
	}
	if updated := nextPayload("project_updated"); updated["folderCount"] != float64(1) {
		t.Errorf("project_updated folderCount: got %v, want 1", updated["folderCount"])
	}
}
