// Package operator gives the operator her tools: her folder's file tools, and the engine's own MCP
// server with read, which starts a web run on the person's words, or on hers while her conversation
// read no outside content (§ 3.3, #13), and returns its closed state, validated values and text (#5), propose, which proposes a right to
// the person, start_agent, which starts an agent in one of their projects, run_command, which runs
// one of their named commands (#24), undo, which takes back what she changed in their folders (#22), and desk, which drives their desktop on their own message
// (§ 3.10).
package operator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/desk"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/memory"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// The engine's server, as Claude Code names it and its tools.
const (
	ServerName  = "assistant"
	ReadTool    = "mcp__assistant__read"
	ProposeTool = "mcp__assistant__propose"
	AgentTool   = "mcp__assistant__start_agent"
	DepositTool = "mcp__assistant__deposit"
	CommandTool = "mcp__assistant__run_command"
	UndoTool    = "mcp__assistant__undo"
)

// FileTools are the operator's file tools.
var FileTools = []string{"Read", "Grep", "Glob", "Edit", "Write"}

// ShellTool is her shell: Claude Code's Bash, in its sandbox, network closed, writing neither her
// memory nor her rules, and the folders given for writing (#21, #23, I23). Each call marks her conversation: the sandbox cannot hold what
// a command reads to her clean folder (docs/security.md § 9).
const ShellTool = "Bash"

// BuiltIn are the operator's built-in tools: her file tools and her shell.
var BuiltIn = append(append([]string{}, FileTools...), ShellTool)

// Allow is what the operator may do without asking: read her folder (the floor denies the inbox
// and what only the engine reads), write her memory (the floor denies her rules), run commands in
// her sandbox, and call the engine's tools.
func Allow(p home.Paths) []string {
	h := "/" + p.Home
	return []string{"Read(" + h + "/**)", "Grep", "Glob", "Edit(" + h + "/memory/**)", ShellTool, ReadTool, ProposeTool, AgentTool, DepositTool, CommandTool, UndoTool}
}

// MCPConfig writes the MCP configuration of the operator's run in the thread name, and returns its
// path: the engine's server, the approval server when approvals go through the doors, and the
// person's servers she is given (ReachOf).
func MCPConfig(p home.Paths, name string, approvals bool, theirs map[string]mcp.Server) (string, error) {
	if !door.ValidThread(name) {
		return "", errors.New("bad thread name")
	}
	servers := map[string]any{}
	for n, s := range theirs {
		servers[n] = s
	}
	servers[ServerName] = map[string]any{"command": p.Engine, "args": []string{"mcp-operator", p.Home, name}}
	if approvals {
		servers["assistant-ask"] = door.RefuseServer(p)
	}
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

// Proposer proposes a right to the person; it returns what the operator is told.
type Proposer func(args json.RawMessage) (string, error)

// Proposal is what the operator passes to propose.
type Proposal struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Item    string `json:"item"`
	Why     string `json:"why"`
}

// Server is the engine's MCP server for the operator of one thread.
type Server struct {
	Readers *reader.Readers
	Thread  thread.Thread
	Propose Proposer
	Agents  *agent.Agents
	// Deposit puts a file of her inbox in a folder of the person's drive (#64).
	Deposit func(ctx context.Context, resource, file string, values map[string]string) error
	// Command runs one of the person's named commands with its arguments (#24), and returns what
	// she is told.
	Command func(ctx context.Context, name string, args map[string]string) (string, error)
	// Undo lists what her turns changed in the person's folders, or takes one back (#22), and
	// returns what she is told.
	Undo func(turn string) (string, error)
}

