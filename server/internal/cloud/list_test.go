package cloud

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
)

// fakeListClaude installs a claude that speaks the stream-json control
// protocol: it records argv, env and every request line, answers initialize,
// then answers the Nth list request with pages[N-1]. A page is the JSON of the
// response body; "{id}" in it becomes the request's id.
func fakeListClaude(t *testing.T, pages ...string) string {
	t.Helper()
	dir := t.TempDir()
	var cases strings.Builder
	for i, page := range pages {
		fmt.Fprintf(&cases, "  %d) echo '{\"type\":\"control_response\",\"response\":{\"subtype\":\"success\",\"request_id\":\"'\"$id\"'\",\"response\":%s}}' ;;\n", i+1, page)
	}
	script := fmt.Sprintf(`#!/bin/sh
R=%q
printf '%%s\n' "$@" > "$R/argv"
env > "$R/env"
pwd > "$R/cwd"
echo '{"type":"system","subtype":"hook_started"}'
n=0
while IFS= read -r line; do
  printf '%%s\n' "$line" >> "$R/stdin"
  id=$(printf '%%s' "$line" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p')
  case "$line" in
  *'"initialize"'*) echo '{"type":"control_response","response":{"subtype":"success","request_id":"init","response":{}}}' ;;
  *list_cloud_sessions*)
    n=$((n+1))
    case $n in
%s    esac ;;
  esac
done
`, dir, cases.String())
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil { //nolint:gosec // test fixture must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return dir
}

func TestListSessions_PagesMapsRowsAndSendsNoPrompt(t *testing.T) {
	dir := fakeListClaude(t,
		`{"status":"ok","truncated":true,"next_cursor":"c1","sessions":[`+
			`{"id":"session_bridge001","title":"Fix\u001b[31m login","status":"running","environment_kind":"bridge","connection_status":"connected","lifecycle_status":"active","origin":"claude_code_cli","repository":"acme/app","branch":"main","current_branch":"feat/x","last_event_at":"2026-12-18T10:00:00.5Z","unread":true,"pinned":false,"summary":"secret"},`+
			`{"id":"not-a-session","title":"dropped"},`+
			`{"id":"session_cloud0001","title":"Cloud","status":"Idle Now","environment_kind":"anthropic_cloud","repository":{"owner":"acme"},"last_event_at":"yesterday"}]}`,
		`{"status":"ok","sessions":[{"id":"session_cloud0001","title":"dup"},{"id":"session_later001","lifecycle_status":"archived","other_repositories":["acme/lib"]}]}`,
	)
	cfg := filepath.Join(dir, "account")
	spawnerEnv := map[string]string{"CLAUDE_CONFIG_DIR": cfg}
	for _, k := range blockedEnvKeys {
		t.Setenv(k, "from-process")
		spawnerEnv[k] = "from-spawner"
	}

	list, err := Runner{}.ListSessions(t.Context(), &ent.Spawner{Env: spawnerEnv})
	if err != nil {
		t.Fatal(err)
	}

	if list.More {
		t.Error("More = true after the last page")
	}
	var ids []string
	for _, s := range list.Sessions {
		ids = append(ids, s.ID)
	}
	if got := strings.Join(ids, ","); got != "session_bridge001,session_cloud0001,session_later001" {
		t.Fatalf("ids = %s", got)
	}
	want := RemoteSession{
		ID: "session_bridge001", URL: "https://claude.ai/code/session_bridge001", Title: "Fix[31m login",
		Status: "running", EnvironmentKind: "bridge", ConnectionStatus: "connected", LifecycleStatus: "active",
		Origin: "claude_code_cli", Repository: "acme/app", Branch: "feat/x", LastEventAt: "2026-12-18T10:00:00Z", Unread: true,
	}
	if list.Sessions[0] != want {
		t.Errorf("row 0 = %+v\nwant   %+v", list.Sessions[0], want)
	}
	if s := list.Sessions[1]; s.Status != "" || s.Repository != "" || s.LastEventAt != "" || s.Title != "Cloud" {
		t.Errorf("unexpected shapes must read as empty: %+v", s)
	}

	if got := list.Sessions[2].Repository; got != "acme/lib" {
		t.Errorf("a session without a main repository names its first other one, got %q", got)
	}

	argv := readRecorded(t, dir, "argv")
	if !strings.Contains(argv, "--setting-sources\n\n") || !strings.Contains(argv, "--no-session-persistence") {
		t.Errorf("argv = %q", argv)
	}
	tmp, err := filepath.EvalSymlinks(os.TempDir()) // a symlink on macOS
	if err != nil {
		t.Fatal(err)
	}
	if cwd := strings.TrimSpace(readRecorded(t, dir, "cwd")); cwd != tmp {
		t.Errorf("cwd = %q", cwd)
	}
	env := readRecorded(t, dir, "env")
	if !strings.Contains(env, "CLAUDE_CONFIG_DIR="+cfg+"\n") {
		t.Error("the account's CLAUDE_CONFIG_DIR did not reach the child")
	}
	for _, k := range blockedEnvKeys {
		if envHas(env, k) {
			t.Errorf("%s reached the child", k)
		}
	}
	stdin := readRecorded(t, dir, "stdin")
	if strings.Contains(stdin, `"type":"user"`) {
		t.Error("a prompt was sent")
	}
	if !strings.Contains(stdin, `"request_id":"list-2","request":{"cursor":"c1"`) {
		t.Errorf("second page did not carry the cursor: %s", stdin)
	}
}

func TestListSessions_StopsWhenTheCursorBringsNothingNew(t *testing.T) {
	page := `{"status":"ok","next_cursor":"same","sessions":[{"id":"session_only0001"}]}`
	fakeListClaude(t, page, page, page)

	list, err := Runner{}.ListSessions(t.Context(), &ent.Spawner{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Sessions) != 1 || !list.More {
		t.Errorf("list = %+v", list)
	}
}

func TestListSessions_RefusalBecomesTheError(t *testing.T) {
	fakeListClaude(t, `{"status":"unavailable","reason":"started_by_session","message":"Cloud sessions cannot be used from a program that was started inside a Claude Code session."}`)

	_, err := Runner{}.ListSessions(t.Context(), &ent.Spawner{})
	if err == nil || !strings.Contains(err.Error(), "started inside a Claude Code session") {
		t.Fatalf("err = %v", err)
	}
}

func TestListSessions_OlderCLIThatDoesNotAnswer(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\necho 'unknown option' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil { //nolint:gosec // test fixture must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")

	_, err := Runner{}.ListSessions(t.Context(), &ent.Spawner{})
	if err == nil || !strings.Contains(err.Error(), "unknown option") {
		t.Fatalf("err = %v", err)
	}
}

func TestListSessions_TimesOutAndKillsTheCLI(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nsleep 30\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil { //nolint:gosec // test fixture must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")

	start := time.Now()
	_, err := Runner{Timeout: 200 * time.Millisecond}.ListSessions(t.Context(), &ent.Spawner{})
	if err != ErrTimeout {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}
