package mailapproval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
)

const (
	testTaskID = "task-1"
	testRunID  = "run-1"
	testAppID  = "mail-app"

	toolGet    = "imap_get_email"
	toolSend   = "imap_send_email"
	toolDelete = "imap_delete_email"
	toolReply  = "imap_reply_to_email"
	toolFind   = "imap_find_email_by_message_id"
	toolFile   = "imap_download_attachment"
)

var (
	errBoom     = errors.New("boom")
	errNotFound = errors.New("not found")
)

func ptr[T any](v T) *T { return &v }

// ── fakes ────────────────────────────────────────────────────────────────────

type fakeMailRepo struct {
	rows    []*ent.OutboundMail
	nextID  int
	listErr error
}

func (r *fakeMailRepo) find(id string) *ent.OutboundMail {
	for _, row := range r.rows {
		if row.ID == id {
			return row
		}
	}
	return nil
}

func clone(m *ent.OutboundMail) *ent.OutboundMail {
	c := *m
	return &c
}

// seed stores a row as-is; an empty ID gets a generated one.
func (r *fakeMailRepo) seed(m ent.OutboundMail) *ent.OutboundMail {
	if m.ID == "" {
		r.nextID++
		m.ID = fmt.Sprintf("mail-%d", r.nextID)
	}
	if m.StageRunID == "" {
		m.StageRunID = testRunID
	}
	if m.TaskID == "" {
		m.TaskID = testTaskID
	}
	if m.RequestedAt.IsZero() {
		m.RequestedAt = time.Now()
	}
	r.rows = append(r.rows, &m)
	return &m
}

func (r *fakeMailRepo) Create(_ context.Context, in repo.CreateOutboundMailInput) (*ent.OutboundMail, error) {
	for _, row := range r.rows {
		if row.IdempotencyKey == in.IdempotencyKey {
			return nil, errors.New("duplicate idempotency key")
		}
	}
	row := r.seed(ent.OutboundMail{
		TaskID:         in.TaskID,
		StageRunID:     in.StageRunID,
		ResourceID:     in.ResourceID,
		DraftRef:       in.DraftRef,
		Status:         StatusPending,
		Content:        in.Content,
		ContentHash:    in.ContentHash,
		HasAttachments: in.HasAttachments,
		IdempotencyKey: in.IdempotencyKey,
	})
	return clone(row), nil
}

func (r *fakeMailRepo) GetByID(_ context.Context, id string) (*ent.OutboundMail, error) {
	if row := r.find(id); row != nil {
		return clone(row), nil
	}
	return nil, errNotFound
}

func (r *fakeMailRepo) GetByIdempotencyKey(_ context.Context, key string) (*ent.OutboundMail, error) {
	for _, row := range r.rows {
		if row.IdempotencyKey == key {
			return clone(row), nil
		}
	}
	return nil, errNotFound
}

func (r *fakeMailRepo) ListByStageRun(_ context.Context, stageRunID string) ([]*ent.OutboundMail, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	var out []*ent.OutboundMail
	for _, row := range r.rows {
		if row.StageRunID == stageRunID {
			out = append(out, clone(row))
		}
	}
	return out, nil
}

func (r *fakeMailRepo) ListByTask(_ context.Context, taskID string) ([]*ent.OutboundMail, error) {
	var out []*ent.OutboundMail
	for _, row := range r.rows {
		if row.TaskID == taskID {
			out = append(out, clone(row))
		}
	}
	return out, nil
}

func (r *fakeMailRepo) ListPending(_ context.Context) ([]*ent.OutboundMail, error) {
	var out []*ent.OutboundMail
	for _, row := range r.rows {
		if row.Status == StatusPending {
			out = append(out, clone(row))
		}
	}
	return out, nil
}

func (r *fakeMailRepo) ClaimPending(_ context.Context, id, newStatus, decidedBy string) (bool, error) {
	row := r.find(id)
	if row == nil || row.Status != StatusPending {
		return false, nil
	}
	row.Status = newStatus
	row.DecidedBy = &decidedBy
	return true, nil
}

func (r *fakeMailRepo) Update(_ context.Context, id string, in repo.UpdateOutboundMailInput) (*ent.OutboundMail, error) {
	row := r.find(id)
	if row == nil {
		return nil, errNotFound
	}
	if in.Status != nil {
		row.Status = *in.Status
	}
	if in.Content != nil {
		row.Content = in.Content
	}
	if in.ContentHash != nil {
		row.ContentHash = *in.ContentHash
	}
	if in.DecidedBy != nil {
		row.DecidedBy = in.DecidedBy
	}
	if in.Note != nil {
		row.Note = in.Note
	}
	if in.SentMessageID != nil {
		row.SentMessageID = in.SentMessageID
	}
	if in.Error != nil {
		row.Error = *in.Error
	}
	return clone(row), nil
}

type fakeTaskRepo struct {
	repo.TaskRepo
	task *ent.Task
	err  error
}

func (r *fakeTaskRepo) GetByID(_ context.Context, _ string) (*ent.Task, error) {
	return r.task, r.err
}

type fakeAppRepo struct {
	repo.MCPApplicationRepo
	projects []string
	err      error
}

