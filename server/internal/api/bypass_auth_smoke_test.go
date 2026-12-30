package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	obsidianapp "github.com/lx-wnk/kontor/server/internal/apps/obsidian"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/time/rate"

	apianalytics "github.com/lx-wnk/kontor/server/internal/api/analytics"
	"github.com/lx-wnk/kontor/server/internal/api/attention"
	apicalendar "github.com/lx-wnk/kontor/server/internal/api/calendar"
	"github.com/lx-wnk/kontor/server/internal/api/cloudroutines"
	"github.com/lx-wnk/kontor/server/internal/api/cloudsessions"
	apicost "github.com/lx-wnk/kontor/server/internal/api/cost"
	apigithub "github.com/lx-wnk/kontor/server/internal/api/github"
	"github.com/lx-wnk/kontor/server/internal/api/grants"
	apihistory "github.com/lx-wnk/kontor/server/internal/api/history"
	apiinsights "github.com/lx-wnk/kontor/server/internal/api/insights"
	apikontorsession "github.com/lx-wnk/kontor/server/internal/api/kontorsession"
	apimemory "github.com/lx-wnk/kontor/server/internal/api/memory"
	"github.com/lx-wnk/kontor/server/internal/api/notifications"
	apiobsidian "github.com/lx-wnk/kontor/server/internal/api/obsidian"
	"github.com/lx-wnk/kontor/server/internal/api/outboundmail"
	apiplugins "github.com/lx-wnk/kontor/server/internal/api/plugins"
	"github.com/lx-wnk/kontor/server/internal/api/presets"
	refineapi "github.com/lx-wnk/kontor/server/internal/api/refine"
	"github.com/lx-wnk/kontor/server/internal/api/remotes"
	"github.com/lx-wnk/kontor/server/internal/api/resources"
	"github.com/lx-wnk/kontor/server/internal/api/schedules"
	"github.com/lx-wnk/kontor/server/internal/api/search"
	"github.com/lx-wnk/kontor/server/internal/api/systemprompts"
	"github.com/lx-wnk/kontor/server/internal/api/tasks"
	"github.com/lx-wnk/kontor/server/internal/api/visualizations"
	apiwp "github.com/lx-wnk/kontor/server/internal/api/wphandler"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/cloud"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/rawrepo"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	histsvc "github.com/lx-wnk/kontor/server/internal/history"
	"github.com/lx-wnk/kontor/server/internal/mailapproval"
	"github.com/lx-wnk/kontor/server/internal/memory"
	"github.com/lx-wnk/kontor/server/internal/merger"
	"github.com/lx-wnk/kontor/server/internal/notify"
	"github.com/lx-wnk/kontor/server/internal/pairing"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
	"github.com/lx-wnk/kontor/server/internal/plugin"
	refinesvc "github.com/lx-wnk/kontor/server/internal/refine"
	"github.com/lx-wnk/kontor/server/internal/serverask"
	"github.com/lx-wnk/kontor/server/internal/sse"
	"github.com/lx-wnk/kontor/server/internal/webpush"
)

// noopOrchestrator satisfies tasks.OrchestratorIface without driving the state machine.
type noopOrchestrator struct{ tasks.OrchestratorIface }

func (noopOrchestrator) ProgressTask(_ context.Context, _ string, _ *pipeline.ProgressOpts) (*ent.StageRun, error) {
	return nil, nil
}
func (noopOrchestrator) ResumeFromUser(_ context.Context, _ string, _ string) (*ent.StageRun, error) {
	return nil, nil
}
func (noopOrchestrator) StopTask(context.Context, string) error                   { return nil }
func (noopOrchestrator) NotifyTaskTerminated(_ context.Context, _, _ string)      {}
func (noopOrchestrator) InvalidateConfigCache()                                   {}
func (noopOrchestrator) ClearStalePendingPermissions(_ context.Context, _ string) {}
func (noopOrchestrator) RequeueForUser(_ context.Context, _ string, _ string) (*ent.StageRun, error) {
	return nil, nil
}
func (noopOrchestrator) EffectiveStageModel(_ context.Context, _ string) string {
	return ""
}

