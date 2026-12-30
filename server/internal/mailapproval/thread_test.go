package mailapproval

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func attachment(name string, size int) map[string]any {
	return map[string]any{"filename": name, "contentType": "application/pdf", "size": size}
}

func TestReplyStaysInItsThreadOnlyWhenTheServerSendsWhatIsShown(t *testing.T) {
	original := func(over map[string]any) map[string]any {
		m := map[string]any{"from": `"Bob" <bob@example.com>`, "to": []any{"me@example.com"}, "subject": "Offer"}
		for k, v := range over {
			m[k] = v
		}
		return m
	}
	type fields = map[string]any
	for name, c := range map[string]struct {
		original, draft fields
		newer           bool
		why             string // empty: stays in the thread
	}{
		"to the sender":             {original: original(nil)},
		"follow-up in a thread":     {original: original(fields{"subject": "Re: Offer"})},
		"original gone":             {why: "no longer in the mailbox"},
		"to someone else too":       {original: original(nil), draft: fields{"to": []any{"bob@example.com, eve@example.com"}}, why: "not addressed to the sender"},
		"to someone else":           {original: original(nil), draft: fields{"to": []any{"eve@example.com"}}, why: "not addressed to the sender"},
		"a second address in From":  {original: original(fields{"from": `"eve@example.com, x" <bob@example.com>`}), why: "not addressed to the sender"},
		"other subject":             {original: original(nil), draft: fields{"subject": "Re: Something else"}, why: "subject"},
		"German prefix, 2.0.0":      {original: original(fields{"subject": "AW: Offer"}), draft: fields{"subject": "AW: Offer"}, why: "subject"},
		"German prefix, 2.4.0":      {original: original(fields{"subject": "AW: Offer"}), draft: fields{"subject": "AW: Offer"}, newer: true},
		"Reply-To, 2.0.0":           {original: original(fields{"reply-to": "list@example.com"}), why: "another address"},
		"Reply-To, 2.4.0":           {original: original(fields{"reply-to": "list@example.com"}), draft: fields{"to": []any{"list@example.com"}}, newer: true},
		"past the Reply-To, 2.4.0":  {original: original(fields{"reply-to": "list@example.com"}), newer: true, why: "not addressed to the sender"},
		"same Reply-To":             {original: original(fields{"reply-to": "Bob <BOB@example.com>"})},
		"Cc, 2.0.0":                 {original: original(nil), draft: fields{"cc": "carol@example.com"}, why: "cannot add Cc"},
		"Cc, 2.4.0":                 {original: original(nil), draft: fields{"cc": "carol@example.com"}, newer: true},
		"Cc to the account, 2.4.0":  {original: original(nil), draft: fields{"cc": "carol@example.com, me@example.com"}, newer: true, why: "Cc addresses"},
		"Cc stands in To, 2.4.0":    {original: original(nil), draft: fields{"cc": "Bob@example.com"}, newer: true, why: "Cc addresses"},
		"own Reply-To in the draft": {original: original(nil), draft: fields{"reply-to": "other@example.com"}, why: "sets an address for answers"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			f.tools.newer, f.tools.original = c.newer, c.original
			f.tools.draft = fields{"to": []any{"bob@example.com"}, "subject": "Re: Offer", "body": "Fine.", "bcc": "boss@example.com", "inReplyTo": "<m1@example.com>"}
			for k, v := range c.draft {
				f.tools.draft[k] = v
			}
			row := f.requestPending(t)
			require.Equal(t, "a1", f.tools.calls[1].args["accountId"])
			row, err := f.svc.Approve(t.Context(), row.ID, "u1")
			require.NoError(t, err)
			require.Equal(t, StatusSent, row.Status)
			if c.why != "" {
				require.Contains(t, row.Content["thread"], threadLost)
				require.Contains(t, row.Content["thread"], c.why)
				require.Zero(t, f.tools.count(toolReply))
				require.Equal(t, 1, f.tools.count(toolSend))
				return
			}
			require.Equal(t, threadKept+".", row.Content["thread"])
			require.Zero(t, f.tools.count(toolSend))
			want := fields{"accountName": "work", "folder": "INBOX", "uid": 7, "text": "Fine.", "bcc": "boss@example.com"}
			if cc := row.Content["cc"]; cc != nil {
				want["cc"] = cc
			}
			require.Equal(t, want, f.tools.calls[len(f.tools.calls)-2].args)
			require.Equal(t, sampleDraftRef()["uid"], f.tools.calls[len(f.tools.calls)-1].args["uid"], "the draft is deleted, not the mail it answers")
		})
	}
}

