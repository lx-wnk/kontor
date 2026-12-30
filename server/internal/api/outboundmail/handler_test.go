package outboundmail_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/api/outboundmail"
	"github.com/lx-wnk/kontor/server/internal/auth"
	"github.com/lx-wnk/kontor/server/internal/db"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/mailapproval"
	"github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
)

const (
	appID     = "mail-app"
	jwtSecret = "test-secret"
)

// ── fakes ────────────────────────────────────────────────────────────────────

// fakeTools stands in for the IMAP MCP server. drafts is keyed by the draft uid.
type fakeTools struct {
	drafts  map[string]map[string]any
	file    string // content of every attachment
	getErr  error
	sendErr error
	calls   []string
}

func (f *fakeTools) Open(context.Context, mcpapps.ServerEntry, map[string]string) (mailapproval.ToolSession, error) {
	return f, nil
}

func (*fakeTools) Close() {}

func (*fakeTools) Takes(context.Context, string, string) (bool, error) { return false, nil }

func (f *fakeTools) Call(_ context.Context, tool string, args map[string]any) (json.RawMessage, error) {
	f.calls = append(f.calls, tool)
	switch tool {
	case "imap_get_email":
		if f.getErr != nil {
			return nil, f.getErr
		}
		draft, ok := f.drafts[fmt.Sprint(args["uid"])]
		if !ok {
			return nil, errors.New("draft not found")
		}
		return json.Marshal(map[string]any{"email": draft})
	case "imap_download_attachment":
		return json.RawMessage(`{"saved":true}`), os.WriteFile(args["savePath"].(string), []byte(f.file), 0o600)
	case "imap_send_email":
		if f.sendErr != nil {
			return nil, f.sendErr
		}
		return json.RawMessage(`{"messageId":"<sent-1@example.com>"}`), nil
	case "imap_delete_email":
		return json.RawMessage(`{}`), nil
	}
	return nil, fmt.Errorf("unexpected tool %q", tool)
}

func (f *fakeTools) count(tool string) int {
	n := 0
	for _, c := range f.calls {
		if c == tool {
			n++
		}
	}
	return n
}

type fakeSecrets struct{ repo.ApplicationSecretRepo }

func (fakeSecrets) Values(context.Context, string) (map[string]string, error) {
	return map[string]string{}, nil
}

type requeueCall struct{ taskID, prompt string }

type fakeOrchestrator struct {
	calls []requeueCall
	err   error
}

func (o *fakeOrchestrator) RequeueForUser(_ context.Context, taskID, prompt string) (*ent.StageRun, error) {
	o.calls = append(o.calls, requeueCall{taskID: taskID, prompt: prompt})
	return nil, o.err
}

// ── fixture ──────────────────────────────────────────────────────────────────

type fixture struct {
	handler   *outboundmail.Handler
	service   *mailapproval.Service
	mails     repo.OutboundMailRepo
	tasks     repo.TaskRepo
	stageRuns repo.StageRunRepo
	tools     *fakeTools
	orch      *fakeOrchestrator
	events    []string
	task      *ent.Task
	run       *ent.StageRun

	// mcpAuth is injected into ingress requests; nil simulates a missing bearer token.
	mcpAuth *mcp.MCPAuthInfo
	// router serves ingress and operator routes without JWT (bypass mode).
	router chi.Router
	// jwtRouter serves operator routes behind auth.RequireAuth.
	jwtRouter chi.Router
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	bundle, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = bundle.Client.Close() })

	apps := repo.NewMCPApplicationRepo(bundle.Client)
	// The command must not match an mcpapps preset, or the service would create an isolated home.
	_, err = apps.Upsert(t.Context(), repo.UpsertMCPApplicationInput{
		ResourceID: appID,
		ServerName: "mail",
		Entry:      json.RawMessage(`{"command":"fake-mail-mcp"}`),
	})
	require.NoError(t, err)

	f := &fixture{
		mails:     repo.NewOutboundMailRepo(bundle.Client),
		tasks:     repo.NewTaskRepo(bundle.Client),
		stageRuns: repo.NewStageRunRepo(bundle.Client),
		tools:     &fakeTools{drafts: map[string]map[string]any{}},
		orch:      &fakeOrchestrator{},
	}
	f.service = mailapproval.New(mailapproval.Deps{
		Mails:    f.mails,
		Apps:     apps,
		Secrets:  fakeSecrets{},
		Tasks:    f.tasks,
		Open:     f.tools.Open,
		HomeRoot: t.TempDir(),
	})
	f.handler = outboundmail.NewHandler(f.service, f.mails, f.stageRuns, f.orch, f.broadcast)
	f.task, f.run = f.addTask(t, "mail-task")
	f.mcpAuth = &mcp.MCPAuthInfo{KeyID: "key-1", StageRunID: f.run.ID, Scopes: map[string]bool{"pipeline:control": true}}

	f.router = chi.NewRouter()
	f.router.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if f.mcpAuth != nil {
					req = req.WithContext(mcp.ContextWithAuth(req.Context(), f.mcpAuth))
				}
				next.ServeHTTP(w, req)
			})
		})
		f.handler.MountIngress(r)
	})
	f.handler.Mount(f.router)
	f.handler.MountDecisions(f.router)

	f.jwtRouter = chi.NewRouter()
	f.jwtRouter.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(jwtSecret))
		f.handler.Mount(r)
		f.handler.MountDecisions(r)
	})
	return f
}

