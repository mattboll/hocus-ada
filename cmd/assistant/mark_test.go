package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/mark"
	"github.com/mattboll/hocus-ada/internal/operator"
	"github.com/mattboll/hocus-ada/internal/thread"
)

// The hook marks her session at its first read of outside content and refuses, from then on, what
// a marked conversation may not do; a clean run is refused what would mark it; it fails closed
// (docs/architecture.md § 3.2).
func TestTheMarkHook(t *testing.T) {
	dir, p, _ := answerFolder(t)
	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	outside := filepath.Join(p.Home, mark.OutsideDir, "seen.md")
	os.MkdirAll(filepath.Dir(outside), 0o700)
	os.WriteFile(outside, []byte("- a supplier wrote\n"), 0o600)
	note := filepath.Join(p.Home, "memory/notes/you.md")
	hook := func(input string, args ...string) (int, string) {
		stdin = strings.NewReader(input)
		code, _, e := call(append([]string{"hook-mark", dir}, args...)...)
		return code, e
	}
	op := []string{"operator", "general", sess.ID}
	read := func(path string) string { return `{"tool_name": "Read", "tool_input": {"file_path": "` + path + `"}}` }
	edit := func(path string) string { return `{"tool_name": "Edit", "tool_input": {"file_path": "` + path + `"}}` }

	// Clean, she does what she does today.
	for _, in := range []string{read(note), edit(note), `{"tool_name": "mcp__assistant__start_agent", "tool_input": {}}`} {
		if code, e := hook(in, op...); code != 0 {
			t.Errorf("clean, %s: %d %s", in, code, e)
		}
	}
	if touched, _ := store.Touched("general", sess.ID); touched {
		t.Fatal("marked without reading outside content")
	}
	// Her first read of outside content goes through, and marks her session.
	if code, e := hook(read(outside), op...); code != 0 {
		t.Fatalf("the read that marks: %d %s", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); !touched {
		t.Fatal("not marked")
	}
	for in, want := range map[string]int{
		read(note): 0, edit(filepath.Join(p.Home, mark.OutsideDir, "supplier.md")): 0,
		edit(note): 2, `{"tool_name": "mcp__assistant__start_agent", "tool_input": {"project": "app", "instruction": "fix it"}}`: 2,
		`{"tool_name": "mcp__assistant__start_agent", "tool_input": {"project": "app"}}`: 0,
	} {
		if code, e := hook(in, op...); code != want || code == 2 && !strings.Contains(e, "read outside content") {
			t.Errorf("marked, %s: %d %q", in, code, e)
		}
	}
	// Words of hers for a web run or an agent (#13). From a session that read no outside content
	// they pass, and the hook leaves a permit for exactly that call; the call that starts a web
	// run marks the session, and is the last her words go in.
	web, _, _ := store.OperatorSession("socks", time.Now(), t.TempDir())
	wop := []string{"operator", "socks", web.ID}
	hers := operator.Read{Skill: "prices", Brief: "Wool socks, size 43."}
	agent := operator.StartAgent{Project: "app", Instruction: "Fix the parser."}
	in := func(tool string, q any) string {
		b, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_input": q})
		return string(b)
	}
	if code, e := hook(in(operator.AgentTool, agent), wop...); code != 0 {
		t.Fatalf("her instruction, clean: %d %s", code, e)
	}
	if code, e := hook(in(operator.ReadTool, hers), wop...); code != 0 {
		t.Fatalf("her brief, clean: %d %s", code, e)
	}
	if touched, _ := store.Touched("socks", web.ID); !touched {
		t.Error("a web run started and the session is not marked")
	}
	for _, key := range []string{hers.Permit(), agent.Permit()} {
		if ok, _ := store.UsePermit("socks", key, time.Now()); !ok {
			t.Error("no permit for words of hers from a clean session")
		}
		if ok, _ := store.UsePermit("socks", key, time.Now()); ok {
			t.Error("a permit used twice")
		}
	}
	// Marked: her words are refused and leave no permit; the skill or the project alone passes,
	// without a permit either, so the engine's tool writes the brief from the person's messages.
	store.Permit("socks", "left-from-before", time.Now())
	for q, want := range map[string]int{
		in(operator.ReadTool, hers): 2, in(operator.ReadTool, operator.Read{Skill: "prices", Targets: []string{"https://shop.example/m"}}): 2,
		in(operator.AgentTool, agent):                         2,
		in(operator.ReadTool, operator.Read{Skill: "prices"}): 0, in(operator.AgentTool, operator.StartAgent{Project: "app"}): 0,
	} {
		if code, e := hook(q, wop...); code != want || code == 2 && !strings.Contains(e, "from the person's own messages") {
			t.Errorf("marked, %s: %d %q", q, code, e)
		}
	}
	for _, key := range []string{hers.Permit(), agent.Permit(), operator.Read{Skill: "prices"}.Permit(), operator.StartAgent{Project: "app"}.Permit(), "left-from-before"} {
		if ok, _ := store.UsePermit("socks", key, time.Now()); ok {
			t.Error("a permit in a session that read outside content")
		}
	}
	// A session that is not the thread's is trusted no more.
	if code, _ := hook(edit(note), "operator", "general", "0123abcd-0123-4567-89ab-0123456789ab"); code != 2 {
		t.Error("another session wrote her notes")
	}
	// A clean run is refused what would mark it, and only that.
	if code, _ := hook(read(note), "clean"); code != 0 {
		t.Error("the dream may not read her notes")
	}
	for _, in := range []string{read(outside), `{"tool_name": "Grep", "tool_input": {"pattern": "x"}, "cwd": "` + p.Home + `"}`, `{"tool_name": "WebFetch", "tool_input": {}}`} {
		if code, e := hook(in, "clean"); code != 2 || e == "" {
			t.Errorf("clean run, %s: %d", in, code)
		}
	}
	// It fails closed.
	for _, args := range [][]string{{"operator", "general"}, {"operator", "no thread!", sess.ID}, {"operator", "general", "x"}, {"other"}} {
		if code, _ := hook(read(note), args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
	if code, _ := hook("garbage", op...); code != 2 {
		t.Error("a call it cannot read")
	}
}
