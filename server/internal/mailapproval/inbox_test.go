package mailapproval

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/mcpapps"
)

// scripted answers each tool with a fixed text and records what it was sent.
type scripted struct {
	answers map[string]string
	sent    map[string]map[string]any
}

func (s *scripted) Call(_ context.Context, tool string, args map[string]any) (json.RawMessage, error) {
	s.sent[tool] = args
	return json.RawMessage(s.answers[tool]), nil
}
func (s *scripted) Takes(context.Context, string, string) (bool, error) { return true, nil }
func (s *scripted) Close()                                              {}

// The answers are those of imap-mcp-server 2.0.0.
func TestInbox_ReadsAFolder(t *testing.T) {
	s := &scripted{sent: map[string]map[string]any{}, answers: map[string]string{
		"imap_folder_status":     `{"folder":"Kontor","messages":{"total":3},"uidvalidity":7,"uidnext":12}`,
		"imap_get_latest_emails": `{"messages":[{"uid":11,"date":"2026-12-30T08:00:00.000Z","from":"Kim <kim@example.com>","to":[],"subject":"Hi","messageId":"<1@x>","flags":[]}]}`,
		"imap_get_email":         `{"email":{"uid":11,"textContent":"plain","markdownContent":"**shown**"}}`,
	}}
	f := newFixture()
	f.svc.d.Open = func(context.Context, mcpapps.ServerEntry, map[string]string) (ToolSession, error) { return s, nil }

	box, err := f.svc.OpenInbox(t.Context(), testAppID, "", "Kontor")
	require.NoError(t, err)
	defer box.Close()
	status, err := box.Status(t.Context())
	require.NoError(t, err)
	require.Equal(t, InboxStatus{Validity: 7, Next: 12}, status)
	mails, err := box.Latest(t.Context(), 1)
	require.NoError(t, err)
	require.Equal(t, []InboxMail{{UID: 11, From: "Kim <kim@example.com>", Subject: "Hi", Date: time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)}}, mails)
	text, err := box.Text(t.Context(), 11, 100)
	require.NoError(t, err)
	require.Equal(t, "**shown**", text)
	require.Equal(t, map[string]any{"folder": "Kontor", "uid": int64(11), "maxContentLength": 100, "includeAttachmentText": false}, s.sent["imap_get_email"])

	s.answers["imap_folder_status"] = `{"folder":"Kontor"}`
	_, err = box.Status(t.Context())
	require.Error(t, err, "without a position every mail would look new")
}

func TestIsMailbox(t *testing.T) {
	require.True(t, IsMailbox(&ent.MCPApplication{Entry: []byte(`{"command":"npx","args":["-y","imap-mcp-server@2.0.0"]}`)}))
	require.False(t, IsMailbox(&ent.MCPApplication{Entry: []byte(`{"command":"npx","args":["-y","other"]}`)}))
}