// buildBypassRouter wires the full production router (every handler mounted) in
// bypass-auth mode against an in-memory SQLite database. It mirrors the DI in
// cmd/serve/di.go so the route set matches production exactly — the point of the
// smoke test below is that NO protected route hard-fails with 401/403 when the
// JWT middleware is skipped (DASHBOARD_AUTH=none).
func buildBypassRouter(t *testing.T) http.Handler {
	t.Helper()
	return NewRouter(bypassRouterDeps(t))
}

func bypassRouterDeps(t *testing.T) RouterDeps {
	t.Helper()
	bundle, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	t.Cleanup(func() { _ = bundle.Close() })
	c := bundle.Client
	rawDB := bundle.DB

	// Refine spawner is stubbed so hitting POST /api/refine/{id}/turn never execs a
	// real `claude` process — it returns an immediately-closed stream.
	stubSpawner := func(_ context.Context, _ refinesvc.SpawnConfig, _ *ent.Spawner) (<-chan string, error) {
		ch := make(chan string)
		close(ch)
		return ch, nil
	}

	deps := RouterDeps{
		Ctx: context.Background(),
		Config: RouterConfig{
			BypassAuth:        true,
			IsLoopback:        true,
			HooksSecret:       testHooksSecret,
			SpawnRateLimit:    5,
			SpawnRateWindowMs: 60000,
			// Defang the per-IP limiter: the walk fires 100+ requests from one IP
			// in a tight loop, and a 429 would otherwise mask the 401/403 we test for.
			AuthRateLimiterConfig: IPRateLimiterConfig{Rate: rate.Limit(1_000_000), Burst: 1_000_000},
		},
		AgentBroadcaster:  sse.NewBroadcaster(),
		Merger:            merger.New(),
		UserRepo:          repo.NewUserRepo(c),
		ApiKeyRepo:        repo.NewApiKeyRepo(c),
		ProjectRepo:       repo.NewProjectRepo(c),
		ProjectFolderRepo: repo.NewProjectFolderRepo(c),
		SpawnerRepo:       repo.NewSpawnerRepo(c),
		TaskHandler: tasks.NewHandler(tasks.Deps{
			Client:            c,
			TaskRepo:          repo.NewTaskRepo(c),
			SRRepo:            repo.NewStageRunRepo(c),
			PermRepo:          repo.NewPermissionRepo(c),
			AuditRepo:         repo.NewAuditEventRepo(c),
			CfgRepo:           repo.NewPipelineConfigRepo(c),
			DepRepo:           repo.NewDependencyRepo(c),
			ProjectRepo:       repo.NewProjectRepo(c),
			ProjectFolderRepo: repo.NewProjectFolderRepo(c),
			SpawnerRepo:       repo.NewSpawnerRepo(c),
			Orchestrator:      noopOrchestrator{},
			Broadcaster:       sse.NewTaskBroadcaster(sse.NewBroadcaster()),
		}),
		WebPushHandler: apiwp.NewHandler(webpush.NewService(
			rawrepo.NewNotificationConfigRepo(rawDB),
			rawrepo.NewPushSubscriptionRepo(rawDB),
		)),
		NotificationsHandler: notifications.NewHandler(notify.New(notify.Options{})),
		CalendarHandler:      apicalendar.NewHandler(nil),
		RemotesHandler:       remotes.NewHandler(repo.NewRemoteRegistrationRepo(c)),
		PresetsHandler:       presets.NewHandler(repo.NewPermissionPresetRepo(c)),
		SystemPromptsHandler: systemprompts.NewHandler(repo.NewSystemPromptRepo(c)),
		GrantsHandler:        grants.NewHandler(repo.NewGrantRepo(c), repo.NewCapabilityRepo(c)),
		ResourcesHandler: resources.NewHandler(repo.NewResourceRepo(c), repo.NewTaskScheduleRepo(c), memory.Gate{
			Capabilities: repo.NewCapabilityRepo(c),
			Grants:       repo.NewGrantRepo(c),
			GrantUsage:   repo.NewGrantUsageRepo(c, bundle.WriteClient),
		}, true),
		SearchHandler:  search.NewHandler(rawrepo.NewSearchRepo(rawDB), merger.New(), nil, true),
		HistoryHandler: apihistory.NewHandler(histsvc.NewImporter(repo.NewAgentCostTrendRepo(c))),
		MemoryHandler: apimemory.NewHandler(
			repo.NewMemoryRepo(c, bundle.WriteClient),
			memory.NewRetriever(rawDB, repo.NewMemoryRepo(c, bundle.WriteClient)),
			memory.Gate{
				Capabilities: repo.NewCapabilityRepo(c),
				Grants:       repo.NewGrantRepo(c),
				GrantUsage:   repo.NewGrantUsageRepo(c, bundle.WriteClient),
			},
		),
		// client is nil here — this router mirrors an unconfigured vault, the
		// common case in production too — so /api/obsidian/index answers 503
		// before ever reaching the gate below.
		ObsidianHandler: apiobsidian.NewHandler(
			obsidianapp.NewClientHolder(nil),
			repo.NewMemoryRepo(c, bundle.WriteClient),
			memory.Gate{
				Capabilities: repo.NewCapabilityRepo(c),
				Grants:       repo.NewGrantRepo(c),
				GrantUsage:   repo.NewGrantUsageRepo(c, bundle.WriteClient),
			},
			"obsidian",
		),
		// client is nil here — this router mirrors an unconfigured GitHub
		// application, the common case in production too — so every
		// /api/github/* route answers 503 before ever reaching the gate.
		GitHubHandler: apigithub.NewHandler(nil, memory.Gate{
			Capabilities: repo.NewCapabilityRepo(c),
			Grants:       repo.NewGrantRepo(c),
			GrantUsage:   repo.NewGrantUsageRepo(c, bundle.WriteClient),
		}),
		RefineHandler: refineapi.NewHandler(refineapi.Deps{
			Turns:     repo.NewRefinementTurnRepo(c),
			Tasks:     repo.NewTaskRepo(c),
			StageRuns: repo.NewStageRunRepo(c),
			Spawner:   stubSpawner,
		}),
		AnalyticsHandler:      apianalytics.NewHandler(rawrepo.NewAnalyticsRepo(rawDB), rawDB, repo.NewPipelineConfigRepo(c)),
		CostHandler:           apicost.NewHandler(rawDB),
		InsightsHandler:       apiinsights.NewHandler(rawDB),
		VisualizationsHandler: visualizations.NewHandler(),
		// Wire the plugin route surface so the route-golden and the bypass-auth
		// smoke both cover it. The registry is empty and the controller is a stub —
		// route registration is static, independent of runtime plugin state.
		PluginRegistry:         plugin.New(""),
		PluginLifecycleHandler: apiplugins.NewLifecycle(stubPluginController{}),
	}
	// Stub, never the real service: the route walk must not be able to spawn a
	// process.
	deps.KontorSessionHandler = apikontorsession.New(stubKontorSessions{})
	// Fake CLI, never cloud.Runner: GET /api/cloud-accounts would otherwise run
	// `claude auth status`.
	cloudBroadcaster := sse.NewTypedBroadcaster[sse.CloudSessionEvent](sse.NewBroadcaster())
	deps.CloudSessionsHandler = cloudsessions.NewHandler(
		t.Context(),
		repo.NewCloudSessionRepo(c),
		deps.SpawnerRepo,
		repo.NewProjectFolderRepo(c),
		stubCloudCLI{},
		cloudBroadcaster,
	)
	// Preview ON so the walk reaches the handlers; the fake firer never touches
	// the network.
	deps.CloudRoutinesHandler = cloudroutines.NewHandler(
		repo.NewCloudRoutineRepo(c, nil),
		repo.NewCloudSessionRepo(c),
		deps.SpawnerRepo,
		stubRoutineFirer{},
		cloudBroadcaster,
		func() bool { return true },
	)

	deps.AttentionHandler = attention.NewHandler(
		repo.NewAttentionMarkRepo(c, bundle.WriteClient),
		sse.NewTypedBroadcaster[sse.AttentionEvent](sse.NewBroadcaster()),
	)

	// Mail-approval handler: mounted so the bypass-auth walk covers its
	// operator routes. The ingress route (/api/outbound-mail/request) is
	// bearer-auth and goes into bypassSkip.
	deps.OutboundMailHandler = outboundmail.NewHandler(
		nil, // no service needed for route walk
		repo.NewOutboundMailRepo(c),
		repo.NewStageRunRepo(c),
		noopOrchestrator{},
		nil, // no broadcaster
	)

	return deps
}

