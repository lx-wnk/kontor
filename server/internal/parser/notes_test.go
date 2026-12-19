package parser

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var noteClock = time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)

func touch(path string, kind sdk.NoteTouchKind, at time.Time) NoteTouch {
	return NoteTouch{Path: path, Kind: kind, At: at}
}

func toolMessage(t *testing.T, at time.Time, name string, input map[string]string) Message {
	t.Helper()
	in, err := json.Marshal(input)
	require.NoError(t, err)
	content, err := json.Marshal([]toolUseBlock{{Type: "tool_use", ID: "t1", Name: name, Input: in}})
	require.NoError(t, err)
	return Message{Role: "assistant", Timestamp: at, Content: content}
}

func TestCurlNoteTouches(t *testing.T) {
	read, write := sdk.NoteTouchKindRead, sdk.NoteTouchKindWrite
	var zero time.Time
	tests := []struct {
		name    string
		command string
		want    []NoteTouch
	}{
		{"default root expands", `curl -sk -H "Authorization: Bearer $OBSIDIAN_API_KEY" "$OBSIDIAN_BASE_URL/vault/${OBSIDIAN_ROOT:-claude-memory}/private/kontor/sessions/hub.md"`,
			[]NoteTouch{touch("claude-memory/private/kontor/sessions/hub.md", read, zero)}},
		{"literal root", `curl -sk "$OBSIDIAN_BASE_URL/vault/claude-memory/misc/tools.md"`,
			[]NoteTouch{touch("claude-memory/misc/tools.md", read, zero)}},
		{"PUT is a write", `curl -sk -X PUT -H "Content-Type: text/markdown" --data-binary @note.md "$OBSIDIAN_BASE_URL/vault/claude-memory/work/x.md"`,
			[]NoteTouch{touch("claude-memory/work/x.md", write, zero)}},
		{"--request PATCH is a write", `curl --request PATCH "$B/vault/claude-memory/work/x.md"`,
			[]NoteTouch{touch("claude-memory/work/x.md", write, zero)}},
		{"-XPOST without a space is a write", `curl -XPOST "$B/vault/claude-memory/work/x.md"`,
			[]NoteTouch{touch("claude-memory/work/x.md", write, zero)}},
		{"a method stays in its own segment", `curl -X PUT "$B/vault/claude-memory/a.md" && curl "$B/vault/claude-memory/b.md"`,
			[]NoteTouch{touch("claude-memory/a.md", write, zero), touch("claude-memory/b.md", read, zero)}},
		{"a bare variable is dropped", `curl "$OBSIDIAN_BASE_URL/vault/$R/x.md"`, nil},
		{"a braced variable without default is dropped", `curl "$B/vault/${ROOT}/x.md"`, nil},
		{"a command substitution is dropped", `for f in a b; do curl "$B/vault/claude-memory/$(echo $f).md"; done`, nil},
		{"percent-encoding is decoded", `curl "$B/vault/claude-memory/Meine%20Notiz%20%C3%BCber.md"`,
			[]NoteTouch{touch("claude-memory/Meine Notiz über.md", read, zero)}},
		{"a directory listing is dropped", `curl "$B/vault/claude-memory/private/"`, nil},
		{"a query string is cut", `curl "$B/vault/claude-memory/x.md?raw=1"`,
			[]NoteTouch{touch("claude-memory/x.md", read, zero)}},
		{"no vault URL", `ls -la`, nil},
		{"a backslash continuation keeps the method with its URL", "curl -sk -X PUT \\\n  \"$B/vault/claude-memory/work/x.md\"", []NoteTouch{touch("claude-memory/work/x.md", write, zero)}},
		{"a write through a variable assigned earlier is a write", `F="$OBSIDIAN_BASE_URL/vault/${OBSIDIAN_ROOT:-claude-memory}/private/kontor/sessions/hub.md"; curl -sk -X PUT --data-binary @n.md "$F"`,
			[]NoteTouch{touch("claude-memory/private/kontor/sessions/hub.md", write, zero)}},
		{"a variable built from another resolves", "ROOT=\"${OBSIDIAN_ROOT:-claude-memory}\"\nBASE=\"$OBSIDIAN_BASE_URL/vault/$ROOT/private/sessions\"\ncurl -sk \"${BASE}/_index.md\"",
			[]NoteTouch{touch("claude-memory/private/sessions/_index.md", read, zero)}},
		{"an assignment alone touches nothing", `URL="$B/vault/claude-memory/x.md"`, nil},
		{"a single-quoted value stays literal", `R='$HOME'; curl "$B/vault/$R/x.md"`, nil},
		{"an unassigned variable is still dropped", `F="$B/vault/claude-memory/x.md"; curl "$G"`, nil},
		{"a path over the length cap is dropped", `curl "$B/vault/` + strings.Repeat("a", 600) + `.md"`, nil},
		{"heredoc body vault URL is not a touch",
			"curl -sk \"$B/vault/claude-memory/real.md\" <<'EOF'\nSee $OBSIDIAN_BASE_URL/vault/claude-memory/false.md\nEOF",
			[]NoteTouch{touch("claude-memory/real.md", read, zero)}},
		{"curl -d arg does not pollute var table",
			`curl -sk "$B/vault/claude-memory/real.md" -d path=x.md; curl "$B/vault/claude-memory/$path"`,
			[]NoteTouch{touch("claude-memory/real.md", read, zero)}},
		{"export F=... is a write",
			`export F="$OBSIDIAN_BASE_URL/vault/${OBSIDIAN_ROOT:-claude-memory}/private/sessions/hub.md"; curl -X PUT "$F"`,
			[]NoteTouch{touch("claude-memory/private/sessions/hub.md", write, zero)}},
		{"subshell F=... resolves to a read",
			`(F="$OBSIDIAN_BASE_URL/vault/${OBSIDIAN_ROOT:-claude-memory}/private/sessions/hub.md"; curl "$F")`,
			[]NoteTouch{touch("claude-memory/private/sessions/hub.md", read, zero)}},
		{"an assignment after then is at command position",
			`if true; then F="$B/vault/claude-memory/x.md"; curl -X PUT "$F"; fi`,
			[]NoteTouch{touch("claude-memory/x.md", write, zero)}},
		{"a second assignment of a prefix run resolves",
			`ROOT="claude-memory" N="$B/vault/$ROOT/x.md"; curl -X PUT "$N"`,
			[]NoteTouch{touch("claude-memory/x.md", write, zero)}},
		{"local with a flag is an assignment",
			`f(){ local -r F="$B/vault/claude-memory/x.md"; curl -X PUT "$F"; }; f`,
			[]NoteTouch{touch("claude-memory/x.md", write, zero)}},
		{"a here-string does not hide later lines",
			"base64 -d <<< SGVsbG8\ncurl \"$B/vault/claude-memory/a.md\"",
			[]NoteTouch{touch("claude-memory/a.md", read, zero)}},
		{"an unclosed heredoc does not hide later lines",
			"curl -d \"a << b\" x\ncurl \"$B/vault/claude-memory/a.md\"",
			[]NoteTouch{touch("claude-memory/a.md", read, zero)}},
		{"a tab-indented heredoc closes",
			"cat <<-EOF\n\tsee /vault/claude-memory/false.md\n\tEOF\ncurl \"$B/vault/claude-memory/a.md\"",
			[]NoteTouch{touch("claude-memory/a.md", read, zero)}},
		{"two heredocs on one line are both stripped",
			"cat <<A && cat <<'B-2'\n/vault/claude-memory/fa.md\nA\n/vault/claude-memory/fb.md\nB-2\ncurl \"$B/vault/claude-memory/a.md\"",
			[]NoteTouch{touch("claude-memory/a.md", read, zero)}},
		{"a body line ending in a backslash swallows the closer, as in bash",
			"cat <<EOF\nfoo \\\nEOF\ncurl \"$B/vault/claude-memory/a.md\"", nil},
		{"a quoted-delimiter body line ending in a backslash does not swallow the closer",
			"cat <<'EOF'\nfoo \\\nEOF\ncurl \"$B/vault/claude-memory/a.md\"",
			[]NoteTouch{touch("claude-memory/a.md", read, zero)}},
		{"an assignment inside a group command resolves",
			`{ F="$B/vault/claude-memory/x.md"; curl -X PUT "$F"; }`,
			[]NoteTouch{touch("claude-memory/x.md", write, zero)}},
		{"a ${F=...} expansion is not an assignment",
			`echo "${F=$B/vault/claude-memory/x.md}"; curl -X PUT "$F"`, nil},
		{"awk braces without a space are not an assignment",
			`a="claude-memory/x.md"; awk '{a=1} END{print a}' f; curl "$B/vault/$a"`,
			[]NoteTouch{touch("claude-memory/x.md", read, zero)}},
		{"awk braces with a space are not an assignment",
			`a="claude-memory/x.md"; awk '{ a=1 }' f; curl "$B/vault/$a"`,
			[]NoteTouch{touch("claude-memory/x.md", read, zero)}},
		{"a multi-line quoted string is not a read",
			"git commit -m \"docs\ncurl $B/vault/claude-memory/x.md\"", nil},
		{"a vault URL outside a curl call is not a touch",
			`echo "$B/vault/claude-memory/x.md"`, nil},
		{"a prefix assignment only reaches its own command",
			`F="$B/vault/claude-memory/x.md" true; curl "$F"`, nil},
		{"a command the parser rejects touches nothing",
			`curl "$B/vault/claude-memory/x.md`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, curlNoteTouches(tt.command))
		})
	}
}

