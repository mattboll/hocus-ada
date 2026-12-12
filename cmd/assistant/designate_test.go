package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/designate"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/fakemcp"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/mcp"
	"github.com/mattboll/hocus-ada/internal/tools"
)

func TestADesignationStartsTheOperatorWithIdsOnly(t *testing.T) {
	fakeclaude.Isolate(t)
	dir := filepath.Join(t.TempDir(), "assistant")
	if code, _, e := call("install", dir); code != 0 {
		t.Fatal(e)
	}
	f := fakeclaude.Install(t, fakeclaude.Script{Result: "I will file it."})
	answer := `{"conversations": [
	  {"id": "c-1", "subject": "SUBJECT TEXT", "from": "someone@example.org", "snippet": "SNIPPET TEXT",
	   "attachments": [{"attachment": "a-1", "name": "NAME.pdf"}]},
	  {"id": "has space", "subject": "OTHER"}]}`
	mail := fakemcp.New(t, "mail", fakemcp.Spec{Tools: []mcp.Tool{fakemcp.ReadOnly("search")}, Results: map[string]string{"search": answer}})
	fakemcp.WriteConfig(t, dir, mail)
	os.WriteFile(filepath.Join(dir, tools.File), []byte(tools.Classification{
		"mail": {Family: tools.Data, Tools: map[string]tools.Class{"search": tools.Read}}}.Text()), 0o600)
	os.WriteFile(filepath.Join(dir, designate.File), []byte(designate.Designations{"labelled": {Server: "mail", Tool: "search",
		Items: "conversations[]", ID: "id", Attachments: "attachments[].attachment", Every: 5}}.Text()), 0o600)

	if code, _, e := call("run", "designate", "labelled", dir); code != 0 {
		t.Fatalf("run: %q", e)
	}
	calls := f.Calls(t)
	if len(calls) != 1 {
		t.Fatalf("%d operator turns", len(calls))
	}
	in := calls[0].Stdin
	for _, want := range []string{`"designation": "labelled"`, `"id": "c-1"`, `"a-1"`} {
		if !strings.Contains(in, want) {
			t.Errorf("her prompt lacks %s", want)
		}
	}
	for _, not := range []string{"SUBJECT", "SNIPPET", "someone@", "NAME.pdf", "has space", "OTHER"} {
		if strings.Contains(in, not) {
			t.Errorf("her prompt holds %q", not)
		}
	}
	if code, _, e := call("run", "designate", "labelled", dir); code != 0 || len(f.Calls(t)) != 1 {
		t.Errorf("a second run handed something again: %d %q", len(f.Calls(t)), e)
	}
	p, _ := home.Open(dir)
	var sb strings.Builder
	journal.Print(&sb, journal.OpenYours(p).Dir(), time.Now().AddDate(0, 0, -1))
	j := sb.String()
	for _, want := range []string{"Designated with labelled: 1 item(s).", "run designate labelled\ndone.\n1 item(s) handed to her, 1 identifier(s) dropped."} {
		if !strings.Contains(j, want) {
			t.Errorf("your journal lacks %q:\n%s", want, j)
		}
	}
	if strings.Count(j, "run designate labelled") != 1 {
		t.Errorf("a run that found nothing new wrote in your journal:\n%s", j)
	}
	// An unknown designation fails.
	if code, _, e := call("run", "designate", "nowhere", dir); code == 0 {
		t.Errorf("an unknown designation: %q", e)
	}
}