type stubCloudCLI struct{}

func (stubCloudCLI) Send(context.Context, *ent.Spawner, string, string) (cloud.SendResult, error) {
	return cloud.SendResult{OK: true}, nil
}

func (stubCloudCLI) AuthStatus(context.Context, *ent.Spawner) (cloud.AuthStatus, error) {
	return cloud.AuthStatus{}, nil
}

func (stubCloudCLI) Start(context.Context, *ent.Spawner, string, string) (cloud.StartResult, error) {
	return cloud.StartResult{}, errors.New("stub cloud CLI never starts a session")
}

func (stubCloudCLI) ListSessions(context.Context, *ent.Spawner) (cloud.SessionList, error) {
	return cloud.SessionList{}, nil
}

type stubRoutineFirer struct{}

func (stubRoutineFirer) Fire(context.Context, string, string, string) (cloud.FireResult, error) {
	return cloud.FireResult{}, nil
}

type stubKontorSessions struct{}

func (stubKontorSessions) Current(context.Context) (int, bool, error)       { return 0, false, nil }
func (stubKontorSessions) Start(context.Context, string) (int, bool, error) { return 1, true, nil }
func (stubKontorSessions) Renew(context.Context, string) (int, error)       { return 1, nil }
func (stubKontorSessions) End(context.Context, string) error                { return nil }