func TestNoteTouchesOf(t *testing.T) {
	read, write := sdk.NoteTouchKindRead, sdk.NoteTouchKindWrite
	at := noteClock
	tests := []struct {
		name string
		msg  Message
		want []NoteTouch
	}{
		{"MCP read_note", toolMessage(t, at, "mcp__obsidian__obsidian_read_note", map[string]string{"vault": "mainvault", "path": "claude-memory/a.md"}),
			[]NoteTouch{touch("claude-memory/a.md", read, at)}},
		{"MCP edit_note", toolMessage(t, at, "mcp__obsidian__obsidian_edit_note", map[string]string{"path": "claude-memory/a.md"}),
			[]NoteTouch{touch("claude-memory/a.md", write, at)}},
		{"MCP create_note", toolMessage(t, at, "mcp__obsidian__obsidian_create_note", map[string]string{"path": "claude-memory/a.md"}),
			[]NoteTouch{touch("claude-memory/a.md", write, at)}},
		{"MCP search is ignored", toolMessage(t, at, "mcp__obsidian__obsidian_search_vault", map[string]string{"query": "x", "path": "claude-memory/a.md"}), nil},
		{"Read of an absolute note path is a read", toolMessage(t, at, "Read", map[string]string{"file_path": "/Users/me/Vault/claude-memory/a.md"}),
			[]NoteTouch{touch("/Users/me/Vault/claude-memory/a.md", read, at)}},
		{"Edit is a write", toolMessage(t, at, "Edit", map[string]string{"file_path": "/v/claude-memory/a.md", "old_string": "x"}),
			[]NoteTouch{touch("/v/claude-memory/a.md", write, at)}},
		{"Write is a write", toolMessage(t, at, "Write", map[string]string{"file_path": "/v/claude-memory/a.md"}),
			[]NoteTouch{touch("/v/claude-memory/a.md", write, at)}},
		{"MultiEdit is a write", toolMessage(t, at, "MultiEdit", map[string]string{"file_path": "/v/claude-memory/a.md"}),
			[]NoteTouch{touch("/v/claude-memory/a.md", write, at)}},
		{"Kontor's own obsidian_read is root-relative", toolMessage(t, at, "mcp__kontor__obsidian_read", map[string]string{"path": "x/a.md"}),
			[]NoteTouch{{Path: "x/a.md", Kind: read, At: at, RootRelative: true}}},
		{"Kontor's own obsidian_write is a root-relative write", toolMessage(t, at, "mcp__obsidian__obsidian_write", map[string]string{"path": "a.md", "content": "x"}),
			[]NoteTouch{{Path: "a.md", Kind: write, At: at, RootRelative: true}}},
		{"Kontor's own obsidian_search is ignored", toolMessage(t, at, "mcp__kontor__obsidian_search", map[string]string{"query": "a.md"}), nil},
		{"Read of a relative path is ignored", toolMessage(t, at, "Read", map[string]string{"file_path": "claude-memory/a.md"}), nil},
		{"Read of a non-note file is ignored", toolMessage(t, at, "Read", map[string]string{"file_path": "/v/claude-memory/a.go"}), nil},
		{"a path over the length cap is dropped", toolMessage(t, at, "mcp__obsidian__obsidian_read_note", map[string]string{"path": strings.Repeat("a", 600) + ".md"}), nil},
		{"Bash carries the message time", toolMessage(t, at, "Bash", map[string]string{"command": `curl "$B/vault/claude-memory/a.md"`}),
			[]NoteTouch{touch("claude-memory/a.md", read, at)}},
		{"a user message is ignored", Message{Role: "user", Timestamp: at, Content: json.RawMessage(`[{"type":"tool_result","tool_use_id":"t1"}]`)}, nil},
		{"string content is ignored", Message{Role: "assistant", Timestamp: at, Content: json.RawMessage(`"hello"`)}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, noteTouchesOf(tt.msg))
		})
	}
}

