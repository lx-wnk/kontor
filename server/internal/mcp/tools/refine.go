package tools

import (
	"context"
	"maps"
	"os"
	"strings"
	"time"

	refineapi "github.com/lx-wnk/kontor/server/internal/api/refine"
	"github.com/lx-wnk/kontor/server/internal/db/ent"
	"github.com/lx-wnk/kontor/server/internal/db/repo"
	mcp "github.com/lx-wnk/kontor/server/internal/mcp"
	"github.com/lx-wnk/kontor/server/internal/refine"
	"github.com/lx-wnk/kontor/server/internal/services"
)

// refineWait is how long refine_task waits for the answer. MCP clients commonly
// give up on a call after 60 seconds, so it stays well below. A variable for tests.
var refineWait = 30 * time.Second

// RefineDeps holds dependencies required by the refinement MCP tools.
type RefineDeps struct {
	Turns     repo.RefinementTurnRepo
	Tasks     repo.TaskRepo
	StageRuns repo.StageRunRepo
	Runner    *refine.Runner
	Advance   func(ctx context.Context, taskID string) error
	Revoke    func(ctx context.Context, stageRunID string) error
	Broadcast func(ctx context.Context, eventType, taskID string)
	Audit     repo.AuditEventRepo
	// ResolveSpawner returns the spawner, with its model, that refines the task.
	// Nil runs the plain claude CLI.
	ResolveSpawner func(ctx context.Context, taskID string) (*ent.Spawner, services.SpawnerSource, error)
}

// RegisterRefineTools registers the refinement MCP tools into the registry.
func RegisterRefineTools(registry mcp.ToolRegistry, d RefineDeps) {
	registerGetRefineStatus(registry, d)
	registerGetRefineDraft(registry, d)
	registerApproveSpec(registry, d)
	registerRefineTask(registry, d)
	registerInjectConcept(registry, d)
}

// registerInjectConcept exposes the direct concept-inject path: an agent hands a
// finished concept to a task in one call (no refine-agent round-trip), landing it
// draft_ready so approve_spec can freeze it onto the task.
func registerInjectConcept(registry mcp.ToolRegistry, d RefineDeps) {
	registry.Register(&mcp.ToolDef{
		Name:        "inject_concept",
		Description: "Inject a finished concept (spec, plan, toolRequests, optional refinedTitle/sourceBranch/targetBranch) onto a task without spawning a refine agent. Marks the task draft_ready; follow with approve_spec to advance it.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id": map[string]any{"type": "string", "description": "Task ID"},
				"concept": map[string]any{"type": "object", "description": "The finished concept as a JSON object (spec, plan, toolRequests, and optional refinedTitle/sourceBranch/targetBranch routing keys)"},
			},
			"required": []string{"task_id", "concept"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			taskID, err := mcp.StringArg(args, "task_id")
			if err != nil {
				return nil, err
			}
			raw, ok := args["concept"].(map[string]any)
			if !ok || len(raw) == 0 {
				return nil, mcp.Fail("concept must be a non-empty object")
			}
			concept := refine.Concept{Raw: raw}
			if s, ok := raw["refinedTitle"].(string); ok {
				concept.RefinedTitle = s
			}
			if s, ok := raw["sourceBranch"].(string); ok {
				concept.SourceBranch = s
			}
			if s, ok := raw["targetBranch"].(string); ok {
				concept.TargetBranch = s
			}
			if d.Runner == nil {
				return nil, mcp.Fail("refinement runner not available")
			}
			if err := refineapi.InjectConcept(ctx, refineapi.InjectDeps{Turns: d.Turns, Runner: d.Runner}, taskID, concept); err != nil {
				return nil, mcp.Fail("inject_concept: " + err.Error())
			}
			safeBroadcast(d.Broadcast, ctx, "task_updated", taskID)
			status, _ := d.Runner.State(taskID)
			return mcp.OK(map[string]any{"status": status})
		},
	})
}