// bypassSkip reports routes that legitimately do NOT pass through the session-auth
// group in bypass mode and therefore may return 401/403 by design.
func bypassSkip(method, pattern string) bool {
	switch {
	case strings.HasPrefix(pattern, "/api/auth/"): // public OAuth dance (may 302/500)
		return true
	case pattern == "/*": // Vue SPA catch-all, not an API route
		return true
	case pattern == "/api/hooks/event", pattern == "/api/hooks/pre-tool",
		pattern == "/api/hooks/permission", pattern == "/api/hooks/notification": // hook-script ingress, bearer-secret auth
		return true
	case pattern == "/api/mcp", pattern == "/api/channel-reply",
		pattern == "/api/channel-stage-output",
		pattern == "/api/permission-requests", pattern == "/api/permission-requests/bulk",
		pattern == "/api/outbound-mail/request": // bearer-token auth, outside JWT group
		return true
	case strings.HasSuffix(pattern, "/replies"): // channel-reply read, bearer auth
		return true
	case pattern == "/api/stream", pattern == "/api/agents/stream", pattern == "/api/tasks/stream",
		pattern == "/api/spawners/stream", pattern == "/api/projects/stream",
		pattern == "/api/cloud-sessions/stream": // long-lived SSE
		return true
	case pattern == "/api/pairing", pattern == "/api/hooks/permission/respond",
		pattern == "/api/capabilities/decisions/respond",
		method == http.MethodPost && (pattern == "/api/tasks/{id}/merge" ||
			pattern == "/api/tasks/{id}/pull-request" || pattern == "/api/tasks/{id}/discard" ||
			pattern == "/api/tasks/{id}/pull-request/merge-approval" ||
			pattern == "/api/tasks/{id}/applications" ||
			pattern == "/api/outbound-mail/{id}/approve" || pattern == "/api/outbound-mail/{id}/reject"): // a paired browser only, see TestBypassAuth_OnlyAPairedBrowserAnswersPermissionPrompts
		return true
	case method == http.MethodDelete && pattern == "/api/me": // account deletion disabled in bypass mode (by design)
		return true
	}
	return false
}

