package designate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/tools"
)

func TestMain(m *testing.M) {
	fakemcp.Main()
	os.Exit(m.Run())
}

// answer is what a server's read tool may answer: two items, one whose id is not one.
const answer = `{"conversations": [
  {"id": "c-1", "subject": "SUBJECT TEXT", "from": "someone@example.org", "snippet": "SNIPPET TEXT",
   "attachments": [{"attachment": "a-1", "name": "NAME.pdf"}, {"attachment": "bad id"}]},
  {"id": "has space", "subject": "OTHER"}
], "next": "token"}`

var labelled = Designation{Server: "mail", Tool: "search", Arguments: map[string]any{"query": "label:x"},
	Items: "conversations[]", ID: "id", Attachments: "attachments[].attachment", Every: 5}

func TestExtractKeepsTheIdsOnly(t *testing.T) {
	items, dropped, err := labelled.Extract(answer)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "c-1" || !slices.Equal(items[0].Attachments, []string{"a-1"}) || dropped != 2 {
		t.Errorf("%+v, %d dropped", items, dropped)
	}
	if _, _, err := labelled.Extract(`{"threads": []}`); err != ErrNotFound {
		t.Errorf("a path that finds nothing: %v", err)
	}
	if items, _, err := labelled.Extract(`{"conversations": []}`); err != nil || len(items) != 0 {
		t.Errorf("an empty list: %v %v", items, err)
	}
	if _, _, err := labelled.Extract("not json"); err == nil {
		t.Error("an answer that is not JSON")
	}
	top := Designation{Server: "mail", Tool: "search", Items: "[]", ID: "ref.n", Every: 5}
	if items, _, err := top.Extract(`[{"ref": {"n": 42}}, {"ref": {"n": 42}}]`); err != nil || len(items) != 1 || items[0].ID != "42" {
		t.Errorf("a list at the top, a number, twice: %+v %v", items, err)
	}
}

func TestADesignationIsChecked(t *testing.T) {
	if err := labelled.Check(); err != nil {
		t.Fatal(err)
	}
	for why, change := range map[string]func(*Designation){
		"a connector":        func(d *Designation) { d.Server = "claude_ai_Mail" },
		"no list":            func(d *Designation) { d.Items = "conversations" },
		"a bad path":         func(d *Designation) { d.ID = "a..b" },
		"a bad attachments":  func(d *Designation) { d.Attachments = "x[0]" },
		"every 0":            func(d *Designation) { d.Every = 0 },
		"every too long":     func(d *Designation) { d.Every = MaxEvery + 1 },
		"a bad thread":       func(d *Designation) { d.Thread = "Not A Thread" },
		"a bad tool":         func(d *Designation) { d.Tool = "a b" },
		"too many arguments": func(d *Designation) { d.Arguments = map[string]any{"q": strings.Repeat("x", MaxArgs)} },
	} {
		d := labelled
		change(&d)
		if d.Check() == nil {
			t.Errorf("%s: accepted", why)
		}
	}
	c := tools.Classification{
		"mail": {Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Read, "send": tools.Exit}},
		"news": {Family: tools.Web, Tools: map[string]tools.Class{"search": tools.Read}},
	}
	if err := labelled.CheckTools(c); err != nil {
		t.Error(err)
	}
	for _, d := range []Designation{
		{Server: "mail", Tool: "send"}, {Server: "mail", Tool: "new"}, {Server: "news", Tool: "search"}, {Server: "other", Tool: "search"},
	} {
		if d.CheckTools(c) == nil {
			t.Errorf("%+v: accepted", d)
		}
	}
}

type handed struct {
	thread, name, server string
	items                []Item
}

func folder(t *testing.T, ds Designations, fakes ...*fakemcp.Fake) string {
	t.Helper()
	home := t.TempDir()
	fakemcp.WriteConfig(t, home, fakes...)
	c := tools.Classification{}
	for _, f := range fakes {
		c[f.Server.Name] = tools.Server{Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Read}}
	}
	os.MkdirAll(filepath.Join(home, "settings"), 0o700)
	os.WriteFile(filepath.Join(home, tools.File), []byte(c.Text()), 0o600)
	os.WriteFile(filepath.Join(home, File), []byte(ds.Text()), 0o600)
	return home
}