func (f *fixture) broadcast(_ context.Context, eventType, taskID string) {
	f.events = append(f.events, eventType+":"+taskID)
}

func (f *fixture) addTask(t *testing.T, slug string) (*ent.Task, *ent.StageRun) {
	t.Helper()
	task, err := f.tasks.Create(t.Context(), repo.CreateTaskInput{
		Slug:          slug,
		Title:         slug,
		Cwd:           "/tmp",
		CurrentStage:  "backlog",
		Priority:      "medium",
		MaxIterations: 20,
		Applications:  []string{appID},
	})
	require.NoError(t, err)
	run, err := f.stageRuns.Create(t.Context(), repo.CreateStageRunInput{TaskID: task.ID, Stage: "implementing", Iteration: 1})
	require.NoError(t, err)
	return task, run
}

// seedMail registers a draft with the fake mailbox and files it for approval on the fixture's run.
func (f *fixture) seedMail(t *testing.T, uid, subject string) *ent.OutboundMail {
	t.Helper()
	return f.seedMailFor(t, f.task, f.run, uid, subject)
}

func (f *fixture) seedMailFor(t *testing.T, task *ent.Task, run *ent.StageRun, uid, subject string) *ent.OutboundMail {
	t.Helper()
	f.tools.drafts[uid] = draftContent(subject)
	mail, err := f.service.RequestSend(t.Context(), task.ID, run.ID, appID, draftRef(uid))
	require.NoError(t, err)
	return mail
}

func draftRef(uid string) map[string]any {
	return map[string]any{"account": "work", "uid": uid, "folder": "Drafts"}
}

func draftContent(subject string) map[string]any {
	return map[string]any{"to": []any{"client@example.com"}, "subject": subject, "textContent": "Hello"}
}

func (f *fixture) requestBody(t *testing.T, stageRunID, application string, ref map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"stageRunId": stageRunID, "application": application, "draftRef": ref})
	require.NoError(t, err)
	return string(raw)
}

func serve(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func serveAsUser(t *testing.T, f *fixture, sub, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	token, err := auth.SignJWT(auth.JWTPayload{Sub: sub, Login: "alex"}, jwtSecret, 3600)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	f.jwtRouter.ServeHTTP(rr, req)
	return rr
}

// ── response decoding ────────────────────────────────────────────────────────

type mailResponse struct {
	ID            string         `json:"id"`
	TaskID        string         `json:"taskId"`
	StageRunID    string         `json:"stageRunId"`
	ResourceID    string         `json:"resourceId"`
	DraftRef      map[string]any `json:"draftRef"`
	Status        string         `json:"status"`
	Content       map[string]any `json:"content"`
	DecidedAt     *string        `json:"decidedAt"`
	DecidedBy     *string        `json:"decidedBy"`
	Note          *string        `json:"note"`
	SentMessageID *string        `json:"sentMessageId"`
	Error         string         `json:"error"`
}

func decodeMail(t *testing.T, rr *httptest.ResponseRecorder) mailResponse {
	t.Helper()
	var m mailResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &m), rr.Body.String())
	return m
}