// bypassMemoryRequestBody is the JSON body driveRequest sends for every
// /api/memory/* write route in this test, a superset of the fields any one
// of them requires (slug, spaceSlug, summary, content, kind, sourceKind,
// supersededBy). An empty "{}" body — every other route's default — would
// hit a route's own required-field validation (400) before the request ever
// reaches h.authorize, masking whichever capability check this test exists
// to guard.
const bypassMemoryRequestBody = `{"slug":"smoke-test","spaceSlug":"smoke-test","summary":"s","content":"c","kind":"fact","sourceKind":"user","supersededBy":"smoke-test"}`

// bypassMemoryExpectedStatus reports the status a /api/memory/* route must
// answer with here, with capabilities seeded but no grant at all: these
// routes are capability-gated (memory.read/memory.write), not JWT-gated, so
// 403 — not 401/403-as-bug — is the fail-closed default the gate is built to
// produce; skipping the whole prefix left a future route that forgets to
// call authorize invisible to this test, so every one of them is asserted
// against a concrete expected code instead.
//
// The two id-addressed routes (supersede, expire) still resolve a different,
// but equally deterministic, code: spaceOfEntry looks the entry up before
// either one reaches authorize, and "smoke-test" is never a real id, so both
// 404 regardless of grants — a real fixture entry would be needed to drive
// them as far as the capability check, which this smoke test does not carry.
func bypassMemoryExpectedStatus(pattern string) int {
	switch {
	case strings.HasSuffix(pattern, "/entries/{id}"):
		return http.StatusNotFound
	default:
		return http.StatusForbidden
	}
}

// concretePath substitutes chi path params ({id}, {taskId:...}) and wildcards with
// a dummy segment so the route is actually reachable.
func concretePath(pattern string) string {
	parts := strings.Split(pattern, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, "{") || p == "*" {
			parts[i] = "smoke-test"
		}
	}
	return strings.Join(parts, "/")
}

// driveRequest runs one request against h with a hard deadline so streaming /
// blocking handlers can't hang the test. The status code is read only after the
// handler goroutine has returned, so there is no race on the recorder.
// jsonBody is ignored for GET/HEAD/OPTIONS; "{}" is the default body every
// route but the memory ones need — an empty object satisfies handlers that
// don't check for required fields and 400s harmlessly on the ones that do.
func driveRequest(h http.Handler, method, path, jsonBody string) int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var body *strings.Reader
	if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
		body = strings.NewReader("")
	} else {
		body = strings.NewReader(jsonBody)
	}
	req := httptest.NewRequest(method, path, body).WithContext(ctx)
	// Loopback host + matching Origin so RequireLoopbackHost and
	// RequireSameOriginForMutations both pass — we are testing auth, not CSRF.
	req.Host = "127.0.0.1"
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		req.Header.Set("Origin", "http://127.0.0.1")
		req.Header.Set("Content-Type", "application/json")
	}

	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(rec, req)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		cancel()
		<-done
	}
	return rec.Code
}

// TestBypassAuth_NoProtectedRouteReturnsAuthError is the regression guard for the
// DASHBOARD_AUTH=none bug class: in bypass mode the RequireAuth middleware is
// skipped, so no JWT payload is placed in the request context. Any handler that
// hard-gates on auth.PayloadFromContext (returning 401/403 when it is absent) is
// unreachable in the default config. This test walks EVERY route registered by
// NewRouter and asserts none of them answer an unauthenticated request with 401
// or 403 — except the explicit bypassSkip allow-list (bearer-auth ingress, the
// public OAuth dance, and account deletion which is disabled in bypass by design).
//
// Because it enumerates routes dynamically, any NEW handler added to NewRouter is
// covered automatically — that is the "never again" guarantee.
func TestBypassAuth_NoProtectedRouteReturnsAuthError(t *testing.T) {
	router := buildBypassRouter(t)
	routes, ok := router.(chi.Routes)
	if !ok {
		t.Fatalf("NewRouter did not return a chi.Routes; got %T", router)
	}

	var mu sync.Mutex
	checked := 0

	walkErr := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if bypassSkip(method, route) {
			return nil
		}
		path := concretePath(route)
		body := "{}"
		if strings.HasPrefix(route, "/api/memory/") {
			body = bypassMemoryRequestBody
			if route == "/api/memory/injections" { // stageRun is a required query param, not a body field
				path += "?stageRun=smoke-test"
			}
		}
		code := driveRequest(router, method, path, body)

		mu.Lock()
		checked++
		mu.Unlock()

		if strings.HasPrefix(route, "/api/memory/") {
			if want := bypassMemoryExpectedStatus(route); code != want {
				t.Errorf("bypass mode: %s %s returned %d, want %d — a capability-gated memory route must fail closed the same way every time; a 200-level response here means a handler forgot to call authorize", method, route, code, want)
			}
			return nil
		}

		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			t.Errorf("bypass mode: %s %s returned %d — handler must not hard-gate on a JWT payload that bypass never sets (use auth.BypassPayload() on !ok, or drop the guard)", method, route, code)
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("chi.Walk: %v", walkErr)
	}

	if checked == 0 {
		t.Fatal("walked zero routes — router wiring is wrong, the guard would be a false pass")
	}
	t.Logf("bypass-auth smoke: %d protected routes checked, none returned 401/403", checked)
}

