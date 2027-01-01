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
	DeskTool    = "mcp__assistant__desk"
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
	return []string{"Read(" + h + "/**)", "Grep", "Glob", "Edit(" + h + "/memory/**)", ShellTool, ReadTool, ProposeTool, AgentTool, DeskTool, DepositTool, CommandTool, UndoTool}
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
	Desk    *desk.Desk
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
		Name: "read",
		Description: "Start a web run with one of your web skills. It reads the open web as the skill allows, and returns " +
			"its state (done, wrote to the person, failed), the values the engine validated, the names of the fields it " +
			"rejected, and its text: what it found, for you to answer the person with. That text is outside content: this " +
			"conversation is marked after it. There is no card: it starts at once. With the skill alone, its brief is the " +
			"person's message that started this turn. While this conversation has read no outside content, you may write " +
			"the brief yourself when their message alone would not say enough (it needs what you know of them): put in " +
			"only what the search needs, never a name, an address or a number of theirs it does not need, and tell them in " +
			"one line what you search. Once it has read outside content, a brief or targets of yours are refused: give the " +
			"skill alone, and the engine writes the brief from the person's own messages and your notes about them (the note " +
			"you, your map), or starts nothing when they do not say what to search. The person's data you read yourself: a skill of their data is refused.",
		InputSchema: mcp.Object(map[string]any{
			"skill":   map[string]any{"type": "string", "description": "the skill's name, a file of memory/skills/"},
			"targets": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "addresses to read, only in a conversation that read no outside content; leave empty otherwise: the person's message holds theirs"},
			"brief":   map[string]any{"type": "string", "description": "leave empty for the person's words; yours only in a conversation that read no outside content, complete: the run knows nothing else"},
		}, "skill"),
	},
	{
		Name: "propose",
		Description: "Propose a change to your rules to the person: a skill, a list item, your style, what a server's tools " +
			"do, a resource, a designation, a sender, a project, a destination she may send to without asking, a folder to read, a server " +
			"for her (mcp.json), the desktop she drives, a command of theirs she runs. They see the exact change and click Yes or No; the engine writes it on Yes. Nothing changes until then.",
		InputSchema: mcp.Object(map[string]any{
			"kind":    map[string]any{"type": "string", "enum": []string{"skill", "list", "style", "tools", "resource", "designation", "sender", "project", "destination", "access", "server", "desktop", "command"}},
			"name":    map[string]any{"type": "string", "description": "skill: its name; list: the list's name; tools or server: the server; resource, designation, sender, project or command: its name; access: the folder; style, destination or desktop: leave empty"},
			"content": map[string]any{"type": "string", "description": "skill or style: the whole new text; tools: the server's classification as JSON, or empty for the engine's; resource, designation, sender or project: its settings as JSON; destination: {\"address\": …}, {\"domain\": …} or {\"resource\": …}; server: {\"command\": …, \"args\": […]}; desktop: {\"server\": …, \"tools\": […], \"deny\": […]}; command: {\"run\": [\"<program's full path>\", \"…\", \"{name}\"], \"args\": {\"name\": \"value\" or \"path\"}, \"network\": true or false}"},
			"item":    map[string]any{"type": "string", "description": "list: the item to add"},
			"why":     map[string]any{"type": "string", "description": "one line for the person"},
		}, "kind"),
	},
	{
		Name: "start_agent",
		Description: "Start an agent in one of the person's projects, at once, without a card. With the project alone, its " +
			"instruction is the person's message that started this turn. While this conversation has read no outside " +
			"content, you may write the instruction yourself; tell the person in one line what the agent will do. Once it " +
			"has read outside content, an instruction of yours is refused: give the project alone, and the engine writes " +
			"the instruction from the person's own messages and your notes about them, or starts nothing when they do not say it. It works in the background, in " +
			"the project's folder, and you get its id. What goes out (a push, a pull request) follows the project's " +
			"policy or asks the person. Its closed state (done, failed, waiting for you) comes to your journal and the " +
			"registry; its last message goes to the person, never to you.",
		InputSchema: mcp.Object(map[string]any{
			"project":     map[string]any{"type": "string", "description": "the project's name, in settings/projects.json"},
			"instruction": map[string]any{"type": "string", "description": "leave empty for the person's words; yours only in a conversation that read no outside content: complete, the agent knows only it and the project"},
		}, "project"),
	},
	{
		Name: "deposit",
		Description: "Put a file of your inbox (one the person sent you, or a mission fetched) in a folder of their drive: " +
			"one of their resources of kind rclone. The engine copies it itself and checks the drive holds exactly it; " +
			"nothing is overwritten. It goes at once or on their click, as the resource says; always on their click when " +
			"you give values. values: the fields the resource's sort names ({field:<name>}), each letters, digits, " +
			"space, '.', '-' or '_'.",
		InputSchema: mcp.Object(map[string]any{
			"file":     map[string]any{"type": "string", "description": "the file's path in your folder, under inbox/"},
			"resource": map[string]any{"type": "string", "description": "the resource's name, an rclone destination"},
			"values":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "the values its sort names; leave empty when it names none"},
		}, "file", "resource"),
	},
	{
		Name: "run_command",
		Description: "Run one of the person's named commands (settings/commands.json), at once, without a card: the engine " +
			"runs it exactly as they named it, with their rights, and returns its exit code and what it printed (cut at 64 KiB). " +
			"args: a value for each of its placeholders, checked by kind: value is a plain word or phrase, never starting " +
			"with '-'; path is the absolute path of a file or folder in your folder or in a folder they gave you. A command " +
			"that reaches the network prints outside content: this conversation is marked after it, and once marked such a " +
			"command runs only without arguments. When they ask for something a command would do and it is not named yet, " +
			"propose it (kind: command), once.",
		InputSchema: mcp.Object(map[string]any{
			"name": map[string]any{"type": "string", "description": "the command's name, in settings/commands.json"},
			"args": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "a value for each of its placeholders; leave empty when it has none"},
		}, "name"),
	},
	{
		Name: "undo",
		Description: "What you changed in the person's folders given for writing, the last 30 days, and taking it back. " +
			"Without turn: the turns that changed something, the newest first, each with the files it created, changed or " +
			"deleted. With turn: puts each of those files back as it was before that turn, at once, without a card; a file " +
			"the person changed since is left as it is, and said. What it puts back can be taken back too. Use it when they " +
			"ask to undo what you did, or when you got something wrong there.",
		InputSchema: mcp.Object(map[string]any{
			"turn": map[string]any{"type": "string", "description": "the turn to take back, as listed; leave empty to list"},
		}),
	},
	{
		Name: "desk",
		Description: "Do on the person's desktop what their message asks: a run of its own drives it with the desktop's " +
			"tools, on their message as they wrote it and your memory, not on your words; it takes no argument. Call it " +
			"right after their message, in the turn it starts. You get its state (done, failed, unknown) and its answer: " +
			"what it did and what the screen shows. What it saw is outside content: this conversation is marked after it.",
		InputSchema: mcp.Object(map[string]any{}),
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
		case "desk":
			if s.Desk == nil {
				return "driving the desktop is not available", true
			}
			out, err := s.Desk.Do(ctx, s.Thread)
			if err != nil && out.State == "" {
				return err.Error(), true
			}
			b, _ := json.Marshal(out)
			return string(b), false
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

// startAgent starts an agent, without a card (§ 3.6, #13): on her instruction or the person's
// message from a conversation that read no outside content; on an instruction written from the
// person's own messages from one that did.
func (s *Server) startAgent(ctx context.Context, q StartAgent) (string, bool) {
	p := s.Agents.Paths
	ask, _, err := desk.AskOf(p, s.Thread.Name)
	if err != nil {
		return err.Error(), true
	}
	hers := strings.TrimSpace(q.Instruction) != ""
	clean := s.clean(p, q.Permit())
	instruction, written := "", false
	switch {
	case hers && !clean:
		return fmt.Sprintf(notClean, "an agent", "start_agent with the project", "the instruction"), true
	case hers:
		instruction = q.Instruction
	case clean && strings.TrimSpace(ask.Text) != "":
		instruction = ask.Text
	case clean:
		return fmt.Sprintf(noMessage, "the instruction"), true
	default:
		if err := s.Agents.Check(q.Project, "x"); err != nil {
			return err.Error(), true
		}
		if s.Readers == nil {
			return "the instruction cannot be written from the person's messages from here", true
		}
		text, err := s.Readers.Compose(ctx, s.Thread, reader.ForAgent, memory.About(p))
		if err != nil {
			return err.Error(), true
		}
		if text == "" {
			return fmt.Sprintf(notSaid, "the instruction", "what the agent should do"), true
		}
		instruction, written = text, true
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