func registerGetRefineDraft(registry mcp.ToolRegistry, d RefineDeps) {
	registry.Register(&mcp.ToolDef{
		Name:        "get_refine_draft",
		Description: "Read the refinement draft for a task — call this before approve_spec to review the concept the agent produced. Returns status, the parsed concept (or null with a reason), and (when include_turns is true) the full turn history.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id":       map[string]any{"type": "string", "description": "Task ID"},
				"include_turns": map[string]any{"type": "boolean", "description": "Include full turn history (default false)"},
			},
			"required": []string{"task_id"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			taskID, err := mcp.StringArg(args, "task_id")
			if err != nil {
				return nil, err
			}
			if d.Runner == nil {
				return nil, mcp.Fail("refinement runner not available")
			}
			if _, err := d.Tasks.GetByID(ctx, taskID); err != nil {
				return nil, mcp.Fail("task not found: " + taskID)
			}

			status, errMsg := d.Runner.State(taskID)
			resp := map[string]any{"status": status}
			if errMsg != "" {
				resp["error"] = errMsg
			}

			rawTurns, err := d.Turns.ListForTask(ctx, taskID, 0)
			if err != nil {
				return nil, mcp.Fail("get_refine_draft: failed to list turns: " + err.Error())
			}

			if len(rawTurns) == 0 {
				resp["concept"] = nil
				resp["concept_reason"] = "no refinement turns"
			} else if c, ok := refine.ExtractConcept(rawTurns); !ok {
				resp["concept"] = nil
				resp["concept_reason"] = "no parseable json concept block in assistant turns"
			} else {
				// Raw verbatim, except the routing keys carry the effective value
				// approve_spec applies (trimmed; blank or non-string dropped).
				concept := maps.Clone(c.Raw)
				for key, val := range map[string]string{
					"refinedTitle": c.RefinedTitle,
					"sourceBranch": c.SourceBranch,
					"targetBranch": c.TargetBranch,
				} {
					if val == "" {
						delete(concept, key)
					} else {
						concept[key] = val
					}
				}
				resp["concept"] = concept
			}

			includeTurns, _ := args["include_turns"].(bool)
			if includeTurns {
				resp["turns"] = refineapi.NewTurnResponses(rawTurns)
			}

			return mcp.OK(resp)
		},
	})
}

func registerGetRefineStatus(registry mcp.ToolRegistry, d RefineDeps) {
	registry.Register(&mcp.ToolDef{
		Name:        "get_refine_status",
		Description: "Get the current refinement run status for a task.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id": map[string]any{"type": "string", "description": "Task ID"},
			},
			"required": []string{"task_id"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			taskID, err := mcp.StringArg(args, "task_id")
			if err != nil {
				return nil, err
			}
			if d.Runner == nil {
				return nil, mcp.Fail("refinement runner not available")
			}
			status, errMsg := d.Runner.State(taskID)
			resp := map[string]any{"status": status}
			if errMsg != "" {
				resp["error"] = errMsg
			}
			return mcp.OK(resp)
		},
	})
}

func registerApproveSpec(registry mcp.ToolRegistry, d RefineDeps) {
	registry.Register(&mcp.ToolDef{
		Name:        "approve_spec",
		Description: "Confirm the refined spec, freezing it onto the task and advancing it past the backlog stage. Fails when the task has already left the backlog.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id": map[string]any{"type": "string", "description": "Task ID"},
			},
			"required": []string{"task_id"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			taskID, err := mcp.StringArg(args, "task_id")
			if err != nil {
				return nil, err
			}
			task, err := refineapi.Confirm(ctx, refineapi.ConfirmDeps{
				Turns:     d.Turns,
				Tasks:     d.Tasks,
				StageRuns: d.StageRuns,
				Advance:   d.Advance,
				Revoke:    d.Revoke,
				Audit:     d.Audit,
				Runner:    d.Runner,
				Origin:    originFromMCP(ctx),
			}, taskID)
			if err != nil {
				return nil, mcp.Fail("approve_spec: " + err.Error())
			}
			safeBroadcast(d.Broadcast, ctx, "task_updated", taskID)
			return mcp.OK(map[string]any{"task": task})
		},
	})
}