// Without a login, loopback and an Origin header any process can set are all that
// guard the API, and an agent could approve its own tool call with curl. The routes
// that release one, and those that land or discard a task's work, therefore also
// need a paired browser.
func TestBypassAuth_OnlyAPairedBrowserAnswersPermissionPrompts(t *testing.T) {
	asker := &recordingResolver{}
	router, secret := buildGatedRouter(t, asker)
	code, _, err := pairing.NewCode(secret, "13120")
	if err != nil {
		t.Fatal(err)
	}
	pair := send(router, http.MethodPost, "/api/pairing", `{"code":"`+code+`"}`, nil)
	var body struct{ Pairing, Key string }
	if err := json.Unmarshal(pair.Body.Bytes(), &body); err != nil || pair.Code != http.StatusOK {
		t.Fatalf("pairing = %d %s", pair.Code, pair.Body)
	}
	var status struct{ Nonce string }
	if err := json.Unmarshal(send(router, http.MethodGet, "/api/pairing", "", nil).Body.Bytes(), &status); err != nil || status.Nonce == "" {
		t.Fatalf("no nonce: %v", err)
	}
	// What the page sends, see usePairing.ts.
	proof := func(path, decision string) string {
		h := hmac.New(sha256.New, []byte(body.Key))
		h.Write([]byte("proof|" + status.Nonce + "\nPOST " + path + "\n" + decision))
		return body.Pairing + "." + hex.EncodeToString(h.Sum(nil))
	}
	const allow = `{"id":"x","decision":"allow"}`
	paired := func(r *http.Request) { r.Header.Set(pairing.ProofHeader, proof(r.URL.Path, allow)) }

	refused := map[string]struct {
		edit func(*http.Request)
		want int
	}{
		"nothing":         {nil, http.StatusUnauthorized},
		"the hook secret": {func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+testHooksSecret) }, http.StatusUnauthorized},
		"a bare key":      {func(r *http.Request) { r.Header.Set(pairing.ProofHeader, body.Pairing+"."+body.Key) }, http.StatusUnauthorized},
		"a deny's proof": {func(r *http.Request) {
			r.Header.Set(pairing.ProofHeader, proof(r.URL.Path, `{"id":"x","decision":"deny"}`))
		}, http.StatusUnauthorized},
		"another route's proof": {func(r *http.Request) {
			r.Header.Set(pairing.ProofHeader, proof(r.URL.Path+"x", allow))
		}, http.StatusUnauthorized},
		"localhost": {func(r *http.Request) {
			paired(r)
			r.Host = "localhost:13120"
			r.Header.Set("Origin", "http://localhost:13120")
		}, http.StatusUnauthorized},
		"no Origin":      {func(r *http.Request) { paired(r); r.Header.Del("Origin") }, http.StatusForbidden},
		"another Origin": {func(r *http.Request) { paired(r); r.Header.Set("Origin", "http://127.0.0.1:4444") }, http.StatusForbidden},
	}
	mailPaths := []string{"/api/outbound-mail/x/approve", "/api/outbound-mail/x/reject"}
	for _, path := range slices.Concat([]string{"/api/hooks/permission/respond", "/api/capabilities/decisions/respond"}, landingPaths, mailPaths, []string{applicationsPath}) {
		for name, tc := range refused {
			if got := send(router, http.MethodPost, path, allow, tc.edit).Code; got != tc.want {
				t.Errorf("%s with %s = %d, want %d", path, name, got, tc.want)
			}
		}
	}
	if asker.calls != 0 {
		t.Fatalf("a refused request reached the asker %d times", asker.calls)
	}

	if got := send(router, http.MethodPost, "/api/hooks/permission/respond", allow, paired).Code; got != http.StatusConflict {
		t.Errorf("paired: %d, want the handler's answer that nothing is held", got)
	}
	send(router, http.MethodPost, "/api/capabilities/decisions/respond", allow, paired)
	if asker.calls != 1 {
		t.Error("a paired browser did not reach the asker")
	}
	for _, path := range append(mailPaths, landingPaths...) {
		if got := send(router, http.MethodPost, path, allow, paired).Code; got != http.StatusNotFound {
			t.Errorf("%s paired = %d, want the handler's 404", path, got)
		}
	}
	const attach = `{"applications":["res-mail"]}`
	attaching := func(r *http.Request) { r.Header.Set(pairing.ProofHeader, proof(r.URL.Path, attach)) }
	if got := send(router, http.MethodPost, applicationsPath, attach, attaching).Code; got != http.StatusNotFound {
		t.Errorf("%s paired = %d, want the handler's 404", applicationsPath, got)
	}
	// Creating a schedule is open to any program, giving it an application is not.
	const mailRoutine = `{"name":"n","cronExpr":"0 9 * * *","slugPrefix":"n","title":"t","cwd":"/tmp","applications":["res-mail"]}`
	if got := send(router, http.MethodPost, "/api/schedules", mailRoutine, nil).Code; got != http.StatusUnauthorized {
		t.Errorf("an unpaired program attached an application: %d", got)
	}
	routine := func(r *http.Request) { r.Header.Set(pairing.ProofHeader, proof(r.URL.Path, mailRoutine)) }
	if got := send(router, http.MethodPost, "/api/schedules", mailRoutine, routine); got.Code != http.StatusCreated {
		t.Errorf("paired: %d %s, want 201", got.Code, got.Body)
	}
	// Asking an agent for more is no different from starting a task, which needs no pairing either.
	if got := send(router, http.MethodPost, "/api/tasks/x/follow-up", `{"message":"more"}`, nil).Code; got == http.StatusUnauthorized {
		t.Error("a follow-up must not need a paired browser")
	}
}