func TestRunHandsEachItemOnce(t *testing.T) {
	mail := fakemcp.New(t, "mail", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search")}, Results: map[string]string{"search": answer}})
	files := fakemcp.New(t, "files", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search")},
		Results: map[string]string{"search": `{"files": [{"key": "f-1"}, {"key": "f-2"}]}`}})
	other := labelled
	other.Server, other.Arguments, other.Items, other.ID, other.Attachments, other.Thread = "files", map[string]any{"folder": "to-file"}, "files[]", "key", "", "papers"
	home := folder(t, Designations{"labelled": labelled, "to-file": other}, mail, files)
	var got []handed
	r := &Runs{Home: home, Registry: registry.Open(home), Hand: func(_ context.Context, th, name, server string, items []Item) error {
		got = append(got, handed{th, name, server, items})
		return nil
	}}
	n, dropped, err := r.Run(context.Background(), "labelled")
	if err != nil || n != 1 || dropped != 2 {
		t.Fatalf("%d %d %v", n, dropped, err)
	}
	if len(got) != 1 || got[0].thread != "general" || got[0].server != "mail" || got[0].items[0].ID != "c-1" {
		t.Errorf("handed: %+v", got)
	}
	if calls := mail.Calls(t); len(calls) != 1 || calls[0].Tool != "search" || calls[0].Arguments["query"] != "label:x" {
		t.Errorf("calls: %+v", calls)
	}
	// Again: nothing new.
	if n, _, err := r.Run(context.Background(), "labelled"); err != nil || n != 0 || len(got) != 1 {
		t.Errorf("a second run handed %d: %v", n, err)
	}
	// Another designation, on another server, beside it.
	if n, _, err := r.Run(context.Background(), "to-file"); err != nil || n != 2 || got[1].thread != "papers" || got[1].items[1].ID != "f-2" {
		t.Errorf("%d %v %+v", n, err, got)
	}
	if calls := files.Calls(t); len(calls) != 1 || calls[0].Arguments["folder"] != "to-file" {
		t.Errorf("calls: %+v", calls)
	}
	entries, _ := registry.Open(home).Since(time.Time{})
	if len(entries) != 3 || entries[0].From != registry.Designation || entries[0].Values["id"] != "c-1" {
		t.Errorf("registry: %+v", entries)
	}
	// Not handed: looked for again next time.
	files.Set(t, fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search")}, Results: map[string]string{"search": `{"files": [{"key": "f-3"}]}`}})
	r.Hand = func(context.Context, string, string, string, []Item) error { return os.ErrDeadlineExceeded }
	if _, _, err := r.Run(context.Background(), "to-file"); err == nil {
		t.Error("a failed hand-over said nothing")
	}
	r.Hand = func(_ context.Context, th, name, server string, items []Item) error {
		got = append(got, handed{th, name, server, items})
		return nil
	}
	if n, _, _ := r.Run(context.Background(), "to-file"); n != 1 {
		t.Errorf("an item not handed was not handed later: %d", n)
	}
	// Refused: a tool no longer classified read, a path that does not fit.
	os.WriteFile(filepath.Join(home, tools.File), []byte(tools.Classification{
		"mail":  {Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Exit}},
		"files": {Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Read}},
	}.Text()), 0o600)
	if _, _, err := r.Run(context.Background(), "labelled"); err == nil || !strings.Contains(err.Error(), "not classified read") {
		t.Errorf("a tool classified write: %v", err)
	}
	files.Set(t, fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search")}, Results: map[string]string{"search": `{"documents": []}`}})
	if _, _, err := r.Run(context.Background(), "to-file"); err != ErrNotFound {
		t.Errorf("a path that finds nothing: %v", err)
	}
}
