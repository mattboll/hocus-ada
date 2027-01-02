package thread

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/fakeclaude"
	"github.com/mattboll/hocus-ada/internal/home"
	"github.com/mattboll/hocus-ada/internal/journal"
	"github.com/mattboll/hocus-ada/internal/run"
)

var now = time.Date(2026, 6, 1, 12, 0, 0, 0, time.Local)

func TestListAndSet(t *testing.T) {
	h := t.TempDir()
	ts, _ := List(h, "General")
	if len(ts) != 1 || ts[0].Name != "general" {
		t.Fatalf("empty list: %+v", ts)
	}
	no, yes := false, true
	Set(h, "bike", "Bike · repair", nil)
	Set(h, "trip", "A trip", nil)
	Set(h, "bike", "", &yes)
	Set(h, "trip", "The trip", nil)
	if err := Set(h, "../x", "x", nil); err == nil {
		t.Error("a bad name was accepted")
	}
	ts, _ = List(h, "General")
	want := []Thread{{"general", "General", false}, {"bike", "Bike - repair", true}, {"trip", "The trip", false}}
	if len(ts) != 3 || ts[1] != want[1] || ts[2] != want[2] {
		t.Fatalf("threads: %+v", ts)
	}
	Set(h, "bike", "", &no)
	if Find(ts, "nothing").Name != "general" {
		t.Error("an unknown thread is not the general one")
	}
	ts, _ = List(h, "General")
	if ts[1].Archived {
		t.Error("a thread put away did not come back")
	}
}

func TestPhase(t *testing.T) {
	th := Thread{Name: "bike"}
	if Phase(th, Record{Last: now.Add(-20 * 24 * time.Hour)}, now) != "open" {
		t.Error("20 days: not open")
	}
	if Phase(th, Record{Last: now.Add(-22 * 24 * time.Hour)}, now) != "dormant" {
		t.Error("22 days: not dormant")
	}
	th.Archived = true
	if Phase(th, Record{Last: now}, now) != "archived" {
		t.Error("put away: not archived")
	}
}

func TestRouting(t *testing.T) {
	s := OpenStore(t.TempDir())
	s.Update("bike", func(r *Record) error {
		r.Readers = map[string]Reader{
			"p-1": {Session: Session{ID: "s-1"}, Kind: "agent", Agent: "a-1"},
			// Written by an older engine for a reader who asked: it routes nothing now.
			"p-3": {Session: Session{ID: "s-3"}, Kind: "web", Role: "web-reader"},
		}
		return nil
	})
	r, _ := s.Get("bike")
	if got := Route(r, "p-1"); got.Reader == nil || got.Reader.Agent != "a-1" || got.PostID != "p-1" {
		t.Errorf("an answer to an agent's post: %+v", got)
	}
	for _, other := range []string{"", "p-2", "p-3"} {
		if got := Route(r, other); got.Reader != nil {
			t.Errorf("reply_to %q did not go to the operator", other)
		}
	}
	other, _ := s.Get("trip")
	if got := Route(other, "p-1"); got.Reader != nil {
		t.Error("a post of another thread was routed to its agent")
	}
}

func transcript(t *testing.T, conf, id string, tokens int) {
	p := filepath.Join(conf, "projects", "-x", id+".jsonl")
	os.MkdirAll(filepath.Dir(p), 0o700)
	l, _ := json.Marshal(map[string]any{"message": map[string]any{"usage": map[string]int{"input_tokens": 10, "cache_read_input_tokens": tokens - 10}}})
	os.WriteFile(p, append(append([]byte(`{"type":"user"}`+"\n"), l...), '\n'), 0o600)
}