func decodeMails(t *testing.T, rr *httptest.ResponseRecorder) []mailResponse {
	t.Helper()
	var ms []mailResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &ms), rr.Body.String())
	return ms
}

func errorMessage(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body), rr.Body.String())
	return body.Error
}

func ids(ms []mailResponse) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

// ── POST /api/outbound-mail/request ──────────────────────────────────────────

func TestRequest_CreatesPendingMailWithoutSending(t *testing.T) {
	f := newFixture(t)
	f.tools.drafts["101"] = draftContent("Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, f.run.ID, appID, draftRef("101")))

	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	got := decodeMail(t, rr)
	require.NotEmpty(t, got.ID)
	require.Equal(t, "pending", got.Status)
	require.Equal(t, f.task.ID, got.TaskID)
	require.Equal(t, f.run.ID, got.StageRunID)
	require.Equal(t, appID, got.ResourceID)
	require.Equal(t, "Quarterly report", got.Content["subject"])
	require.Equal(t, draftRef("101"), got.DraftRef)
	require.Equal(t, 0, f.tools.count("imap_send_email"), "requesting approval must never send")

	stored, err := f.mails.GetByID(t.Context(), got.ID)
	require.NoError(t, err)
	require.Equal(t, "pending", stored.Status)
	require.Equal(t, []string{"outbound_mail_created:" + f.task.ID}, f.events)
}

func TestRequest_SameDraftTwice_ReturnsTheSameRow(t *testing.T) {
	f := newFixture(t)
	f.tools.drafts["101"] = draftContent("Quarterly report")
	body := f.requestBody(t, f.run.ID, appID, draftRef("101"))

	first := decodeMail(t, serve(f.router, http.MethodPost, "/api/outbound-mail/request", body))
	second := decodeMail(t, serve(f.router, http.MethodPost, "/api/outbound-mail/request", body))

	require.Equal(t, first.ID, second.ID)
	rows, err := f.mails.ListByTask(t.Context(), f.task.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
}

func TestRequest_KeyWithoutStageRunBinding_MayActOnAnyRun(t *testing.T) {
	f := newFixture(t)
	f.mcpAuth = &mcp.MCPAuthInfo{KeyID: "person-key", Scopes: map[string]bool{"pipeline:control": true}}
	f.tools.drafts["101"] = draftContent("Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, f.run.ID, appID, draftRef("101")))

	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
}

func TestRequest_WithoutAuth_Returns401(t *testing.T) {
	f := newFixture(t)
	f.mcpAuth = nil
	f.tools.drafts["101"] = draftContent("Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, f.run.ID, appID, draftRef("101")))

	require.Equal(t, http.StatusUnauthorized, rr.Code)
	require.Empty(t, f.tools.calls)
}

func TestRequest_KeyIssuedForAnotherRun_Returns403AndTouchesNothing(t *testing.T) {
	f := newFixture(t)
	_, otherRun := f.addTask(t, "other-task")
	f.tools.drafts["101"] = draftContent("Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, otherRun.ID, appID, draftRef("101")))

	require.Equal(t, http.StatusForbidden, rr.Code)
	require.Equal(t, "key not issued for this stage run", errorMessage(t, rr))
	require.Empty(t, f.tools.calls)
	rows, err := f.mails.ListPending(t.Context())
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestRequest_InvalidBody_Returns400(t *testing.T) {
	f := newFixture(t)
	run := f.run.ID
	cases := map[string]struct {
		body    string
		wantMsg string
	}{
		"empty body":          {body: ``, wantMsg: "invalid JSON"},
		"malformed JSON":      {body: `{"stageRunId":`, wantMsg: "invalid JSON"},
		"empty object":        {body: `{}`, wantMsg: "stageRunId, application and draftRef are required"},
		"missing stageRunId":  {body: `{"application":"mail-app","draftRef":{"uid":"1"}}`, wantMsg: "stageRunId, application and draftRef are required"},
		"missing application": {body: fmt.Sprintf(`{"stageRunId":%q,"draftRef":{"uid":"1"}}`, run), wantMsg: "stageRunId, application and draftRef are required"},
		"missing draftRef":    {body: fmt.Sprintf(`{"stageRunId":%q,"application":"mail-app"}`, run), wantMsg: "stageRunId, application and draftRef are required"},
		"empty draftRef":      {body: fmt.Sprintf(`{"stageRunId":%q,"application":"mail-app","draftRef":{}}`, run), wantMsg: "stageRunId, application and draftRef are required"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", tc.body)

			require.Equal(t, http.StatusBadRequest, rr.Code)
			require.Equal(t, tc.wantMsg, errorMessage(t, rr))
		})
	}
	require.Empty(t, f.tools.calls)
}

func TestRequest_UnknownStageRun_Returns404(t *testing.T) {
	f := newFixture(t)
	f.mcpAuth = &mcp.MCPAuthInfo{KeyID: "person-key"}

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, "no-such-run", appID, draftRef("101")))

	require.Equal(t, http.StatusNotFound, rr.Code)
	require.Equal(t, "stage run not found", errorMessage(t, rr))
}

func TestRequest_ApplicationNotAttachedToTask_Returns403(t *testing.T) {
	f := newFixture(t)
	f.tools.drafts["101"] = draftContent("Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, f.run.ID, "unattached-app", draftRef("101")))

	require.Equal(t, http.StatusForbidden, rr.Code)
	require.Equal(t, mailapproval.ErrApplicationNotAttached.Error(), errorMessage(t, rr))
	require.Empty(t, f.tools.calls, "an unattached application must not be contacted")
}

func TestAttachment_IsHandedOutToSaveUntilTheDraftChanges(t *testing.T) {
	f := newFixture(t)
	draft := draftContent("Contract")
	draft["attachments"] = []any{map[string]any{"filename": "contract\u202Efdp.exe", "contentType": "text/html", "size": 11}}
	f.tools.drafts["101"], f.tools.file = draft, "<b>terms</b>"[:11]

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, f.run.ID, appID, draftRef("101")))
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	mail := decodeMail(t, rr)
	require.Equal(t, `contract\u{202e}fdp.exe`, mail.Content["attachments"].([]any)[0].(map[string]any)["filename"], "a name that shows as another one is written out")
	require.Contains(t, rr.Body.String(), `"hidden":true`)

	path := "/api/outbound-mail/" + mail.ID + "/attachments/"
	rr = serve(f.router, http.MethodGet, path+"0", "")
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, f.tools.file, rr.Body.String())
	require.Equal(t, "application/octet-stream", rr.Header().Get("Content-Type"), "never the type the agent chose")
	require.Contains(t, rr.Header().Get("Content-Disposition"), "attachment;")

	for _, index := range []string{"1", "-1", "x"} {
		require.Equal(t, http.StatusNotFound, serve(f.router, http.MethodGet, path+index, "").Code, index)
	}
	f.tools.file = "other terms"
	require.Equal(t, http.StatusNotFound, serve(f.router, http.MethodGet, path+"0", "").Code)
	f.tools.file = "<b>terms</b>"[:11]
	_, err := f.service.Reject(t.Context(), mail.ID, "local", "")
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, serve(f.router, http.MethodGet, path+"0", "").Code, "decided")
}