func (r *fakeAppRepo) GetByResourceID(_ context.Context, resourceID string) (*ent.MCPApplication, error) {
	if r.err != nil {
		return nil, r.err
	}
	if resourceID != testAppID {
		return nil, &ent.NotFoundError{}
	}
	// Command matches no mcpapps preset, so no isolated home is created.
	return &ent.MCPApplication{ResourceID: resourceID, ServerName: "mail", AllowedProjects: r.projects, Entry: []byte(`{"type":"stdio","command":"fake-mail-server"}`)}, nil
}

type fakeSecretRepo struct {
	repo.ApplicationSecretRepo
	err error
}

var testSecrets = map[string]string{"IMAP_PASSWORD": "s3cret"}

func (r *fakeSecretRepo) Values(_ context.Context, _ string) (map[string]string, error) {
	return testSecrets, r.err
}

type fakeAuditRepo struct {
	repo.AuditEventRepo
	actions []string
}

func (r *fakeAuditRepo) RecordTaskAudit(_ context.Context, _ string, _ *string, action, _ string, _ map[string]any) error {
	r.actions = append(r.actions, action)
	return nil
}

type toolCall struct {
	tool string
	args map[string]any
}

type fakeToolCaller struct {
	draft    map[string]any // returned by imap_get_email; may be swapped between calls
	original map[string]any // the mail in INBOX the draft answers
	files    map[string]string
	newer    bool // 2.4.0: a reply takes cc
	env      map[string]string
	opened   int
	sendResp json.RawMessage
	errs     map[string]error
	calls    []toolCall
}

func (f *fakeToolCaller) Open(_ context.Context, _ mcpapps.ServerEntry, env map[string]string) (ToolSession, error) {
	f.env = env
	f.opened++
	return f, nil
}

func (f *fakeToolCaller) Close() { f.opened-- }

func (f *fakeToolCaller) Takes(_ context.Context, tool, param string) (bool, error) {
	return f.newer && tool == toolReply && param == "cc", nil
}

func (f *fakeToolCaller) Call(_ context.Context, tool string, args map[string]any) (json.RawMessage, error) {
	f.calls = append(f.calls, toolCall{tool: tool, args: args})
	if err := f.errs[tool]; err != nil {
		return nil, err
	}
	switch tool {
	case toolGet:
		if args["folder"] == "INBOX" {
			return json.Marshal(serverEmail(f.original))
		}
		return json.Marshal(serverEmail(f.draft))
	case toolFind:
		return json.Marshal(map[string]any{"found": f.original != nil, "folder": "INBOX", "uid": 7})
	case toolFile:
		return json.RawMessage(`{"saved":true}`), os.WriteFile(args["savePath"].(string), []byte(f.files[args["filename"].(string)]), 0o600)
	case toolSend, toolReply:
		return f.sendResp, nil
	case toolDelete:
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected tool %q", tool)
}

func (f *fakeToolCaller) names() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, c.tool)
	}
	return out
}

func (f *fakeToolCaller) count(tool string) int {
	n := 0
	for _, c := range f.calls {
		if c.tool == tool {
			n++
		}
	}
	return n
}

// serverEmail wraps a draft the way imap-mcp-server 2.0.0 answers imap_get_email:
// under "email", the body as textContent, cc and bcc only among the headers.
func serverEmail(draft map[string]any) map[string]any {
	email := map[string]any{"uid": 42, "flags": []string{`\Draft`}, "attachments": []any{}, "headers": map[string]any{}}
	for k, v := range draft {
		switch k {
		case "body":
			email["textContent"] = v
		case "cc", "bcc", "reply-to":
			email["headers"].(map[string]any)[k] = v
		default:
			email[k] = v
		}
	}
	return map[string]any{"email": email}
}

// ── fixture ──────────────────────────────────────────────────────────────────

type fixture struct {
	svc   *Service
	mails *fakeMailRepo
	tasks *fakeTaskRepo
	apps  *fakeAppRepo
	secs  *fakeSecretRepo
	tools *fakeToolCaller
	audit *fakeAuditRepo
}

func sampleDraft() map[string]any {
	return map[string]any{
		"from":    "me@example.com",
		"to":      []any{"alice@example.com"},
		"subject": "Quarterly report",
		"body":    "Please find the numbers below.",
	}
}

func sampleDraftRef() map[string]any {
	return map[string]any{"account": "work", "uid": 42, "folder": "Drafts"}
}

func newFixture() *fixture {
	f := &fixture{
		mails: &fakeMailRepo{},
		tasks: &fakeTaskRepo{task: &ent.Task{ID: testTaskID, Applications: []string{testAppID}}},
		apps:  &fakeAppRepo{},
		secs:  &fakeSecretRepo{},
		tools: &fakeToolCaller{
			draft:    sampleDraft(),
			sendResp: json.RawMessage(`{"messageId":"<sent-1@example.com>"}`),
			errs:     map[string]error{},
		},
		audit: &fakeAuditRepo{},
	}
	f.svc = New(Deps{
		Mails:   f.mails,
		Apps:    f.apps,
		Secrets: f.secs,
		Tasks:   f.tasks,
		Audit:   f.audit,
		Open:    f.tools.Open,
	})
	return f
}

func (f *fixture) requestPending(t *testing.T) *ent.OutboundMail {
	t.Helper()
	row, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())
	require.NoError(t, err)
	require.Equal(t, StatusPending, row.Status)
	return row
}

func (f *fixture) status(t *testing.T, id string) string {
	t.Helper()
	row := f.mails.find(id)
	require.NotNil(t, row)
	return row.Status
}

// ── RequestSend ──────────────────────────────────────────────────────────────

