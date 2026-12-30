package mailapproval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
)

// mailServer is the preset of the one mail server whose tools Kontor calls itself.
const mailServer = "imap-mcp-server"

// IsMailbox reports whether Kontor can read mail with this application.
func IsMailbox(app *ent.MCPApplication) bool {
	entry, err := mcpapps.ParseEntry(app.Entry)
	if err != nil {
		return false
	}
	preset, ok := mcpapps.FindPreset(entry)
	return ok && preset.Server == mailServer
}

// InboxFolder reads one folder of a mailbox. It never changes a mail, not even
// its read mark.
type InboxFolder struct{ box *mailbox }

// InboxStatus is where a folder stands. A UID below Next belongs to a mail that
// was there already, as long as Validity stays the same.
type InboxStatus struct {
	Validity int64 `json:"uidvalidity"`
	Next     int64 `json:"uidnext"`
}

// InboxMail is the head of one mail, as its sender wrote it.
type InboxMail struct {
	UID     int64     `json:"uid"`
	From    string    `json:"from"`
	Subject string    `json:"subject"`
	Date    time.Time `json:"date"`
}

// OpenInbox starts the application's server; ctx has to outlive the folder. An
// empty account is the only one of a mailbox that has just one.
func (s *Service) OpenInbox(ctx context.Context, resourceID, account, folder string) (*InboxFolder, error) {
	ref := map[string]any{"folder": folder}
	if account != "" {
		ref["account"] = account
	}
	box, err := s.openMailbox(ctx, resourceID, ref)
	if err != nil {
		return nil, err
	}
	return &InboxFolder{box: box}, nil
}

func (f *InboxFolder) Close() { f.box.Close() }

func (f *InboxFolder) Status(ctx context.Context) (InboxStatus, error) {
	var out InboxStatus
	if err := f.call(ctx, "imap_folder_status", nil, &out); err != nil {
		return out, err
	}
	if out.Next <= 0 {
		return out, errors.New("mailapproval: the mail server did not say where the folder stands")
	}
	return out, nil
}

// Latest returns the count mails that came into the folder last.
func (f *InboxFolder) Latest(ctx context.Context, count int) ([]InboxMail, error) {
	var out struct {
		Messages []InboxMail `json:"messages"`
	}
	err := f.call(ctx, "imap_get_latest_emails", map[string]any{"count": count}, &out)
	return out.Messages, err
}

// Text returns up to maxChars of a mail as text; HTML arrives as Markdown.
func (f *InboxFolder) Text(ctx context.Context, uid int64, maxChars int) (string, error) {
	var out struct {
		Email struct {
			Text     string `json:"textContent"`
			Markdown string `json:"markdownContent"`
		} `json:"email"`
	}
	err := f.call(ctx, "imap_get_email", map[string]any{
		"uid": uid, "maxContentLength": maxChars, "includeAttachmentText": false,
	}, &out)
	if out.Email.Markdown != "" {
		return out.Email.Markdown, err
	}
	return out.Email.Text, err
}

func (f *InboxFolder) call(ctx context.Context, tool string, args map[string]any, out any) error {
	raw, err := f.box.Call(ctx, tool, f.box.with(args))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("mailapproval: %s: %w", tool, err)
	}
	return nil
}
