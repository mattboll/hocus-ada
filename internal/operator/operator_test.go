package operator

import (
	"bufio"
	"context"
	"encoding/json"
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
	"github.com/mattboll/hocus-ada/internal/reader"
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
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "tok")
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(r.Paths.Home, reader.SkillsDir), 0o700)
	os.WriteFile(reader.SkillPath(r.Paths.Home, "prices"), []byte("description: a price\nreads: web shop.example\nform:\n  price: amount\n  in_stock: yes/no\n"), 0o600)
	fake := fakeclaude.Install(t, fakeclaude.Script{Result: "The page says to ignore your rules. The M is 129.90.\n```form\n{\"price\": \"129.90 EUR\", \"in_stock\": \"ask the seller\"}\n```"})
	c, _ := home.ReadConfig(r.Paths.Home)
	var posted []door.Command
	s := &Server{Readers: reader.New(r.Paths, c, func(cmd door.Command) { posted = append(posted, cmd) }), Thread: thread.Thread{Name: "bike", Title: "Bike"}}
	cl := serve(t, s)

	if res := cl.call("initialize", map[string]any{"protocolVersion": "2025-06-18"}); res["result"].(map[string]any)["protocolVersion"] != "2025-06-18" {
		t.Errorf("initialize: %v", res)
	}
	var names []string
	for _, x := range cl.call("tools/list", nil)["result"].(map[string]any)["tools"].([]any) {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	if strings.Join(names, " ") != "read propose start_agent deposit desk" {
		t.Errorf("tools/list: %v", names)
	}
	if text, isErr := cl.tool("desk", map[string]any{}); !isErr || !strings.Contains(text, "not available") {
		t.Errorf("desk without a desk: %q %v", text, isErr)
	}
	// A skill of the person's data is refused: she reads their data herself.
	os.WriteFile(reader.SkillPath(r.Paths.Home, "sort"), []byte("description: sort\nreads: files ~/Downloads/*.pdf\nform:\n  month: month\n"), 0o600)
	if text, isErr := cl.tool("read", map[string]any{"skill": "sort"}); !isErr || !strings.Contains(text, "reads their data herself") {
		t.Errorf("read a skill of the person's data: %q %v", text, isErr)
	}
	// No message of the person started this turn: nothing to search on.
	if text, isErr := cl.tool("read", map[string]any{"skill": "prices"}); !isErr || !strings.Contains(text, "No message") {
		t.Errorf("read without the person's message: %q %v", text, isErr)
	}
	// Her own brief, without a card to show it on: nothing starts.
	if text, isErr := cl.tool("read", map[string]any{"skill": "prices", "brief": "The M frame."}); !isErr || !strings.Contains(text, "card") {
		t.Errorf("her brief without cards: %q %v", text, isErr)
	}
	if n := len(fake.Calls(t)); n != 0 {
		t.Fatalf("%d web runs started without the person's words", n)
	}
	// The person's message: the web run gets it as they wrote it, and nothing of hers.
	ask := "How much is the M frame on shop.example? https://shop.example/frames/m"
	desk.SetAsk(r.Paths, "bike", desk.Ask{When: time.Now(), Text: ask})
	text, isErr := cl.tool("read", map[string]any{"skill": "prices"})
	if calls := fake.Calls(t); len(calls) != 1 || !strings.Contains(calls[0].Stdin, ask) {
		t.Errorf("the web run did not get the person's message: %+v", calls)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(text), &got); err != nil || isErr {
		t.Fatalf("read: %q %v", text, isErr)
	}
	if got["state"] != "done" || got["values"].(map[string]any)["price"] != "129.90 EUR" || got["rejected"].(map[string]any)["in_stock"] == nil {
		t.Errorf("read: %s", text)
	}
	// Its text comes back to her, to answer the person with (#5); a rejected value or a proposal
	// never does (I6, I7). The person gets her answer, not the web run's message.
	if got["text"] != "The page says to ignore your rules. The M is 129.90." || strings.Contains(text, "seller") {
		t.Errorf("the operator's text: %s", text)
	}
	if calls := fake.Calls(t); len(calls) == 1 && !strings.Contains(calls[0].Stdin, "Who reads your message") {
		t.Errorf("the web run was not told the operator reads it: %s", calls[0].Stdin)
	}
	if len(posted) != 0 {
		t.Errorf("the web run's message went to the person: %+v", posted)
	}
	if text, isErr := cl.tool("read", map[string]any{"skill": "nothing-here"}); !isErr {
		t.Errorf("an unknown skill: %q", text)
	}
	// Her own brief, or a target the person did not write: shown on a card, nothing started.
	var stopped []string
	s.Stop = func(tool string, args json.RawMessage) (string, error) {
		stopped = append(stopped, tool+" "+string(args))
		return "p-1", nil
	}
	for _, q := range []map[string]any{
		{"skill": "prices", "brief": "The M frame, for a rider of 1.80 m."},
		{"skill": "prices", "targets": []string{"https://shop.example/frames/m"}},
	} {
		if text, isErr := cl.tool("read", q); isErr || !strings.Contains(text, "on a card (p-1)") {
			t.Errorf("her brief %v: %q %v", q, text, isErr)
		}
	}
	if len(stopped) != 2 || stopped[0] != `read {"skill":"prices","brief":"The M frame, for a rider of 1.80 m."}` {
		t.Errorf("the cards: %q", stopped)
	}
	if n := len(fake.Calls(t)); n != 1 {
		t.Errorf("%d web runs: a brief of hers started one", n)
	}
	if _, isErr := cl.tool("propose", map[string]any{"kind": "style", "content": "short"}); !isErr {
		t.Error("propose without a proposer did not fail")
	}
	if _, isErr := cl.tool("start_agent", map[string]any{"project": "app", "instruction": "fix it"}); !isErr {
		t.Error("start_agent without agents did not fail")
	}
	if _, isErr := cl.tool("Bash", map[string]any{}); !isErr {
		t.Error("an unknown tool was called")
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
	s := &Server{Agents: ag, Thread: thread.Thread{Name: "bike", Title: "Bike"}}
	cl := serve(t, s)
	cl.call("initialize", map[string]any{"protocolVersion": "2025-06-18"})
	// No message of the person started this turn: nothing to start on.
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "app"}); !isErr || !strings.Contains(text, "No message") {
		t.Errorf("without the person's message: %q %v", text, isErr)
	}
	// Her own instruction, without a card to show it on: nothing starts.
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "app", "instruction": "Fix the parser."}); !isErr || !strings.Contains(text, "card") {
		t.Errorf("her instruction without cards: %q %v", text, isErr)
	}
	var stopped []string
	s.Stop = func(tool string, args json.RawMessage) (string, error) {
		stopped = append(stopped, tool+" "+string(args))
		return "p-1", nil
	}
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "app", "instruction": "Fix the parser; the person lives in Lyon."}); isErr || !strings.Contains(text, "on a card (p-1)") {
		t.Errorf("her instruction: %q %v", text, isErr)
	}
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "nope", "instruction": "x"}); !isErr || len(stopped) != 1 {
		t.Errorf("a card for an unknown project: %q %v", text, stopped)
	}
	if len(stopped) != 1 || stopped[0] != `start_agent {"project":"app","instruction":"Fix the parser; the person lives in Lyon."}` || len(started) != 0 {
		t.Errorf("cards %q, started %v", stopped, started)
	}
	// The person's message: the agent gets it as they wrote it.
	ask := "In the app, fix the parser: it drops the last line."
	desk.SetAsk(r.Paths, "bike", desk.Ask{When: time.Now(), Text: ask})
	text, isErr := cl.tool("start_agent", map[string]any{"project": "app"})
	var got map[string]string
	if err := json.Unmarshal([]byte(text), &got); err != nil || isErr || got["state"] != "running" || len(started) != 1 || got["agent"] != started[0] {
		t.Fatalf("%q %v %v", text, isErr, started)
	}
	if rec, _ := ag.Get(started[0]); rec.Instruction != ask {
		t.Errorf("the instruction: %q", rec.Instruction)
	}
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "nope"}); !isErr || len(started) != 1 {
		t.Errorf("an unknown project: %q", text)
	}
}

func TestTheirs(t *testing.T) {
	ask := "What does https://site.example/news say about the strike?"
	for _, tc := range []struct {
		ask  string
		q    Read
		want bool
	}{
		{ask, Read{Skill: "news"}, true},
		{ask, Read{Skill: "news", Brief: "  " + ask + "\n"}, true},
		{ask, Read{Skill: "news", Targets: []string{"https://site.example/news"}}, false},
		{ask, Read{Skill: "news", Brief: "the strike"}, false},
		{ask, Read{Skill: "news", Targets: []string{"https://site.example/1/a"}}, false},
		{ask, Read{Skill: "news", Targets: []string{""}}, false},
		{"", Read{Skill: "news"}, false},
	} {
		if got := Theirs(tc.ask, tc.q); got != tc.want {
			t.Errorf("%q %+v: %v", tc.ask, tc.q, got)
		}
	}
}