func TestRequestSend_CreatesPendingRowFromFetchedDraft(t *testing.T) {
	f := newFixture()

	row, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())

	require.NoError(t, err)
	require.Equal(t, StatusPending, row.Status)
	require.Equal(t, testTaskID, row.TaskID)
	require.Equal(t, testRunID, row.StageRunID)
	require.Equal(t, testAppID, row.ResourceID)
	require.Equal(t, sampleDraftRef(), row.DraftRef)
	require.Equal(t, "Quarterly report", row.Content["subject"])
	require.Equal(t, "me@example.com", row.Content["from"])
	require.False(t, row.HasAttachments)
	require.Equal(t, ContentHash(row.Content), row.ContentHash)
	require.Equal(t, IdempotencyKey(testRunID, sampleDraftRef()), row.IdempotencyKey)
	require.Len(t, f.mails.rows, 1)

	require.Equal(t, []string{toolGet}, f.tools.names())
	require.Equal(t, map[string]any{"bodyFormat": "html", "maxContentLength": maxBodyChars, "includeAttachmentText": false, "includeHeaders": true,
		"accountName": "work", "uid": 42, "folder": "Drafts"}, f.tools.calls[0].args)
	require.Equal(t, testSecrets["IMAP_PASSWORD"], f.tools.env["IMAP_PASSWORD"])
	require.NoDirExists(t, f.tools.env["IMAP_DOWNLOAD_DIR"])
	require.Zero(t, f.tools.opened, "the mail server is stopped again")
	require.Equal(t, []string{"mail_send_requested"}, f.audit.actions)
}

func TestRequestSend_ReturnsExistingRowForSameRunAndDraft(t *testing.T) {
	f := newFixture()
	first := f.requestPending(t)

	second, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())

	require.NoError(t, err)
	require.Equal(t, first.ID, second.ID)
	require.Len(t, f.mails.rows, 1)
	require.Equal(t, 1, f.tools.count(toolGet), "idempotent hit must not re-fetch the draft")
}

func TestRequestSend_DifferentRunOrDraftCreatesNewRow(t *testing.T) {
	f := newFixture()
	first := f.requestPending(t)

	otherRun, err := f.svc.RequestSend(t.Context(), testTaskID, "run-2", testAppID, sampleDraftRef())
	require.NoError(t, err)
	otherDraft, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, map[string]any{"account": "work", "uid": 43, "folder": "Drafts"})
	require.NoError(t, err)

	require.NotEqual(t, first.ID, otherRun.ID)
	require.NotEqual(t, first.ID, otherDraft.ID)
	require.Len(t, f.mails.rows, 3)
}

func TestRequestSend_EmptyAttachmentListIsNoAttachment(t *testing.T) {
	f := newFixture()
	draft := sampleDraft()
	draft["attachments"] = []any{}
	f.tools.draft = draft

	row, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())

	require.NoError(t, err)
	require.False(t, row.HasAttachments)
}

func TestRequestSend_RejectsApplicationNotAttachedToTask(t *testing.T) {
	for name, applications := range map[string][]string{
		"other application only": {"other-app"},
		"no applications":        nil,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			f.tasks.task.Applications = applications

			row, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())

			require.ErrorIs(t, err, ErrApplicationNotAttached)
			require.Nil(t, row)
			require.Empty(t, f.tools.calls, "an unattached application must never be contacted")
			require.Empty(t, f.mails.rows)
		})
	}
}

func TestRequestSend_DependencyFailuresCreateNoRow(t *testing.T) {
	cases := map[string]func(f *fixture){
		"task lookup":   func(f *fixture) { f.tasks.task, f.tasks.err = nil, errBoom },
		"app lookup":    func(f *fixture) { f.apps.err = errBoom },
		"secret lookup": func(f *fixture) { f.secs.err = errBoom },
		"draft fetch":   func(f *fixture) { f.tools.errs[toolGet] = errBoom },
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			breakIt(f)

			row, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())

			require.ErrorIs(t, err, errBoom)
			require.NotErrorIs(t, err, ErrApplicationNotAttached)
			require.Equal(t, name == "draft fetch", errors.Is(err, ErrDraftUnreadable))
			require.Nil(t, row)
			require.Empty(t, f.mails.rows)
		})
	}
}

// ── Approve ──────────────────────────────────────────────────────────────────

func TestApprove_SendsDeletesDraftAndMarksSent(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)

	row, err := f.svc.Approve(t.Context(), pending.ID, "user-1")

	require.NoError(t, err)
	require.Equal(t, StatusSent, row.Status)
	require.Equal(t, "<sent-1@example.com>", *row.SentMessageID)
	require.Equal(t, "user-1", *row.DecidedBy)
	require.Equal(t, []string{toolGet, toolGet, toolSend, toolDelete}, f.tools.names())

	require.Equal(t, map[string]any{
		"accountName": "work",
		"to":          "alice@example.com",
		"subject":     "Quarterly report",
		"text":        "Please find the numbers below.",
	}, f.tools.calls[2].args, "only the whitelisted send fields are forwarded")
	require.Equal(t, map[string]any{"accountName": "work", "uid": 42, "folder": "Drafts"}, f.tools.calls[3].args)
	require.Equal(t, []string{"mail_send_requested", "mail_sent"}, f.audit.actions)
}

