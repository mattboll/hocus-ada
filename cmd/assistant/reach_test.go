package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/access"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/mission"
	"github.com/mattboll/hocus-ada/internal/rights"
	"github.com/mattboll/hocus-ada/internal/thread"
	"github.com/mattboll/hocus-ada/internal/tools"
)

// Her hook refuses a server of the web family, and a file outside her folder that is not in one
// of the person's listed folders; reading one of those marks her (§ 3.2).
func TestTheMarkHookHoldsWhatSheReads(t *testing.T) {
	dir, p, _ := answerFolder(t)
	docs := filepath.Join(t.TempDir(), "Documents")
	os.MkdirAll(docs, 0o700)
	b, _ := os.ReadFile(filepath.Join(p.Home, "config.json"))
	var cfg map[string]any
	json.Unmarshal(b, &cfg)
	cfg["files"] = []string{docs}
	b, _ = json.Marshal(cfg)
	os.WriteFile(filepath.Join(p.Home, "config.json"), b, 0o600)
	cl := tools.Classification{"search": {Family: tools.Web, Tools: map[string]tools.Class{"query": tools.Read}}}
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(p.Home, tools.File), []byte(cl.Text()), 0o600)
	defer func() { stdin = os.Stdin }()
	store := thread.OpenStore(p.State)
	sess, _, _ := store.OperatorSession("general", time.Now(), t.TempDir())
	hook := func(tool string, in map[string]any) (int, string) {
		b, _ := json.Marshal(map[string]any{"tool_name": tool, "tool_input": in, "cwd": p.Home})
		stdin = strings.NewReader(string(b))
		code, _, e := call("hook-mark", dir, "operator", "general", sess.ID)
		return code, e
	}
	if code, e := hook("mcp__search__query", map[string]any{"q": "x"}); code != 2 || !strings.Contains(e, "open web") {
		t.Errorf("web: %d %q", code, e)
	}
	if code, e := hook("Read", map[string]any{"file_path": filepath.Join(t.TempDir(), "x")}); code != 2 || !strings.Contains(e, "gave you") {
		t.Errorf("elsewhere: %d %q", code, e)
	}
	if code, e := hook("Write", map[string]any{"file_path": filepath.Join(docs, "x")}); code != 2 || !strings.Contains(e, "write nothing") {
		t.Errorf("write: %d %q", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); touched {
		t.Error("marked by refused calls")
	}
	if code, e := hook("Read", map[string]any{"file_path": filepath.Join(docs, "taxes.pdf")}); code != 0 {
		t.Errorf("listed: %d %q", code, e)
	}
	if touched, _ := store.Touched("general", sess.ID); !touched {
		t.Error("reading the person's files did not mark her")
	}
	// A file that looks like a secret is left out, until the person gives it back (#108).
	os.MkdirAll(filepath.Join(docs, "app"), 0o700)
	os.WriteFile(filepath.Join(docs, "app", ".env"), []byte("TOKEN=x"), 0o600)
	if code, e := hook("Read", map[string]any{"file_path": filepath.Join(docs, "app", ".env")}); code != 2 || !strings.Contains(e, "looks like a secret") {
		t.Errorf("a secret: %d %q", code, e)
	}
	// One that holds a secret too, read when she reads it (#3).
	os.WriteFile(filepath.Join(docs, "app", "notes.txt"), []byte("token: gh"+"p_"+strings.Repeat("a1", 18)), 0o600)
	if code, e := hook("Read", map[string]any{"file_path": filepath.Join(docs, "app", "notes.txt")}); code != 2 || !strings.Contains(e, "holds one") {
		t.Errorf("a secret in a file: %d %q", code, e)
	}
	a := access.Access{}.With(docs, access.Folder{Include: []string{"app/.env"}})
	os.WriteFile(filepath.Join(p.Home, access.File), []byte(a.Text()), 0o600)
	if code, e := hook("Read", map[string]any{"file_path": filepath.Join(docs, "app", ".env")}); code != 0 {
		t.Errorf("given back: %d %q", code, e)
	}
}

