// Package mailapproval implements the agent-drafts-operator-approves mail flow
// (spec §3.6–§3.7). An agent creates a draft via the MCP mail server; the
// dashboard fetches it, hashes the content, and parks the run. On approval the
// dashboard re-fetches, compares the hash, sends via imap_send_email, deletes
// the draft, and resumes the run.
package mailapproval

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
)

// Status constants for outbound_mail rows.
const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
	StatusSent     = "sent"
	StatusFailed   = "failed"
	StatusExpired  = "expired"
	StatusChanged  = "changed"
)

// WaitReason is why a run that asked for a mail is parked.
const WaitReason = "Awaiting mail approval"

// terminal returns true when no further action is possible on this row.
func terminal(status string) bool {
	switch status {
	case StatusSent, StatusFailed, StatusExpired, StatusChanged, StatusRejected:
		return true
	}
	return false
}

// ErrAttachmentsNotSupported is returned when a draft has attachments (v1).
var ErrAttachmentsNotSupported = errors.New("mailapproval: drafts with attachments are not supported in v1 — rewrite without attachments")

// ErrDraftUnusable is returned for a draft that cannot be shown and sent in full.
var ErrDraftUnusable = errors.New("mailapproval: draft cannot be sent")

// ErrDraftUnreadable is returned when the mail server did not hand out the draft.
var ErrDraftUnreadable = errors.New("mailapproval: the draft could not be read; check its account, folder and uid")

// ErrAlreadyDecided is returned for approve/reject on a non-pending row.
var ErrAlreadyDecided = errors.New("mailapproval: mail already decided")

// ErrDraftChanged is returned when the draft's content changed after display.
var ErrDraftChanged = errors.New("mailapproval: draft content changed since it was shown — not sent")

// ErrApplicationNotAttached is returned when the application is not attached to the run's task.
var ErrApplicationNotAttached = errors.New("mailapproval: application is not attached to this task")

// ToolCaller executes one tool on an application's MCP server.
type ToolCaller interface {
	Call(ctx context.Context, entry mcpapps.ServerEntry, env map[string]string, tool string, args map[string]any) (json.RawMessage, error)
}

// Deps holds all dependencies for the mail approval service.
type Deps struct {
	Mails    repo.OutboundMailRepo
	Apps     repo.MCPApplicationRepo
	Secrets  repo.ApplicationSecretRepo
	Tasks    repo.TaskRepo
	Audit    repo.AuditEventRepo
	Tools    ToolCaller
	HomeRoot string // isolated-home root for mcpapps.WithIsolatedHome
}

// Service is the mail approval service.
type Service struct{ d Deps }

func New(d Deps) *Service { return &Service{d: d} }

// IdempotencyKey derives the key from stage_run_id and draft_ref.
func IdempotencyKey(stageRunID string, draftRef map[string]any) string {
	raw, _ := json.Marshal(draftRef)
	h := sha256.Sum256(append([]byte(stageRunID+":"), raw...))
	return fmt.Sprintf("%x", h)
}

// ContentHash computes the SHA-256 of the mail content map.
func ContentHash(content map[string]any) string {
	raw, _ := json.Marshal(content)
	h := sha256.Sum256(raw)
	return fmt.Sprintf("%x", h)
}

