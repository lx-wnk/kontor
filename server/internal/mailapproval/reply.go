package mailapproval

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
)

const (
	threadKept = "Stays in the thread of the mail it answers"
	threadLost = "Goes out as a new mail outside its thread, because "
)

// replyPrefixRE is what newer servers take for a reply's subject already.
var replyPrefixRE = regexp.MustCompile(`(?i)^(re|aw)\s*:`)

// reply finds the mail a draft answers. Only imap_reply_to_email keeps a thread,
// and it sets the recipients and the subject itself. So args, what that tool needs
// besides the text, is returned only when it sends exactly the draft the operator
// sees; otherwise it is nil. note tells the operator which of the two happens.
func (b *mailbox) reply(ctx context.Context, account mailAccount, inReplyTo string, content map[string]any) (args map[string]any, note string, err error) {
	raw, err := b.Call(ctx, "imap_find_email_by_message_id", map[string]any{"accountId": account.ID, "messageId": inReplyTo})
	if err != nil {
		return nil, "", err
	}
	var found struct {
		Found  bool   `json:"found"`
		Folder string `json:"folder"`
		UID    int    `json:"uid"`
	}
	if err := json.Unmarshal(raw, &found); err != nil {
		return nil, "", fmt.Errorf("parse imap_find_email_by_message_id result: %w", err)
	}
	if !found.Found {
		return nil, threadLost + "that mail is no longer in the mailbox.", nil
	}
	at := map[string]any{"folder": found.Folder, "uid": found.UID}
	raw, err = b.Call(ctx, "imap_get_email", b.with(map[string]any{"folder": found.Folder, "uid": found.UID,
		"bodyFormat": "text", "maxContentLength": 1, "includeAttachmentText": false, "includeHeaders": true}))
	if err != nil {
		return nil, "", err
	}
	var res struct {
		Email struct {
			From    string         `json:"from"`
			Subject string         `json:"subject"`
			Headers map[string]any `json:"headers"`
		} `json:"email"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, "", fmt.Errorf("parse imap_get_email result: %w", err)
	}
	// The same version (2.4.0) added Cc, honours Reply-To and knows "AW:".
	newer, err := b.Takes(ctx, "imap_reply_to_email", "cc")
	if err != nil {
		return nil, "", err
	}

	original := res.Email
	field := func(name string) string { s, _ := content[name].(string); return s }
	if field("replyTo") != "" {
		return nil, threadLost + "it sets an address for answers.", nil
	}

	to, ok := addressSet(original.From)
	if header, has := original.Headers["reply-to"]; has && header != "" {
		s, _ := header.(string)
		wanted, valid := addressSet(s)
		// 2.0.0 ignores Reply-To, 2.1.1 to 2.3.0 honour it and cannot be told apart.
		if !newer && !slices.Equal(wanted, to) {
			return nil, threadLost + "that mail asks for answers to another address, which this version of the mail server does not support.", nil
		}
		to, ok = wanted, valid
	}
	draftTo, valid := addressSet(field("to"))
	if !ok || !valid || !slices.Equal(draftTo, to) {
		return nil, threadLost + "it is not addressed to the sender of that mail alone.", nil
	}

	if cc := field("cc"); cc != "" {
		if !newer {
			return nil, threadLost + "this version of the mail server cannot add Cc to a reply.", nil
		}
		// The server silently leaves out a Cc that is the account's own or in To already.
		addresses, valid := addressSet(cc)
		taken := slices.Clone(to)
		for _, own := range account.Own {
			set, _ := addressSet(own)
			taken = append(taken, set...)
		}
		if !valid || slices.ContainsFunc(addresses, func(a string) bool { return slices.Contains(taken, a) }) {
			return nil, threadLost + "one of its Cc addresses is yours or stands in To already.", nil
		}
		at["cc"] = cc
	}

	subject := "Re: " + original.Subject
	if strings.HasPrefix(original.Subject, "Re: ") || newer && replyPrefixRE.MatchString(original.Subject) {
		subject = original.Subject
	}
	// Versions before 2.4.0 differ on a subject like "AW: …".
	unclear := !newer && !strings.HasPrefix(original.Subject, "Re: ") && replyPrefixRE.MatchString(original.Subject)
	if unclear || field("subject") != subject {
		return nil, threadLost + "its subject is not the one of that mail with “Re: ” in front.", nil
	}
	return at, threadKept + ".", nil
}

// addressSet returns the bare addresses of a header, sorted. It is not ok when
// another parser may read other recipients out of it.
func addressSet(header string) ([]string, bool) {
	list, err := mail.ParseAddressList(header)
	if err != nil {
		return nil, false
	}
	var out []string
	for _, a := range list {
		if strings.Contains(a.Name, "@") && !strings.EqualFold(a.Name, a.Address) {
			return nil, false
		}
		out = append(out, strings.ToLower(a.Address))
	}
	slices.Sort(out)
	return out, len(slices.Compact(slices.Clone(out))) == len(out)
}