var landingPaths = []string{"/api/tasks/x/merge", "/api/tasks/x/pull-request", "/api/tasks/x/discard", "/api/tasks/x/pull-request/merge-approval"}

const applicationsPath = "/api/tasks/x/applications"

// With a login the session proves the human, and no pairing is asked for.
func TestLandingRoutes_ALoginIsEnough(t *testing.T) {
	const secret = "test-secret-minimum-32-characters-x"
	router := NewRouter(RouterDeps{
		Ctx:              t.Context(),
		Config:           RouterConfig{JWTSecret: secret, IsLoopback: true, HooksSecret: testHooksSecret},
		AgentBroadcaster: sse.NewBroadcaster(),
		Merger:           merger.New(),
		TaskHandler:      emptyTaskHandler(t),
	})
	token, err := auth.SignJWT(auth.JWTPayload{Sub: "1", Login: "alice"}, secret, 3600)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range landingPaths {
		if got := send(router, http.MethodPost, path, "{}", nil).Code; got != http.StatusUnauthorized {
			t.Errorf("%s without a session = %d, want 401", path, got)
		}
		loggedIn := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "auth_token", Value: token}) }
		if got := send(router, http.MethodPost, path, "{}", loggedIn).Code; got != http.StatusNotFound {
			t.Errorf("%s with a session = %d, want the handler's 404", path, got)
		}
	}
}