// RequestSend is called by the channel bridge when an agent requests mail
// sending. It fetches the draft from the mailbox, stores it, and returns the
// outbound_mail row. The caller is responsible for parking the run. application
// is the server name an agent sees in its tools (mcp__<name>__…), or the
// resource ID.
func (s *Service) RequestSend(ctx context.Context, taskID, stageRunID, application string, draftRef map[string]any) (*ent.OutboundMail, error) {
	// Idempotency: if a row with this key exists, return it.
	key := IdempotencyKey(stageRunID, draftRef)
	if existing, err := s.d.Mails.GetByIdempotencyKey(ctx, key); err == nil {
		return existing, nil
	}

	// Verify application is attached to the task.
	task, err := s.d.Tasks.GetByID(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("mailapproval.RequestSend: task lookup: %w", err)
	}
	resourceID, err := s.attached(ctx, task, application)
	if err != nil {
		return nil, err
	}

	// Fetch the draft from the mailbox.
	content, err := s.fetchDraft(ctx, resourceID, draftRef)
	if err != nil {
		return nil, fmt.Errorf("mailapproval.RequestSend: fetch draft: %w", err)
	}

	// v1: refuse drafts with attachments.
	hasAttachments := hasAttachmentContent(content)
	if hasAttachments {
		return nil, ErrAttachmentsNotSupported
	}

	hash := ContentHash(content)

	row, err := s.d.Mails.Create(ctx, repo.CreateOutboundMailInput{
		TaskID:         taskID,
		StageRunID:     stageRunID,
		ResourceID:     resourceID,
		DraftRef:       draftRef,
		Content:        content,
		ContentHash:    hash,
		HasAttachments: hasAttachments,
		IdempotencyKey: key,
	})
	if err != nil {
		return nil, fmt.Errorf("mailapproval.RequestSend: create: %w", err)
	}

	s.audit(ctx, taskID, "mail_send_requested", row.ID, map[string]any{
		"resource_id": resourceID,
		"subject":     content["subject"],
	})

	return row, nil
}

// Approve re-fetches the draft, compares the hash, sends, and deletes the draft.
func (s *Service) Approve(ctx context.Context, mailID, userID string) (*ent.OutboundMail, error) {
	// A browser that goes away mid-send must not leave a sent mail unrecorded.
	ctx = context.WithoutCancel(ctx)
	mail, err := s.d.Mails.GetByID(ctx, mailID)
	if err != nil {
		return nil, fmt.Errorf("mailapproval.Approve: %w", err)
	}
	if mail.Status != StatusPending {
		return nil, ErrAlreadyDecided
	}

	// Re-fetch the draft to detect bait-and-switch.
	content, err := s.fetchDraft(ctx, mail.ResourceID, mail.DraftRef)
	if err != nil {
		return s.markFailed(ctx, mail, userID, fmt.Sprintf("re-fetch draft: %s", err))
	}

	currentHash := ContentHash(content)
	if currentHash != mail.ContentHash {
		return s.d.Mails.Update(ctx, mailID, repo.UpdateOutboundMailInput{
			Status:    strPtr(StatusChanged),
			DecidedBy: &userID,
		})
	}

	// Atomically claim the row — prevents double-send on concurrent approves.
	claimed, claimErr := s.d.Mails.ClaimPending(ctx, mailID, StatusApproved, userID)
	if claimErr != nil {
		return nil, fmt.Errorf("mailapproval.Approve: claim: %w", claimErr)
	}
	if !claimed {
		return nil, ErrAlreadyDecided
	}

	// Send the mail.
	msgID, err := s.sendMail(ctx, mail.ResourceID, mail.DraftRef, content)
	if err != nil {
		return s.markFailed(ctx, mail, userID, fmt.Sprintf("send: %s", err))
	}

	// Delete the draft from the mailbox.
	if delErr := s.deleteDraft(ctx, mail.ResourceID, mail.DraftRef); delErr != nil {
		slog.Warn("mailapproval: draft deletion failed (mail was sent)", "id", mailID, "err", delErr)
	}

	row, err := s.d.Mails.Update(ctx, mailID, repo.UpdateOutboundMailInput{
		Status:        strPtr(StatusSent),
		SentMessageID: &msgID,
	})
	if err != nil {
		return nil, fmt.Errorf("mailapproval.Approve: mark sent: %w", err)
	}

	s.audit(ctx, mail.TaskID, "mail_sent", mailID, map[string]any{
		"decided_by":      userID,
		"sent_message_id": msgID,
		"subject":         content["subject"],
	})

	return row, nil
}

