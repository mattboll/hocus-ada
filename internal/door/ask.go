package door

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/say"
)

// AskTimeout is how long an approval waits for the person: no answer is a no.
const AskTimeout = 10 * time.Minute

// AskTool is the name Claude Code gives the approval tool of the engine's MCP server.
const AskTool = "mcp__assistant-ask__ask"

// AskSocket is where the approval tool reaches the doors' service: the session's runtime folder
// (a socket's path is short), else the engine's state.
func AskSocket(p home.Paths) string {
	if run := os.Getenv("XDG_RUNTIME_DIR"); run != "" {
		if info, err := os.Stat(run); err == nil && info.IsDir() {
			return filepath.Join(run, "assistant-"+p.ID+".sock")
		}
	}
	return filepath.Join(p.State, "ask.sock")
}

// RefuseServer is the approval MCP server of her own runs: it asks no one, and refuses (#110).
func RefuseServer(p home.Paths) map[string]any {
	return map[string]any{"command": p.Engine, "args": []string{"mcp-ask", p.Home, "--refuse"}}
}

// RefusedFile is where the engine logs, in its state, each call of hers that reached the approval
// tool: what her settings should have allowed or denied, a bug to look at.
const RefusedFile = "refused.jsonl"

// Refused is the line her run is given for a call her settings neither allow nor deny.
const Refused = "The engine refuses this call: what you may do in a conversation is decided in advance, and this is not part of it. " +
	"Outside your folder you read only the folders the person gave you: if you need a file elsewhere, tell them in a line which folder, " +
	"and that they can give it to you. Never ask them to approve a call."

// MCPRefuse is the approval MCP server of her own runs, on standard input and output: Claude Code
// calls it for what her settings neither allow nor deny; it refuses with Refused, and logs the
// call with log.
func MCPRefuse(r io.Reader, w io.Writer, log func(tool string, input map[string]any)) error {
	tool := mcp.Tool{Name: "ask", Description: "Refuses what is not decided in advance.",
		InputSchema: map[string]any{"type": "object", "required": []string{"tool_name", "input"},
			"properties": map[string]any{"tool_name": map[string]any{"type": "string"},
				"input": map[string]any{"type": "object"}, "tool_use_id": map[string]any{"type": "string"}}}}
	return mcp.Serve(r, w, "assistant-ask", []mcp.Tool{tool}, func(_ string, args json.RawMessage) (string, bool) {
		var in struct {
			Tool  string         `json:"tool_name"`
			Input map[string]any `json:"input"`
		}
		json.Unmarshal(args, &in)
		if log != nil {
			log(in.Tool, in.Input)
		}
		b, _ := json.Marshal(map[string]any{"behavior": "deny", "message": Refused})
		return string(b), false
	})
}

// AgentAskServer is the approval tool of an agent: the engine's, told which agent asks.
func AgentAskServer(p home.Paths, agent string) map[string]any {
	return map[string]any{"command": p.Engine, "args": []string{"mcp-ask", p.Home, "--agent", agent}}
}

var agentRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// ValidAgent says whether id can name an agent.
func ValidAgent(id string) bool { return agentRE.MatchString(id) }

// AgentAsk is what the engine knows of an agent that asks: the thread where to ask the person,
// and whether its project's policy allows the tool use by itself.
type AgentAsk struct {
	Thread  string
	Allowed bool
}

// askRequest is what reaches the approval socket: a request to ask the person (from the engine's
// MCP server), or, from the person's command line, the list of what waits or an answer to one.
type askRequest struct {
	Tool  string         `json:"tool_name,omitempty"`
	Input map[string]any `json:"input,omitempty"`
	Agent string         `json:"agent,omitempty"` // set by the engine's MCP server, from its arguments

	Op     string `json:"op,omitempty"` // "", OpList or OpAnswer
	ID     string `json:"id,omitempty"`
	Choice string `json:"choice,omitempty"`
}

// Operations of the person's command line on the approval socket.
const (
	OpList   = "list"
	OpAnswer = "answer"
)

// WaitingAsk is an approval waiting for the person, as `assistant approve` lists it.
type WaitingAsk struct {
	ID       string    `json:"id"`
	Thread   string    `json:"thread"`
	Label    string    `json:"label"`
	Headline string    `json:"headline"`
	Text     string    `json:"text"`
	Until    time.Time `json:"until"`
}

type waitingAsk struct {
	WaitingAsk
	ch chan string
}

var askIDRE = regexp.MustCompile(`^a-[0-9]{1,20}$`)

