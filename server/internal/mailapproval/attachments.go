package mailapproval

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// maxAttachmentBytes is what the attachments of one mail may hold together;
// common providers take no more.
const maxAttachmentBytes = 25 << 20

// ErrAttachmentGone is returned for an attachment that is not there any more or
// is no longer the one the operator was asked about.
var ErrAttachmentGone = errors.New("mailapproval: the draft no longer holds this attachment")

// listedAttachment is an attachment as imap_get_email reports it.
type listedAttachment struct {
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int    `json:"size"`
	ContentID   string `json:"contentId"`
}

// attachments reads every attachment of the draft into the mailbox's directory.
// shown is what the operator sees and the hash covers, sent the matching
// argument of the sending tools. The HTML comes back with its pictures as the
// references they are in the draft; the server hands them out written into it.
func (b *mailbox) attachments(ctx context.Context, listed []listedAttachment, html string) (shown, sent []any, _ string, err error) {
	total := 0
	names := map[string]bool{}
	for _, a := range listed {
		// The server finds an attachment by its name or content ID and drops folders from a name.
		if a.Filename != strings.TrimSpace(path.Base(a.Filename)) || names[a.Filename] || a.ContentID != "" && names[a.ContentID] {
			return nil, nil, "", fmt.Errorf("%w: every attachment needs a plain file name of its own", ErrDraftUnusable)
		}
		names[a.Filename], names[a.ContentID] = true, true
		if a.Size == 0 {
			return nil, nil, "", fmt.Errorf("%w: the attachment %q is empty", ErrDraftUnusable, a.Filename)
		}
		total += a.Size
	}
	if total > maxAttachmentBytes {
		return nil, nil, "", fmt.Errorf("%w: its attachments are larger than %d MB", ErrDraftUnusable, maxAttachmentBytes>>20)
	}
	for i, a := range listed {
		file, data, err := b.download(ctx, i, a.Filename)
		if err != nil {
			return nil, nil, "", err
		}
		if len(data) != a.Size {
			return nil, nil, "", fmt.Errorf("%w: the attachment %q could not be told from the others", ErrDraftUnusable, a.Filename)
		}
		show := map[string]any{"filename": a.Filename, "contentType": a.ContentType, "size": a.Size, "sha256": checksum(data)}
		send := map[string]any{"filename": a.Filename, "contentType": a.ContentType, "path": file}
		if cid := strings.Trim(a.ContentID, "<>"); cid != "" && html != "" {
			picture := "data:" + a.ContentType + ";base64," + base64.StdEncoding.EncodeToString(data)
			if strings.Contains(html, picture) {
				html = strings.ReplaceAll(html, picture, "cid:"+cid)
				show["inline"] = true
				send["cid"], send["contentDisposition"] = cid, "inline"
			}
		}
		shown, sent = append(shown, show), append(sent, send)
	}
	return shown, sent, html, nil
}

func (b *mailbox) download(ctx context.Context, index int, filename string) (file string, data []byte, err error) {
	file = filepath.Join(b.dir, strconv.Itoa(index))
	if _, err := b.Call(ctx, "imap_download_attachment", b.with(map[string]any{"filename": filename, "savePath": file, "extractText": false})); err != nil {
		slog.WarnContext(ctx, "mailapproval: attachment not read", "err", err)
		return "", nil, fmt.Errorf("%w: the attachment %q could not be read", ErrDraftUnusable, filename)
	}
	data, err = os.ReadFile(file) // #nosec G304 -- in the directory made for this mailbox
	return file, data, err
}

func checksum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Attachment reads one attachment of a mail that waits for a decision, for the
// operator to look at. It is never another one than the mail will carry.
func (s *Service) Attachment(ctx context.Context, mailID string, index int) (filename string, data []byte, err error) {
	row, err := s.d.Mails.GetByID(ctx, mailID)
	if err != nil {
		return "", nil, fmt.Errorf("mailapproval.Attachment: %w", err)
	}
	list, _ := row.Content["attachments"].([]any)
	if row.Status != StatusPending || index < 0 || index >= len(list) {
		return "", nil, ErrAttachmentGone
	}
	shown, _ := list[index].(map[string]any)
	filename, _ = shown["filename"].(string)
	ctx, cancel := context.WithTimeout(ctx, mailboxTimeout)
	defer cancel()
	box, err := s.openMailbox(ctx, row.ResourceID, row.DraftRef)
	if err != nil {
		return "", nil, err
	}
	defer box.Close()
	if _, data, err = box.download(ctx, index, filename); err != nil {
		return "", nil, err
	}
	if checksum(data) != shown["sha256"] {
		return "", nil, ErrAttachmentGone
	}
	return filename, data, nil
}