// Reject marks the mail as rejected with an optional note.
func (s *Service) Reject(ctx context.Context, mailID, userID, note string) (*ent.OutboundMail, error) {
	mail, err := s.d.Mails.GetByID(ctx, mailID)
	if err != nil {
		return nil, fmt.Errorf("mailapproval.Reject: %w", err)
	}
	if mail.Status != StatusPending {
		return nil, ErrAlreadyDecided
	}

	// Claimed like an approval, so a mail that is being sent cannot turn into a rejected one.
	claimed, err := s.d.Mails.ClaimPending(ctx, mailID, StatusRejected, userID)
	if err != nil {
		return nil, fmt.Errorf("mailapproval.Reject: claim: %w", err)
	}
	if !claimed {
		return nil, ErrAlreadyDecided
	}
	row, err := s.d.Mails.Update(ctx, mailID, repo.UpdateOutboundMailInput{Note: &note})
	if err != nil {
		return nil, fmt.Errorf("mailapproval.Reject: %w", err)
	}

	s.audit(ctx, mail.TaskID, "mail_rejected", mailID, map[string]any{
		"decided_by": userID,
		"note":       note,
		"subject":    mail.Content["subject"],
	})

	return row, nil
}

// ExpirePending expires all pending mails for a stage run. Called by the sweep.
func (s *Service) ExpirePending(ctx context.Context, stageRunID string) (int, error) {
	rows, err := s.d.Mails.ListByStageRun(ctx, stageRunID)
	if err != nil {
		return 0, err
	}
	expired := 0
	for _, row := range rows {
		if row.Status != StatusPending {
			continue
		}
		if _, err := s.d.Mails.Update(ctx, row.ID, repo.UpdateOutboundMailInput{
			Status: strPtr(StatusExpired),
		}); err != nil {
			return expired, err
		}
		s.audit(ctx, row.TaskID, "mail_expired", row.ID, nil)
		expired++
	}
	return expired, nil
}

// AllDecided returns true when every outbound_mail for stageRunID is in a
// terminal status.
func (s *Service) AllDecided(ctx context.Context, stageRunID string) (bool, error) {
	rows, err := s.d.Mails.ListByStageRun(ctx, stageRunID)
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return true, nil
	}
	for _, row := range rows {
		if !terminal(row.Status) {
			return false, nil
		}
	}
	return true, nil
}

// HasMail reports whether the run asked for a mail. Such a run is parked even
// when every mail was decided before its agent ended the turn: nobody has told
// the agent the outcome yet, and the sweep resumes it with that.
func (s *Service) HasMail(ctx context.Context, stageRunID string) (bool, error) {
	rows, err := s.d.Mails.ListByStageRun(ctx, stageRunID)
	return len(rows) > 0, err
}

// BuildResumePrompt builds the message that resumes the agent with the outcome
// of all its mail requests.
func (s *Service) BuildResumePrompt(ctx context.Context, stageRunID string) (string, error) {
	rows, err := s.d.Mails.ListByStageRun(ctx, stageRunID)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "No outbound mail requests.", nil
	}
	var lines []string
	for _, row := range rows {
		subject, _ := row.Content["subject"].(string)
		switch row.Status {
		case StatusSent:
			line := fmt.Sprintf("✓ sent (%s)", subject)
			if row.SentMessageID != nil {
				line += fmt.Sprintf(" Message-ID: %s", *row.SentMessageID)
			}
			lines = append(lines, line)
		case StatusRejected:
			line := fmt.Sprintf("✗ rejected (%s)", subject)
			if row.Note != nil && *row.Note != "" {
				line += fmt.Sprintf(" — %s", *row.Note)
			}
			lines = append(lines, line)
		case StatusChanged:
			lines = append(lines, fmt.Sprintf("⚠ not sent — draft changed after approval (%s)", subject))
		case StatusFailed:
			lines = append(lines, fmt.Sprintf("⚠ send failed (%s): %s", subject, row.Error))
		case StatusExpired:
			lines = append(lines, fmt.Sprintf("⏱ not approved in time (%s)", subject))
		default:
			lines = append(lines, fmt.Sprintf("? %s (%s)", row.Status, subject))
		}
	}
	result := "Mail approval results:\n"
	for _, l := range lines {
		result += "- " + l + "\n"
	}
	return result, nil
}

// ── helpers ──────────────────────────────────────────────────────────────────

