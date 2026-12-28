package cloud

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"syscall"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/sanitize"
	"github.com/lx-wnk/kontor/server/internal/services"
)

// DefaultListTimeout bounds listing an account's cloud sessions when Runner.Timeout is zero.
const DefaultListTimeout = 60 * time.Second

const (
	// listPageLimit is the most the CLI allows per page; it may return fewer.
	listPageLimit = 1000
	// maxListPages bounds the pages one list reads.
	maxListPages = 10
	// maxListLine bounds one stream-json line: a page of 1000 rows.
	maxListLine = 32 << 20
	// listExitGrace is how long the CLI may take to exit once stdin closes.
	listExitGrace = 5 * time.Second
	listStatusOK  = "ok"
	// maxListText matches the import route's title cap, so a listed title can be tracked as is.
	maxListText = 200
)

// listArgs run the CLI as a stream-json host. No prompt is ever sent, so no
// model turn runs. --setting-sources "" keeps the account's hooks from firing
// for every list, and the CLI keeps no transcript of it.
var listArgs = []string{
	"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
	"--strict-mcp-config", "--no-session-persistence", "--setting-sources", "",
}

// listToken matches the CLI's own status words (running, bridge, claude_code_cli…).
var listToken = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// RemoteSession is one cloud session as claude.ai lists it for the account.
// EnvironmentKind "bridge" is a Remote Control session on someone's computer.
type RemoteSession struct {
	ID               string `json:"id"`
	URL              string `json:"url"`
	Title            string `json:"title"`
	Status           string `json:"status"`
	EnvironmentKind  string `json:"environmentKind"`
	ConnectionStatus string `json:"connectionStatus"`
	LifecycleStatus  string `json:"lifecycleStatus"`
	WorkerStatus     string `json:"workerStatus"`
	Origin           string `json:"origin"`
	Repository       string `json:"repository"`
	Branch           string `json:"branch"`
	Model            string `json:"model"`
	LastEventAt      string `json:"lastEventAt"`
	UpdatedAt        string `json:"updatedAt"`
	CreatedAt        string `json:"createdAt"`
	Unread           bool   `json:"unread"`
	Pinned           bool   `json:"pinned"`
}

// SessionList is what ListSessions read. More is true when claude.ai holds
// sessions past the pages read.
type SessionList struct {
	Sessions []RemoteSession
	More     bool
}

type controlRequest struct {
	Type      string         `json:"type"`
	RequestID string         `json:"request_id"`
	Request   map[string]any `json:"request"`
}

type controlResponse struct {
	Type     string `json:"type"`
	Response struct {
		Subtype   string          `json:"subtype"`
		RequestID string          `json:"request_id"`
		Response  json.RawMessage `json:"response"`
		Error     string          `json:"error"`
	} `json:"response"`
}

type listPage struct {
	Status     string           `json:"status"`
	Reason     string           `json:"reason"`
	Message    string           `json:"message"`
	NextCursor string           `json:"next_cursor"`
	Sessions   []map[string]any `json:"sessions"`
}

// ListSessions asks the CLI, under the spawner's account, for the cloud
// sessions claude.ai serves that account (the CLI's list_cloud_sessions
// control request). The CLI signs in itself; Kontor never sees a token.
func (r Runner) ListSessions(ctx context.Context, sp *ent.Spawner) (SessionList, error) {
	if ok, reason := services.ValidateSpawnerCommand(claudeCommand); !ok {
		return SessionList{}, fmt.Errorf("claude command not permitted: %s", reason)
	}
	runCtx, cancel := context.WithTimeout(ctx, r.timeout(DefaultListTimeout))
	defer cancel()

	// #nosec G204 -- the command is the constant "claude" (allow-list checked
	// above), argv is constant and exec.CommandContext uses no shell.
	cmd := exec.CommandContext(runCtx, claudeCommand, listArgs...)
	cmd.Env = childEnv(sp)
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd.Process.Pid) }
	cmd.WaitDelay = killGrace
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return SessionList{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return SessionList{}, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return SessionList{}, ErrClaudeNotFound
		}
		return SessionList{}, fmt.Errorf("claude: %w", err)
	}

	list, answered, listErr := readSessionPages(stdin, stdout)
	_ = stdin.Close()
	// Keep reading so a CLI with more to say never blocks on a full pipe.
	go func() { _, _ = io.Copy(io.Discard, stdout) }()
	exit := time.AfterFunc(listExitGrace, cancel)
	waitErr := cmd.Wait()
	exit.Stop()

	switch {
	case answered:
		return list, listErr
	case ctx.Err() != nil:
		return SessionList{}, fmt.Errorf("claude: %w", ctx.Err())
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		return SessionList{}, ErrTimeout
	case waitErr != nil && cleanStderr(stderr.Bytes()) != "":
		return SessionList{}, fmt.Errorf("claude failed: %s", cleanStderr(stderr.Bytes()))
	case listErr != nil:
		return SessionList{}, listErr
	case waitErr != nil:
		return SessionList{}, fmt.Errorf("claude: %w", waitErr)
	default:
		return SessionList{}, errors.New("claude ended without listing cloud sessions; it may be too old")
	}
}

