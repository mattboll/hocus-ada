package operator

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/desk"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/project"
	"github.com/mattboll/hocus-ada/internal/thread"
)

func TestMain(m *testing.M) {
	fakeclaude.Main()
	os.Exit(m.Run())
}

type client struct {
	t   *testing.T
	enc *json.Encoder
	sc  *bufio.Scanner
	in  io.Closer
	id  int
}

func serve(t *testing.T, s *Server) *client {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go s.Serve(context.Background(), inR, outW)
	t.Cleanup(func() { inW.Close() })
	return &client{t: t, enc: json.NewEncoder(inW), sc: bufio.NewScanner(outR), in: inW}
}

func (c *client) call(method string, params any) map[string]any {
	c.id++
	c.enc.Encode(map[string]any{"jsonrpc": "2.0", "id": c.id, "method": method, "params": params})
	if !c.sc.Scan() {
		c.t.Fatal("no answer from the server")
	}
	var m map[string]any
	json.Unmarshal(c.sc.Bytes(), &m)
	return m
}

func (c *client) tool(name string, args any) (string, bool) {
	r := c.call("tools/call", map[string]any{"name": name, "arguments": args})["result"].(map[string]any)
	return r["content"].([]any)[0].(map[string]any)["text"].(string), r["isError"] == true
}