// emptyTaskHandler serves a database without tasks.
func emptyTaskHandler(t *testing.T) *tasks.Handler {
	t.Helper()
	bundle, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bundle.Close() })
	return tasks.NewHandler(tasks.Deps{TaskRepo: repo.NewTaskRepo(bundle.Client), Broadcaster: sse.NewTaskBroadcaster(sse.NewBroadcaster())})
}

// The code must not be obtainable over HTTP, or an agent could pair itself.
func TestBypassAuth_ThePairingRouteHandsOutNoCode(t *testing.T) {
	router, _ := buildGatedRouter(t, nil)
	var got map[string]any
	if err := json.Unmarshal(send(router, http.MethodGet, "/api/pairing", "", nil).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	delete(got, "nonce") // public, and useless without a paired browser's key
	if len(got) != 2 || got["paired"] != false || got["redeemed"] != false {
		t.Errorf("GET /api/pairing = %v", got)
	}
}

type recordingResolver struct{ calls int }

func (r *recordingResolver) SetOnChange(func()) {}
func (r *recordingResolver) Resolve(string, string) (serverask.Pending, error) {
	r.calls++
	return serverask.Pending{}, nil
}

const testHooksSecret = "test-hooks-secret-please-ignore-32b"

// buildGatedRouter is the no-login router of a Kontor on port 13120.
func buildGatedRouter(t *testing.T, asker *recordingResolver) (http.Handler, string) {
	t.Helper()
	secret := filepath.Join(t.TempDir(), "secret")
	deps := RouterDeps{
		Ctx:              t.Context(),
		Config:           RouterConfig{BypassAuth: true, IsLoopback: true, HooksSecret: testHooksSecret},
		AgentBroadcaster: sse.NewBroadcaster(),
		Merger:           merger.New(),
		Pairing:          pairing.New(secret, "13120"),
		TaskHandler:      emptyTaskHandler(t),
	}
	bundle, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bundle.Client.Close() })
	mails := repo.NewOutboundMailRepo(bundle.Client)
	apps := repo.NewMCPApplicationRepo(bundle.Client)
	if _, err := apps.Upsert(t.Context(), repo.UpsertMCPApplicationInput{ResourceID: "res-mail", ServerName: "mail"}); err != nil {
		t.Fatal(err)
	}
	deps.SchedulesHandler = schedules.NewHandler(repo.NewTaskScheduleRepo(bundle.Client), nil, nil, apps, repo.NewTaskRepo(bundle.Client), repo.NewStageRunRepo(bundle.Client), true)
	deps.OutboundMailHandler = outboundmail.NewHandler(mailapproval.New(mailapproval.Deps{Mails: mails}), mails, nil, nil, nil)
	if asker != nil {
		deps.CapabilityAsker = asker
	}
	return NewRouter(deps), secret
}

func send(h http.Handler, method, path, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "127.0.0.1:13120"
	r.Header.Set("Origin", "http://127.0.0.1:13120")
	r.Header.Set("Content-Type", "application/json")
	if edit != nil {
		edit(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// The cloud session and routine routes mount inside the group that applies
// RequireSameOriginForMutations; a mutation without an Origin must be refused
// before the handler runs.
func TestBypassAuth_CloudMutationsRequireSameOrigin(t *testing.T) {
	router := buildBypassRouter(t)
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/cloud-sessions/import"},
		{http.MethodPost, "/api/cloud-sessions/smoke-test/messages"},
		{http.MethodDelete, "/api/cloud-sessions/smoke-test"},
		{http.MethodPost, "/api/cloud-routines"},
		{http.MethodPatch, "/api/cloud-routines/smoke-test"},
		{http.MethodDelete, "/api/cloud-routines/smoke-test"},
		{http.MethodPost, "/api/cloud-routines/smoke-test/fire"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
		req.Host = "127.0.0.1"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s without Origin = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}
}

func TestBypassAuth_AttentionMutationRequiresSameOrigin(t *testing.T) {
	router := buildBypassRouter(t)
	req := httptest.NewRequest(http.MethodPut, "/api/attention/marks", strings.NewReader("{}"))
	req.Host = "127.0.0.1"
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("PUT /api/attention/marks without Origin = %d, want 403", rec.Code)
	}
}