func (s *Service) fetchDraft(ctx context.Context, resourceID string, draftRef map[string]any) (map[string]any, error) {
	app, entry, env, err := s.loadApp(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	_ = app

	// Call imap_get_email with the draft ref. bodyFormat html returns the body as
	// written; the default converts it to Markdown and leaves the HTML out.
	args := map[string]any{"bodyFormat": "html", "maxContentLength": maxBodyChars, "includeAttachmentText": false, "includeHeaders": true}
	if account, ok := draftRef["account"]; ok {
		args["accountName"] = account
	}
	if uid, ok := draftRef["uid"]; ok {
		args["uid"] = uid
	}
	if folder, ok := draftRef["folder"]; ok {
		args["folder"] = folder
	}
	raw, err := s.d.Tools.Call(ctx, entry, env, "imap_get_email", args)
	if err != nil {
		return nil, fmt.Errorf("%w: imap_get_email: %w", ErrDraftUnreadable, err)
	}
	content, err := draftContent(raw)
	if err != nil {
		return nil, err
	}
	account, _ := draftRef["account"].(string)
	bcc, err := accountBcc(entry, env, account)
	if err != nil {
		slog.WarnContext(ctx, "mailapproval: account settings not read", "resource", resourceID, "err", err)
		return nil, fmt.Errorf("%w: the default Bcc of its account could not be read", ErrDraftUnusable)
	}
	if bcc != "" {
		content["accountBcc"] = bcc
	}
	return content, nil
}

// accountBcc returns the addresses imap-mcp-server adds as Bcc to every mail of
// the account. None of its tools reports them, so this reads its settings file,
// where 2.0.0 looks for it: under the HOME the server is started with.
func accountBcc(entry mcpapps.ServerEntry, env map[string]string, account string) (string, error) {
	home := cmp.Or(env["HOME"], entry.Env["HOME"])
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return "", err
		}
	}
	raw, err := os.ReadFile(filepath.Join(home, ".imap-mcp", "accounts.json")) // #nosec G304 -- the operator's own home
	if err != nil {
		return "", err
	}
	var accounts []struct {
		Name       string `json:"name"`
		DefaultBcc any    `json:"defaultBcc"`
	}
	if err := json.Unmarshal(raw, &accounts); err != nil {
		return "", err
	}
	for _, a := range accounts {
		// Without a name the server takes the only account there is.
		if a.Name != account && (account != "" || len(accounts) != 1) {
			continue
		}
		switch v := a.DefaultBcc.(type) {
		case nil:
			return "", nil
		case string:
			return strings.TrimSpace(v), nil
		case []any:
			addresses := make([]string, 0, len(v))
			for _, address := range v {
				s, ok := address.(string)
				if !ok {
					return "", errors.New("unexpected defaultBcc")
				}
				addresses = append(addresses, s)
			}
			return strings.Join(addresses, ", "), nil
		default:
			return "", errors.New("unexpected defaultBcc")
		}
	}
	return "", errors.New("account not found")
}

// maxBodyChars is what a draft body may hold; a longer one is refused, not cut.
const maxBodyChars = 1_000_000

