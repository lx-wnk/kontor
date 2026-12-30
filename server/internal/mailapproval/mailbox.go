package mailapproval

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lx-wnk/kontor/server/internal/mcpapps"
)

// ToolSession is an application's running MCP server.
type ToolSession interface {
	Call(ctx context.Context, tool string, args map[string]any) (json.RawMessage, error)
	// Takes reports whether the tool declares that parameter.
	Takes(ctx context.Context, tool, param string) (bool, error)
	Close()
}

// OpenStdio is the production Deps.Open: it starts the application's own server.
func OpenStdio(ctx context.Context, entry mcpapps.ServerEntry, env map[string]string) (ToolSession, error) {
	transport, err := mcpapps.StdioTransport(entry, env)
	if err != nil {
		return nil, err
	}
	session, err := mcpapps.OpenTools(ctx, transport)
	if err != nil {
		return nil, err
	}
	return session, nil
}

// mailboxTimeout bounds everything done with a mailbox in one go. Attachments
// are read and sent within it.
const mailboxTimeout = 3 * time.Minute

// mailbox is an application's mail server, running for one draft.
type mailbox struct {
	ToolSession
	entry mcpapps.ServerEntry
	env   map[string]string
	// ref addresses the draft in a tool call: accountName, folder, uid.
	ref map[string]any
	// dir is where the server and Kontor hand each other attachments.
	dir string
}

// openMailbox starts the application's server; ctx has to outlive the mailbox.
func (s *Service) openMailbox(ctx context.Context, resourceID string, draftRef map[string]any) (*mailbox, error) {
	entry, env, err := s.loadApp(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "kontor-mail-")
	if err != nil {
		return nil, err
	}
	// imap-mcp-server from 2.3.0 on reads and writes files only in this directory.
	withDir := map[string]string{"IMAP_DOWNLOAD_DIR": dir}
	for k, v := range env {
		if k != "IMAP_DOWNLOAD_DIR" {
			withDir[k] = v
		}
	}
	session, err := s.d.Open(ctx, entry, withDir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("%w: %w", ErrDraftUnreadable, err)
	}
	box := &mailbox{ToolSession: session, entry: entry, env: env, dir: dir, ref: map[string]any{}}
	for from, to := range map[string]string{"account": "accountName", "uid": "uid", "folder": "folder"} {
		if v, ok := draftRef[from]; ok {
			box.ref[to] = v
		}
	}
	return box, nil
}

func (b *mailbox) Close() {
	b.ToolSession.Close()
	_ = os.RemoveAll(b.dir)
}

// with returns the draft's address plus args.
func (b *mailbox) with(args map[string]any) map[string]any {
	out := maps.Clone(b.ref)
	maps.Copy(out, args)
	return out
}

// mailAccount is what the server's settings file says about an account and none
// of its tools reports.
type mailAccount struct {
	ID string
	// Bcc are the addresses the server adds to every mail it sends.
	Bcc string
	// Own are the account's addresses; the server leaves them out of a reply's Cc.
	Own []string
}

// readAccount reads the settings of imap-mcp-server where 2.0.0 to 2.4.0 look for
// them: under the HOME the server is started with.
func readAccount(entry mcpapps.ServerEntry, env map[string]string, account string) (mailAccount, error) {
	home := cmp.Or(env["HOME"], entry.Env["HOME"])
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return mailAccount{}, err
		}
	}
	raw, err := os.ReadFile(filepath.Join(home, ".imap-mcp", "accounts.json")) // #nosec G304 -- the operator's own home
	if err != nil {
		return mailAccount{}, err
	}
	var accounts []struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		User        string   `json:"user"`
		Email       string   `json:"email"`
		AllowedFrom []string `json:"allowedFrom"`
		DefaultBcc  any      `json:"defaultBcc"`
	}
	if err := json.Unmarshal(raw, &accounts); err != nil {
		return mailAccount{}, err
	}
	for _, a := range accounts {
		// Without a name the server takes the only account there is.
		if a.Name != account && (account != "" || len(accounts) != 1) {
			continue
		}
		out := mailAccount{ID: a.ID, Own: append(a.AllowedFrom, a.User, a.Email)}
		switch v := a.DefaultBcc.(type) {
		case nil:
		case string:
			out.Bcc = strings.TrimSpace(v)
		case []any:
			addresses := make([]string, 0, len(v))
			for _, address := range v {
				s, ok := address.(string)
				if !ok {
					return mailAccount{}, errors.New("unexpected defaultBcc")
				}
				addresses = append(addresses, s)
			}
			out.Bcc = strings.Join(addresses, ", ")
		default:
			return mailAccount{}, errors.New("unexpected defaultBcc")
		}
		return out, nil
	}
	return mailAccount{}, errors.New("account not found")
}