func registerRefineTask(registry mcp.ToolRegistry, d RefineDeps) {
	registry.Register(&mcp.ToolDef{
		Name:        "refine_task",
		Description: "Submit a refinement message for a task in the backlog. Returns the assistant response when it arrives within 30 seconds; otherwise returns status refining while the run goes on: poll get_refine_status until the status is draft_ready or failed, then read the response with get_refine_draft (include_turns: true).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task_id": map[string]any{"type": "string", "description": "Task ID"},
				"message": map[string]any{"type": "string", "description": "Refinement message to submit"},
			},
			"required": []string{"task_id", "message"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*mcp.ToolResult, error) {
			taskID, err := mcp.StringArg(args, "task_id")
			if err != nil {
				return nil, err
			}
			message, err := mcp.StringArg(args, "message")
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(message) == "" {
				return nil, mcp.Fail("message must not be blank")
			}
			if d.Runner == nil {
				return nil, mcp.Fail("refinement runner not available")
			}

			task, err := d.Tasks.GetByID(ctx, taskID)
			if err != nil {
				return nil, mcp.Fail("task not found: " + taskID)
			}
			if err := refineapi.RequireBacklog(task); err != nil {
				return nil, mcp.Fail("refine_task: " + err.Error())
			}

			history, err := d.Turns.ListForTaskNewest(ctx, taskID, 20)
			if err != nil {
				return nil, mcp.Fail("refine_task: failed to fetch history: " + err.Error())
			}

			turns := make([]refine.Turn, 0, len(history))
			for _, t := range history {
				if t.Phase != nil && *t.Phase == "confirmed" {
					continue
				}
				turns = append(turns, refine.Turn{
					Role:    string(t.Role),
					Content: t.Content,
				})
			}

			workDir := task.Cwd
			if workDir == "" {
				workDir, _ = os.Getwd()
			}

			var desc string
			if task.Description != nil {
				desc = *task.Description
			}

			cfg := refine.SpawnConfig{
				TaskTitle:       task.Title,
				TaskDescription: desc,
				History:         turns,
				UserMessage:     message,
				WorkDir:         workDir,
			}

			if d.Runner.IsRunning(taskID) {
				return nil, mcp.Fail("a refinement run is already in progress for this task")
			}

			var spawner *ent.Spawner
			if d.ResolveSpawner != nil {
				if spawner, _, err = d.ResolveSpawner(ctx, taskID); err != nil {
					return nil, mcp.Fail("refine_task: spawner resolution failed: " + err.Error())
				}
			}

			if _, err := d.Turns.Create(ctx, repo.CreateTurnInput{
				TaskID:  taskID,
				Role:    "user",
				Content: message,
			}); err != nil {
				return nil, mcp.Fail("refine_task: failed to store user turn: " + err.Error())
			}

			// MCP tools cannot stream SSE, so a quick answer comes back in one result.
			// The run is detached: it goes on and stores its turn after we stop waiting.
			out, err := d.Runner.Start(taskID, cfg, spawner)
			if err != nil {
				return nil, mcp.Fail("refine_task: " + err.Error())
			}

			var sb strings.Builder
			timeout := time.After(refineWait)
			for open := true; open; {
				var line string
				select {
				case line, open = <-out:
					if !open {
						break
					}
					if sb.Len() > 0 {
						sb.WriteString("\n")
					}
					sb.WriteString(line)
				case <-timeout:
					return mcp.OK(map[string]any{
						"status": refine.StatusRefining,
						"next":   "The refinement is still running. Poll get_refine_status until the status is draft_ready or failed, then read the response with get_refine_draft (include_turns: true). Do not send the message again.",
					})
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}

			status, errMsg := d.Runner.State(taskID)
			resp := map[string]any{
				"status":   status,
				"response": sb.String(),
			}
			if errMsg != "" {
				resp["error"] = errMsg
			}
			return mcp.OK(resp)
		},
	})
}