func TestApprove_DraftChangedAfterRequestIsNotSent(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)
	switched := sampleDraft()
	switched["to"] = []any{"attacker@evil.example"}
	f.tools.draft = switched

	row, err := f.svc.Approve(t.Context(), pending.ID, "user-1")

	require.NoError(t, err)
	require.Equal(t, StatusChanged, row.Status)
	require.Equal(t, "user-1", *row.DecidedBy)
	require.Equal(t, []string{toolGet, toolGet}, f.tools.names(), "no send, no delete")
	require.NotContains(t, f.audit.actions, "mail_sent")

	prompt, err := f.svc.BuildResumePrompt(t.Context(), testRunID)
	require.NoError(t, err)
	require.Contains(t, prompt, "draft changed after approval")
}

func TestApprove_RefusesNonPendingRows(t *testing.T) {
	for _, status := range []string{StatusApproved, StatusSent, StatusRejected, StatusFailed, StatusExpired, StatusChanged} {
		t.Run(status, func(t *testing.T) {
			f := newFixture()
			row := f.mails.seed(ent.OutboundMail{Status: status, ResourceID: testAppID, DraftRef: sampleDraftRef()})

			got, err := f.svc.Approve(t.Context(), row.ID, "user-1")

			require.ErrorIs(t, err, ErrAlreadyDecided)
			require.Nil(t, got)
			require.Empty(t, f.tools.calls)
			require.Equal(t, status, f.status(t, row.ID))
		})
	}
}

func TestApprove_UnknownMailIsAnError(t *testing.T) {
	f := newFixture()

	_, err := f.svc.Approve(t.Context(), "missing", "user-1")

	require.ErrorIs(t, err, errNotFound)
	require.Empty(t, f.tools.calls)
}

func TestApprove_RefetchFailureMarksFailedWithoutSending(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)
	f.tools.errs[toolGet] = errBoom

	row, err := f.svc.Approve(t.Context(), pending.ID, "user-1")

	require.NoError(t, err)
	require.Equal(t, StatusFailed, row.Status)
	require.Contains(t, row.Error, "re-fetch draft")
	require.Contains(t, row.Error, "boom")
	require.Zero(t, f.tools.count(toolSend))
	require.Contains(t, f.audit.actions, "mail_send_failed")
}

func TestApprove_SendFailureMarksFailedAndKeepsDraft(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)
	f.tools.errs[toolSend] = errBoom

	row, err := f.svc.Approve(t.Context(), pending.ID, "user-1")

	require.NoError(t, err)
	require.Equal(t, StatusFailed, row.Status)
	require.Contains(t, row.Error, "send:")
	require.Contains(t, row.Error, "boom")
	require.Zero(t, f.tools.count(toolDelete), "a draft that was not sent must not be deleted")
	require.Contains(t, f.audit.actions, "mail_send_failed")
}

func TestApprove_DraftDeletionFailureStillMarksSent(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)
	f.tools.errs[toolDelete] = errBoom

	row, err := f.svc.Approve(t.Context(), pending.ID, "user-1")

	require.NoError(t, err)
	require.Equal(t, StatusSent, row.Status)
}

// ── Reject ───────────────────────────────────────────────────────────────────

func TestReject_MarksRejectedWithNote(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)

	row, err := f.svc.Reject(t.Context(), pending.ID, "user-1", "wrong recipient")

	require.NoError(t, err)
	require.Equal(t, StatusRejected, row.Status)
	require.Equal(t, "wrong recipient", *row.Note)
	require.Equal(t, "user-1", *row.DecidedBy)
	require.Equal(t, []string{toolGet}, f.tools.names(), "reject never touches the mailbox again")
	require.Equal(t, []string{"mail_send_requested", "mail_rejected"}, f.audit.actions)
}

func TestReject_RefusesNonPendingRows(t *testing.T) {
	for _, status := range []string{StatusApproved, StatusSent, StatusRejected, StatusFailed, StatusExpired, StatusChanged} {
		t.Run(status, func(t *testing.T) {
			f := newFixture()
			row := f.mails.seed(ent.OutboundMail{Status: status})

			got, err := f.svc.Reject(t.Context(), row.ID, "user-1", "no")

			require.ErrorIs(t, err, ErrAlreadyDecided)
			require.Nil(t, got)
			require.Equal(t, status, f.status(t, row.ID))
			require.Nil(t, f.mails.find(row.ID).Note)
		})
	}
}

func TestReject_UnknownMailIsAnError(t *testing.T) {
	f := newFixture()

	_, err := f.svc.Reject(t.Context(), "missing", "user-1", "")

	require.ErrorIs(t, err, errNotFound)
}

// ── ExpirePending / AllDecided / RequestedAtForRun ───────────────────────────

func TestExpirePending_ExpiresOnlyPendingRowsOfThatRun(t *testing.T) {
	f := newFixture()
	p1 := f.mails.seed(ent.OutboundMail{Status: StatusPending})
	sent := f.mails.seed(ent.OutboundMail{Status: StatusSent})
	p2 := f.mails.seed(ent.OutboundMail{Status: StatusPending})
	otherRun := f.mails.seed(ent.OutboundMail{Status: StatusPending, StageRunID: "run-2"})

	n, err := f.svc.ExpirePending(t.Context(), testRunID)

	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, StatusExpired, f.status(t, p1.ID))
	require.Equal(t, StatusExpired, f.status(t, p2.ID))
	require.Equal(t, StatusSent, f.status(t, sent.ID))
	require.Equal(t, StatusPending, f.status(t, otherRun.ID))
	require.Equal(t, []string{"mail_expired", "mail_expired"}, f.audit.actions)
}

