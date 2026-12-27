package hookscript_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/server/internal/hookscript"
	"github.com/lx-wnk/kontor/server/internal/pairing"
)

const testPairingSecret = "0123456789abcdef0123456789abcdef"

const permissionPayload = `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"printf '%s\\n' \"ä\""}}`

const allowBody = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`

// hookCommand returns the installed script, ready to run against url with both
// secrets in place. Its HOME is a temporary directory.
func hookCommand(t *testing.T, url, payload string, args ...string) (cmd *exec.Cmd, home string) {
	t.Helper()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not on PATH")
	}
	home = t.TempDir()
	script, err := hookscript.Install(home)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, secret := range map[string]string{"kontor-hooks-secret": "test-secret", "kontor-pairing-secret": testPairingSecret} {
		if err := os.WriteFile(filepath.Join(home, ".claude", name), []byte(secret+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd = exec.Command("bash", append([]string{script}, args...)...)
	cmd.Stdin = strings.NewReader(payload)
	cmd.Env = []string{"PATH=" + pathEnv(), "HOME=" + home, "KONTOR_URL=" + url}
	return cmd, home
}

// run executes the script and returns its stdout. Whatever it prints IS the
// decision Claude Code acts on, so every case below is really asking: can this
// response make the hook say "allow"?
func run(t *testing.T, srv *httptest.Server, args ...string) string {
	t.Helper()
	cmd, _ := hookCommand(t, srv.URL, permissionPayload, args...)
	return output(t, cmd)
}

func output(t *testing.T, cmd *exec.Cmd) string {
	t.Helper()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("script exited non-zero (%v); Claude Code would report a hook failure", err)
	}
	return string(out)
}

func serve(t *testing.T, status int, contentType, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// serveSigned answers as Kontor does, with a decision signed by secret. mangle,
// when set, changes what is signed or sent.
func serveSigned(t *testing.T, secret, decision string, mangle func(nonce string, request []byte, sig string) (string, []byte, string)) *httptest.Server {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	pairer := pairing.New(path, "13120")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, _ := io.ReadAll(r.Body)
		nonce, body := r.Header.Get("X-Kontor-Nonce"), decision
		if mangle != nil {
			nonce, request, body = mangle(nonce, request, body)
		}
		sig, err := pairer.SignDecision(nonce, request, []byte(decision))
		if err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, sig+"\n"+body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPrintsASignedDecision(t *testing.T) {
	for _, decision := range []string{allowBody, strings.Replace(allowBody, `"allow"`, `"deny","message":"Denied in Kontor."`, 1)} {
		if got := run(t, serveSigned(t, testPairingSecret, decision, nil)); got != decision+"\n" {
			t.Fatalf("stdout = %q, want %q", got, decision)
		}
	}
}

// Kontor's port is free while Kontor is down, and any local process can take
// it: an agent, for one. It must not be able to approve a prompt that way.
func TestPrintsNothingWithoutAValidSignature(t *testing.T) {
	for name, srv := range map[string]*httptest.Server{
		"unsigned":            serve(t, 200, "application/json", allowBody),
		"made-up signature":   serve(t, 200, "", strings.Repeat("a", 64)+"\n"+allowBody),
		"another secret":      serveSigned(t, strings.Repeat("f", 32), allowBody, nil),
		"signed for a replay": serveSigned(t, testPairingSecret, allowBody, func(_ string, r []byte, d string) (string, []byte, string) { return strings.Repeat("0", 32), r, d }),
		"signed for other call": serveSigned(t, testPairingSecret, allowBody, func(n string, _ []byte, d string) (string, []byte, string) {
			return n, []byte(`{"tool_name":"Read"}`), d
		}),
		"changed after signing": serveSigned(t, testPairingSecret, strings.Replace(allowBody, "allow", "deny", 1), func(n string, r []byte, _ string) (string, []byte, string) { return n, r, allowBody }),
	} {
		t.Run(name, func(t *testing.T) {
			if got := run(t, srv); got != "" {
				t.Fatalf("stdout = %q, want nothing", got)
			}
		})
	}
}

func TestPrintsNothingForNoDecision(t *testing.T) {
	if got := run(t, serve(t, 200, "application/json", "{}\n")); got != "" {
		t.Fatalf("stdout = %q, want nothing for an empty object", got)
	}
}

// curl without --fail exits 0 on 4xx and prints the body, so a rotated secret
// once made the hook emit {"error":"unauthorized"} as its decision.
func TestPrintsNothingOnAnErrorStatus(t *testing.T) {
	for _, status := range []int{401, 500} {
		if got := run(t, serve(t, status, "application/json", `{"error":"unauthorized"}`)); got != "" {
			t.Fatalf("stdout = %q, want nothing on %d", got, status)
		}
	}
}

func TestIsSilentAndFastWhenKontorIsNotRunning(t *testing.T) {
	srv := serve(t, 200, "", "")
	srv.Close()
	start := time.Now()
	if got := run(t, srv); got != "" {
		t.Fatalf("stdout = %q, want nothing", got)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %s with nothing on the port", took)
	}
}

// The notification path is fire-and-forget and must never speak on stdout: it
// runs on a hook whose output would otherwise be read the same way.
func TestNotificationPathIsSilent(t *testing.T) {
	if got := run(t, serveSigned(t, testPairingSecret, allowBody, nil), "notification"); got != "" {
		t.Fatalf("stdout = %q, want nothing from the notification path", got)
	}
}

// A session that was running during an update has the script registered as a
// PreToolUse hook, which fires for calls nobody is asked about.
func TestOnlyAPermissionRequestReachesTheServer(t *testing.T) {
	srv, posts := recordPosts(t)
	cmd, _ := hookCommand(t, srv.URL, strings.Replace(permissionPayload, "PermissionRequest", "PreToolUse", 1))
	if got := output(t, cmd); got != "" {
		t.Fatalf("stdout = %q", got)
	}
	select {
	case p := <-posts:
		t.Fatalf("a PreToolUse call was posted to %s", p.path)
	default:
	}
}

func TestSilentWithoutThePairingSecret(t *testing.T) {
	srv, posts := recordPosts(t)
	cmd, home := hookCommand(t, srv.URL, permissionPayload)
	if err := os.Remove(filepath.Join(home, ".claude", "kontor-pairing-secret")); err != nil {
		t.Fatal(err)
	}
	if got := output(t, cmd); got != "" || len(posts) != 0 {
		t.Fatalf("stdout = %q, %d requests; want neither", got, len(posts))
	}
}

// A file to write can be far larger than one process argument may be.
func TestALargeCallIsSentWhole(t *testing.T) {
	big := strings.Repeat("0123456789abcdef", 32*1024)
	payload := strings.Replace(permissionPayload, "printf", big, 1)
	received := make(chan int, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		received <- len(b)
	}))
	t.Cleanup(srv.Close)
	cmd, _ := hookCommand(t, srv.URL, payload)
	output(t, cmd)
	select {
	case n := <-received:
		if n != len(payload) {
			t.Fatalf("server received %d bytes, want %d", n, len(payload))
		}
	default:
		t.Fatal("nothing reached the server")
	}
}

// Claude Code sends SIGTERM when the prompt is cancelled in the terminal; the
// server learns of it by the connection closing.
func TestEndingTheScriptEndsTheRequest(t *testing.T) {
	arrived, gone := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		close(arrived)
		<-r.Context().Done()
		close(gone)
	}))
	t.Cleanup(srv.Close)
	cmd, _ := hookCommand(t, srv.URL, permissionPayload)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	<-arrived
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gone:
	case <-time.After(2 * time.Second):
		t.Error("the request outlived the script")
	}
	_ = cmd.Wait()
}

// Without a secret the bridge cannot authenticate, so it must stay out of the
// way entirely rather than send an unauthenticated request.
func TestSilentWithoutASecret(t *testing.T) {
	srv, posts := recordPosts(t)
	cmd, home := hookCommand(t, srv.URL, permissionPayload)
	if err := os.Remove(filepath.Join(home, ".claude", "kontor-hooks-secret")); err != nil {
		t.Fatal(err)
	}
	if got := output(t, cmd); got != "" || len(posts) != 0 {
		t.Fatalf("stdout = %q, %d requests; want neither", got, len(posts))
	}
}

// The secret must not reach curl through argv: process arguments are readable
// by any process of the same user, and world-readable on a default Linux. The
// hold makes that window continuous rather than a spike.
func TestSecretIsNotPassedInArgv(t *testing.T) {
	dir := t.TempDir()
	script, err := hookscript.Install(dir)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	body, err := readFile(script)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Contains(body, `-H "Authorization: Bearer $secret"`) {
		t.Fatal("the secret is passed to curl as an argument")
	}
	if !strings.Contains(body, "--config <(") {
		t.Fatal("the secret is not fed to curl through a file descriptor")
	}
	if !strings.Contains(body, "--data-binary @-") {
		t.Fatal("the tool call is not fed to curl over stdin")
	}
	if !strings.Contains(body, "noproxy") {
		t.Fatal("no --noproxy: an inherited http_proxy would receive the tool input and the secret")
	}
}

func readFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	return string(b), err
}

func pathEnv() string {
	if p := os.Getenv("PATH"); p != "" {
		return p
	}
	return "/usr/bin:/bin"
}

// runStatusline executes the installed statusline script with payload on stdin.
// The environment is bare: no secret (env or file, HOME is empty) and an
// unroutable URL, so the script exits before the POST and cannot reach anything.
func runStatusline(t *testing.T, payload string, extraEnv ...string) string {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not on PATH")
	}
	dir := t.TempDir()
	script, err := hookscript.InstallStatusline(dir)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	cmd := exec.Command("bash", script)
	cmd.Stdin = strings.NewReader(payload)
	cmd.Env = append([]string{"PATH=" + pathEnv(), "HOME=" + dir, "KONTOR_URL=http://127.0.0.1:1"}, extraEnv...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("script exited non-zero (%v); Claude Code would blank the status line", err)
	}
	return string(out)
}

const statuslinePayload = `{"model":{"id":"claude-opus","display_name":"Opus"},"workspace":{"current_dir":"/home/me/code/myrepo"},"cwd":"/elsewhere","rate_limits":{"five_hour":{"used_percentage":12}}}`

func TestStatuslineDefaultIsAMinimalLine(t *testing.T) {
	got := runStatusline(t, statuslinePayload)
	if got != "[Opus] myrepo\n" {
		t.Fatalf("stdout = %q, want %q", got, "[Opus] myrepo\n")
	}
	if strings.Contains(got, "{") {
		t.Fatalf("stdout = %q, must not echo the raw JSON payload", got)
	}
}

func TestStatuslineDefaultFallsBackToCwd(t *testing.T) {
	got := runStatusline(t, `{"model":{"display_name":"Opus"},"cwd":"/home/me/code/other"}`)
	if got != "[Opus] other\n" {
		t.Fatalf("stdout = %q, want %q", got, "[Opus] other\n")
	}
}

func TestStatuslineDefaultIsEmptyForInvalidJSON(t *testing.T) {
	if got := runStatusline(t, "not json {"); got != "" {
		t.Fatalf("stdout = %q, want nothing for a payload that is not JSON", got)
	}
}

func TestStatuslineChainedCommandOutputIsUnchanged(t *testing.T) {
	got := runStatusline(t, statuslinePayload, "KONTOR_STATUSLINE_CMD=tr a-z A-Z")
	if want := strings.ToUpper(statuslinePayload); got != want {
		t.Fatalf("stdout = %q, want the chained command's output %q", got, want)
	}
}

type recordedPost struct {
	method, path, auth string
	body               []byte
}

// recordPosts serves 204 and records every request. The POST runs in a
// background subshell of the script, so tests read from the channel with a
// timeout instead of assuming it has landed when the script exits.
func recordPosts(t *testing.T) (*httptest.Server, <-chan recordedPost) {
	t.Helper()
	posts := make(chan recordedPost, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		posts <- recordedPost{method: r.Method, path: r.URL.Path, auth: r.Header.Get("Authorization"), body: body}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return srv, posts
}

func statuslineEnvFor(srv *httptest.Server) []string {
	return []string{"KONTOR_URL=" + srv.URL, "KONTOR_HOOKS_SECRET=test-secret", "CLAUDE_CONFIG_DIR=/cfg/acct"}
}

func TestStatuslinePostsOnlyTheRateLimitsBlock(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not on PATH")
	}
	srv, posts := recordPosts(t)
	payload := `{"model":{"display_name":"Opus"},"cwd":"/secret/project","session_id":"s1",` +
		`"rate_limits":{"five_hour":{"used_percentage":12,"resets_at":1790000000},"seven_day":{"used_percentage":3,"resets_at":1790500000}}}`
	runStatusline(t, payload, statuslineEnvFor(srv)...)

	select {
	case got := <-posts:
		if got.method != http.MethodPost || got.path != "/api/hooks/plan-usage" {
			t.Fatalf("request = %s %s, want POST /api/hooks/plan-usage", got.method, got.path)
		}
		if got.auth != "Bearer test-secret" {
			t.Fatalf("Authorization = %q, want the bearer secret", got.auth)
		}
		var gotBody, wantBody any
		if err := json.Unmarshal(got.body, &gotBody); err != nil {
			t.Fatalf("body %q is not JSON: %v", got.body, err)
		}
		want := `{"config_dir":"/cfg/acct","rate_limits":{"five_hour":{"used_percentage":12,"resets_at":1790000000},"seven_day":{"used_percentage":3,"resets_at":1790500000}}}`
		if err := json.Unmarshal([]byte(want), &wantBody); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(gotBody, wantBody) {
			t.Fatalf("body = %s, want exactly %s (nothing but config_dir and rate_limits)", got.body, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no POST reached Kontor")
	}
}

func TestStatuslineSkipsThePostWithoutRateLimits(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not on PATH")
	}
	for name, payload := range map[string]string{
		"no rate_limits key": `{"model":{"display_name":"Opus"},"cwd":"/work/repo"}`,
		"null rate_limits":   `{"model":{"display_name":"Opus"},"rate_limits":null}`,
		"payload not JSON":   "not json {",
	} {
		t.Run(name, func(t *testing.T) {
			srv, posts := recordPosts(t)
			runStatusline(t, payload, statuslineEnvFor(srv)...)
			select {
			case got := <-posts:
				t.Fatalf("unexpected %s %s with body %q", got.method, got.path, got.body)
			case <-time.After(500 * time.Millisecond):
			}
		})
	}
}

// A background subagent's terminal prompt waits for this script, so a Kontor that
// accepts the call and then hangs must not hide it for ten minutes.
func TestASubagentsPromptIsGivenBackSoon(t *testing.T) {
	for name, tc := range map[string]struct{ payload, limit string }{
		"subagent":     {strings.Replace(permissionPayload, "{", `{"agent_id":"a1",`, 1), "-m 30"},
		"main session": {permissionPayload, "-m 590"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd, home := hookCommand(t, "http://127.0.0.1:1", tc.payload)
			bin := filepath.Join(home, "bin")
			args := filepath.Join(home, "args")
			if err := os.MkdirAll(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bin, "curl"), []byte("#!/bin/sh\necho \"$@\" > "+args+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd.Env = append(cmd.Env, "PATH="+bin+":"+os.Getenv("PATH"))
			output(t, cmd)
			got, _ := os.ReadFile(args)
			if !strings.Contains(string(got), tc.limit+" ") {
				t.Fatalf("curl %s, want %s", got, tc.limit)
			}
		})
	}
}