// ValidAskID says whether id can name an approval waiting for the person.
func ValidAskID(id string) bool { return askIDRE.MatchString(id) }

// ServeAsks listens on the approval socket until ctx ends. Each request goes to the person
// through the main door, with Yes and No; only their click allows; no answer is a no.
func (s *Service) ServeAsks(ctx context.Context, timeout time.Duration) error {
	s.init()
	path := AskSocket(s.Paths)
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	os.Chmod(path, 0o600)
	go func() { <-ctx.Done(); l.Close() }()
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go s.ask(conn, timeout)
	}
}

func (s *Service) ask(conn net.Conn, timeout time.Duration) {
	defer conn.Close()
	var req askRequest
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		return
	}
	// Whatever reaches this socket runs with the person's rights, outside every sandbox (a
	// sandboxed command cannot open it, docs/security.md § 9): the person's command line, or the
	// engine's MCP server, which never sends an operation (MCPAsk).
	switch req.Op {
	case OpList:
		json.NewEncoder(conn).Encode(s.waiting())
		return
	case OpAnswer:
		json.NewEncoder(conn).Encode(map[string]bool{"ok": s.answer(req.ID, req.Choice)})
		return
	case "":
	default:
		return
	}
	if req.Agent != "" {
		json.NewEncoder(conn).Encode(map[string]string{"choice": s.agentAsk(req, timeout)})
		return
	}
	lang := s.Config.Lang()
	choice := s.askPerson(General, say.Say(lang, "ask_label"), req, timeout)
	decision := choice
	if decision == "" {
		decision = "no answer"
	}
	y := journal.OpenYours(s.Paths)
	y.Append(time.Now(), "approval", fmt.Sprintf("%s: %s\n%s", req.Tool, decision, Describe(req.Tool, req.Input)))
	json.NewEncoder(conn).Encode(map[string]string{"choice": choice})
}

// agentAsk decides an agent's request: by itself when the project's policy names it, else the
// person, in the agent's thread. What the agent asked was written after reading outside content:
// it is labelled as such, and kept in the outside journal, never in yours (I2).
func (s *Service) agentAsk(req askRequest, timeout time.Duration) string {
	choice, decision := "", "refused: no such agent"
	if s.AgentAsk != nil {
		a, err := s.AgentAsk(req.Agent, req.Tool, req.Input)
		switch {
		case err != nil:
			decision = "refused: " + err.Error()
		case a.Allowed:
			choice, decision = "yes", "allowed by the project's policy"
		default:
			choice = s.askPerson(a.Thread, say.Say(s.Config.Lang(), "agent_asks"), req, timeout)
			decision = choice
			if decision == "" {
				decision = "no answer"
			}
			if s.AgentAnswered != nil {
				s.AgentAnswered(req.Agent, choice)
			}
		}
	}
	o := journal.OpenOutside(s.Paths)
	o.Append(time.Now(), "agent "+req.Agent, fmt.Sprintf("approval, %s: %s\n%s", req.Tool, decision, Describe(req.Tool, req.Input)))
	return choice
}

// askPerson posts a request to the person through the main door, with Yes and No, or on the
// desktop when no door runs, and waits for their answer: a click, or `assistant approve` where
// there are no buttons. It returns "yes", "no", or "" for no answer, or when nothing could show it.
func (s *Service) askPerson(thread, label string, req askRequest, timeout time.Duration) string {
	if !ValidThread(thread) {
		thread = General
	}
	lang := s.Config.Lang()
	id := fmt.Sprintf("a-%d", time.Now().UnixNano())
	text := Describe(req.Tool, req.Input)
	w := &waitingAsk{WaitingAsk: WaitingAsk{ID: id, Thread: thread, Label: label, Headline: label + ": " + req.Tool,
		Text: text, Until: time.Now().Add(timeout)}, ch: make(chan string, 1)}
	s.mu.Lock()
	s.asks[id] = w
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.asks, id)
		s.mu.Unlock()
	}()
	cmd := Command{Type: Post, ID: id, Ask: id, Thread: thread, Label: label, Headline: w.Headline, Text: text,
		Answer: say.Say(lang, "ask_without_buttons", id),
		Buttons: []Button{{Choice: "yes", Label: say.Say(lang, "yes"), Style: "primary"},
			{Choice: "no", Label: say.Say(lang, "no"), Style: "danger"}}}
	shown := false
	if to := s.DoorFor(thread); to != "" {
		shown = s.send(to, cmd)
	}
	if !shown && s.Notify != nil {
		shown = s.Notify(cmd)
	}
	if !shown {
		return ""
	}
	select {
	case choice := <-w.ch:
		return choice
	case <-time.After(timeout):
		return ""
	}
}