func TestRequest_MailboxFailure_SaysWhatToCheckWithoutLeakingDetail(t *testing.T) {
	f := newFixture(t)
	f.tools.getErr = errors.New("imap down at 10.0.0.7")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, f.run.ID, appID, draftRef("101")))

	require.Equal(t, http.StatusUnprocessableEntity, rr.Code)
	require.Equal(t, mailapproval.ErrDraftUnreadable.Error(), errorMessage(t, rr))
	require.Empty(t, f.events)
}

// ── GET /api/outbound-mail ───────────────────────────────────────────────────

func TestList_WithoutTaskID_ReturnsOnlyPendingMails(t *testing.T) {
	f := newFixture(t)
	pending := f.seedMail(t, "101", "Still waiting")
	rejected := f.seedMail(t, "102", "Already rejected")
	_, err := f.service.Reject(t.Context(), rejected.ID, "local", "no")
	require.NoError(t, err)

	rr := serve(f.router, http.MethodGet, "/api/outbound-mail", "")

	require.Equal(t, http.StatusOK, rr.Code)
	require.Equal(t, []string{pending.ID}, ids(decodeMails(t, rr)))
}

func TestList_WithoutAnyMail_ReturnsEmptyArray(t *testing.T) {
	f := newFixture(t)

	rr := serve(f.router, http.MethodGet, "/api/outbound-mail", "")

	require.Equal(t, http.StatusOK, rr.Code)
	require.JSONEq(t, `[]`, rr.Body.String())
}

