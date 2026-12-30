package mcpapps

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lx-wnk/kontor/server/internal/version"
)

// callToolTimeout bounds one operator-initiated tool call, matching the
// catalogue refresh's own bound.
const callToolTimeout = 30 * time.Second

// CallTool runs one tool on an application's own MCP server and returns the
// raw JSON of its result.
//
// This is an operator action — a human clicked something in the UI — so no
// grant is consulted; grants gate what an *agent* may call. Callers document
// that where they expose it.
func CallTool(ctx context.Context, transport mcp.Transport, name string, args map[string]any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, callToolTimeout)
	defer cancel()
	session, err := OpenTools(ctx, transport)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	return session.Call(ctx, name, args)
}

// ToolSession is one running MCP server, for work that takes several calls.
type ToolSession struct{ session *mcp.ClientSession }

// OpenTools starts the server. ctx has to outlive the session.
func OpenTools(ctx context.Context, transport mcp.Transport) (*ToolSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "agent-dashboard", Version: version.Version}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("mcpapps.OpenTools: %w", err)
	}
	return &ToolSession{session: session}, nil
}

func (s *ToolSession) Close() { _ = s.session.Close() }

// Call runs one tool. A server may answer with structured content or with text
// content holding JSON; the published mail server does the latter, so both are
// accepted and the text body is returned verbatim.
func (s *ToolSession) Call(ctx context.Context, name string, args map[string]any) (json.RawMessage, error) {
	// An empty object, never nil: a nil map marshals to "arguments": null, and
	// a server validating its input against a schema rejects that outright —
	// the published mail server answers "expected record, received null".
	if args == nil {
		args = map[string]any{}
	}
	res, err := s.session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, fmt.Errorf("mcpapps.CallTool %s: %w", name, err)
	}
	if res.IsError {
		return nil, fmt.Errorf("mcpapps.CallTool %s: %s", name, firstText(res))
	}
	if res.StructuredContent != nil {
		encoded, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return nil, fmt.Errorf("mcpapps.CallTool %s: encode structured content: %w", name, err)
		}
		return encoded, nil
	}
	text := firstText(res)
	if text == "" {
		return nil, fmt.Errorf("mcpapps.CallTool %s: the server returned no content", name)
	}
	return json.RawMessage(text), nil
}

// Takes reports whether the server's tool declares that parameter. A server
// drops one it does not know without a word.
func (s *ToolSession) Takes(ctx context.Context, name, param string) (bool, error) {
	for tool, err := range s.session.Tools(ctx, nil) {
		if err != nil {
			return false, fmt.Errorf("mcpapps.Takes %s: %w", name, err)
		}
		if tool.Name != name {
			continue
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			return false, fmt.Errorf("mcpapps.Takes %s: %w", name, err)
		}
		var input struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(raw, &input); err != nil {
			return false, fmt.Errorf("mcpapps.Takes %s: %w", name, err)
		}
		_, ok := input.Properties[param]
		return ok, nil
	}
	return false, nil
}

func firstText(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok && t.Text != "" {
			return t.Text
		}
	}
	return ""
}