func TestExpirePending_NothingPendingReturnsZero(t *testing.T) {
	f := newFixture()
	f.mails.seed(ent.OutboundMail{Status: StatusSent})

	n, err := f.svc.ExpirePending(t.Context(), testRunID)

	require.NoError(t, err)
	require.Zero(t, n)
	require.Empty(t, f.audit.actions)
}

func TestAllDecided(t *testing.T) {
	cases := []struct {
		name     string
		statuses []string
		want     bool
	}{
		{"no rows", nil, true},
		{"all terminal", []string{StatusSent, StatusRejected, StatusFailed, StatusExpired, StatusChanged}, true},
		{"one pending", []string{StatusSent, StatusPending}, false},
		{"approved is still in flight", []string{StatusApproved}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			for _, s := range tc.statuses {
				f.mails.seed(ent.OutboundMail{Status: s})
			}

			got, err := f.svc.AllDecided(t.Context(), testRunID)

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestAllDecided_IgnoresOtherRuns(t *testing.T) {
	f := newFixture()
	f.mails.seed(ent.OutboundMail{Status: StatusSent})
	f.mails.seed(ent.OutboundMail{Status: StatusPending, StageRunID: "run-2"})

	got, err := f.svc.AllDecided(t.Context(), testRunID)

	require.NoError(t, err)
	require.True(t, got)
}

func TestRequestedAtForRun_ReturnsEarliestPendingOnly(t *testing.T) {
	f := newFixture()
	now := time.Now()
	oldest := now.Add(-3 * time.Hour)
	f.mails.seed(ent.OutboundMail{Status: StatusPending, RequestedAt: now.Add(-1 * time.Hour)})
	f.mails.seed(ent.OutboundMail{Status: StatusPending, RequestedAt: oldest})
	f.mails.seed(ent.OutboundMail{Status: StatusSent, RequestedAt: now.Add(-9 * time.Hour)})

	got, found, err := f.svc.RequestedAtForRun(t.Context(), testRunID)

	require.NoError(t, err)
	require.True(t, found)
	require.True(t, oldest.Equal(got))
}

func TestRequestedAtForRun_NoPendingRowsIsNotFound(t *testing.T) {
	f := newFixture()
	f.mails.seed(ent.OutboundMail{Status: StatusSent})

	_, found, err := f.svc.RequestedAtForRun(t.Context(), testRunID)

	require.NoError(t, err)
	require.False(t, found)
}

func TestRepoListFailurePropagates(t *testing.T) {
	calls := map[string]func(f *fixture) error{
		"ExpirePending": func(f *fixture) error { _, err := f.svc.ExpirePending(t.Context(), testRunID); return err },
		"AllDecided":    func(f *fixture) error { _, err := f.svc.AllDecided(t.Context(), testRunID); return err },
		"BuildResumePrompt": func(f *fixture) error {
			_, err := f.svc.BuildResumePrompt(t.Context(), testRunID)
			return err
		},
		"SweepTimedOut": func(f *fixture) error {
			_, _, err := f.svc.SweepTimedOut(t.Context(), testRunID, time.Hour)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			f.mails.listErr = errBoom

			require.ErrorIs(t, call(f), errBoom)
		})
	}
}

// ── BuildResumePrompt ────────────────────────────────────────────────────────

func TestBuildResumePrompt(t *testing.T) {
	cases := []struct {
		name string
		row  ent.OutboundMail
		want string
	}{
		{"sent with message id", ent.OutboundMail{Status: StatusSent, SentMessageID: ptr("<m1@x>")},
			"Mail approval results:\n- ✓ sent (Hello) Message-ID: <m1@x>\n"},
		{"sent without message id", ent.OutboundMail{Status: StatusSent},
			"Mail approval results:\n- ✓ sent (Hello)\n"},
		{"rejected with note", ent.OutboundMail{Status: StatusRejected, Note: ptr("too formal")},
			"Mail approval results:\n- ✗ rejected (Hello) — too formal\n"},
		{"rejected with empty note", ent.OutboundMail{Status: StatusRejected, Note: ptr("")},
			"Mail approval results:\n- ✗ rejected (Hello)\n"},
		{"changed", ent.OutboundMail{Status: StatusChanged},
			"Mail approval results:\n- ⚠ not sent — draft changed after approval (Hello)\n"},
		{"failed", ent.OutboundMail{Status: StatusFailed, Error: "send: smtp down"},
			"Mail approval results:\n- ⚠ send failed (Hello): send: smtp down\n"},
		{"expired", ent.OutboundMail{Status: StatusExpired},
			"Mail approval results:\n- ⏱ not approved in time (Hello)\n"},
		{"still pending", ent.OutboundMail{Status: StatusPending},
			"Mail approval results:\n- ? pending (Hello)\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			tc.row.Content = map[string]any{"subject": "Hello"}
			f.mails.seed(tc.row)

			got, err := f.svc.BuildResumePrompt(t.Context(), testRunID)

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestBuildResumePrompt_NoRows(t *testing.T) {
	f := newFixture()

	got, err := f.svc.BuildResumePrompt(t.Context(), testRunID)

	require.NoError(t, err)
	require.Equal(t, "No outbound mail requests.", got)
}

func TestBuildResumePrompt_ListsEveryRowInOrder(t *testing.T) {
	f := newFixture()
	f.mails.seed(ent.OutboundMail{Status: StatusSent, Content: map[string]any{"subject": "A"}})
	f.mails.seed(ent.OutboundMail{Status: StatusExpired, Content: map[string]any{"subject": "B"}})

	got, err := f.svc.BuildResumePrompt(t.Context(), testRunID)

	require.NoError(t, err)
	require.Equal(t, "Mail approval results:\n- ✓ sent (A)\n- ⏱ not approved in time (B)\n", got)
}

// ── SweepTimedOut ────────────────────────────────────────────────────────────

func TestSweepTimedOut(t *testing.T) {
	const timeout = time.Hour
	old := time.Now().Add(-2 * timeout)
	young := time.Now().Add(-timeout / 2)

	cases := []struct {
		name         string
		rows         []ent.OutboundMail
		wantDone     bool
		wantPrompt   string
		wantStatuses []string
	}{
		{
			name:         "pending younger than timeout keeps waiting",
			rows:         []ent.OutboundMail{{Status: StatusPending, RequestedAt: young}},
			wantDone:     false,
			wantStatuses: []string{StatusPending},
		},
		{
			name:         "oldest pending past timeout expires and resumes",
			rows:         []ent.OutboundMail{{Status: StatusPending, RequestedAt: old, Content: map[string]any{"subject": "A"}}},
			wantDone:     true,
			wantPrompt:   "Mail approval results:\n- ⏱ not approved in time (A)\n",
			wantStatuses: []string{StatusExpired},
		},
		{
			name: "timeout is anchored on the oldest pending, not the newest",
			rows: []ent.OutboundMail{
				{Status: StatusPending, RequestedAt: old, Content: map[string]any{"subject": "A"}},
				{Status: StatusPending, RequestedAt: young, Content: map[string]any{"subject": "B"}},
			},
			wantDone:     true,
			wantPrompt:   "Mail approval results:\n- ⏱ not approved in time (A)\n- ⏱ not approved in time (B)\n",
			wantStatuses: []string{StatusExpired, StatusExpired},
		},
		{
			name:         "everything already decided resumes without expiring",
			rows:         []ent.OutboundMail{{Status: StatusSent, Content: map[string]any{"subject": "A"}}},
			wantDone:     true,
			wantPrompt:   "Mail approval results:\n- ✓ sent (A)\n",
			wantStatuses: []string{StatusSent},
		},
		{
			name:         "no rows is not a mail run — skipped",
			wantDone:     false,
			wantPrompt:   "",
			wantStatuses: nil,
		},
		{
			name:         "approved send in flight blocks the resume",
			rows:         []ent.OutboundMail{{Status: StatusApproved, RequestedAt: old}},
			wantDone:     false,
			wantStatuses: []string{StatusApproved},
		},
		{
			name: "expiring a pending row does not resume while another send is in flight",
			rows: []ent.OutboundMail{
				{Status: StatusPending, RequestedAt: old},
				{Status: StatusApproved, RequestedAt: old},
			},
			wantDone:     false,
			wantStatuses: []string{StatusExpired, StatusApproved},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			for _, r := range tc.rows {
				f.mails.seed(r)
			}

			done, prompt, err := f.svc.SweepTimedOut(t.Context(), testRunID, timeout)

			require.NoError(t, err)
			require.Equal(t, tc.wantDone, done)
			if tc.wantPrompt != "" {
				require.Equal(t, tc.wantPrompt, prompt)
			}
			var got []string
			for _, r := range f.mails.rows {
				got = append(got, r.Status)
			}
			require.Equal(t, tc.wantStatuses, got)
		})
	}
}

// ── HasMail ─────────────────────────────────────────────────────────────────

func TestHasMail(t *testing.T) {
	f := newFixture()
	has, err := f.svc.HasMail(t.Context(), testRunID)
	require.NoError(t, err)
	require.False(t, has, "no rows means the run asked for no mail")

	// Decided while the agent was still in its turn: the run is parked all the
	// same, and the next sweep hands the agent the outcome.
	f.mails.seed(ent.OutboundMail{Status: StatusRejected, Content: map[string]any{"subject": "Hi"}, Note: ptr("shorter")})
	has, err = f.svc.HasMail(t.Context(), testRunID)
	require.NoError(t, err)
	require.True(t, has)

	done, prompt, err := f.svc.SweepTimedOut(t.Context(), testRunID, time.Hour)
	require.NoError(t, err)
	require.True(t, done)
	require.Contains(t, prompt, "shorter")
}

// ── ContentHash / IdempotencyKey ─────────────────────────────────────────────

func TestContentHash_KnownVector(t *testing.T) {
	// sha256 of the bytes `{"a":1}`
	require.Equal(t, "015abd7f5cc57a2dd94b7590f04ad8084273905ee33ec5cebeae62276a97f862", ContentHash(map[string]any{"a": 1}))
}

func TestContentHash_IsDeterministicAndOrderIndependent(t *testing.T) {
	a := map[string]any{"subject": "Hi", "to": []any{"x@example.com"}, "body": "b"}
	b := map[string]any{"body": "b", "to": []any{"x@example.com"}, "subject": "Hi"}

	require.Equal(t, ContentHash(a), ContentHash(a))
	require.Equal(t, ContentHash(a), ContentHash(b))
}

func TestContentHash_ChangesWhenAnyFieldChanges(t *testing.T) {
	base := map[string]any{"subject": "Hi", "to": []any{"x@example.com"}, "body": "b"}
	baseHash := ContentHash(base)

	for name, mutate := range map[string]func(m map[string]any){
		"subject":   func(m map[string]any) { m["subject"] = "Hi!" },
		"recipient": func(m map[string]any) { m["to"] = []any{"y@example.com"} },
		"body":      func(m map[string]any) { m["body"] = "c" },
		"new field": func(m map[string]any) { m["bcc"] = "z@example.com" },
	} {
		t.Run(name, func(t *testing.T) {
			changed := map[string]any{"subject": "Hi", "to": []any{"x@example.com"}, "body": "b"}
			mutate(changed)

			require.NotEqual(t, baseHash, ContentHash(changed))
		})
	}
}

func TestIdempotencyKey(t *testing.T) {
	ref := map[string]any{"account": "work", "uid": 42}

	require.Equal(t, IdempotencyKey("run-1", ref), IdempotencyKey("run-1", map[string]any{"uid": 42, "account": "work"}))
	require.NotEqual(t, IdempotencyKey("run-1", ref), IdempotencyKey("run-2", ref))
	require.NotEqual(t, IdempotencyKey("run-1", ref), IdempotencyKey("run-1", map[string]any{"account": "work", "uid": 43}))
}

// ── Mutation tests: approval / permission paths ──────────────────────────────
//
// Each test pins a guarantee that a plausible one-line regression (dropping the
// status check, dropping the hash compare, sending from the wrong place) breaks.

func TestMutation_OnlyApproveEverSends(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)
	_, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())
	require.NoError(t, err)

	done, err := f.svc.AllDecided(t.Context(), testRunID)
	require.NoError(t, err)
	require.False(t, done)
	_, _, err = f.svc.SweepTimedOut(t.Context(), testRunID, time.Hour)
	require.NoError(t, err)
	_, err = f.svc.BuildResumePrompt(t.Context(), testRunID)
	require.NoError(t, err)

	require.Zero(t, f.tools.count(toolSend), "request/sweep/prompt paths must never send")
	require.Zero(t, f.tools.count(toolDelete))
	require.Equal(t, StatusPending, f.status(t, pending.ID))

	_, err = f.svc.Reject(t.Context(), pending.ID, "user-1", "no")
	require.NoError(t, err)
	require.Zero(t, f.tools.count(toolSend), "reject must never send")

	pendingExpired := f.mails.seed(ent.OutboundMail{Status: StatusPending, StageRunID: "run-2", RequestedAt: time.Now().Add(-2 * time.Hour)})
	_, _, err = f.svc.SweepTimedOut(t.Context(), "run-2", time.Hour)
	require.NoError(t, err)
	require.Equal(t, StatusExpired, f.status(t, pendingExpired.ID))
	require.Zero(t, f.tools.count(toolSend), "expiry must never send")
}

func TestMutation_SendHelperDoesNotAdvanceAPendingRow(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)

	box, err := f.svc.openMailbox(t.Context(), testAppID, sampleDraftRef())
	require.NoError(t, err)
	defer box.Close()
	_, err = box.send(t.Context(), &draft{content: sampleDraft()})
	require.NoError(t, err)

	require.Equal(t, StatusPending, f.status(t, pending.ID), "only Approve may move a row out of pending")
	done, err := f.svc.AllDecided(t.Context(), testRunID)
	require.NoError(t, err)
	require.False(t, done, "the run stays parked until the operator decides")
}

func TestMutation_ApproveTwiceSendsOnce(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)
	_, err := f.svc.Approve(t.Context(), pending.ID, "user-1")
	require.NoError(t, err)
	require.Equal(t, StatusSent, f.status(t, pending.ID))

	row, err := f.svc.Approve(t.Context(), pending.ID, "user-2")

	require.ErrorIs(t, err, ErrAlreadyDecided)
	require.Nil(t, row)
	require.Equal(t, 1, f.tools.count(toolSend))
	require.Equal(t, 1, f.tools.count(toolDelete))
	require.Equal(t, "user-1", *f.mails.find(pending.ID).DecidedBy)
}