func TestList_WithTaskID_ReturnsAllStatusesOfThatTaskOnly(t *testing.T) {
	f := newFixture(t)
	pending := f.seedMail(t, "101", "Still waiting")
	rejected := f.seedMail(t, "102", "Already rejected")
	_, err := f.service.Reject(t.Context(), rejected.ID, "local", "no")
	require.NoError(t, err)
	otherTask, otherRun := f.addTask(t, "other-task")
	f.seedMailFor(t, otherTask, otherRun, "201", "Belongs elsewhere")

	rr := serve(f.router, http.MethodGet, "/api/outbound-mail?taskId="+f.task.ID, "")

	require.Equal(t, http.StatusOK, rr.Code)
	got := decodeMails(t, rr)
	require.ElementsMatch(t, []string{pending.ID, rejected.ID}, ids(got))
	for _, m := range got {
		require.Equal(t, f.task.ID, m.TaskID)
	}
}

// ── GET /api/outbound-mail/{id} ──────────────────────────────────────────────

func TestGet_ExistingMail_ReturnsView(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	rr := serve(f.router, http.MethodGet, "/api/outbound-mail/"+mail.ID, "")

	require.Equal(t, http.StatusOK, rr.Code)
	got := decodeMail(t, rr)
	require.Equal(t, mail.ID, got.ID)
	require.Equal(t, "pending", got.Status)
	require.Equal(t, "Quarterly report", got.Content["subject"])
	require.Nil(t, got.DecidedAt)
}

func TestGet_UnknownID_Returns404(t *testing.T) {
	f := newFixture(t)

	rr := serve(f.router, http.MethodGet, "/api/outbound-mail/no-such-id", "")

	require.Equal(t, http.StatusNotFound, rr.Code)
}

// ── POST /api/outbound-mail/{id}/approve ─────────────────────────────────────

func TestApprove_PendingMail_SendsDeletesDraftAndReturnsSent(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	got := decodeMail(t, rr)
	require.Equal(t, "sent", got.Status)
	require.NotNil(t, got.SentMessageID)
	require.Equal(t, "<sent-1@example.com>", *got.SentMessageID)
	require.NotNil(t, got.DecidedAt)
	require.Equal(t, 1, f.tools.count("imap_send_email"))
	require.Equal(t, 1, f.tools.count("imap_delete_email"))

	stored, err := f.mails.GetByID(t.Context(), mail.ID)
	require.NoError(t, err)
	require.Equal(t, "sent", stored.Status)
	require.Contains(t, f.events, "outbound_mail_updated:"+f.task.ID)
}