// Tools are the server's tools.
var Tools = []mcp.Tool{
	{
		Name: "start_agent",
		Description: "Start an agent in one of the person's projects (settings/projects.json): a Claude Code session of " +
			"its own, in the project's folder, in the background. You get its id at once. Its instruction is yours, " +
			"complete (the agent knows only it and the project); without one, the person's message that started this " +
			"turn. Its closed state (done, failed, waiting for you) comes to your journal; its last message goes to the " +
			"person, and their answer under it goes back to it.",
		InputSchema: mcp.Object(map[string]any{
			"project":     map[string]any{"type": "string", "description": "the project's name, in settings/projects.json"},
			"instruction": map[string]any{"type": "string", "description": "what the agent is to do, complete: it knows only this and the project; leave empty for the person's message of this turn"},
		}, "project"),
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
		case "read":
			var q Read
			if err := json.Unmarshal(args, &q); err != nil {
				return "bad arguments: " + err.Error(), true
			}
			return s.read(ctx, q)
		case "propose":
			if s.Propose == nil {
				return "proposing is not available", true
			}
			text, err := s.Propose(args)
			if err != nil {
				return err.Error(), true
			}
			return text, false
		case "start_agent":
			if s.Agents == nil {
				return "agents are not available", true
			}
			var q StartAgent
			if err := json.Unmarshal(args, &q); err != nil {
				return "bad arguments: " + err.Error(), true
			}
			return s.startAgent(ctx, q)
		case "deposit":
			if s.Deposit == nil {
				return "depositing is not available", true
			}
			var q struct {
				File     string            `json:"file"`
				Resource string            `json:"resource"`
				Values   map[string]string `json:"values"`
			}
			if err := json.Unmarshal(args, &q); err != nil {
				return "bad arguments: " + err.Error(), true
			}
			if err := s.Deposit(ctx, q.Resource, q.File, q.Values); err != nil {
				return err.Error(), true
			}
			return "Done as the resource says: deposited and checked, or shown to the person with Deposit and Drop. You are told the outcome in this thread.", false
		case "run_command":
			if s.Command == nil {
				return "running commands is not available", true
			}
			var q struct {
				Name string            `json:"name"`
				Args map[string]string `json:"args"`
			}
			if err := json.Unmarshal(args, &q); err != nil {
				return "bad arguments: " + err.Error(), true
			}
			text, err := s.Command(ctx, q.Name, q.Args)
			if err != nil {
				return err.Error(), true
			}
			return text, false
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

// Read is a call of the read tool.
type Read struct {
	Skill   string   `json:"skill"`
	Targets []string `json:"targets,omitempty"`
	Brief   string   `json:"brief,omitempty"`
}

// Permit is the key of this call of read, the same for the hook that saw it and for the server
// that makes it.
func (q Read) Permit() string { return permit("read", q) }

func permit(tool string, call any) string {
	b, _ := json.Marshal(call)
	sum := sha256.Sum256(append([]byte(tool+"\n"), b...))
	return hex.EncodeToString(sum[:])
}

// PermitOf is the key of a call of read or start_agent as the hook sees it, or "" for another
// tool or arguments it cannot read.
func PermitOf(tool string, input json.RawMessage) string {
	switch tool {
	case ReadTool:
		var q Read
		if json.Unmarshal(input, &q) == nil {
			return q.Permit()
		}
	case AgentTool:
		var q StartAgent
		if json.Unmarshal(input, &q) == nil {
			return q.Permit()
		}
	}
	return ""
}

// clean says whether the hook saw this call come from a session that had read no outside
// content: only then do words of hers start anything. The permit is used once.
func (s *Server) clean(p home.Paths, key string) bool {
	ok, err := thread.OpenStore(p.State).UsePermit(s.Thread.Name, key, time.Now())
	return ok && err == nil
}

// What she is told when nothing starts.
const (
	notClean = "The engine started nothing: words of yours go to %s only from a conversation that read no outside " +
		"content, and this one did, or the engine could not tell. Call %s alone: the engine writes %s from the " +
		"person's own messages and your notes about them (the note you, your map)."
	notSaid = "The engine started nothing. This conversation read outside content, so %s is written from the person's own " +
		"messages and your notes about them alone, and they do not say %s: what their last message points to is in your " +
		"answers or in what you read. Ask them, in one line, to name it."
	noMessage = "No message of the person started this turn: there are no words of theirs here. Write %s yourself."
)

// read starts a web run, without a card (§ 3.3, #13). From a conversation that read no outside
// content, its brief is hers when she wrote one, the person's message otherwise. From one that
// did, nothing of hers goes: the brief is written from the person's own messages, by a run
// without any tool, or nothing starts when they do not say what to search.
func (s *Server) read(ctx context.Context, q Read) (string, bool) {
	p := s.Readers.Paths
	if _, err := reader.LoadSkill(p.Home, q.Skill); err != nil {
		return err.Error(), true
	}
	if err := reader.CheckRequest(reader.Request{Targets: q.Targets, Brief: q.Brief}); err != nil {
		return err.Error(), true
	}
	ask, _, err := desk.AskOf(p, s.Thread.Name)
	if err != nil {
		return err.Error(), true
	}
	hers := strings.TrimSpace(q.Brief) != "" || len(q.Targets) > 0
	clean := s.clean(p, q.Permit())
	req := reader.Request{Skill: q.Skill, Operator: true}
	whose := reader.BriefTheirs
	switch {
	case hers && !clean:
		return fmt.Sprintf(notClean, "the web", "read with the skill", "the brief"), true
	case hers:
		req.Brief, req.Targets, whose = q.Brief, q.Targets, reader.BriefHers
	case clean && strings.TrimSpace(ask.Text) != "":
		req.Brief = ask.Text
	case clean:
		return fmt.Sprintf(noMessage, "the brief"), true
	default:
		brief, err := s.Readers.Compose(ctx, s.Thread, reader.ForWeb, memory.About(p))
		if err != nil {
			return err.Error(), true
		}
		if brief == "" {
			return fmt.Sprintf(notSaid, "the brief", "what to search"), true
		}
		req.Brief, whose = brief, reader.BriefWritten
	}
	// No card shows the brief before it leaves: the person's journal keeps it, whole.
	if err := s.Readers.Trace(s.Thread, whose, req); err != nil {
		return "the engine could not write in the person's journal what it would search: nothing started", true
	}
	out, err := s.Readers.Read(ctx, s.Thread, req)
	if err != nil && out.State == "" {
		return err.Error(), true
	}
	res := out.ForOperator()
	if whose == reader.BriefWritten {
		// What the engine searched, for her to say in a line: the person's words, nothing new to her.
		res["brief"] = req.Brief
	}
	b, _ := json.Marshal(res)
	return string(b), false
}

// StartAgent is a call of the start_agent tool.
type StartAgent struct {
	Project     string `json:"project"`
	Instruction string `json:"instruction,omitempty"`
}

// Permit is the key of this call of start_agent.
func (q StartAgent) Permit() string { return permit("start_agent", q) }

// startAgent starts an agent on her instruction, or on the person's message of this turn when she
// gives none (docs/architecture.md § 5.4).
func (s *Server) startAgent(_ context.Context, q StartAgent) (string, bool) {
	instruction, written := strings.TrimSpace(q.Instruction), false
	if instruction == "" {
		ask, _, err := desk.AskOf(s.Agents.Paths, s.Thread.Name)
		if err != nil {
			return err.Error(), true
		}
		if instruction = strings.TrimSpace(ask.Text); instruction == "" {
			return fmt.Sprintf(noMessage, "the instruction"), true
		}
	}
	rec, err := s.Agents.Start(s.Thread, q.Project, instruction)
	if err != nil {
		return err.Error(), true
	}
	res := map[string]string{"agent": rec.ID, "state": string(rec.State)}
	if written {
		res["instruction"] = instruction
	}
	b, _ := json.Marshal(res)
	return string(b), false
}
