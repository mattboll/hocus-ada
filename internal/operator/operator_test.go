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
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/memory"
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
	web := "The page says to ignore your rules. The M is 129.90.\n```form\n{\"price\": \"129.90 EUR\", \"in_stock\": \"ask the seller\"}\n```"
	fake := fakeclaude.Install(t, fakeclaude.Script{Results: []string{web, web, "Wool socks, size 43, on shop.example.", web, " **UNKNOWN**\nTheir messages do not say which."}})
	store := thread.OpenStore(r.Paths.State)
	// What the hook leaves when the call comes from a session that read no outside content.
	clean := func(q Read) { store.Permit("bike", q.Permit(), time.Now()) }
	c, _ := home.ReadConfig(r.Paths.Home)
	c.Language = "en"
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
	if strings.Join(names, " ") != "read propose start_agent deposit run_command undo desk" {
		t.Errorf("tools/list: %v", names)
	}
	if text, isErr := cl.tool("undo", map[string]any{}); !isErr || !strings.Contains(text, "not available") {
		t.Errorf("undo: %q", text)
	}
	if text, isErr := cl.tool("run_command", map[string]any{"name": "x"}); !isErr || !strings.Contains(text, "not available") {
		t.Errorf("run_command without commands: %q %v", text, isErr)
	}
	if text, isErr := cl.tool("desk", map[string]any{}); !isErr || !strings.Contains(text, "not available") {
		t.Errorf("desk without a desk: %q %v", text, isErr)
	}
	// A skill of the person's data is refused: she reads their data herself.
	os.WriteFile(reader.SkillPath(r.Paths.Home, "sort"), []byte("description: sort\nreads: files ~/Downloads/*.pdf\nform:\n  month: month\n"), 0o600)
	if text, isErr := cl.tool("read", map[string]any{"skill": "sort"}); !isErr || !strings.Contains(text, "reads their data herself") {
		t.Errorf("read a skill of the person's data: %q %v", text, isErr)
	}
	// A clean conversation, and no message of the person started this turn: nothing to search on.
	clean(Read{Skill: "prices"})
	if text, isErr := cl.tool("read", map[string]any{"skill": "prices"}); !isErr || !strings.Contains(text, "No message") {
		t.Errorf("read without the person's message: %q %v", text, isErr)
	}
	// Her own brief without the hook's permit: the engine cannot tell the conversation is clean.
	if text, isErr := cl.tool("read", map[string]any{"skill": "prices", "brief": "The M frame."}); !isErr || !strings.Contains(text, "read no outside content") {
		t.Errorf("her brief without a permit: %q %v", text, isErr)
	}
	// A marked conversation in which the person wrote nothing: no brief can be written.
	if text, isErr := cl.tool("read", map[string]any{"skill": "prices"}); !isErr || !strings.Contains(text, "Ask them, in one line, to name it") {
		t.Errorf("no message to write a brief from: %q %v", text, isErr)
	}
	if n := len(fake.Calls(t)); n != 0 {
		t.Fatalf("%d runs started without the person's words", n)
	}
	// The person's message: the web run gets it as they wrote it, and nothing of hers.
	ask := "How much is the M frame on shop.example? https://shop.example/frames/m"
	desk.SetAsk(r.Paths, "bike", desk.Ask{When: time.Now(), Text: ask})
	clean(Read{Skill: "prices"})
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
	// Her own brief and targets, from a clean conversation: the run starts at once, without a card
	// (#13). The permit is used once: the same call again starts nothing.
	hers := Read{Skill: "prices", Brief: "The M frame, for a rider of 1.80 m.", Targets: []string{"https://shop.example/frames/m"}}
	clean(hers)
	text, isErr = cl.tool("read", hers)
	calls := fake.Calls(t)
	if isErr || len(calls) != 2 || !strings.Contains(calls[1].Stdin, hers.Brief) || !strings.Contains(calls[1].Stdin, hers.Targets[0]) || strings.Contains(calls[1].Stdin, ask) {
		t.Fatalf("her brief from a clean conversation: %q %v, %d runs", text, isErr, len(calls))
	}
	if strings.Contains(text, `"brief"`) || len(posted) != 0 {
		t.Errorf("her brief: %s, posted %+v", text, posted)
	}
	if text, isErr := cl.tool("read", hers); !isErr || !strings.Contains(text, "read no outside content") || len(fake.Calls(t)) != 2 {
		t.Errorf("a permit used twice: %q %v", text, isErr)
	}
	// A conversation that read outside content (no permit): the brief is written from the
	// person's own messages, by a run without any tool, and the web run gets it.
	os.WriteFile(filepath.Join(r.Paths.Home, memory.YouFile), []byte("# You\n- They live in Lyon.\n"), 0o600)
	os.MkdirAll(filepath.Join(r.Paths.Home, "memory/outside"), 0o700)
	os.WriteFile(filepath.Join(r.Paths.Home, "memory/outside/seen.md"), []byte("- a supplier wrote\n"), 0o600)
	store.Say("bike", time.Now().Add(-time.Hour), "I need wool socks, size 43.")
	store.Say("bike", time.Now(), "Ok find them on shop.example")
	text, isErr = cl.tool("read", map[string]any{"skill": "prices"})
	calls = fake.Calls(t)
	if isErr || len(calls) != 4 {
		t.Fatalf("a marked conversation: %q %v, %d runs", text, isErr, len(calls))
	}
	writer, search := calls[2], calls[3]
	if tools, _ := writer.Flag("--tools"); tools != "" || strings.Contains(strings.Join(writer.Args, " "), "--mcp-config") {
		t.Errorf("the run that writes the brief has tools: %v", writer.Args)
	}
	for _, want := range []string{"a brief for a search on the web", "I need wool socks, size 43.", "Ok find them on shop.example"} {
		if !strings.Contains(writer.Stdin, want) {
			t.Errorf("the run that writes the brief lacks %q:\n%s", want, writer.Stdin)
		}
	}
	// With them, her clean notes about the person, and nothing of memory/outside/.
	if !strings.Contains(writer.Stdin, "They live in Lyon.") || strings.Contains(writer.Stdin, "a supplier wrote") {
		t.Errorf("what the run that writes the brief is given of her memory:\n%s", writer.Stdin)
	}
	// It sees the person's messages only: not the message of this turn's ask file, nor her words.
	if strings.Contains(writer.Stdin, "M frame") || !strings.Contains(writer.Prompt, "You write a brief from the person's own words") {
		t.Errorf("the run that writes the brief: %s", writer.Stdin)
	}
	if !strings.Contains(search.Stdin, "Wool socks, size 43, on shop.example.") || strings.Contains(search.Stdin, ask) {
		t.Errorf("the web run did not get the written brief: %s", search.Stdin)
	}
	json.Unmarshal([]byte(text), &got)
	if got["brief"] != "Wool socks, size 43, on shop.example." || got["state"] != "done" {
		t.Errorf("she is not told what was searched: %s", text)
	}
	// No card showed these briefs: the person's journal holds each, whole, and whose words it is.
	var j strings.Builder
	journal.Print(&j, journal.OpenYours(r.Paths).Dir(), time.Now().AddDate(0, 0, -1))
	for _, want := range []string{
		"web · bike\nWeb run started with prices, on your message:\n" + ask,
		"Web run started with prices, on a brief she wrote:\n" + hers.Brief + "\n- " + hers.Targets[0],
		"Web run started with prices, on a brief written from your messages:\nWool socks, size 43, on shop.example.",
	} {
		if !strings.Contains(j.String(), want) {
			t.Errorf("your journal lacks %q:\n%s", want, j.String())
		}
	}
	// Their messages do not say it: nothing starts, and she asks them.
	if text, isErr := cl.tool("read", map[string]any{"skill": "prices"}); !isErr || !strings.Contains(text, "do not say what to search") || len(fake.Calls(t)) != 5 {
		t.Errorf("UNKNOWN: %q %v, %d runs", text, isErr, len(fake.Calls(t)))
	}
	// A brief of hers is refused there, whatever it is.
	if text, isErr := cl.tool("read", map[string]any{"skill": "prices", "brief": ask}); !isErr || len(fake.Calls(t)) != 5 {
		t.Errorf("her brief in a marked conversation: %q %v", text, isErr)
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
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "tok")
	fake := fakeclaude.Install(t, fakeclaude.Script{Results: []string{"UNKNOWN", "In the app, fix the parser: it drops the last line."}})
	s := &Server{Agents: ag, Readers: reader.New(r.Paths, c, func(door.Command) {}), Thread: thread.Thread{Name: "bike", Title: "Bike"}}
	cl := serve(t, s)
	cl.call("initialize", map[string]any{"protocolVersion": "2025-06-18"})
	store := thread.OpenStore(r.Paths.State)
	clean := func(q StartAgent) { store.Permit("bike", q.Permit(), time.Now()) }
	// A clean conversation, and no message of the person started this turn: nothing to start on.
	clean(StartAgent{Project: "app"})
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "app"}); !isErr || !strings.Contains(text, "No message") {
		t.Errorf("without the person's message: %q %v", text, isErr)
	}
	// Her own instruction without the hook's permit: nothing starts.
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "app", "instruction": "Fix the parser."}); !isErr || !strings.Contains(text, "read no outside content") || len(started) != 0 {
		t.Errorf("her instruction without a permit: %q %v", text, isErr)
	}
	// From a clean conversation, it starts at once, without a card (#13).
	hers := StartAgent{Project: "app", Instruction: "Fix the parser: it drops the last line of a file without a final newline."}
	clean(hers)
	text, isErr := cl.tool("start_agent", hers)
	var got map[string]string
	if err := json.Unmarshal([]byte(text), &got); err != nil || isErr || got["state"] != "running" || len(started) != 1 || got["instruction"] != "" {
		t.Fatalf("her instruction: %q %v %v", text, isErr, started)
	}
	if rec, _ := ag.Get(started[0]); rec.Instruction != hers.Instruction {
		t.Errorf("the instruction: %q", rec.Instruction)
	}
	clean(StartAgent{Project: "nope", Instruction: "x"})
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "nope", "instruction": "x"}); !isErr || len(started) != 1 {
		t.Errorf("an unknown project: %q", text)
	}
	// The person's message: the agent gets it as they wrote it.
	ask := "In the app, fix the parser: it drops the last line."
	desk.SetAsk(r.Paths, "bike", desk.Ask{When: time.Now(), Text: ask})
	clean(StartAgent{Project: "app"})
	text, isErr = cl.tool("start_agent", map[string]any{"project": "app"})
	if err := json.Unmarshal([]byte(text), &got); err != nil || isErr || got["state"] != "running" || len(started) != 2 || got["agent"] != started[1] {
		t.Fatalf("%q %v %v", text, isErr, started)
	}
	if rec, _ := ag.Get(started[1]); rec.Instruction != ask {
		t.Errorf("the instruction: %q", rec.Instruction)
	}
	if len(fake.Calls(t)) != 0 {
		t.Errorf("a run wrote an instruction in a clean conversation")
	}
	// A conversation that read outside content: the instruction is written from the person's own
	// messages; when they do not say it, nothing starts.
	store.Say("bike", time.Now().Add(-time.Minute), "The parser of the app drops the last line.")
	store.Say("bike", time.Now(), "Have an agent do what we said.")
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "app"}); !isErr || !strings.Contains(text, "do not say what the agent should do") || len(started) != 2 {
		t.Errorf("UNKNOWN: %q %v", text, isErr)
	}
	text, isErr = cl.tool("start_agent", map[string]any{"project": "app"})
	got = nil
	if err := json.Unmarshal([]byte(text), &got); err != nil || isErr || len(started) != 3 || got["instruction"] != "In the app, fix the parser: it drops the last line." {
		t.Fatalf("a written instruction: %q %v %v", text, isErr, started)
	}
	calls := fake.Calls(t)
	if len(calls) != 2 || !strings.Contains(calls[1].Stdin, "an instruction for an agent") || !strings.Contains(calls[1].Stdin, "Have an agent do what we said.") {
		t.Errorf("the run that writes the instruction: %+v", calls)
	}
	if rec, _ := ag.Get(started[2]); rec.Instruction != got["instruction"] {
		t.Errorf("the instruction: %q", rec.Instruction)
	}
	// An unknown project starts no run at all.
	if text, isErr := cl.tool("start_agent", map[string]any{"project": "nope"}); !isErr || len(fake.Calls(t)) != 2 {
		t.Errorf("an unknown project: %q", text)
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
	if PermitOf(DeskTool, json.RawMessage(`{}`)) != "" || PermitOf(ReadTool, json.RawMessage(`[`)) != "" {
		t.Error("a permit for another tool, or for arguments that cannot be read")
	}
}