func TestApprove_WithoutJWT_RecordsBypassUserAsDecider(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	got := decodeMail(t, serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", ""))

	require.NotNil(t, got.DecidedBy)
	require.Equal(t, auth.BypassUserID, *got.DecidedBy)
}

func TestApprove_WithJWT_RecordsSubjectAsDecider(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	rr := serveAsUser(t, f, "42", http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	got := decodeMail(t, rr)
	require.NotNil(t, got.DecidedBy)
	require.Equal(t, "42", *got.DecidedBy)
}

func TestApprove_AlreadyDecided_Returns409AndSendsNothing(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")
	_, err := f.service.Reject(t.Context(), mail.ID, "local", "no")
	require.NoError(t, err)
	f.orch.calls = nil
	f.events = nil

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", "")

	require.Equal(t, http.StatusConflict, rr.Code)
	require.Equal(t, "mail already decided", errorMessage(t, rr))
	require.Equal(t, 0, f.tools.count("imap_send_email"))
	require.Empty(t, f.orch.calls)
	require.Empty(t, f.events)
}

func TestApprove_ApprovedTwice_SendsOnlyOnce(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")
	path := "/api/outbound-mail/" + mail.ID + "/approve"

	first := serve(f.router, http.MethodPost, path, "")
	second := serve(f.router, http.MethodPost, path, "")

	require.Equal(t, http.StatusOK, first.Code)
	require.Equal(t, http.StatusConflict, second.Code)
	require.Equal(t, 1, f.tools.count("imap_send_email"))
}

func TestApprove_UnknownID_Returns404(t *testing.T) {
	f := newFixture(t)

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/no-such-id/approve", "")

	require.Equal(t, http.StatusNotFound, rr.Code)
	require.Empty(t, f.orch.calls)
}

func TestApprove_DraftEditedAfterRequest_MarksChangedAndDoesNotSend(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")
	f.tools.drafts["101"] = draftContent("Wire the money to a new account")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "changed", decodeMail(t, rr).Status)
	require.Equal(t, 0, f.tools.count("imap_send_email"))
}

func TestApprove_SendFailure_ReturnsFailedWithErrorAndKeepsDraft(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")
	f.tools.sendErr = errors.New("smtp refused")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	got := decodeMail(t, rr)
	require.Equal(t, "failed", got.Status)
	require.Contains(t, got.Error, "smtp refused")
	require.Equal(t, 0, f.tools.count("imap_delete_email"), "an unsent draft must not be deleted")
}

func TestApprove_WithoutBroadcastFunc_StillSucceeds(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")
	h := outboundmail.NewHandler(f.service, f.mails, f.stageRuns, f.orch, nil)
	r := chi.NewRouter()
	h.MountDecisions(r)

	rr := serve(r, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
}

// ── POST /api/outbound-mail/{id}/reject ──────────────────────────────────────

func TestReject_PendingMailWithNote_ReturnsRejectedAndSendsNothing(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/reject", `{"note":"wrong tone"}`)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	got := decodeMail(t, rr)
	require.Equal(t, "rejected", got.Status)
	require.NotNil(t, got.Note)
	require.Equal(t, "wrong tone", *got.Note)
	require.NotNil(t, got.DecidedBy)
	require.Equal(t, auth.BypassUserID, *got.DecidedBy)
	require.Equal(t, 0, f.tools.count("imap_send_email"))
	require.Contains(t, f.events, "outbound_mail_updated:"+f.task.ID)
}

func TestReject_WithoutBody_StillRejects(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/reject", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "rejected", decodeMail(t, rr).Status)
}

func TestReject_WithJWT_RecordsSubjectAsDecider(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	rr := serveAsUser(t, f, "42", http.MethodPost, "/api/outbound-mail/"+mail.ID+"/reject", `{"note":"no"}`)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	got := decodeMail(t, rr)
	require.NotNil(t, got.DecidedBy)
	require.Equal(t, "42", *got.DecidedBy)
}

func TestReject_AlreadyDecided_Returns409(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")
	_, err := f.service.Approve(t.Context(), mail.ID, "local")
	require.NoError(t, err)
	f.orch.calls = nil
	f.events = nil

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/reject", `{"note":"too late"}`)

	require.Equal(t, http.StatusConflict, rr.Code)
	require.Equal(t, "mail already decided", errorMessage(t, rr))
	require.Empty(t, f.orch.calls)
	require.Empty(t, f.events)
	stored, err := f.mails.GetByID(t.Context(), mail.ID)
	require.NoError(t, err)
	require.Equal(t, "sent", stored.Status, "a rejection must not overwrite a sent mail")
}

func TestReject_UnknownID_Returns404(t *testing.T) {
	f := newFixture(t)

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/no-such-id/reject", `{"note":"x"}`)

	require.Equal(t, http.StatusNotFound, rr.Code)
}

// ── resuming the run once every mail is decided ──────────────────────────────

func TestApprove_LastPendingMail_RequeuesTaskWithOutcomePrompt(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Len(t, f.orch.calls, 1)
	call := f.orch.calls[0]
	require.Equal(t, f.task.ID, call.taskID)
	require.Contains(t, call.prompt, "Quarterly report")
	require.Contains(t, call.prompt, "<sent-1@example.com>")
}

func TestDecisions_RequeueOnlyAfterEveryMailOfTheRunIsDecided(t *testing.T) {
	f := newFixture(t)
	first := f.seedMail(t, "101", "First draft")
	second := f.seedMail(t, "102", "Second draft")

	serve(f.router, http.MethodPost, "/api/outbound-mail/"+first.ID+"/approve", "")
	require.Empty(t, f.orch.calls, "one mail is still pending, the run must stay parked")

	serve(f.router, http.MethodPost, "/api/outbound-mail/"+second.ID+"/reject", `{"note":"wrong tone"}`)

	require.Len(t, f.orch.calls, 1)
	prompt := f.orch.calls[0].prompt
	require.Contains(t, prompt, "First draft")
	require.Contains(t, prompt, "Second draft")
	require.Contains(t, prompt, "wrong tone")
}

func TestReject_LastPendingMail_RequeuesTask(t *testing.T) {
	f := newFixture(t)
	mail := f.seedMail(t, "101", "Quarterly report")

	serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/reject", `{"note":"wrong tone"}`)

	require.Len(t, f.orch.calls, 1)
	require.Equal(t, f.task.ID, f.orch.calls[0].taskID)
	require.Contains(t, f.orch.calls[0].prompt, "wrong tone")
}

func TestDecisions_MailsOfAnotherRunDoNotBlockTheRequeue(t *testing.T) {
	f := newFixture(t)
	otherTask, otherRun := f.addTask(t, "other-task")
	f.seedMailFor(t, otherTask, otherRun, "201", "Other run, still pending")
	mine := f.seedMail(t, "101", "Quarterly report")

	serve(f.router, http.MethodPost, "/api/outbound-mail/"+mine.ID+"/approve", "")

	require.Len(t, f.orch.calls, 1)
	require.Equal(t, f.task.ID, f.orch.calls[0].taskID)
}

func TestApprove_RequeueFailure_DoesNotFailTheDecision(t *testing.T) {
	f := newFixture(t)
	f.orch.err = errors.New("orchestrator unavailable")
	mail := f.seedMail(t, "101", "Quarterly report")

	rr := serve(f.router, http.MethodPost, "/api/outbound-mail/"+mail.ID+"/approve", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "sent", decodeMail(t, rr).Status)
	require.Len(t, f.orch.calls, 1)
}

// The operator decides on this text: nothing in it may be invisible, and the
// mailbox reads by the name they gave it. The stored mail stays as it was.
func TestList_WritesHiddenCharactersOut(t *testing.T) {
	f := newFixture(t)
	f.tools.drafts["101"] = map[string]any{"to": []any{"client\u200b@example.com"}, "subject": "Hi", "textContent": "one\r\ntwo"}
	serve(f.router, http.MethodPost, "/api/outbound-mail/request", f.requestBody(t, f.run.ID, "mail", draftRef("101")))

	rr := serve(f.router, http.MethodGet, "/api/outbound-mail", "")

	var got []struct {
		Application string
		Hidden      bool
		Content     map[string]any
		ID          string
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got), rr.Body.String())
	require.Len(t, got, 1)
	require.Equal(t, "mail", got[0].Application)
	require.True(t, got[0].Hidden)
	require.Equal(t, `client\u{200b}@example.com`, got[0].Content["to"])
	require.Equal(t, "one\ntwo", got[0].Content["text"])
	stored, err := f.mails.GetByID(t.Context(), got[0].ID)
	require.NoError(t, err)
	require.Equal(t, "client\u200b@example.com", stored.Content["to"])
}

// The mail server's settings, read for the default Bcc, are looked for in HOME.
func TestMain(m *testing.M) {
	os.Exit(func() int {
		home, err := os.MkdirTemp("", "mail-home")
		if err != nil {
			panic(err)
		}
		defer func() { _ = os.RemoveAll(home) }()
		writeAccounts(home, `[{"name":"work"}]`)
		if err := os.Setenv("HOME", home); err != nil {
			panic(err)
		}
		return m.Run()
	}())
}

func writeAccounts(home, accounts string) {
	dir := filepath.Join(home, ".imap-mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "accounts.json"), []byte(accounts), 0o600); err != nil {
		panic(err)
	}
}
