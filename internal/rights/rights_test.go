package rights

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/destination"
	"github.com/mattboll/hocus-ada/internal/door"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/form"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/reader"
	"github.com/mattboll/hocus-ada/internal/thread"
)

const skill = "description: the price of a frame\nreads: web shop.example\nform:\n  price: amount\n"

var bike = thread.Thread{Name: "bike", Title: "Bike"}

func setup(t *testing.T) (*Rights, *[]door.Command) {
	t.Helper()
	fakeclaude.Isolate(t)
	r, err := install.Install(filepath.Join(t.TempDir(), "assistant"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := home.ReadConfig(r.Paths.Home)
	if err != nil {
		t.Fatal(err)
	}
	c.Language = "en"
	var posts []door.Command
	return New(r.Paths, c, func(cmd door.Command) { posts = append(posts, cmd) }), &posts
}

func yours(t *testing.T, r *Rights) string {
	var sb strings.Builder
	journal.Print(&sb, r.Yours.Dir(), time.Now().AddDate(0, 0, -1))
	return sb.String()
}

func TestASkillAccepted(t *testing.T) {
	r, posts := setup(t)
	p, err := r.Propose(bike, Proposal{Kind: Skill, Name: "prices", Content: skill, Why: "You asked me to watch the price."})
	if err != nil {
		t.Fatal(err)
	}
	if len(*posts) != 1 {
		t.Fatalf("posts: %+v", *posts)
	}
	post := (*posts)[0]
	if post.ID != p.ID || post.Ask != p.ID || len(post.Buttons) != 2 || post.Buttons[0].Choice != "yes" || post.Thread != "bike" {
		t.Errorf("post: %+v", post)
	}
	for _, want := range []string{"New skill: prices", "You asked me to watch", "+ reads: web shop.example", "+   price: amount"} {
		if !strings.Contains(post.Text, want) {
			t.Errorf("the post lacks %q:\n%s", want, post.Text)
		}
	}
	path := reader.SkillPath(r.Paths.Home, "prices")
	if _, err := os.Stat(path); err == nil {
		t.Fatal("written before the person said yes")
	}
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatalf("decide: %v %v", ok, err)
	}
	if b, _ := os.ReadFile(path); string(b) != skill {
		t.Errorf("the skill: %q", b)
	}
	out, _ := exec.Command("git", "-C", r.Paths.Home, "log", "--format=%s").Output()
	if !strings.Contains(string(out), "rights: skill prices accepted") {
		t.Errorf("not committed: %s", out)
	}
	if !strings.Contains(yours(t, r), "you · bike\nYes to: New skill: prices") {
		t.Errorf("your journal: %s", yours(t, r))
	}
	// A second click finds nothing to decide.
	if ok, _ := r.Decide(p.ID, "no"); ok {
		t.Error("a decided proposal was decided again")
	}
	// The operator learns it once, closed.
	if o, _ := r.Outcomes("bike"); len(o) != 1 || o[0] != "skill prices: accepted" {
		t.Errorf("outcomes: %v", o)
	}
	if o, _ := r.Outcomes("bike"); len(o) != 0 {
		t.Errorf("outcomes told twice: %v", o)
	}
	// A change: the difference shows what goes and what comes.
	_, err = r.Propose(bike, Proposal{Kind: Skill, Name: "prices", Content: strings.Replace(skill, "amount", "integer", 1)})
	if err != nil {
		t.Fatal(err)
	}
	if text := (*posts)[1].Text; !strings.Contains(text, "-   price: amount") || !strings.Contains(text, "+   price: integer") || !strings.Contains(text, "  reads: web shop.example") {
		t.Errorf("the difference:\n%s", text)
	}
}

func TestRefusedUnansweredOrOutdated(t *testing.T) {
	r, _ := setup(t)
	os.WriteFile(filepath.Join(r.Paths.Home, reader.StyleFile), []byte("Short.\n"), 0o600)
	refused, _ := r.Propose(bike, Proposal{Kind: Style, Content: "Long and warm."})
	unanswered, _ := r.Propose(bike, Proposal{Kind: Style, Content: "Formal."})
	r.Decide(refused.ID, "no")
	if b, _ := os.ReadFile(filepath.Join(r.Paths.Home, reader.StyleFile)); string(b) != "Short.\n" {
		t.Errorf("after a no: %q", b)
	}
	if !r.Pending(unanswered.ID) || r.Pending(refused.ID) {
		t.Error("pending")
	}
	// The style changes by hand after it was shown: a yes writes nothing.
	os.WriteFile(filepath.Join(r.Paths.Home, reader.StyleFile), []byte("Shorter.\n"), 0o600)
	r.Decide(unanswered.ID, "yes")
	if b, _ := os.ReadFile(filepath.Join(r.Paths.Home, reader.StyleFile)); string(b) != "Shorter.\n" {
		t.Errorf("an outdated proposal was written: %q", b)
	}
	if o, _ := r.Outcomes("bike"); strings.Join(o, ", ") != "style: refused, style: outdated" {
		t.Errorf("outcomes: %v", o)
	}
}

func TestRefusedBeforeShown(t *testing.T) {
	r, posts := setup(t)
	bad := []Proposal{
		{Kind: Skill, Name: "prices", Content: "description: d\nreads: web\nform:\n  note: text\n"},
		{Kind: Skill, Name: "prices", Content: "description: d\nreads:\n  files ~/x/*\n  web\nform:\n  day: date\n"},
		{Kind: Skill, Name: "../config", Content: skill},
		{Kind: List, Name: "suppliers", Item: "two\nlines"},
		{Kind: List, Name: "suppliers", Item: strings.Repeat("a", 81)},
		{Kind: List, Name: "Suppliers", Item: "Acme"},
		// Several items at once: the engine's alone, each a short line, none twice.
		{Kind: List, Name: "topics", Content: "chess\ngarden"},
		{Kind: List, Name: "topics", Content: "chess\ngarden", From: FromReader},
		{Kind: List, Name: "topics", Content: "chess\nchess", From: FromEngine},
		{Kind: List, Name: "topics", Content: "chess\n- garden", From: FromEngine},
		{Kind: "settings", Name: "x", Content: "y"},
		{Kind: Style, Content: strings.Repeat("a", MaxContent+1)},
		{Kind: Style, Content: "x", Why: "one\ntwo"},
	}
	for _, p := range bad {
		if _, err := r.Propose(bike, p); err == nil {
			t.Errorf("%+v was shown", p)
		}
	}
	if len(*posts) != 0 {
		t.Errorf("posts: %+v", *posts)
	}
}

func TestAReaderItemStaysWithThePerson(t *testing.T) {
	r, posts := setup(t)
	os.MkdirAll(filepath.Join(r.Paths.Home, "memory", "lists"), 0o700)
	os.WriteFile(filepath.Join(r.Paths.Home, "memory", "lists", "suppliers.md"), []byte("- Acme"), 0o600)
	if err := r.ProposeItem(bike, "suppliers", "Initech"); err != nil {
		t.Fatal(err)
	}
	post := (*posts)[0]
	if !strings.Contains(post.Headline, "Add Initech to suppliers?") || !strings.Contains(post.Label, "from outside") {
		t.Errorf("post: %+v", post)
	}
	r.Decide(post.ID, "no")
	if j := yours(t, r); strings.Contains(j, "Initech") || !strings.Contains(j, "No to: an item for suppliers") {
		t.Errorf("your journal, which the operator reads: %s", j)
	}
	if o, _ := r.Outcomes("bike"); len(o) != 0 {
		t.Errorf("the operator learns a reader's proposal: %v", o)
	}
	r.ProposeItem(bike, "suppliers", "Globex")
	r.Decide((*posts)[1].ID, "yes")
	if b, _ := os.ReadFile(filepath.Join(r.Paths.Home, "memory", "lists", "suppliers.md")); string(b) != "- Acme\n- Globex\n" {
		t.Errorf("the list: %q", b)
	}
	if err := r.ProposeItem(bike, "suppliers", "Globex"); err == nil {
		t.Error("an item already in the list was proposed")
	}
}

func TestDiff(t *testing.T) {
	got := Diff("a\nb\nc\n", "a\nc\nd\n")
	if got != "  a\n- b\n  c\n+ d\n" {
		t.Errorf("%q", got)
	}
	if Diff("", "x\n") != "+ x\n" {
		t.Error("from nothing")
	}
}

func TestWaitingProposalsAreShownAsPosted(t *testing.T) {
	r, posts := setup(t)
	p, err := r.Propose(bike, Proposal{Kind: Style, Content: "Short and warm.", Why: "You said so."})
	if err != nil {
		t.Fatal(err)
	}
	post := (*posts)[len(*posts)-1]
	if !strings.Contains(post.Answer, "assistant rights yes "+p.ID) || strings.Contains(post.Text, "assistant rights yes") {
		t.Errorf("the post says nothing for a door without buttons, or says it in its text:\n%s\n%s", post.Text, post.Answer)
	}
	ws, err := r.Waiting()
	if err != nil || len(ws) != 1 || ws[0].ID != p.ID || post.Text != ws[0].Text || ws[0].Label != post.Label {
		t.Fatalf("waiting: %+v %v", ws, err)
	}
	r.Decide(p.ID, "no")
	if ws, _ := r.Waiting(); len(ws) != 0 {
		t.Errorf("still waiting: %+v", ws)
	}
	if got, ok := r.Get(p.ID); !ok || got.State != Refused {
		t.Errorf("%+v", got)
	}
}

func TestABrowserSkillSaysWhatItsBrowserGivesUp(t *testing.T) {
	r, posts := setup(t)
	browse := "description: the price of a frame\nreads: web shop.example\nbrowser: yes\nform:\n  price: amount\n"
	if _, err := r.Propose(bike, Proposal{Kind: Skill, Name: "prices", Content: browse}); err != nil {
		t.Fatal(err)
	}
	if text := (*posts)[0].Text; strings.Contains(text, "proxy") || strings.Contains(text, "sessions") {
		t.Errorf("the default gives up nothing:\n%s", text)
	}
	r.Config.Browser.Without = []string{home.WithoutProxy, home.WithoutProfile}
	if _, err := r.Propose(thread.Thread{Name: "car", Title: "Car"}, Proposal{Kind: Skill, Name: "prices", Content: browse}); err != nil {
		t.Fatal(err)
	}
	text := (*posts)[1].Text
	for _, want := range []string{"without the engine's proxy", "Her browser is yours"} {
		if !strings.Contains(text, want) {
			t.Errorf("the post lacks %q:\n%s", want, text)
		}
	}
	// A skill without a browser says nothing of it.
	if _, err := r.Propose(thread.Thread{Name: "boat", Title: "Boat"}, Proposal{Kind: Skill, Name: "prices", Content: skill}); err != nil {
		t.Fatal(err)
	}
	if text := (*posts)[2].Text; strings.Contains(text, "proxy") {
		t.Errorf("no browser:\n%s", text)
	}
}

func TestTheEngineProposesSeveralItemsAtOnce(t *testing.T) {
	r, posts := setup(t)
	os.MkdirAll(filepath.Dir(form.Lists{Home: r.Paths.Home}.Path("topics")), 0o700)
	os.WriteFile(form.Lists{Home: r.Paths.Home}.Path("topics"), []byte("- chess\n"), 0o600)
	if _, err := r.Propose(bike, Proposal{Kind: List, Name: "topics", Content: "chess\ngarden", From: FromEngine}); err == nil {
		t.Error("an item already in the list was proposed again")
	}
	p, err := r.Propose(bike, Proposal{Kind: List, Name: "topics", Content: " garden \nclimbing roses\n", From: FromEngine})
	if err != nil {
		t.Fatal(err)
	}
	if got := (*posts)[0]; got.Headline != "Add these to topics?" || !strings.Contains(got.Text, "\n- garden\n- climbing roses\n") {
		t.Errorf("the card: %q %q", got.Headline, got.Text)
	}
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if items, _ := (form.Lists{Home: r.Paths.Home}).Items("topics"); strings.Join(items, ",") != "chess,garden,climbing roses" {
		t.Errorf("the list: %q", items)
	}
}

func TestADestinationProposed(t *testing.T) {
	r, posts := setup(t)
	for _, bad := range []Proposal{
		{Kind: Destination, Content: `{"address": "not an address"}`},
		{Kind: Destination, Content: `{"resource": "unknown"}`},
		{Kind: Destination, Content: `{"url": "https://x.example"}`},
	} {
		if _, err := r.Propose(bike, bad); err == nil {
			t.Errorf("%+v was shown", bad)
		}
	}
	p, err := r.Propose(bike, Proposal{Kind: Destination, Content: `{"address": "Accountant@Firm.example"}`, Why: "they get your statements"})
	if err != nil {
		t.Fatal(err)
	}
	if got := (*posts)[0]; got.Headline != "Let her send to accountant@firm.example without asking you?" || !strings.Contains(got.Text, "a call whose every destination is approved goes without asking you") || strings.Contains(got.Text, "addresses") {
		t.Errorf("the card: %q %q", got.Headline, got.Text)
	}
	if ok, err := r.Decide(p.ID, "yes"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	d, err := destination.Load(r.Paths.Home)
	if err != nil || !d.Has(destination.One{Address: "accountant@firm.example"}) {
		t.Errorf("%+v %v", d, err)
	}
	if _, err := r.Propose(bike, Proposal{Kind: Destination, Content: `{"address": "accountant@firm.example"}`}); err == nil {
		t.Error("an approved destination was proposed again")
	}
}
