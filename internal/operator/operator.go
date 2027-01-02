// Package operator gives her turn the engine's own MCP server: start_agent, which starts an agent
// in one of the person's projects, and undo, which takes back what her file tools changed outside
// her folder (docs/architecture.md § 5.4, § 5.6).
package operator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// The engine's server, as Claude Code names it and its tools.
const (
	ServerName = "assistant"
	AgentTool  = "mcp__assistant__start_agent"
	UndoTool   = "mcp__assistant__undo"
)

// AutoMCPConfig writes the MCP configuration of her turn in the thread name, in auto mode, and
// returns its path (docs/architecture.md § 2): the person's own servers, as their Claude Code
// loads them in every folder, then hers (mcp.json), which win on a name both have, then the
// engine's server. Each server is passed on as written.
func AutoMCPConfig(p home.Paths, name string) (string, error) {
	if !door.ValidThread(name) {
		return "", errors.New("bad thread name")
	}
	servers := map[string]json.RawMessage{}
	theirs, err := serversIn(PersonConfig())
	if err != nil {
		return "", err
	}
	hers, err := serversIn(filepath.Join(p.Home, "mcp.json"))
	if err != nil {
		return "", err
	}
	for _, m := range []map[string]json.RawMessage{theirs, hers} {
		for n, s := range m {
			servers[n] = s
		}
	}
	engine, err := json.Marshal(map[string]any{"command": p.Engine, "args": []string{"mcp-operator", p.Home, name}})
	if err != nil {
		return "", err
	}
	servers[ServerName] = engine
	b, err := json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
	if err != nil {
		return "", err
	}
	dir := filepath.Join(p.State, "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "operator-"+name+".json")
	return path, os.WriteFile(path, b, 0o600)
}

// PersonConfig is the file where the person's Claude Code keeps the servers it loads in every
// folder: .claude.json in CLAUDE_CONFIG_DIR when it is set, in their home folder otherwise.
func PersonConfig() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, ".claude.json")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude.json")
}

// serversIn reads the mcpServers of a configuration file, each as written; a missing file has
// none.
func serversIn(path string) (map[string]json.RawMessage, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if f.MCPServers == nil {
		return map[string]json.RawMessage{}, nil
	}
	return f.MCPServers, nil
}

// Server is the engine's MCP server for the operator of one thread.
type Server struct {
	Thread thread.Thread
	Agents *agent.Agents
	// Undo lists what her turns changed outside her folder, or takes one back, and returns what she
	// is told.
	Undo func(turn string) (string, error)
}

// Tools are the server's tools.
var Tools = []mcp.Tool{
	{
		Name: "start_agent",
		Description: "Start an agent in one of the person's projects (settings/projects.json): a Claude Code session of " +
			"its own, in auto mode, in the project's folder, in the background. You get its id at once. Its instruction " +
			"is yours, complete: the agent knows only it and the project. Its closed state (done, failed, waiting for you) comes to your journal; its last message goes to the " +
			"person, and their answer under it goes back to it.",
		InputSchema: mcp.Object(map[string]any{
			"project":     map[string]any{"type": "string", "description": "the project's name, in settings/projects.json"},
			"instruction": map[string]any{"type": "string", "description": "what the agent is to do, complete: it knows only this and the project"},
		}, "project", "instruction"),
	},
	{
		Name: "undo",
		Description: "What your file tools changed outside your folder, the last 30 days, and taking it back. " +
			"Without turn: the turns that changed something, the newest first, each with the files it created, changed or " +
			"deleted. With turn: puts each of those files back as it was before that turn, at once, without a card; a file " +
			"the person changed since is left as it is, and said. What it puts back can be taken back too. Use it when they " +
			"ask to undo what you did, or when you got something wrong. What your shell changed is not kept.",
		InputSchema: mcp.Object(map[string]any{
			"turn": map[string]any{"type": "string", "description": "the turn to take back, as listed; leave empty to list"},
		}),
	},
}

// Serve answers the operator's calls on r and w.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	return mcp.Serve(r, w, ServerName, Tools, func(tool string, args json.RawMessage) (string, bool) {
		switch tool {
		case "start_agent":
			if s.Agents == nil {
				return "agents are not available", true
			}
			var q StartAgent
			if err := json.Unmarshal(args, &q); err != nil {
				return "bad arguments: " + err.Error(), true
			}
			return s.startAgent(ctx, q)
		case "undo":
			if s.Undo == nil {
				return "undo is not available", true
			}
			var q struct {
				Turn string `json:"turn"`
			}
			if err := json.Unmarshal(args, &q); err != nil {
				return "bad arguments: " + err.Error(), true
			}
			text, err := s.Undo(strings.TrimSpace(q.Turn))
			if err != nil {
				return err.Error(), true
			}
			return text, false
		}
		return "unknown tool", true
	})
}

// StartAgent is a call of the start_agent tool.
type StartAgent struct {
	Project     string `json:"project"`
	Instruction string `json:"instruction,omitempty"`
}

// startAgent starts an agent on her instruction (docs/architecture.md § 5.4).
func (s *Server) startAgent(_ context.Context, q StartAgent) (string, bool) {
	instruction := strings.TrimSpace(q.Instruction)
	if instruction == "" {
		return "An agent knows only its instruction and the project: write it, complete.", true
	}
	rec, err := s.Agents.Start(s.Thread, q.Project, instruction)
	if err != nil {
		return err.Error(), true
	}
	b, _ := json.Marshal(map[string]string{"agent": rec.ID, "state": string(rec.State)})
	return string(b), false
}