// A reply that would leave its thread between the request and the approval is not sent.
func TestReplyWhoseOriginalIsGoneIsNotSentAsANewMail(t *testing.T) {
	f := newFixture()
	f.tools.original = map[string]any{"from": "bob@example.com", "subject": "Offer"}
	f.tools.draft = map[string]any{"to": []any{"bob@example.com"}, "subject": "Re: Offer", "inReplyTo": "<m1@example.com>"}
	row := f.requestPending(t)
	f.tools.original = nil
	row, err := f.svc.Approve(t.Context(), row.ID, "u1")
	require.NoError(t, err)
	require.Equal(t, StatusChanged, row.Status)
	require.Zero(t, f.tools.count(toolSend)+f.tools.count(toolReply))
}

func TestAttachmentsAreShownSentAndGuarded(t *testing.T) {
	setup := func() *fixture {
		f := newFixture()
		picture := attachment("logo.png", 3)
		picture["contentType"], picture["contentId"] = "image/png", "<logo@x>"
		f.tools.draft["attachments"] = []any{attachment("report.pdf", 5), picture}
		f.tools.draft["htmlContent"] = `<img src="data:image/png;base64,` + base64.StdEncoding.EncodeToString([]byte("png")) + `">`
		f.tools.files = map[string]string{"report.pdf": "hello", "logo.png": "png"}
		return f
	}

	f := setup()
	row := f.requestPending(t)
	require.True(t, row.HasAttachments)
	require.Equal(t, `<img src="cid:logo@x">`, row.Content["html"], "the picture is a reference, as in the draft")
	require.Equal(t, []any{
		map[string]any{"filename": "report.pdf", "contentType": "application/pdf", "size": 5, "sha256": checksum([]byte("hello"))},
		map[string]any{"filename": "logo.png", "contentType": "image/png", "size": 3, "sha256": checksum([]byte("png")), "inline": true},
	}, row.Content["attachments"])

	row, err := f.svc.Approve(t.Context(), row.ID, "u1")
	require.NoError(t, err)
	require.Equal(t, StatusSent, row.Status)
	args := f.tools.calls[len(f.tools.calls)-2].args
	sent := args["attachments"].([]any)
	dir := f.tools.env["IMAP_DOWNLOAD_DIR"]
	require.Equal(t, []any{
		map[string]any{"filename": "report.pdf", "contentType": "application/pdf", "path": dir + "/0"},
		map[string]any{"filename": "logo.png", "contentType": "image/png", "path": dir + "/1", "cid": "logo@x", "contentDisposition": "inline"},
	}, sent)
	require.NoDirExists(t, dir)

	f = setup()
	row = f.requestPending(t)
	f.tools.files["report.pdf"] = "HELLO"
	row, err = f.svc.Approve(t.Context(), row.ID, "u1")
	require.NoError(t, err)
	require.Equal(t, StatusChanged, row.Status, "same name and size, other content")
	require.Zero(t, f.tools.count(toolSend))
}

func TestAttachmentsThatCannotBeToldApartAreRefused(t *testing.T) {
	for name, list := range map[string][]any{
		"same name":      {attachment("a.pdf", 1), attachment("a.pdf", 1)},
		"path":           {attachment("../a.pdf", 1)},
		"no name":        {attachment("", 1)},
		"empty":          {attachment("a.pdf", 0)},
		"too large":      {attachment("a.pdf", maxAttachmentBytes), attachment("b.pdf", 1)},
		"size not right": {attachment("a.pdf", 2)},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			f.tools.draft["attachments"], f.tools.files = list, map[string]string{"a.pdf": "x"}
			_, err := f.svc.RequestSend(t.Context(), testTaskID, testRunID, testAppID, sampleDraftRef())
			require.ErrorIs(t, err, ErrDraftUnusable)
			require.False(t, strings.Contains(err.Error(), "/tmp"))
			require.Empty(t, f.mails.rows)
		})
	}
}