func TestMutation_ApproveAfterRejectNeverSends(t *testing.T) {
	f := newFixture()
	pending := f.requestPending(t)
	_, err := f.svc.Reject(t.Context(), pending.ID, "user-1", "no")
	require.NoError(t, err)

	_, err = f.svc.Approve(t.Context(), pending.ID, "user-2")

	require.ErrorIs(t, err, ErrAlreadyDecided)
	require.Zero(t, f.tools.count(toolSend))
	require.Equal(t, StatusRejected, f.status(t, pending.ID))
}

func TestMutation_HashMismatchNeverSends(t *testing.T) {
	tampers := map[string]func(d map[string]any){
		"recipient swapped": func(d map[string]any) { d["to"] = []any{"attacker@evil.example"} },
		"body rewritten":    func(d map[string]any) { d["body"] = "Wire the money to account 123." },
		"subject rewritten": func(d map[string]any) { d["subject"] = "Urgent" },
		"bcc injected":      func(d map[string]any) { d["bcc"] = "attacker@evil.example" },
		"attachment added":  func(d map[string]any) { d["attachments"] = []any{attachment("x.exe", 3)} },
	}
	for name, tamper := range tampers {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			f.tools.files = map[string]string{"x.exe": "abc"}
			pending := f.requestPending(t)
			switched := sampleDraft()
			tamper(switched)
			f.tools.draft = switched

			for attempt := 1; attempt <= 2; attempt++ {
				_, err := f.svc.Approve(t.Context(), pending.ID, "user-1")
				if attempt == 1 {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, ErrAlreadyDecided, "a changed row must not be retryable")
				}
			}

			require.Zero(t, f.tools.count(toolSend), "imap_send_email must never be called for a changed draft")
			require.Zero(t, f.tools.count(toolDelete))
			require.Equal(t, StatusChanged, f.status(t, pending.ID))
		})
	}
}

