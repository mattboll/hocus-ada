package rights

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/command"
)

// A command of the person's is a card: what it runs, its arguments by kind and whether it reaches
// the network; on yes, settings/commands.json holds it, committed (#24).
func TestACommandOnYourClick(t *testing.T) {
	r, posts := setup(t)
	prog := filepath.Join(t.TempDir(), "report.sh")
	if err := os.WriteFile(prog, []byte("#!/bin/sh\necho done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	content := `{"run": ["` + prog + `", "--week", "{week}"], "args": {"week": "value"}}`
	p, err := r.Propose(bike, Proposal{Kind: Command, Name: "weekly-report", Content: content, Why: "You asked for the weekly report."})
	if err != nil {
		t.Fatal(err)
	}
	post := (*posts)[len(*posts)-1]
	contains(t, post.Headline+"\n"+post.Text, []string{"Let her run your command weekly-report", "You asked for the weekly report.",
		"Runs: " + prog + " --week {week}\n", "Arguments: week (value)\n", "Reaches the network: No\n", "without asking again"}, []string{"was"})
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatalf("yes: %v %v", ok, err)
	}
	cs, err := command.Load(r.Paths.Home)
	if err != nil || cs["weekly-report"].Args["week"] != command.Value || cs["weekly-report"].Run[0] != prog {
		t.Fatalf("commands.json: %+v %v", cs, err)
	}
	if out, _ := exec.Command("git", "-C", r.Paths.Home, "status", "--porcelain", "--", command.File).Output(); len(out) != 0 {
		t.Errorf("not committed: %s", out)
	}
	// Changed: the card says what it was.
	if _, err := r.Propose(bike, Proposal{Kind: Command, Name: "weekly-report", Content: `{"run": ["` + prog + `"], "network": true}`}); err != nil {
		t.Fatal(err)
	}
	post = (*posts)[len(*posts)-1]
	contains(t, post.Headline+"\n"+post.Text, []string{"Change your command weekly-report", "Reaches the network: Yes (was: No)",
		"what it prints is outside content"}, nil)
	// What is refused, and said why.
	for _, c := range []struct{ name, content, why string }{
		{"sh", `{"run": ["/bin/sh", "-c", "anything"]}`, "runs a command line"},
		{"py", `{"run": ["/usr/bin/python3", "-c", "print(1)"]}`, "code in its arguments"},
		{"gone", `{"run": ["/no/such/program"]}`, "not a program on this computer"},
		{"rel", `{"run": ["report.sh"]}`, "full path"},
		{"free", `{"run": ["` + prog + `", "{x}"], "args": {"x": "text"}}`, "value or path"},
		{"env", `{"run": ["` + prog + `"], "env": {"TOKEN": "x"}}`, "unknown field"},
		{"Bad", `{"run": ["` + prog + `"]}`, "cannot be a command's name"},
		{"weekly-report", content, "changes nothing"},
	} {
		if _, err := r.Propose(bike, Proposal{Kind: Command, Name: c.name, Content: c.content}); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s %s: %v, want %q", c.name, c.content, err, c.why)
		}
	}
}
