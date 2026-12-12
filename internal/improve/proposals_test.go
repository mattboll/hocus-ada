package improve

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
)

func TestSplitProposals(t *testing.T) {
	rest, raw := SplitProposals("Ideas.\n```proposals\n[{\"axis\": \"security\", \"title\": \"a\"}]\n```\n```form\n{\"proposals\": 1}\n```")
	if raw != `[{"axis": "security", "title": "a"}]` || strings.Contains(rest, "proposals\n") || !strings.HasPrefix(rest, "Ideas.") || !strings.Contains(rest, "```form") {
		t.Errorf("%q %q", rest, raw)
	}
	rest, raw = SplitProposals("Ideas.\n```proposals\nnot json\n```\nEnd.")
	if raw != "" || rest != "Ideas.\n\nEnd." {
		t.Errorf("a broken block: %q %q", rest, raw)
	}
	if rest, raw := SplitProposals("No block."); rest != "No block." || raw != "" {
		t.Errorf("%q %q", rest, raw)
	}
	list, dropped := ParseProposals(`[{"axis": "Security", "title": " Ask before a push "}, {"axis": "style", "title": "x"},
		{"axis": "helping", "title": "two\nlines"}, {"axis": "helping", "title": ""}, {"axis": "helping", "title": "` + strings.Repeat("x", 121) + `"}]`)
	if len(list) != 1 || list[0].Axis != "security" || list[0].Title != "Ask before a push" || dropped != 4 {
		t.Errorf("%+v %d", list, dropped)
	}
	var many []string
	for i := range MaxProposals + 3 {
		many = append(many, fmt.Sprintf(`{"axis": "helping", "title": "p%d"}`, i))
	}
	if list, dropped := ParseProposals("[" + strings.Join(many, ",") + "]"); len(list) != MaxProposals || dropped != 3 {
		t.Errorf("too many: %d %d", len(list), dropped)
	}
}

func TestEachProposalIsAskedAfterTheMessage(t *testing.T) {
	im, _, ps := setup(t, fakeclaude.Script{Result: "Two ideas, with their sources.\n" +
		"```proposals\n[{\"axis\": \"security\", \"title\": \"Ask before each push\"}, {\"axis\": \"dreams and memory\", \"title\": \"Dream twice a week\"}, {\"axis\": \"nowhere\", \"title\": \"Dropped\"}]\n```\n" +
		"```form\n{\"proposals\": 2}\n```"})
	if rep, err := im.Run(context.Background(), ""); err != nil || rep.State != "done" {
		t.Fatalf("%+v %v", rep, err)
	}
	if len(ps.all) != 3 {
		t.Fatalf("posts: %+v", ps.all)
	}
	msg := ps.all[0]
	if strings.Contains(msg.Text, "```") || strings.Contains(msg.Text, "Dropped") || !strings.Contains(msg.Text, "2 proposal(s) below") || !strings.Contains(msg.Text, "assistant improve") {
		t.Errorf("the message: %q", msg.Text)
	}
	for i, want := range []string{"Ask before each push", "Dream twice a week"} {
		c := ps.all[i+1]
		id, ok := ProposalAsk(c.Ask)
		if !ok || c.ID != c.Ask || c.Headline != want || c.Thread != door.General || !strings.Contains(c.Label, "from outside") ||
			len(c.Buttons) != 2 || c.Buttons[0].Choice != Kept || c.Buttons[1].Choice != Refused || !PendingProposal(im.Paths, id) {
			t.Errorf("proposal %d: %+v", i, c)
		}
	}
	// A click changes the state once.
	first, _ := ProposalAsk(ps.all[1].Ask)
	second, _ := ProposalAsk(ps.all[2].Ask)
	got := &posts{}
	now := time.Now()
	if ok, err := DecideProposal(im.Paths, im.Config, got.post, now, first, Kept); !ok || err != nil || len(got.all) != 1 {
		t.Errorf("kept: %v %v %+v", ok, err, got.all)
	}
	if ok, _ := DecideProposal(im.Paths, im.Config, got.post, now, first, Refused); ok || len(got.all) != 1 || PendingProposal(im.Paths, first) {
		t.Error("a second click changed something")
	}
	if ok, _ := DecideProposal(im.Paths, im.Config, nil, now, second, Refused); !ok {
		t.Error("refused")
	}
	if ok, err := DecideProposal(im.Paths, im.Config, nil, now, "20990101000000-0", Kept); ok || err != nil {
		t.Error("an unknown id was taken")
	}
	if _, err := DecideProposal(im.Paths, im.Config, nil, now, second, "maybe"); err == nil {
		t.Error("an unknown choice was taken")
	}
	for _, ask := range []string{"imp-../x", "draft-20260101000000-0", "imp-"} {
		if _, ok := ProposalAsk(ask); ok {
			t.Errorf("%q taken as a proposal", ask)
		}
	}
	// The next task holds what they said; your journal holds none of it.
	text, err := im.Task()
	if err != nil {
		t.Fatal(err)
	}
	k, r := strings.Index(text, "Kept by them"), strings.Index(text, "Refused by them")
	if k < 0 || r < 0 || !strings.Contains(text[k:r], "security · Ask before each push") || !strings.Contains(text[r:], "dreams and memory · Dream twice a week") {
		t.Errorf("the next task:\n%s", text)
	}
	var mine, outside strings.Builder
	since := now.AddDate(0, 0, -1)
	journal.Print(&mine, journal.OpenYours(im.Paths).Dir(), since)
	journal.Print(&outside, journal.OpenOutside(im.Paths).Dir(), since)
	if strings.Contains(mine.String(), "Ask before each push") || strings.Contains(mine.String(), "Dream twice") ||
		!strings.Contains(outside.String(), "kept: security: Ask before each push") {
		t.Errorf("your journal:\n%s\noutside:\n%s", mine.String(), outside.String())
	}
}

func TestHistory(t *testing.T) {
	p := home.Paths{Outside: t.TempDir()}
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	if h, _ := History(p, now); h != "Nothing yet." {
		t.Errorf("%q", h)
	}
	KeepProposals(p, now.AddDate(0, 0, -100), []Proposal{{Axis: "helping", Title: "old and unanswered"}})
	KeepProposals(p, now.AddDate(0, 0, -10), []Proposal{{Axis: "helping", Title: "recent and unanswered"}})
	if h, _ := History(p, now); strings.Contains(h, "old and unanswered") || !strings.Contains(h, "Not answered yet") || !strings.Contains(h, "recent and unanswered") {
		t.Errorf("%q", h)
	}
	var list []Proposal
	for i := range MaxHistory + 5 {
		list = append(list, Proposal{Axis: "security", Title: fmt.Sprintf("t%02d", i)})
	}
	list, _ = KeepProposals(p, now.Add(-time.Hour), list)
	for _, x := range list {
		DecideProposal(p, home.Config{Language: "en"}, nil, now, x.ID, Refused)
	}
	h, _ := History(p, now)
	if n := strings.Count(h, "· security ·"); n != MaxHistory || strings.Contains(h, "· t00\n") || !strings.Contains(h, "t64") {
		t.Errorf("%d refused in the history:\n%s", n, h)
	}
}