// assistant access lists what she reads, shows the card a folder would be, takes one back (#108).
func TestAccessFromTheCommandLine(t *testing.T) {
	dir, p, _ := answerFolder(t)
	work := t.TempDir()
	os.WriteFile(filepath.Join(work, ".env"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(work, "notes.md"), []byte("x"), 0o600)
	code, out, e := call("access", "give", work, dir)
	if code != 0 || !strings.Contains(out, "Folder: "+work) || !strings.Contains(out, "assistant rights yes p-") {
		t.Fatalf("give: %d %q %q", code, out, e)
	}
	id := out[strings.Index(out, "assistant rights yes ")+len("assistant rights yes ") : strings.Index(out, "   or")]
	if code, _, e := call("rights", "yes", id, dir); code != 0 {
		t.Fatalf("yes: %q", e)
	}
	code, out, _ = call("access", dir)
	if code != 0 || !strings.Contains(out, work) || !strings.Contains(out, "1 left out") || !strings.Contains(out, "Left out, look like secrets") {
		t.Errorf("list:\n%s", out)
	}
	if code, out, e := call("access", "remove", work, dir); code != 0 || !strings.Contains(out, "no longer reads") {
		t.Errorf("remove: %d %q %q", code, out, e)
	}
	if a, _ := access.Load(p.Home); len(a.Folders) != 0 {
		t.Errorf("still there: %+v", a)
	}
	if code, _, _ := call("access", "remove", work, dir); code != 1 {
		t.Error("removed twice")
	}
	if code, _, _ := call("access", "give"); code != 2 {
		t.Error("give without a folder")
	}
}

// A server classified before the five classes is proposed again once, as it is read now.
func TestTheOldClassesAreProposedAgainOnce(t *testing.T) {
	_, p, c := answerFolder(t)
	f := fakemcp.New(t, "mail", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search"), fakemcp.Plain("send")}})
	g := fakemcp.New(t, "notes", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("list")}})
	fakemcp.WriteConfig(t, p.Home, f, g)
	os.MkdirAll(filepath.Join(p.Home, "settings"), 0o700)
	os.WriteFile(filepath.Join(p.Home, tools.File), []byte(`{
		"mail": {"family": "data", "tools": {"search": "read", "send": "write"}},
		"notes": {"family": "data", "tools": {"list": "read"}}}`), 0o600)
	var posted []door.Command
	rts := rights.New(p, c, func(cmd door.Command) { posted = append(posted, cmd) })
	var logs strings.Builder
	proposeClassesAgain(p, c, rts, log.New(&logs, "", 0))
	w, _ := rts.Waiting()
	if len(w) != 1 || !strings.Contains(w[0].Diff, `+       "send": "exit"`) || len(posted) != 1 {
		t.Fatalf("%+v, %d posted, %s", w, len(posted), logs.String())
	}
	proposeClassesAgain(p, c, rts, log.New(&logs, "", 0))
	if w, _ := rts.Waiting(); len(w) != 1 {
		t.Errorf("proposed again: %d", len(w))
	}
}

// Her notes' names are proposed once, on one card, as the topics imagining searches on.
func TestTheTopicsAreProposedOnce(t *testing.T) {
	_, p, c := answerFolder(t)
	for _, n := range []string{"memory/notes/topics/chess.md", "memory/notes/projects/garden.md", "memory/notes/people/sam.md"} {
		os.MkdirAll(filepath.Dir(filepath.Join(p.Home, n)), 0o700)
		os.WriteFile(filepath.Join(p.Home, n), []byte("# x\n"), 0o600)
	}
	var posted []door.Command
	rts := rights.New(p, c, func(cmd door.Command) { posted = append(posted, cmd) })
	var logs strings.Builder
	proposeTopics(p, c, rts, log.New(&logs, "", 0))
	w, _ := rts.Waiting()
	if len(w) != 1 || len(posted) != 1 || !strings.Contains(w[0].Text, "\n- chess\n- garden\n") || strings.Contains(w[0].Text, "sam") {
		t.Fatalf("%+v, %d posted, %s", w, len(posted), logs.String())
	}
	proposeTopics(p, c, rts, log.New(&logs, "", 0))
	if w, _ := rts.Waiting(); len(w) != 1 {
		t.Errorf("proposed again: %d", len(w))
	}
	if ok, err := rts.Decide(w[0].ID, "yes"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if items, _ := (form.Lists{Home: p.Home}).Items(mission.TopicsList); strings.Join(items, ",") != "chess,garden" {
		t.Errorf("the list: %q", items)
	}
}
