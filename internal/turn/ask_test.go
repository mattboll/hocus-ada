package turn

import (
	"context"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/desk"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
)

// The person's message is kept while the turn it starts lasts, and only then: a web run's or an
// agent's brief is written from it once she is marked (docs/architecture.md § 3.3).
func TestTheirMessageIsKeptDuringTheirTurn(t *testing.T) {
	tu, _, _ := setup(t, fakeclaude.Script{Result: "Done.", Sleep: "400ms"})
	now := time.Now()
	done := make(chan error, 1)
	go func() {
		done <- tu.Handle(context.Background(), []Msg{
			{Thread: "bike", Text: "Open my editor.", When: now},
			{Thread: "bike", Text: "On the left screen.", When: now},
		}, true)
	}()
	var seen desk.Ask
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if a, ok, _ := desk.AskOf(tu.Paths, "bike"); ok {
			seen = a
			break
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if seen.Text != "Open my editor.\n\nOn the left screen." {
		t.Errorf("kept during the turn: %q", seen.Text)
	}
	if _, ok, _ := desk.AskOf(tu.Paths, "bike"); ok {
		t.Error("still kept after the turn")
	}
}
