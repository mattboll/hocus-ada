package dream

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/clock"
	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/install"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/registry"
	"github.com/mattboll/hocus-ada/internal/run"
	"github.com/mattboll/hocus-ada/internal/thread"
)

func TestMain(m *testing.M) {
	fakeclaude.Main()
	os.Exit(m.Run())
}

func setup(t *testing.T, s fakeclaude.Script) (*Dreamer, *fakeclaude.Fake) {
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
	f := fakeclaude.Install(t, s)
	return New(r.Paths, c), f
}

const longNote = "# Sam\n- one\n- two\n- three\n- four\n- five\n- six\n- seven\n- eight\n- nine\n- ten\n- eleven\n"

func TestTheDreamReadsOnlyYourJournalAndTheRegistry(t *testing.T) {
	d, f := setup(t, fakeclaude.Script{
		Result: "Summarized one day, merged two notes.\n\n```form\n" +
			`{"repeated_message": 2, "needless_approval": "many", "made_up": 3}` + "\n```",
		CostUSD: 0.4,
		Files: map[string]string{
			"memory/notes/people/sam.md":  "# Sam\n- one\n", // 12 lines → 2: put back
			"memory/notes/people/leo.md":  "",               // deleted: put back
			"memory/notes/topics/bike.md": "# Bike\n- a\n- b\n- c\n- d\n- e\n- f\n- g\n- h\n- i\n- j\n- k\n- l\n- m\n",
			"memory/days/today.md":        "# A day\n",
		},
	})
	h := d.Paths.Home
	for rel, text := range map[string]string{
		"memory/notes/people/sam.md":  longNote,
		"memory/notes/people/leo.md":  strings.ReplaceAll(longNote, "Sam", "Leo"),
		"memory/notes/topics/bike.md": "# Bike\n- a\n- b\n- c\n- d\n- e\n- f\n- g\n- h\n- i\n",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(h, rel)), 0o700)
		os.WriteFile(filepath.Join(h, rel), []byte(text), 0o600)
	}
	now := time.Now()
	journal.OpenYours(d.Paths).Append(now.Add(-time.Hour), "you · bike", "The race is on Sunday.")
	journal.OpenOutside(d.Paths).Append(now.Add(-time.Hour), "sort-files · bike", "OUTSIDE TEXT a reader wrote")
	journal.OpenYours(d.Paths).AppendMarked(now.Add(-time.Hour), "her · bike", "MARKED TEXT a touched session said")
	store := thread.OpenStore(d.Paths.State)
	store.OperatorSession("bike", now.Add(-time.Hour), t.TempDir())
	registry.Open(h).Record(registry.Entry{At: now.Add(-time.Hour), From: registry.Reader, Name: "sort-files", Thread: "bike", Values: map[string]any{"kind": "receipt"}})

	rep, err := d.Dream(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c := f.Calls(t)[0]
	if tools, _ := c.Flag("--tools"); tools != "Read,Grep,Glob,Edit,Write" {
		t.Errorf("tools: %s", tools)
	}
	if _, ok := c.Flag("--mcp-config"); ok {
		t.Error("the dream was given an MCP server")
	}
	var s run.Settings
	json.Unmarshal([]byte(c.Settings), &s)
	if !slices.Equal(s.Permissions.Allow, []string{"Read(/" + h + "/**)", "Grep", "Glob", "Edit(/" + h + "/memory/**)"}) || len(s.Sandbox.Network.AllowedDomains) != 0 {
		t.Errorf("allow %v, network %v", s.Permissions.Allow, s.Sandbox.Network.AllowedDomains)
	}
	if !slices.Contains(s.Permissions.Deny, "Read(/"+filepath.Join(h, "inbox")+"/**)") {
		t.Error("the dream may read the inbox")
	}
	if !strings.Contains(c.Prompt, "You tend your memory") || !strings.Contains(c.Prompt, "The format of your memory") {
		t.Error("the dream's system prompt")
	}
	for _, want := range []string{"you · bike\nThe race is on Sunday.", "reader sort-files · bike · {kind: receipt}", "people/sam.md", "Your last dream: never"} {
		if !strings.Contains(c.Stdin, want) {
			t.Errorf("the dream's prompt lacks %q", want)
		}
	}
	if strings.Contains(c.Stdin, "OUTSIDE TEXT") {
		t.Error("the dream read the outside journal") // I15
	}
	// One memory: what an older engine marked is read as any other line, and no hook keeps it
	// apart (docs/architecture.md § 5.3).
	if !strings.Contains(c.Stdin, "MARKED TEXT") {
		t.Error("the dream was not given a marked entry")
	}
	if len(s.Hooks) != 0 {
		t.Errorf("the dream's hook: %+v", s.Hooks)
	}
	// Each thread starts the day clean.
	if r, _ := store.Get("bike"); r.Operator != nil {
		t.Errorf("a session outlived the dream: %+v", r.Operator)
	}
	// The safeguard.
	for _, rel := range []string{"memory/notes/people/sam.md", "memory/notes/people/leo.md"} {
		if b, _ := os.ReadFile(filepath.Join(h, rel)); !strings.Contains(string(b), "eleven") {
			t.Errorf("%s was not put back: %q", rel, b)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(h, "memory/notes/topics/bike.md")); !strings.Contains(string(b), "- m") {
		t.Error("a note that grew was not kept")
	}
	flagged, _ := os.ReadFile(filepath.Join(h, "memory", "dreams", now.Format("2006-01-02")+".md"))
	if !strings.Contains(string(flagged), "people/sam.md (12 → 2 lines)") || !strings.Contains(string(flagged), "people/leo.md (12 → 0 lines)") {
		t.Errorf("dream journal: %s", flagged)
	}
	// What went wrong: only valid fields reach the registry.
	e, ok, _ := registry.Open(h).Last(registry.Dream, "dream")
	if !ok || e.Values["repeated_message"] != float64(2) || e.Values["needless_approval"] != nil || e.Values["made_up"] != nil || !slices.Contains(e.Rejected, "needless_approval") {
		t.Errorf("registry: %+v", e)
	}
	if rep.State != "done" || rep.Cost != 0.4 || !strings.HasPrefix(rep.Line, "Summarized one day") || !strings.Contains(rep.Line, "put back") {
		t.Errorf("report: %+v", rep)
	}
	st, _ := clock.LoadState(d.Paths)
	if st.LastDream.IsZero() || st.LastDigest.IsZero() {
		t.Errorf("state: %+v", st)
	}
	if out, _ := gitStatus(h); out != "" {
		t.Errorf("not committed:\n%s", out)
	}
	// The next dream starts from the last one.
	journal.OpenYours(d.Paths).Append(time.Now().Add(time.Minute), "you · bike", "Second message.")
	f.SetScript(t, fakeclaude.Script{Result: "Nothing more."})
	d.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	d.Dream(context.Background())
	c = f.Calls(t)[1]
	if strings.Contains(c.Stdin, "The race is on Sunday.") || !strings.Contains(c.Stdin, "Second message.") {
		t.Errorf("the second dream's journal:\n%s", c.Stdin)
	}
}

func TestTheDigestRunsOnWhatWasSaidSince(t *testing.T) {
	d, f := setup(t, fakeclaude.Script{Result: "Noted the race."})
	rep, err := d.Digest(context.Background())
	if err != nil || rep.State != "nothing to do" || len(f.Calls(t)) != 0 {
		t.Fatalf("with nothing said: %+v %v, %d runs", rep, err, len(f.Calls(t)))
	}
	y := journal.OpenYours(d.Paths)
	y.Append(time.Now().Add(-2*time.Hour), "you · bike", "Old words.")
	clock.UpdateState(d.Paths, func(s *clock.State) error { s.LastDigest = time.Now().Add(-time.Hour); return nil })
	y.Append(time.Now(), "you · bike", "The race is on Sunday.")
	rep, err = d.Digest(context.Background())
	if err != nil || rep.State != "done" || rep.Line != "Noted the race." {
		t.Fatalf("%+v %v", rep, err)
	}
	c := f.Calls(t)[0]
	if strings.Contains(c.Stdin, "Old words.") || !strings.Contains(c.Stdin, "The race is on Sunday.") {
		t.Errorf("the digest's journal:\n%s", c.Stdin)
	}
	if turns, _ := c.Flag("--max-turns"); turns != "40" {
		t.Errorf("turns: %s", turns)
	}
}

func gitStatus(dir string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	return string(out), err
}

// The first dream after the update folds memory/outside/ into her memory, in a commit of its own,
// before it tends her memory (docs/architecture.md § 8).
func TestTheDreamFoldsMemoryOutside(t *testing.T) {
	d, f := setup(t, fakeclaude.Script{Result: "Tidied."})
	h := d.Paths.Home
	os.MkdirAll(filepath.Join(h, "memory/outside"), 0o700)
	os.WriteFile(filepath.Join(h, "memory/outside/supplier.md"), []byte("# Supplier\n- The order ships on 14 March.\n"), 0o600)
	if _, err := d.Dream(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(h, "memory/supplier.md")); err != nil || !strings.Contains(string(b), "14 March") {
		t.Errorf("not folded in: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(h, "memory/outside")); !os.IsNotExist(err) {
		t.Errorf("memory/outside/ is still there: %v", err)
	}
	out, _ := exec.Command("git", "-C", h, "log", "--format=%s").Output()
	if !strings.Contains(string(out), "memory: memory/outside folded in") {
		t.Errorf("no commit of its own:\n%s", out)
	}
	if len(f.Calls(t)) != 1 {
		t.Errorf("%d dream runs", len(f.Calls(t)))
	}
}