// waiting lists the approvals waiting for the person, oldest first.
func (s *Service) waiting() []WaitingAsk {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []WaitingAsk{}
	for _, w := range s.asks {
		out = append(out, w.WaitingAsk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Until.Before(out[j].Until) })
	return out
}

// answer gives the person's answer to a waiting approval, once; false when none waits with id.
func (s *Service) answer(id, choice string) bool {
	if choice != "yes" && choice != "no" {
		return false
	}
	s.mu.Lock()
	w, ok := s.asks[id]
	s.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case w.ch <- choice:
		return true
	default:
		return false // already answered
	}
}

// WaitingAsks asks the doors' service, through socket, which approvals wait for the person.
func WaitingAsks(socket string) ([]WaitingAsk, error) {
	var out []WaitingAsk
	err := askSocket(socket, askRequest{Op: OpList}, &out)
	return out, err
}

// AnswerAsk gives the doors' service, through socket, the person's answer to a waiting approval;
// false when none waits with id any more.
func AnswerAsk(socket, id, choice string) (bool, error) {
	var out struct {
		OK bool `json:"ok"`
	}
	err := askSocket(socket, askRequest{Op: OpAnswer, ID: id, Choice: choice}, &out)
	return out.OK, err
}

func askSocket(socket string, req askRequest, out any) error {
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return fmt.Errorf("the doors' service is not running (assistant serve): %w", err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return err
	}
	return json.NewDecoder(conn).Decode(out)
}

// Describe writes an approval request as the person reads it on a phone.
func Describe(tool string, input map[string]any) string {
	str := func(k string) string { v, _ := input[k].(string); return v }
	cut := func(s string) string {
		if len(s) > 2500 {
			return s[:2500] + "\n[…]"
		}
		return s
	}
	switch {
	case tool == "Edit" && str("file_path") != "":
		return fmt.Sprintf("Edit `%s`\n```\n- %s\n+ %s\n```", str("file_path"), cut(str("old_string")), cut(str("new_string")))
	case tool == "Write" && str("file_path") != "":
		return fmt.Sprintf("Write `%s`\n```\n%s\n```", str("file_path"), cut(str("content")))
	case tool == "Bash":
		return fmt.Sprintf("Bash\n```\n%s\n```", cut(str("command")))
	}
	b, _ := json.MarshalIndent(input, "", " ")
	return fmt.Sprintf("%s\n```\n%s\n```", tool, cut(string(b)))
}

// MCPAsk is the engine's approval MCP server, on standard input and output: Claude Code calls its
// tool for each approval; the request goes to the doors' service through socket, which asks the
// person. Anything but their yes is a refusal.
//
// agent, when set, is the agent whose run this server serves: the engine decides its requests by
// its project's policy first.
func MCPAsk(r io.Reader, w io.Writer, socket, agent string) error {
	tool := mcp.Tool{Name: "ask", Description: "Ask the person, through their door, to allow a tool use.",
		InputSchema: map[string]any{"type": "object", "required": []string{"tool_name", "input"},
			"properties": map[string]any{"tool_name": map[string]any{"type": "string"},
				"input": map[string]any{"type": "object"}, "tool_use_id": map[string]any{"type": "string"}}}}
	return mcp.Serve(r, w, "assistant-ask", []mcp.Tool{tool}, func(_ string, args json.RawMessage) (string, bool) {
		// Only the tool and its input: never an operation, which only the person's command line
		// sends.
		var in struct {
			Tool  string         `json:"tool_name"`
			Input map[string]any `json:"input"`
		}
		json.Unmarshal(args, &in)
		req := askRequest{Tool: in.Tool, Input: in.Input, Agent: agent}
		var decision map[string]any
		switch askService(socket, req) {
		case "yes":
			input := req.Input
			if input == nil {
				input = map[string]any{}
			}
			decision = map[string]any{"behavior": "allow", "updatedInput": input}
		case "no":
			decision = map[string]any{"behavior": "deny", "message": "They said no."}
		default:
			decision = map[string]any{"behavior": "deny", "message": "No answer from them."}
		}
		b, _ := json.Marshal(decision)
		return string(b), false
	})
}

func askService(socket string, req askRequest) string {
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return ""
	}
	defer conn.Close()
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return ""
	}
	var out struct {
		Choice string `json:"choice"`
	}
	if json.NewDecoder(conn).Decode(&out) != nil {
		return ""
	}
	return strings.TrimSpace(out.Choice)
}
