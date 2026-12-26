package pipeline_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/pipeline"
)

// spawnAllow returns the --allowedTools values of a real spawn. Going through the
// spawn is the point: a derivation that is correct but never reaches the command
// line leaves the agent asking for permission anyway.
func spawnAllow(t *testing.T, opts pipeline.SpawnAgentOptions) []string {
	t.Helper()
	opts.Task = &ent.Task{ID: "t-allow", Autonomy: "manual"}
	argv, _ := spawnRecording(t, "", opts)
	return flagValues(argv, "--allowedTools")
}

func TestSpawnStageAgent_PreApprovesTheToolsTheStageRunKeyUnlocks(t *testing.T) {
	allow := spawnAllow(t, pipeline.SpawnAgentOptions{
		TaskAPIToken: "stagerun-tok",
		MCPUrl:       "http://127.0.0.1:13120",
	})
	require.Subset(t, allow, mcp.StageRunAllowedTools(),
		"under --permission-mode default an MCP tool that is not pre-approved raises a "+
			"permission request on its first call, parking the stage run in awaiting_user")
}

func TestSpawnStageAgent_NoStageRunCredentialPreApprovesNoTaskTools(t *testing.T) {
	for name, opts := range map[string]pipeline.SpawnAgentOptions{
		"no credential minted": {MCPUrl: "http://127.0.0.1:13120"},
		"no dashboard URL":     {TaskAPIToken: "stagerun-tok"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, entry := range spawnAllow(t, opts) {
				require.False(t, strings.HasPrefix(entry, "mcp__"+mcp.ServerName+"__"),
					"the spawn config carries no %s server, so nothing may pre-approve its tools, got %q",
					mcp.ServerName, entry)
			}
		})
	}
}