// draftContent turns the answer of imap_get_email (imap-mcp-server 2.0.0) into
// the fields the operator decides on, named like the arguments of
// imap_send_email. Flags and dates stay out: they change without the mail
// changing, and the hash covers everything returned here.
//
// shortcut: imap_send_email takes no In-Reply-To, so a reply is sent as a new
// mail; use imap_reply_to_email when threading matters.
func draftContent(raw json.RawMessage) (map[string]any, error) {
	var res struct {
		Email *struct {
			From             string         `json:"from"`
			To               []string       `json:"to"`
			Subject          string         `json:"subject"`
			Text             string         `json:"textContent"`
			HTML             string         `json:"htmlContent"`
			Attachments      []any          `json:"attachments"`
			Headers          map[string]any `json:"headers"`
			ContentTruncated any            `json:"contentTruncated"`
		} `json:"email"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("parse imap_get_email result: %w", err)
	}
	m := res.Email
	if m == nil {
		return nil, fmt.Errorf("%w: the mail server returned no email", ErrDraftUnusable)
	}
	if m.ContentTruncated != nil {
		return nil, fmt.Errorf("%w: its body is longer than %d characters", ErrDraftUnusable, maxBodyChars)
	}
	to := strings.Join(m.To, ", ")
	if strings.TrimSpace(to) == "" {
		return nil, fmt.Errorf("%w: it has no recipient", ErrDraftUnusable)
	}
	content := map[string]any{"to": to, "subject": m.Subject}
	// Shown only: imap_send_email takes no sender and uses the account's own
	// address, the one imap_save_draft writes into the draft.
	if m.From != "" {
		content["from"] = m.From
	}
	// The server reports these only among the raw headers.
	for header, field := range map[string]string{"cc": "cc", "bcc": "bcc", "reply-to": "replyTo"} {
		switch v := m.Headers[header].(type) {
		case nil:
		case string:
			content[field] = v
		default:
			return nil, fmt.Errorf("%w: unexpected %s header", ErrDraftUnusable, header)
		}
	}
	if m.Text != "" {
		content["text"] = m.Text
	}
	if m.HTML != "" {
		content["html"] = m.HTML
	}
	if len(m.Attachments) > 0 {
		content["attachments"] = m.Attachments
	}
	return content, nil
}

func (s *Service) sendMail(ctx context.Context, resourceID string, draftRef, content map[string]any) (string, error) {
	_, entry, env, err := s.loadApp(ctx, resourceID)
	if err != nil {
		return "", err
	}

	// Build imap_send_email args from the draft content.
	args := map[string]any{}
	if account, ok := draftRef["account"]; ok {
		args["accountName"] = account
	}
	for _, key := range []string{"to", "cc", "bcc", "replyTo", "subject", "text", "html"} {
		if v, ok := content[key]; ok {
			args[key] = v
		}
	}

	raw, err := s.d.Tools.Call(ctx, entry, env, "imap_send_email", args)
	if err != nil {
		return "", fmt.Errorf("imap_send_email: %w", err)
	}

	// Try to extract a message ID from the response.
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err == nil {
		if msgID, ok := result["messageId"].(string); ok {
			return msgID, nil
		}
	}
	return "", nil
}

func (s *Service) deleteDraft(ctx context.Context, resourceID string, draftRef map[string]any) error {
	_, entry, env, err := s.loadApp(ctx, resourceID)
	if err != nil {
		return err
	}
	args := map[string]any{}
	if account, ok := draftRef["account"]; ok {
		args["accountName"] = account
	}
	if uid, ok := draftRef["uid"]; ok {
		args["uid"] = uid
	}
	if folder, ok := draftRef["folder"]; ok {
		args["folder"] = folder
	}
	_, err = s.d.Tools.Call(ctx, entry, env, "imap_delete_email", args)
	return err
}

func (s *Service) loadApp(ctx context.Context, resourceID string) (*ent.MCPApplication, mcpapps.ServerEntry, map[string]string, error) {
	app, err := s.d.Apps.GetByResourceID(ctx, resourceID)
	if err != nil {
		return nil, mcpapps.ServerEntry{}, nil, fmt.Errorf("load app %s: %w", resourceID, err)
	}
	entry, err := mcpapps.ParseEntry(app.Entry)
	if err != nil {
		return nil, mcpapps.ServerEntry{}, nil, fmt.Errorf("parse entry %s: %w", resourceID, err)
	}
	env, err := s.d.Secrets.Values(ctx, resourceID)
	if err != nil {
		return nil, mcpapps.ServerEntry{}, nil, fmt.Errorf("secrets for %s: %w", resourceID, err)
	}
	if preset, ok := mcpapps.FindPreset(entry); ok {
		env, err = mcpapps.WithIsolatedHome(env, preset, s.d.HomeRoot, resourceID)
		if err != nil {
			return nil, mcpapps.ServerEntry{}, nil, err
		}
	}
	return app, entry, env, nil
}

func (s *Service) markFailed(ctx context.Context, mail *ent.OutboundMail, userID, errMsg string) (*ent.OutboundMail, error) {
	row, err := s.d.Mails.Update(ctx, mail.ID, repo.UpdateOutboundMailInput{
		Status:    strPtr(StatusFailed),
		DecidedBy: &userID,
		Error:     &errMsg,
	})
	if err != nil {
		return nil, fmt.Errorf("mailapproval: mark failed: %w", err)
	}
	s.audit(ctx, mail.TaskID, "mail_send_failed", mail.ID, map[string]any{
		"decided_by": userID,
		"error":      errMsg,
	})
	return row, nil
}

func (s *Service) audit(ctx context.Context, taskID, action, target string, meta map[string]any) {
	if s.d.Audit == nil {
		return
	}
	_ = s.d.Audit.RecordTaskAudit(ctx, taskID, nil, action, target, meta)
}

// attached returns the resource ID of the application the task was given under
// that name or ID. The project limit is checked again: it may have been set
// after the run got its servers, and the answer to a request carries the mail.
func (s *Service) attached(ctx context.Context, task *ent.Task, application string) (string, error) {
	for _, id := range task.Applications {
		app, err := s.d.Apps.GetByResourceID(ctx, id)
		if ent.IsNotFound(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("mailapproval.RequestSend: load app %s: %w", id, err)
		}
		if (id == application || app.ServerName == application) && mcpapps.LimitsOf(app).AllowsProject(task.ProjectID) {
			return id, nil
		}
	}
	return "", ErrApplicationNotAttached
}

// ApplicationName is the name the operator gave the mailbox, or the ID of one
// that is gone.
func (s *Service) ApplicationName(ctx context.Context, resourceID string) string {
	if app, err := s.d.Apps.GetByResourceID(ctx, resourceID); err == nil {
		return app.ServerName
	}
	return resourceID
}

// hasAttachmentContent checks if the draft content has attachments.
func hasAttachmentContent(content map[string]any) bool {
	attachments, ok := content["attachments"]
	if !ok {
		return false
	}
	list, ok := attachments.([]any)
	return ok && len(list) > 0
}

func strPtr(s string) *string { return &s }

// SweepTimedOut expires pending mails older than timeout and returns whether
// all mails are now decided plus the resume prompt. Designed for the
// orchestrator's MailApprovalSweepFn callback.
func (s *Service) SweepTimedOut(ctx context.Context, stageRunID string, timeout time.Duration) (allDone bool, resumePrompt string, err error) {
	earliest, found, err := s.RequestedAtForRun(ctx, stageRunID)
	if err != nil {
		return false, "", err
	}
	if !found {
		// No pending mails. If there are no rows at all, this is not a
		// mail-approval run — the sweep must skip it.
		rows, err := s.d.Mails.ListByStageRun(ctx, stageRunID)
		if err != nil {
			return false, "", err
		}
		if len(rows) == 0 {
			return false, "", nil
		}
		// Rows exist but none pending: check if all are terminal
		// (approved-in-flight would be non-terminal).
		for _, row := range rows {
			if !terminal(row.Status) {
				return false, "", nil
			}
		}
		prompt, err := s.BuildResumePrompt(ctx, stageRunID)
		return true, prompt, err
	}
	if time.Since(earliest) < timeout {
		return false, "", nil
	}
	if _, err := s.ExpirePending(ctx, stageRunID); err != nil {
		return false, "", err
	}
	done, err := s.AllDecided(ctx, stageRunID)
	if err != nil {
		return false, "", err
	}
	prompt, err := s.BuildResumePrompt(ctx, stageRunID)
	return done, prompt, err
}

// RequestedAtForRun returns the earliest requested_at among pending mails for
// a stage run, for timeout anchoring.
func (s *Service) RequestedAtForRun(ctx context.Context, stageRunID string) (time.Time, bool, error) {
	rows, err := s.d.Mails.ListByStageRun(ctx, stageRunID)
	if err != nil {
		return time.Time{}, false, err
	}
	var earliest time.Time
	found := false
	for _, row := range rows {
		if row.Status != StatusPending {
			continue
		}
		if !found || row.RequestedAt.Before(earliest) {
			earliest = row.RequestedAt
			found = true
		}
	}
	return earliest, found, nil
}