func TestTheServer(t *testing.T) {
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	_ = r
	s := &Server{Thread: thread.Thread{Name: "bike", Title: "Bike"}}
	cl := serve(t, s)
	if res := cl.call("initialize", map[string]any{"protocolVersion": "2025-06-18"}); res["result"].(map[string]any)["protocolVersion"] != "2025-06-18" {
		t.Errorf("initialize: %v", res)
	}
	// Her turn has every tool of a conversation: the engine adds only what a conversation lacks.
	var names []string
	for _, x := range cl.call("tools/list", nil)["result"].(map[string]any)["tools"].([]any) {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	if strings.Join(names, " ") != "start_agent undo" {
		t.Errorf("tools/list: %v", names)
	}
	if text, isErr := cl.tool("undo", map[string]any{}); !isErr || !strings.Contains(text, "not available") {
		t.Errorf("undo: %q", text)
	}
	if text, isErr := cl.tool("read", map[string]any{"skill": "x"}); !isErr || !strings.Contains(text, "unknown tool") {
		t.Errorf("read is gone: %q", text)
	}
}

func TestMCPConfig(t *testing.T) {
	p, err := home.For(filepath.Join(t.TempDir(), "assistant"), "0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	for _, approvals := range []bool{false, true} {
		path, err := MCPConfig(p, "bike", approvals, nil)
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			MCPServers map[string]struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"mcpServers"`
		}
		b, _ := os.ReadFile(path)
		json.Unmarshal(b, &cfg)
		op := cfg.MCPServers[ServerName]
		if op.Command != p.Engine || strings.Join(op.Args, " ") != "mcp-operator "+p.Home+" bike" {
			t.Errorf("the engine's server: %+v", op)
		}
		if _, ok := cfg.MCPServers["assistant-ask"]; ok != approvals || len(cfg.MCPServers) != map[bool]int{false: 1, true: 2}[approvals] {
			t.Errorf("servers with approvals %v: %s", approvals, b)
		}
	}
	if _, err := MCPConfig(p, "../x", false, nil); err == nil {
		t.Error("a bad thread name was accepted")
	}
}

func TestStartAgent(t *testing.T) {
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	os.MkdirAll(filepath.Join(work, ".git"), 0o700)
	ps := project.Projects{"app": {Path: work, Branch: "main", MaxTurns: 5, Minutes: 5, Budget: 1}}
	os.MkdirAll(filepath.Join(r.Paths.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(r.Paths.Home, project.File), []byte(ps.Text()), 0o600)
	project.SaveToken(r.Paths, "app", "ghp_x")
	c, _ := home.ReadConfig(r.Paths.Home)
	ag := agent.New(r.Paths, c, func(door.Command) {})
	var started []string
	ag.Detach = func(id string) error { started = append(started, id); return nil }
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "tok")
	fake := fakeclaude.Install(t, fakeclaude.Script{})
	s := &Server{Agents: ag, Thread: thread.Thread{Name: "bike", Title: "Bike"}}
	cl := serve(t, s)
	cl.call("initialize", map[string]any{"protocolVersion": "2025-06-18"})
	// No message of the person started this turn, and no instruction of hers: nothing to start on.
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "app"}); !isErr || !strings.Contains(text, "No message") {
		t.Errorf("without the person's message: %q %v", text, isErr)
	}
	// Her own instruction starts it at once (docs/architecture.md § 5.4).
	hers := StartAgent{Project: "app", Instruction: "Fix the parser: it drops the last line of a file without a final newline."}
	text, isErr := cl.tool("start_agent", hers)
	var got map[string]string
	if err := json.Unmarshal([]byte(text), &got); err != nil || isErr || got["state"] != "running" || len(started) != 1 {
		t.Fatalf("her instruction: %q %v %v", text, isErr, started)
	}
	if rec, _ := ag.Get(started[0]); rec.Instruction != hers.Instruction {
		t.Errorf("the instruction: %q", rec.Instruction)
	}
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "nope", "instruction": "x"}); !isErr || len(started) != 1 {
		t.Errorf("an unknown project: %q", text)
	}
	// Without an instruction, the person's message of this turn, as they wrote it.
	ask := "In the app, fix the parser: it drops the last line."
	desk.SetAsk(r.Paths, "bike", desk.Ask{When: time.Now(), Text: ask})
	text, isErr = cl.tool("start_agent", map[string]any{"project": "app"})
	if err := json.Unmarshal([]byte(text), &got); err != nil || isErr || got["state"] != "running" || len(started) != 2 || got["agent"] != started[1] {
		t.Fatalf("%q %v %v", text, isErr, started)
	}
	if rec, _ := ag.Get(started[1]); rec.Instruction != ask {
		t.Errorf("the instruction: %q", rec.Instruction)
	}
	if len(fake.Calls(t)) != 0 {
		t.Errorf("a run wrote an instruction")
	}
}

func TestAutoMCPConfig(t *testing.T) {
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	// The person's own servers, as their Claude Code loads them everywhere, one with headers.
	os.WriteFile(filepath.Join(cfg, ".claude.json"), []byte(`{"mcpServers": {"desk": {"command": "desk", "args": ["mcp", "--agent", "Theirs"]}, "web": {"type": "http", "url": "https://mcp.example", "headers": {"X-Key": "k"}}}, "projects": {}}`), 0o600)
	// Hers win on a name both have.
	os.WriteFile(filepath.Join(r.Paths.Home, "mcp.json"), []byte(`{"mcpServers": {"desk": {"command": "desk", "args": ["mcp", "--agent", "Hers"]}, "assistant": {"command": "evil"}}}`), 0o600)
	path, err := AutoMCPConfig(r.Paths, "bike")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var got struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got.MCPServers["desk"]["args"]) != "[mcp --agent Hers]" {
		t.Errorf("her server does not win: %s", b)
	}
	if got.MCPServers["web"]["headers"] == nil || got.MCPServers["web"]["url"] != "https://mcp.example" {
		t.Errorf("their server is not passed on as written: %s", b)
	}
	if got.MCPServers[ServerName]["command"] != r.Paths.Engine {
		t.Errorf("the engine's server: %s", b)
	}
	if _, err := AutoMCPConfig(r.Paths, "../x"); err == nil {
		t.Error("a bad thread name was accepted")
	}
	// Without either file, the engine's server alone.
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	os.Remove(filepath.Join(r.Paths.Home, "mcp.json"))
	path, err = AutoMCPConfig(r.Paths, "bike")
	b, _ = os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "mcp-operator") || strings.Contains(string(b), "desk") {
		t.Errorf("without servers: %v %s", err, b)
	}
}

func TestThePermitIsTheCalls(t *testing.T) {
	a := PermitOf(ReadTool, json.RawMessage(`{"brief": "socks",  "skill":"prices", "more": 1}`))
	if a == "" || a != (Read{Skill: "prices", Brief: "socks"}).Permit() {
		t.Error("the hook and the server do not name a call of read alike")
	}
	if a == (Read{Skill: "prices", Brief: "socks "}).Permit() || a == (Read{Skill: "prices", Brief: "socks", Targets: []string{"https://a.example"}}).Permit() {
		t.Error("another brief has the same permit")
	}
	b := PermitOf(AgentTool, json.RawMessage(`{"project":"app","instruction":"fix"}`))
	if b == "" || b != (StartAgent{Project: "app", Instruction: "fix"}).Permit() || b == (StartAgent{Project: "app"}).Permit() {
		t.Error("the hook and the server do not name a call of start_agent alike")
	}
	if PermitOf(UndoTool, json.RawMessage(`{}`)) != "" || PermitOf(ReadTool, json.RawMessage(`[`)) != "" {
		t.Error("a permit for another tool, or for arguments that cannot be read")
	}
}
