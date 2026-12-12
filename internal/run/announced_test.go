package run

import (
	"context"
	"slices"
	"testing"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
)

func TestAnnounced(t *testing.T) {
	init := `{"type":"system","subtype":"init","tools":["Read","mcp__claude_ai_Shared_Drive__search"]}` + "\n" +
		`{"type":"result","result":"never read"}` + "\n"
	r, f := runner(t, fakeclaude.Script{Raw: "not json\n" + init})
	tools, err := r.Announced(context.Background())
	if err != nil || !slices.Equal(tools, []string{"Read", "mcp__claude_ai_Shared_Drive__search"}) {
		t.Fatalf("%v %v", tools, err)
	}
	c := f.Calls(t)[0]
	if _, strict := c.Flag("--strict-mcp-config"); strict {
		t.Error("the servers Claude Code loads by itself were not loaded")
	}
	if v, _ := c.Flag("--tools"); v != "" {
		t.Errorf("tools: %q", v)
	}
	if v, _ := c.Flag("--max-turns"); v != "1" {
		t.Errorf("max turns: %q", v)
	}
	f.SetScript(t, fakeclaude.Script{Raw: `{"type":"result"}` + "\n"})
	if _, err := r.Announced(context.Background()); err == nil {
		t.Error("no init event, no error")
	}
}