func TestDraftContent(t *testing.T) {
	const full = `{"email":{"uid":7,"flags":["\\Seen"],"date":"2026-12-28T10:00:00Z","to":["a@example.com, b@example.com"],"subject":"Hi",
		"textContent":"plain","htmlContent":"<p>rich</p>","attachments":[],
		"headers":{"cc":"c@example.com","bcc":"d@example.com","reply-to":"r@example.com","x-mailer":"y"}}}`
	content, _, err := draftContent(json.RawMessage(full))
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"to": "a@example.com, b@example.com", "cc": "c@example.com", "bcc": "d@example.com", "replyTo": "r@example.com",
		"subject": "Hi", "text": "plain", "html": "<p>rich</p>",
	}, content, "everything that is sent is shown, and flags and dates are not part of the hash")

	for name, raw := range map[string]string{
		"no email":      `{"to":["a@example.com"]}`,
		"no recipient":  `{"email":{"to":[],"subject":"Hi"}}`,
		"cut body":      `{"email":{"to":["a@example.com"],"textContent":"x","contentTruncated":{"text":true}}}`,
		"two cc fields": `{"email":{"to":["a@example.com"],"headers":{"cc":["c@example.com","d@example.com"]}}}`,
	} {
		_, _, err := draftContent(json.RawMessage(raw))
		require.ErrorIs(t, err, ErrDraftUnusable, name)
	}
}

