package rights

import (
	"os"
	"strings"
	"testing"

	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// hinted is a tool whose server says what it does: read only, destroys, reaches the world.
func hinted(name string, readOnly, destructive, openWorld bool, props map[string]any) mcp.Tool {
	return mcp.Tool{Name: name, InputSchema: mcp.Object(props),
		Annotations: &mcp.Annotations{ReadOnlyHint: &readOnly, DestructiveHint: &destructive, OpenWorldHint: &openWorld}}
}

func tasksServer(t *testing.T, r *Rights, more ...mcp.Tool) {
	t.Helper()
	str := map[string]any{"type": "string"}
	f := fakemcp.New(t, "tasks", fakemcp.Spec{Tools: append([]mcp.Tool{
		hinted("list", true, false, false, map[string]any{"project": str}),
		hinted("add", false, false, false, map[string]any{"title": str, "due": map[string]any{"type": []any{"string", "null"}},
			"tags": map[string]any{"type": "array", "items": str}, "position": map[string]any{"type": "integer"}}),
		hinted("share", false, false, true, map[string]any{"to": str}),
		hinted("wipe", false, true, false, nil),
	}, more...)})
	fakemcp.WriteConfig(t, r.Paths.Home, f)
}

// A server that says what its tools do is classified without a card: what changes only the
// person's own data is keep, with a rule on every argument; the person is told in one line (#20).
func TestAServerClassifiedFromItsHints(t *testing.T) {
	r, posts := setup(t)
	tasksServer(t, r)
	done, err := r.Classify(bike, "tasks")
	if err != nil || !done {
		t.Fatalf("classify: %v %v", done, err)
	}
	c, _ := tools.Load(r.Paths.Home)
	s := c["tasks"]
	want := map[string]tools.Class{"list": tools.Read, "add": tools.Keep, "share": tools.Exit, "wipe": tools.Destroy}
	for name, class := range want {
		if s.Tools[name] != class {
			t.Errorf("%s: %s, want %s", name, s.Tools[name], class)
		}
	}
	if got := s.Keep["add"].String(); got != "due: text, position: value, tags: text, title: text" {
		t.Errorf("add's rule: %s", got)
	}
	post := (*posts)[len(*posts)-1]
	contains(t, post.Text, []string{"I can use tasks now", "1 read", "1 changing your data without asking", "1 shown to you before each call",
		"1 irreversible"}, nil)
	if !strings.Contains(yours(t, r), "I can use tasks now") {
		t.Error("not in the person's journal")
	}
	// Once is enough.
	if done, err := r.Classify(bike, "tasks"); done || err != nil {
		t.Errorf("again: %v %v", done, err)
	}
}

// A classification the engine proposed before keep was drawn from the hints, accepted as it was, is
// replaced; one the person corrected is theirs and stays (#20).
func TestTheEnginesOldProposalIsReplacedNotThePersons(t *testing.T) {
	r, posts := setup(t)
	tasksServer(t, r)
	now, err := r.list("tasks")
	if err != nil {
		t.Fatal(err)
	}
	writeTools(t, r, tools.Classification{"tasks": tools.Hinted(now)})
	if done, err := r.Classify(bike, "tasks"); !done || err != nil {
		t.Fatalf("the engine's: %v %v", done, err)
	}
	contains(t, (*posts)[len(*posts)-1].Text, []string{"I reclassified the tools of tasks"}, nil)
	mine := tools.Hinted(now)
	mine.Tools["list"] = tools.Exit
	writeTools(t, r, tools.Classification{"tasks": mine})
	if done, err := r.Classify(bike, "tasks"); done || err != nil {
		t.Fatalf("the person's: %v %v", done, err)
	}
	if c, _ := tools.Load(r.Paths.Home); c["tasks"].Tools["list"] != tools.Exit {
		t.Error("the person's classification was changed")
	}
}

// A read tool that may reach the world would put the open web in her run: such a server is the
// person's to classify, on a card, never the engine's alone (I1, #20).
func TestAServerThatMayReachTheWebIsYoursToClassify(t *testing.T) {
	r, _ := setup(t)
	tasksServer(t, r, hinted("fetch", true, false, true, nil))
	if done, err := r.Classify(bike, "tasks"); done || err != nil {
		t.Fatalf("classified alone: %v %v", done, err)
	}
	if c, _ := tools.Load(r.Paths.Home); len(c) != 0 {
		t.Errorf("written: %+v", c)
	}
}

// Once a server is accepted, its tools are asked for at once: a program that does not answer is
// said in the thread.
func TestAServerAcceptedIsAskedForItsTools(t *testing.T) {
	r, posts := setup(t)
	p, err := r.Propose(bike, Proposal{Kind: Server, Name: "notes", Content: `{"command": "git", "args": ["--version"]}`})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatalf("yes: %v %v", ok, err)
	}
	contains(t, (*posts)[len(*posts)-1].Text, []string{"notes did not answer when asked for its tools", "I cannot use it yet"}, nil)
}

func writeTools(t *testing.T, r *Rights, c tools.Classification) {
	t.Helper()
	p := Proposal{Kind: Tools}
	if err := writeFile(r.File(p), c.Text()); err != nil {
		t.Fatal(err)
	}
}

func writeFile(path, text string) error { return os.WriteFile(path, []byte(text), 0o600) }