// readSessionPages sends initialize and then one list request per page, and
// collects the answers. answered is false when no list answer came at all.
func readSessionPages(stdin io.Writer, stdout io.Reader) (SessionList, bool, error) {
	send := func(id string, req map[string]any) error {
		b, _ := json.Marshal(controlRequest{Type: "control_request", RequestID: id, Request: req})
		_, err := stdin.Write(append(b, '\n'))
		return err
	}
	page := 1
	listID := func() string { return fmt.Sprintf("list-%d", page) }
	if err := send("init", map[string]any{"subtype": "initialize"}); err != nil {
		return SessionList{}, false, fmt.Errorf("claude: %w", err)
	}
	if err := send(listID(), map[string]any{"subtype": "list_cloud_sessions", "limit": listPageLimit}); err != nil {
		return SessionList{}, false, fmt.Errorf("claude: %w", err)
	}

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64<<10), maxListLine)
	var list SessionList
	seen := map[string]bool{}
	for sc.Scan() {
		var msg controlResponse
		if json.Unmarshal(sc.Bytes(), &msg) != nil || msg.Type != "control_response" || msg.Response.RequestID != listID() {
			continue
		}
		if msg.Response.Subtype != "success" {
			return SessionList{}, true, fmt.Errorf("claude did not list cloud sessions: %s", displayText(msg.Response.Error))
		}
		var body listPage
		if err := json.Unmarshal(msg.Response.Response, &body); err != nil {
			return SessionList{}, true, errors.New("claude listed cloud sessions in a shape Kontor does not know")
		}
		if body.Status != listStatusOK {
			return SessionList{}, true, listRefusal(body)
		}
		added := 0
		for _, row := range body.Sessions {
			if s, ok := remoteSession(row); ok && !seen[s.ID] {
				seen[s.ID] = true
				list.Sessions = append(list.Sessions, s)
				added++
			}
		}
		if body.NextCursor == "" {
			return list, true, nil
		}
		// A page with nothing new means the cursor went unheard; stop rather than loop.
		if added == 0 || page == maxListPages {
			list.More = true
			return list, true, nil
		}
		page++
		if err := send(listID(), map[string]any{"subtype": "list_cloud_sessions", "limit": listPageLimit, "cursor": body.NextCursor}); err != nil {
			list.More = true
			return list, true, nil
		}
	}
	if err := sc.Err(); err != nil {
		return SessionList{}, false, fmt.Errorf("claude: %w", err)
	}
	return SessionList{}, false, nil
}

func listRefusal(body listPage) error {
	if msg := displayText(body.Message); msg != "" {
		return errors.New(msg)
	}
	return fmt.Errorf("claude did not list cloud sessions (%s: %s)", displayText(body.Status), displayText(body.Reason))
}

// remoteSession maps one row; a row without a valid session ID is dropped.
// Rows are decoded loosely so a field the service reshapes reads as empty
// instead of failing the whole list.
func remoteSession(row map[string]any) (RemoteSession, bool) {
	id, _ := row["id"].(string)
	if !sessionIDPattern.MatchString(id) {
		return RemoteSession{}, false
	}
	return RemoteSession{
		ID:               id,
		URL:              SessionURL(id),
		Title:            displayText(row["title"]),
		Status:           token(row["status"]),
		EnvironmentKind:  token(row["environment_kind"]),
		ConnectionStatus: token(row["connection_status"]),
		LifecycleStatus:  token(row["lifecycle_status"]),
		WorkerStatus:     token(row["worker_status"]),
		Origin:           token(row["origin"]),
		Repository:       displayText(firstString(row["repository"], firstOf(row["other_repositories"]))),
		Branch:           displayText(firstString(row["current_branch"], row["branch"])),
		Model:            displayText(row["model"]),
		LastEventAt:      timestamp(row["last_event_at"]),
		UpdatedAt:        timestamp(row["updated_at"]),
		CreatedAt:        timestamp(row["created_at"]),
		Unread:           row["unread"] == true,
		Pinned:           row["pinned"] == true,
	}, true
}

func firstString(vals ...any) any {
	for _, v := range vals {
		if s, _ := v.(string); s != "" {
			return s
		}
	}
	return nil
}

func firstOf(v any) any {
	if list, _ := v.([]any); len(list) > 0 {
		return list[0]
	}
	return nil
}

func displayText(v any) string {
	s, _ := v.(string)
	text, _ := sanitize.ForDisplayCapped(s, maxListText)
	return text
}

func token(v any) string {
	s, _ := v.(string)
	if !listToken.MatchString(s) {
		return ""
	}
	return s
}

func timestamp(v any) string {
	s, _ := v.(string)
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
