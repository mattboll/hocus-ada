package reader

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/thread"
)

func TestABriefFromThePersonsOwnWords(t *testing.T) {
	rd, f, _ := setup(t, fakeclaude.Script{Results: []string{"Wool socks, size 43.", "unknown.", "", strings.Repeat("x", composeOutput+1)}, CostUSD: 0.01}, nil)
	th := thread.Thread{Name: "bike", Title: "Bike"}
	ctx := context.Background()
	about := "## The person\n\nThey live in Lyon."
	// The person wrote nothing in this thread: no run.
	if brief, err := rd.Compose(ctx, th, ForWeb, about); brief != "" || err != nil || len(f.Calls(t)) != 0 {
		t.Fatalf("without a message: %q %v", brief, err)
	}
	store := thread.OpenStore(rd.Paths.State)
	store.Say("other", time.Now(), "A message of another thread.")
	store.Say("bike", time.Now().Add(-time.Minute), "I need wool socks, size 43.")
	store.Say("bike", time.Now(), "Ok find them.")
	brief, err := rd.Compose(ctx, th, ForWeb, about)
	if brief != "Wool socks, size 43." || err != nil {
		t.Fatalf("%q %v", brief, err)
	}
	c := f.Calls(t)[0]
	// A run of one turn, with no tool, no server and no network, on the person's own login.
	if tools, _ := c.Flag("--tools"); tools != "" || strings.Contains(strings.Join(c.Args, " "), "--mcp-config") {
		t.Errorf("the run has tools: %v", c.Args)
	}
	if turns, _ := c.Flag("--max-turns"); turns != "1" {
		t.Errorf("turns: %q", turns)
	}
	if model, _ := c.Flag("--model"); model != "sonnet" {
		t.Errorf("model: %q", model)
	}
	if strings.Contains(c.Settings, `"allow": [`+"\n") || strings.Contains(c.Settings, "allowedDomains\": [\n") {
		t.Errorf("the run is allowed something:\n%s", c.Settings)
	}
	if !strings.Contains(c.Stdin, "I need wool socks, size 43.") || !strings.Contains(c.Stdin, "Ok find them.") || !strings.Contains(c.Stdin, "They live in Lyon.") || strings.Contains(c.Stdin, "another thread") {
		t.Errorf("what it is given:\n%s", c.Stdin)
	}
	if strings.Index(c.Stdin, "I need wool socks") > strings.Index(c.Stdin, "Ok find them.") {
		t.Error("the messages are not oldest first")
	}
	// UNKNOWN, in any case: nothing to search. A run that fails or writes too much is an error.
	if brief, err := rd.Compose(ctx, th, ForAgent, about); brief != "" || err != nil {
		t.Errorf("unknown: %q %v", brief, err)
	}
	if !strings.Contains(f.Calls(t)[1].Stdin, string(ForAgent)) {
		t.Error("the run is not told it writes an agent's instruction")
	}
	for i := 0; i < 2; i++ {
		if brief, err := rd.Compose(ctx, th, ForWeb, about); brief != "" || err == nil {
			t.Errorf("a run that wrote nothing, or too much: %q %v", brief, err)
		}
	}
}

func TestWhatIsGivenIsBounded(t *testing.T) {
	var msgs []thread.Said
	for i := 0; i < thread.SaidKept; i++ {
		msgs = append(msgs, thread.Said{When: time.Unix(int64(i)*60, 0), Text: strings.Repeat("a", thread.SaidLength)})
	}
	msgs = append(msgs, thread.Said{When: time.Unix(9999, 0), Text: "the last one"})
	got := said(msgs, time.UTC)
	if len(got) > composeInput+thread.SaidLength || !strings.HasSuffix(got, "the last one") || strings.Count(got, "### ") >= len(msgs) {
		t.Errorf("%d characters, %d messages", len(got), strings.Count(got, "### "))
	}
	for text, want := range map[string]bool{"UNKNOWN": true, "unknown.": true, " **Unknown**\nwhy": true, "\"UNKNOWN\"": true, "Socks of an unknown brand": false, "": false} {
		if unknown(text) != want {
			t.Errorf("unknown(%q) = %v", text, !want)
		}
	}
}
