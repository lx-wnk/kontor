package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lx-wnk/kontor/sdk"
	"github.com/stretchr/testify/require"
)

// blockLine is one content block of a response, the way Claude Code writes it:
// every block repeats the message.id and the usage.
func blockLine(ts, id, model, block string, out int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"id":%q,"role":"assistant","model":%q,"content":[%s],"usage":{"input_tokens":1000000,"output_tokens":%d}}}`+"\n",
		ts, id, model, block, out)
}

const textBlock, toolBlock = `{"type":"text","text":"hi"}`, `{"type":"tool_use","id":"t1","name":"Bash","input":{}}`

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestParseSessionFile_CountsAMultiBlockResponseOnce(t *testing.T) {
	resetTokenOffsetCache(t)
	const ts = "2026-01-15T10:00:00Z"
	path := writeFile(t, blockLine(ts, "msg_1", "claude-opus-5", textBlock, 1)+
		blockLine(ts, "msg_1", "claude-opus-5", toolBlock, 5)+
		blockLine(ts, "msg_1", "claude-opus-5", toolBlock, 5))

	data, err := ParseSessionFile(path)
	require.NoError(t, err)
	require.Equal(t, sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 5}, data.TokenUsage, "the last usage wins")
	require.Equal(t, 1, data.ConversationTurns)
	require.Equal(t, 2, data.ToolCounts["Bash"], "every block still counts as its own tool call")

	sub, err := ParseSubagentFile(path)
	require.NoError(t, err)
	require.Equal(t, 1_000_005, sub.TokensUsed)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	tail, _ := tailOnlyTokenUsage(string(content))
	require.Equal(t, data.TokenUsage, tail)
}

func TestTokenUsageForFile_ResponseSplitOverTwoReads(t *testing.T) {
	resetTokenOffsetCache(t)
	const ts = "2026-01-15T10:00:00Z"
	first := blockLine(ts, "msg_1", "claude-opus-5", textBlock, 1)
	second := blockLine(ts, "msg_1", "claude-opus-5", toolBlock, 7)
	third := blockLine(ts, "msg_2", "claude-opus-5", textBlock, 3)
	path := writeFile(t, first+second[:40])

	for _, step := range []struct {
		content string
		want    sdk.TokenUsage
	}{
		{first + second[:40], sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 1}},
		{first + second, sdk.TokenUsage{InputTokens: 1_000_000, OutputTokens: 7}},
		{first + second + third, sdk.TokenUsage{InputTokens: 2_000_000, OutputTokens: 10}},
	} {
		require.NoError(t, os.WriteFile(path, []byte(step.content), 0o600))
		got, err := tokenUsageForFile(path)
		require.NoError(t, err)
		require.Equal(t, step.want, got.TokenUsage)
	}
}

func TestTokenUsageForFile_LinesWithoutIDCountEach(t *testing.T) {
	resetTokenOffsetCache(t)
	line := blockLine("2026-01-15T10:00:00Z", "", "claude-opus-5", textBlock, 1)
	got, err := tokenUsageForFile(writeFile(t, line+line))
	require.NoError(t, err)
	require.Equal(t, 2_000_000, got.InputTokens)
}

func TestSessionUsage_CountsAResponseOnceAcrossTheFilesOfASession(t *testing.T) {
	resetTokenOffsetCache(t)
	const ts, model = "2026-01-15T10:00:00Z", "claude-opus-5"
	shared := blockLine(ts, "msg_1", model, textBlock, 0) + blockLine(ts, "msg_2", model, textBlock, 0)
	path := writeFile(t, shared)
	dir := filepath.Join(filepath.Dir(path), "s", "subagents")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "agent-1.jsonl"), []byte(shared+blockLine(ts, "msg_3", model, textBlock, 0)), 0o600))

	for range 2 { // merging must not change the cached file
		usage, cost, err := SessionUsage(path, time.Time{})
		require.NoError(t, err)
		require.Equal(t, 3_000_000, usage.InputTokens)
		require.InDelta(t, 15, cost.Total, 1e-9)
	}
}
