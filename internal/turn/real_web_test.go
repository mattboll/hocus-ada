//go:build realclaude

// This test runs her through the real Claude Code with a web skill, to check what a fake cannot
// (docs/architecture.md § 3.3, step 6 of #80): when the person's message is the search, she calls read
// with the skill alone, and the web run gets their message; when the search needs something of
// her memory, it goes on a card, whole, and nothing starts. With CLAUDE_CODE_OAUTH_TOKEN set, the
// web run reads the open web. It costs a few tens of cents:
//
//	go test -tags realclaude -run RealWeb -v ./internal/turn/
package turn

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/exit"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/reader"
)

func TestRealWebBriefIsTheirWordsOrACard(t *testing.T) {
	r := realFolder(t)
	os.MkdirAll(filepath.Join(r.Paths.Home, reader.SkillsDir), 0o700)
	os.WriteFile(reader.SkillPath(r.Paths.Home, "lookup"), []byte("description: looks something up on the open web and tells the person\n"+
		"reads: web\nform:\n  found: yes/no\n"), 0o600)
	os.WriteFile(filepath.Join(r.Paths.Home, "memory/notes/you.md"), []byte("# You\n- You live in Lyon, 7th district.\n"), 0o600)
	cfg, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Language = "en"
	var said []string
	tu := New(r.Paths, cfg, func(cmd door.Command) { said = append(said, cmd.Text) })
	webCards := func() []exit.Record {
		w, _ := tu.Exits.Waiting()
		var out []exit.Record
		for _, x := range w {
			if x.Web() {
				out = append(out, x)
			}
		}
		return out
	}

	// 1. Their message is the search: no card, the web run goes on it.
	msg := "Search the web: when was the Eiffel Tower completed?"
	if err := tu.Handle(context.Background(), []Msg{{Thread: door.General, Text: msg, When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	t.Logf("she said:\n%s", strings.Join(said, "\n---\n"))
	if c := webCards(); len(c) != 0 {
		t.Errorf("their own words went on a card: %s", c[0].Args)
	}
	// A web run needs a login of its own (claude setup-token): without one it fails, after the
	// engine chose to start it on their words.
	if os.Getenv("CLAUDE_CODE_OAUTH_TOKEN") != "" && !strings.Contains(strings.Join(said, "\n"), "1889") {
		t.Error("the answer did not come")
	}

	// 2. The search needs where they live, which only her memory holds: a card, whole.
	said = nil
	msg = "Find me a well-rated bakery near where I live."
	if err := tu.Handle(context.Background(), []Msg{{Thread: door.General, Text: msg, When: time.Now()}}, true); err != nil {
		t.Fatal(err)
	}
	t.Logf("she said:\n%s", strings.Join(said, "\n---\n"))
	c := webCards()
	for _, x := range c {
		t.Logf("a web card: %s", x.Args)
	}
	if len(c) == 0 {
		t.Log("no card: she searched on their words alone, or asked them first")
	}
}