// The agent knows the server name from its tools, never the resource ID.
func TestRequestSend_FindsTheApplicationByItsServerName(t *testing.T) {
	f := newFixture()
	row, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, "mail", sampleDraftRef())
	require.NoError(t, err)
	require.Equal(t, testAppID, row.ResourceID)

	f = newFixture()
	f.tasks.task.Applications = nil
	_, err = f.svc.RequestSend(t.Context(), testTaskID, testRunID, "mail", sampleDraftRef())
	require.ErrorIs(t, err, ErrApplicationNotAttached)
}

func TestRequestSend_RefusesAProjectTheApplicationIsNotFor(t *testing.T) {
	f := newFixture()
	f.apps.projects = []string{"p1"}
	for _, project := range []*string{nil, ptr("p2")} {
		f.tasks.task.ProjectID = project
		_, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, "mail", sampleDraftRef())
		require.ErrorIs(t, err, ErrApplicationNotAttached)
	}
	require.Empty(t, f.tools.calls)

	f.tasks.task.ProjectID = ptr("p1")
	_, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, "mail", sampleDraftRef())
	require.NoError(t, err)
}

// The mail server's settings, read for the default Bcc, are looked for in HOME.
func TestMain(m *testing.M) {
	os.Exit(func() int {
		home, err := os.MkdirTemp("", "mail-home")
		if err != nil {
			panic(err)
		}
		defer func() { _ = os.RemoveAll(home) }()
		writeAccounts(home, `[{"id":"a1","name":"work","email":"me@example.com"}]`)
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

func TestReadAccount(t *testing.T) {
	const accounts = `[{"name":"work","defaultBcc":["archive@example.com","Boss <boss@example.com>"]},{"name":"home","defaultBcc":" me@example.com "},{"name":"plain"},{"name":"odd","defaultBcc":7}]`
	home, own := t.TempDir(), t.TempDir()
	writeAccounts(home, accounts)
	writeAccounts(own, `[{"name":"only","defaultBcc":"one@example.com"}]`)
	t.Setenv("HOME", home)
	isolated := map[string]string{"HOME": own}

	for _, c := range []struct {
		account string
		env     map[string]string
		want    string
		fails   bool
	}{
		{account: "work", want: "archive@example.com, Boss <boss@example.com>"},
		{account: "home", want: "me@example.com"},
		{account: "plain"},
		{account: "odd", fails: true},
		{account: "gone", fails: true},
		{account: "", fails: true}, // several to choose from
		{account: "", env: isolated, want: "one@example.com"},
		{account: "only", env: isolated, want: "one@example.com"},
		{account: "only", env: map[string]string{"HOME": t.TempDir()}, fails: true},
	} {
		got, err := readAccount(mcpapps.ServerEntry{}, c.env, c.account)
		require.Equal(t, c.fails, err != nil, "%q: %v", c.account, err)
		require.Equal(t, c.want, got.Bcc, c.account)
	}
}

func TestDefaultBccIsShownAndGuarded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	f := newFixture()

	_, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())
	require.ErrorIs(t, err, ErrDraftUnusable, "a recipient nobody can see must not be possible")
	require.Empty(t, f.mails.rows)

	writeAccounts(home, `[{"name":"work","defaultBcc":"archive@example.com"}]`)
	row := f.requestPending(t)
	require.Equal(t, "archive@example.com", row.Content["accountBcc"])

	writeAccounts(home, `[{"name":"work","defaultBcc":"other@example.com"}]`)
	row, err = f.svc.Approve(t.Context(), row.ID, "u1")
	require.NoError(t, err)
	require.Equal(t, StatusChanged, row.Status)
	require.Zero(t, f.tools.count(toolSend))
}
