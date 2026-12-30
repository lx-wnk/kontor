package mailapproval

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"strings"
)

// draft is a mail as it would go out.
type draft struct {
	// content is what the operator decides on; the hash covers all of it.
	content map[string]any
	// attachments and reply are arguments for the sending tool. reply is nil
	// for a mail that does not go into a thread.
	attachments []any
	reply       map[string]any
}

func (b *mailbox) fetchDraft(ctx context.Context) (*draft, error) {
	// bodyFormat html returns the body as written; the default converts it to
	// Markdown and leaves the HTML out.
	raw, err := b.Call(ctx, "imap_get_email", b.with(map[string]any{"bodyFormat": "html", "maxContentLength": maxBodyChars, "includeAttachmentText": false, "includeHeaders": true}))
	if err != nil {
		return nil, fmt.Errorf("%w: imap_get_email: %w", ErrDraftUnreadable, err)
	}
	content, email, err := draftContent(raw)
	if err != nil {
		return nil, err
	}
	name, _ := b.ref["accountName"].(string)
	account, err := readAccount(b.entry, b.env, name)
	if err != nil {
		slog.WarnContext(ctx, "mailapproval: account settings not read", "err", err)
		return nil, fmt.Errorf("%w: the default Bcc of its account could not be read", ErrDraftUnusable)
	}
	if account.Bcc != "" {
		content["accountBcc"] = account.Bcc
	}
	d := &draft{content: content}
	if len(email.Attachments) > 0 {
		shown, sent, html, err := b.attachments(ctx, email.Attachments, email.HTML)
		if err != nil {
			return nil, err
		}
		content["attachments"], d.attachments = shown, sent
		if html != "" {
			content["html"] = html
		}
	}
	if email.InReplyTo != "" {
		var note string
		if d.reply, note, err = b.reply(ctx, account, email.InReplyTo, content); err != nil {
			return nil, fmt.Errorf("%w: look up the mail it answers: %w", ErrDraftUnreadable, err)
		}
		content["thread"] = note
	}
	return d, nil
}

// send returns the Message-ID, if the server names one.
func (b *mailbox) send(ctx context.Context, d *draft) (string, error) {
	tool, fields := "imap_send_email", []string{"to", "cc", "bcc", "replyTo", "subject", "text", "html"}
	args := map[string]any{}
	if d.reply != nil {
		tool, fields = "imap_reply_to_email", []string{"bcc", "text", "html"}
		args = maps.Clone(d.reply)
	}
	if account, ok := b.ref["accountName"]; ok {
		args["accountName"] = account
	}
	for _, key := range fields {
		if v, ok := d.content[key]; ok {
			args[key] = v
		}
	}
	if len(d.attachments) > 0 {
		args["attachments"] = d.attachments
	}
	raw, err := b.Call(ctx, tool, args)
	if err != nil {
		return "", fmt.Errorf("%s: %w", tool, err)
	}
	var result struct {
		MessageID string `json:"messageId"`
	}
	_ = json.Unmarshal(raw, &result)
	return result.MessageID, nil
}

// maxBodyChars is what a draft body may hold; a longer one is refused, not cut.
const maxBodyChars = 1_000_000

// draftEmail is the part of an imap_get_email answer Kontor uses.
type draftEmail struct {
	From             string             `json:"from"`
	To               []string           `json:"to"`
	Subject          string             `json:"subject"`
	Text             string             `json:"textContent"`
	HTML             string             `json:"htmlContent"`
	InReplyTo        string             `json:"inReplyTo"`
	Attachments      []listedAttachment `json:"attachments"`
	Headers          map[string]any     `json:"headers"`
	ContentTruncated any                `json:"contentTruncated"`
}

// draftContent turns the answer of imap_get_email (imap-mcp-server 2.0.0 to 2.4.0) into
// the fields the operator decides on, named like the arguments of
// imap_send_email. Flags and dates stay out: they change without the mail
// changing, and the hash covers everything returned here.
func draftContent(raw json.RawMessage) (map[string]any, *draftEmail, error) {
	var res struct {
		Email *draftEmail `json:"email"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, nil, fmt.Errorf("parse imap_get_email result: %w", err)
	}
	m := res.Email
	if m == nil {
		return nil, nil, fmt.Errorf("%w: the mail server returned no email", ErrDraftUnusable)
	}
	if m.ContentTruncated != nil {
		return nil, nil, fmt.Errorf("%w: its body is longer than %d characters", ErrDraftUnusable, maxBodyChars)
	}
	to := strings.Join(m.To, ", ")
	if strings.TrimSpace(to) == "" {
		return nil, nil, fmt.Errorf("%w: it has no recipient", ErrDraftUnusable)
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
			return nil, nil, fmt.Errorf("%w: unexpected %s header", ErrDraftUnusable, header)
		}
	}
	if m.Text != "" {
		content["text"] = m.Text
	}
	if m.HTML != "" {
		content["html"] = m.HTML
	}
	return content, m, nil
}
