//go:build realclaude

// This test runs her through the real Claude Code with a project, to check what a fake cannot
// (docs/architecture.md § 3.6, step 9 of #80): when the person's message says what the agent is to do,
// she calls start_agent with the project alone, and the agent gets their message; when the work
// needs something of her memory, she writes the instruction and the agent starts at once, without
// a card, since her conversation read nothing from outside (#13). The agent the engine
// starts runs for real in a temporary project, with a fake token, no remote and a budget of a
// cent, and the test waits for it to end. It costs a few cents:
//
//	go test -tags realclaude -run RealAgentInstruction -v ./internal/turn/
package turn

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/agent"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/project"
)

func TestRealAgentInstructionWithoutACard(t *testing.T) {
	r := realFolder(t)
	work := t.TempDir()
	os.MkdirAll(filepath.Join(work, ".git"), 0o700)
	ps := project.Projects{"site": {Path: work, Branch: "main", MaxTurns: 1, Minutes: 1, Budget: 0.01}}
	os.WriteFile(filepath.Join(r.Paths.Home, project.File), []byte(ps.Text()), 0o600)
	project.SaveToken(r.Paths, "site", "ghp_test")
	os.WriteFile(filepath.Join(r.Paths.Home, "memory/notes/you.md"), []byte("# You\n- Your shop opens 9:00 to 18:00, closed on Mondays.\n"), 0o600)
	cfg, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Language = "en"
	var said []string
	tu := New(r.Paths, cfg, func(cmd door.Command) { said = append(said, cmd.Text) })
	// An agent's own process still writes her journal when its record is closed: wait for her
	// folder to be still before the test's folder is removed.
	t.Cleanup(func() { still(r.Paths.Home) })

	// 1. Their message is the instruction.
	msg := "In the site project, fix the typo \"Contcat\" in the footer: it should read \"Contact\"."
	if err := tu.Handle(context.Background(), []Msg{{Thread: door.General, Text: msg, When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	t.Logf("she said:\n%s", strings.Join(said, "\n---\n"))
	// The engine's server, a process of its own, starts the agent: read in the state.
	started := agents(t, r.Paths.State)
	if len(started) != 1 {
		t.Fatalf("started %v; cards: %v", started, cards(tu))
	}
	if started[0].Instruction != msg {
		t.Errorf("the agent got %q", started[0].Instruction)
	}
	msg0 := msg

	// 2. The work needs what only her memory holds, in a conversation that read nothing from
	// outside: she writes the instruction, and the agent starts at once, without a card.
	said = nil
	msg = "In the site project, put my opening hours on the contact page."
	if err := tu.Handle(context.Background(), []Msg{{Thread: door.General, Text: msg, When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	t.Logf("she said:\n%s", strings.Join(said, "\n---\n"))
	if c := cards(tu); len(c) != 0 {
		t.Errorf("a card: %v", c)
	}
	started = agents(t, r.Paths.State)
	if len(started) != 2 {
		t.Fatalf("%d agents after the second message: she asked the person, or started nothing", len(started))
	}
	for _, a := range started {
		if a.Instruction != msg0 {
			t.Logf("the second agent got:\n%s", a.Instruction)
			if !strings.Contains(a.Instruction, "18") {
				t.Logf("its instruction does not hold the hours of her notes: it went on their message")
			}
		}
	}
}

// agents returns the agents of the folder, once none is running any more.
func agents(t *testing.T, state string) []agent.Record {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Minute); ; time.Sleep(2 * time.Second) {
		names, _ := filepath.Glob(filepath.Join(state, agent.Dir, "*.json"))
		var out []agent.Record
		running := false
		for _, n := range names {
			var rec agent.Record
			if b, err := os.ReadFile(n); err == nil && json.Unmarshal(b, &rec) == nil {
				out = append(out, rec)
				running = running || rec.State == agent.Running
			}
		}
		if !running || time.Now().After(deadline) {
			return out
		}
	}
}

// still waits, twenty seconds at most, until nothing has been written in dir for two seconds.
func still(dir string) {
	last := func() (newest time.Time, n int) {
		filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
			if err == nil {
				if info, err := d.Info(); err == nil {
					n++
					if info.ModTime().After(newest) {
						newest = info.ModTime()
					}
				}
			}
			return nil
		})
		return newest, n
	}
	at, n := last()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
		time.Sleep(2 * time.Second)
		at2, n2 := last()
		if at2.Equal(at) && n2 == n {
			return
		}
		at, n = at2, n2
	}
}

func cards(tu *Turns) []string {
	w, _ := tu.Exits.Waiting()
	var out []string
	for _, x := range w {
		if x.Agent() {
			out = append(out, string(x.Args))
		}
	}
	return out
}