func TestMergeNoteTouches(t *testing.T) {
	read, write := sdk.NoteTouchKindRead, sdk.NoteTouchKindWrite
	now := noteClock

	t.Run("keeps the newest touch per path and kind, newest first", func(t *testing.T) {
		got := mergeNoteTouches(
			[]NoteTouch{touch("a.md", read, now.Add(-5*time.Minute))},
			[]NoteTouch{touch("a.md", read, now.Add(-time.Minute)), touch("a.md", write, now.Add(-2*time.Minute))},
		)
		assert.Equal(t, []NoteTouch{touch("a.md", read, now.Add(-time.Minute)), touch("a.md", write, now.Add(-2*time.Minute))}, got)
	})

	t.Run("keeps a root-relative touch apart from a vault-relative one of the same path", func(t *testing.T) {
		rootRel := NoteTouch{Path: "a.md", Kind: read, At: now, RootRelative: true}
		got := mergeNoteTouches(nil, []NoteTouch{touch("a.md", read, now), rootRel})
		assert.ElementsMatch(t, []NoteTouch{touch("a.md", read, now), rootRel}, got)
	})

	t.Run("keeps the whole session's touches and drops untimed ones", func(t *testing.T) {
		got := mergeNoteTouches(nil, []NoteTouch{
			touch("old.md", read, now.Add(-24*time.Hour)),
			touch("untimed.md", read, time.Time{}),
		})
		assert.Equal(t, []NoteTouch{touch("old.md", read, now.Add(-24*time.Hour))}, got)
	})

	t.Run("caps at the newest maxNoteTouches", func(t *testing.T) {
		var add []NoteTouch
		for i := range maxNoteTouches + 10 {
			add = append(add, touch(fmt.Sprintf("n%03d.md", i), write, now.Add(-time.Duration(i)*time.Second)))
		}
		got := mergeNoteTouches(nil, add)
		require.Len(t, got, maxNoteTouches)
		assert.Equal(t, "n000.md", got[0].Path)
		assert.Equal(t, fmt.Sprintf("n%03d.md", maxNoteTouches-1), got[maxNoteTouches-1].Path)
	})
}