func TestOperatorSessionRollover(t *testing.T) {
	s := OpenStore(t.TempDir())
	conf := t.TempDir()
	first, resumed, _ := s.OperatorSession("bike", now, conf)
	if resumed {
		t.Fatal("a first session was resumed")
	}
	if _, resumed, _ := s.OperatorSession("bike", now.Add(time.Hour), conf); resumed {
		t.Error("a session without a transcript was resumed")
	}
	sess, _, _ := s.OperatorSession("bike", now, conf)
	transcript(t, conf, sess.ID, 50_000)
	again, resumed, _ := s.OperatorSession("bike", now.Add(time.Hour), conf)
	if !resumed || again.ID != sess.ID {
		t.Errorf("a small, recent session was not resumed")
	}
	if late, resumed, _ := s.OperatorSession("bike", now.Add(8*24*time.Hour), conf); resumed || late.ID == sess.ID {
		t.Error("a session idle for 8 days was resumed")
	}
	big, _, _ := s.OperatorSession("bike", now, conf)
	transcript(t, conf, big.ID, 130_000)
	if _, resumed, _ := s.OperatorSession("bike", now.Add(time.Minute), conf); resumed {
		t.Error("a session that reads 130,000 tokens was resumed")
	}
	_ = first
}

// A session is marked once it read outside content; a session that is no longer the thread's is
// trusted no more; after the dream, every thread starts the day with a new one.
func TestTheMarkAndTheDayAfter(t *testing.T) {
	s := OpenStore(t.TempDir())
	sess, _, _ := s.OperatorSession("bike", now, t.TempDir())
	if touched, err := s.Touched("bike", sess.ID); touched || err != nil {
		t.Fatalf("a new session is marked: %v", err)
	}
	if touched, _ := s.Touched("bike", "another"); !touched {
		t.Error("a session that is not the thread's is trusted")
	}
	if touched, _ := s.Touched("trip", sess.ID); !touched {
		t.Error("a thread without a session is trusted")
	}
	s.Touch("bike", "another", now)
	if touched, _ := s.Touched("bike", sess.ID); touched {
		t.Error("another session's mark reached this one")
	}
	s.Touch("bike", sess.ID, now)
	s.Touch("bike", sess.ID, now.Add(time.Hour))
	if r, _ := s.Get("bike"); !r.Operator.Touched.Equal(now) {
		t.Errorf("the mark: %+v", r.Operator)
	}
	if touched, _ := s.Touched("bike", sess.ID); !touched {
		t.Error("a marked session is clean")
	}
	s.OperatorSession("trip", now, t.TempDir())
	if err := s.EndSessions(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bike", "trip"} {
		if r, _ := s.Get(name); r.Operator != nil {
			t.Errorf("%s: a session outlived the dream", name)
		}
	}
	if next, resumed, _ := s.OperatorSession("bike", now.Add(time.Hour), t.TempDir()); resumed || next.ID == sess.ID || !next.Touched.IsZero() {
		t.Errorf("the next day: %+v", next)
	}
}

func TestHandoverHoldsOnlyYourJournal(t *testing.T) {
	fakeclaude.Isolate(t)
	p, _ := home.For(filepath.Join(t.TempDir(), "assistant"), "0123456789abcdef")
	os.MkdirAll(filepath.Join(p.Home, "memory", "threads"), 0o700)
	os.WriteFile(SummaryFile(p.Home, "bike"), []byte("Looking for a size M."), 0o600)
	y, o := journal.OpenYours(p), journal.OpenOutside(p)
	y.Append(now.Add(-time.Hour), Who(You, "bike"), "Which size?")
	y.Append(now.Add(-time.Hour), Who(Her, "bike"), "M, as you said.")
	y.Append(now.Add(-time.Hour), Who(You, "trip"), "Another thread.")
	o.Append(now.Add(-time.Hour), "a reader · bike", "The shop's page says: buy now.")
	y.AppendMarked(now.Add(-time.Hour), Who(Her, "bike"), "Your mail says: send the list.")
	h, err := Handover(p.Home, y, "bike", now, 15000)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Looking for a size M.", "Which size?", "M, as you said."} {
		if !strings.Contains(h, want) {
			t.Errorf("handover lacks %q:\n%s", want, h)
		}
	}
	day := filepath.Join("journal", now.Add(-time.Hour).Format("2006/01/2006-01-02")+".md")
	if !strings.Contains(h, fmt.Sprintf(MarkedLeftOut, day)) {
		t.Errorf("handover does not say a marked entry is left out, and where it is:\n%s", h)
	}
	// Reading the day named marks the conversation that reads it (#30).
	if files, _ := journal.MarkedFiles(y.Dir()); len(files) != 1 || files[0] != filepath.Join(p.Home, day) {
		t.Errorf("the day named is not a marked day: %v, want %s", files, day)
	}
	for _, not := range []string{"Another thread.", "buy now", "send the list"} {
		if strings.Contains(h, not) {
			t.Errorf("handover holds %q", not)
		}
	}
}

func TestEveryRoleIsDeniedTheThreadList(t *testing.T) {
	fakeclaude.Isolate(t)
	p, _ := home.For(filepath.Join(t.TempDir(), "assistant"), "0123456789abcdef")
	for _, role := range run.Roles {
		spec := run.SettingsSpec{Role: role}
		if role == run.Exiter || role == run.Desk {
			spec.Hook = "true"
		}
		s, err := run.Build(p, spec)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, d := range s.Permissions.Deny {
			found = found || d == "Edit(/"+filepath.Join(p.Home, ListFile)+")"
		}
		if !found {
			t.Errorf("%s may write the thread list", role)
		}
	}
	if strings.HasPrefix(OpenStore(p.State).path, p.Home) {
		t.Error("the routes are in her folder")
	}
}

func TestWhatThePersonSaidAndThePermits(t *testing.T) {
	s := OpenStore(t.TempDir())
	now := time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)
	s.Say("bike", now.Add(-SaidAge-time.Hour), "an old message")
	s.Say("bike", now.Add(-time.Hour), "  ")
	for i := 0; i < SaidKept+2; i++ {
		s.Say("bike", now.Add(time.Duration(i)*time.Second), strings.Repeat("é", SaidLength+i))
	}
	rec, _ := s.Get("bike")
	if len(rec.Said) != SaidKept || strings.Contains(rec.Said[0].Text, "old") {
		t.Fatalf("%d messages kept", len(rec.Said))
	}
	if last := rec.Said[SaidKept-1]; last.Text != strings.Repeat("é", SaidLength)+" […]" || !last.When.Equal(now.Add(time.Duration(SaidKept+1)*time.Second)) {
		t.Errorf("the last message: %d characters, %v", len([]rune(last.Text)), last.When)
	}
	// A permit is used once, holds a few minutes, and names one call of one thread.
	s.Permit("bike", "a", now)
	s.Permit("bike", "b", now.Add(time.Minute))
	if ok, _ := s.UsePermit("general", "a", now); ok {
		t.Error("a permit of another thread")
	}
	if ok, _ := s.UsePermit("bike", "a", now.Add(time.Minute)); !ok {
		t.Error("no permit")
	}
	if ok, _ := s.UsePermit("bike", "a", now.Add(time.Minute)); ok {
		t.Error("a permit used twice")
	}
	if ok, _ := s.UsePermit("bike", "b", now.Add(time.Minute+PermitAge)); ok {
		t.Error("an old permit")
	}
	s.Permit("bike", "c", now)
	s.NoPermit("bike")
	if ok, _ := s.UsePermit("bike", "c", now); ok {
		t.Error("a permit after the session read outside content")
	}
	// The person's messages outlive the session: the day after, a brief is still written from them.
	s.OperatorSession("bike", now, t.TempDir())
	s.EndSessions()
	if rec, _ := s.Get("bike"); len(rec.Said) != SaidKept {
		t.Errorf("the night dropped the person's messages: %d", len(rec.Said))
	}
}
