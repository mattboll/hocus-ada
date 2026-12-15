package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
)

// running is a door served on pipes and a socket of its own, with what it told the engine.
type running struct {
	d      *Door
	engine *bufio.Scanner
	toDoor io.WriteCloser
	inbox  string
	stop   func()
}

func start(t *testing.T, dir string) *running {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	d, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	d.Log = io.Discard
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx, inR, outW); close(done) }()
	r := &running{d: d, engine: bufio.NewScanner(outR), toDoor: inW, inbox: filepath.Join(t.TempDir(), "inbox")}
	r.stop = func() { cancel(); inW.Close(); outR.Close(); <-done }
	t.Cleanup(r.stop)
	if ev := r.event(t); ev.Type != door.Ready {
		t.Fatalf("first: %+v", ev)
	}
	return r
}

func (r *running) event(t *testing.T) door.Event {
	t.Helper()
	if !r.engine.Scan() {
		t.Fatal("the door said nothing")
	}
	var e door.Event
	json.Unmarshal(r.engine.Bytes(), &e)
	return e
}

func (r *running) command(t *testing.T, c door.Command) {
	t.Helper()
	b, _ := json.Marshal(c)
	if _, err := r.toDoor.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
}

// window is a connected window, reading what the door tells it.
type window struct {
	c  net.Conn
	sc *bufio.Scanner
	l  *Lines
}

func connect(t *testing.T, r *running) *window {
	t.Helper()
	var c net.Conn
	var err error
	for i := 0; i < 50; i++ {
		if c, err = net.Dial("unix", r.d.Socket); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return &window{c: c, sc: bufio.NewScanner(c), l: NewLines(c)}
}

func (w *window) next(t *testing.T) ToWindow {
	t.Helper()
	w.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if !w.sc.Scan() {
		t.Fatal("the window got nothing")
	}
	var v ToWindow
	json.Unmarshal(w.sc.Bytes(), &v)
	return v
}

// until reads until a line of type typ.
func (w *window) until(t *testing.T, typ string) ToWindow {
	t.Helper()
	for {
		if v := w.next(t); v.Type == typ {
			return v
		}
	}
}

func TestTheDoorCarriesTheConversation(t *testing.T) {
	dir := t.TempDir()
	r := start(t, dir)
	r.command(t, door.Command{Type: door.Hello, Inbox: r.inbox, Threads: map[string]door.ThreadInfo{
		"general": {Title: "General"}, "bike": {Title: "Bike"}, "old": {Title: "Old", Archived: true}}})
	w := connect(t, r)
	// The window may connect before the door has read hello: the state after it says the threads.
	names := map[string]bool{}
	var st ToWindow
	for len(names) < 3 {
		st, names = w.until(t, State), map[string]bool{}
		for _, th := range st.Threads {
			names[th.Name] = !th.Archived
		}
	}
	if !names["general"] || !names["bike"] || names["old"] {
		t.Errorf("threads: %+v", st.Threads)
	}
	r.command(t, door.Command{Type: door.Post, ID: "p-1", Thread: "bike", Title: "Bike", Label: "From a reader",
		Headline: "20% off", Text: "Until Sunday.", Ask: "p-1",
		Buttons: []door.Button{{Choice: "yes", Label: "Yes"}, {Choice: "no", Label: "No"}}})
	it := w.until(t, Added).Item
	if it == nil || it.ID != "p-1" || it.From != Her || it.Headline != "20% off" || len(it.Buttons) != 2 {
		t.Fatalf("item: %+v", it)
	}
	on := true
	r.command(t, door.Command{Type: door.Typing, Place: "bike", Ref: "m-1", On: &on})
	if v := w.until(t, Typing); v.Thread != "bike" || !v.On {
		t.Errorf("typing: %+v", v)
	}
	// A window that connects while she answers knows it.
	if st := connect(t, r).until(t, State); len(st.Busy) != 1 || st.Busy[0] != "bike" {
		t.Errorf("busy: %v", st.Busy)
	}
	// The person writes, with a file, under her message.
	file := filepath.Join(t.TempDir(), "receipt.pdf")
	os.WriteFile(file, []byte("%PDF"), 0o600)
	w.l.Send(FromWindow{Type: Write, Thread: "bike", Text: " yes, but Saturday ", ReplyTo: "p-1", Files: []string{file}, Ref: "w-1"})
	ev := r.event(t)
	if ev.Type != door.Message || ev.Thread != "bike" || ev.Text != "yes, but Saturday" || ev.ReplyTo != "p-1" || ev.Place != "bike" || ev.Ref == "" {
		t.Fatalf("message: %+v", ev)
	}
	if len(ev.Files) != 1 || filepath.Dir(ev.Files[0]) != r.inbox {
		t.Fatalf("files: %v", ev.Files)
	}
	if _, err := door.Decode(r.engine.Bytes(), r.inbox); err != nil {
		t.Errorf("the engine would refuse it: %v", err)
	}
	if mine := w.until(t, Added).Item; mine.From != You || mine.Text != "yes, but Saturday" || mine.Ref != "w-1" {
		t.Errorf("her window shows: %+v", mine)
	}
	// A click, once; a choice the post does not offer, never.
	w.l.Send(FromWindow{Type: Click, Ask: "p-1", Choice: "maybe"})
	w.l.Send(FromWindow{Type: Click, Ask: "p-1", Choice: "yes"})
	w.l.Send(FromWindow{Type: Click, Ask: "p-1", Choice: "no"})
	if ev := r.event(t); ev.Type != door.Answer || ev.Ask != "p-1" || ev.Choice != "yes" {
		t.Fatalf("answer: %+v", ev)
	}
	if v := w.until(t, Chosen); v.Item.Chosen != "yes" || v.Item.ChosenAt.IsZero() {
		t.Errorf("chosen: %+v", v)
	}
	// What the person has seen, kept; an item of another thread is not a mark.
	w.l.Send(FromWindow{Type: Look, Thread: "general", ID: "p-1"})
	w.l.Send(FromWindow{Type: Look, Thread: "bike", ID: "p-1"})
	if v := w.until(t, Seen); v.Thread != "bike" || v.ID != "p-1" {
		t.Errorf("seen: %+v", v)
	}
	// A thread of the person's own, under a name the engine takes.
	w.l.Send(FromWindow{Type: Rework, Action: "created", Title: "Vacances d'été !"})
	if ev := r.event(t); ev.Type != door.ThreadEv || ev.Action != "created" || ev.Thread != "vacances-d-ete" || ev.Title != "Vacances d'été !" {
		t.Fatalf("thread: %+v", ev)
	}
	w.l.Send(FromWindow{Type: Rework, Action: "archived", Thread: "general"})
	w.l.Send(FromWindow{Type: Rework, Action: "archived", Thread: "bike"})
	if ev := r.event(t); ev.Action != "archived" || ev.Thread != "bike" {
		t.Errorf("archived: %+v", ev)
	}
	// Something that is not a file is not given.
	w.l.Send(FromWindow{Type: Write, Thread: "general", Text: "here", Files: []string{t.TempDir()}})
	w.l.Send(FromWindow{Type: Write, Thread: "nowhere", Text: "lost?"})
	if ev := r.event(t); ev.Text != "lost?" || ev.Thread != "general" {
		t.Errorf("after a refused file: %+v", ev)
	}

	// A window that connects later, and a door that starts again, show the past.
	r.stop()
	r2 := start(t, dir)
	w2 := connect(t, r2)
	st = w2.until(t, State)
	var texts []string
	for _, it := range st.Items {
		texts = append(texts, it.From+":"+it.Headline+it.Text+":"+it.Chosen)
	}
	got := strings.Join(texts, " | ")
	if len(st.Read) != 1 || st.Read["bike"] != "p-1" || len(st.Busy) != 0 {
		t.Errorf("after a restart: read %v, busy %v", st.Read, st.Busy)
	}
	for _, want := range []string{"her:20% offUntil Sunday.:yes", "you:yes, but Saturday:", "you:lost?:"} {
		if !strings.Contains(got, want) {
			t.Errorf("the past lacks %q: %s", want, got)
		}
	}
	if info, err := os.Stat(filepath.Join(dir, "desktop", "state.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("state: %v %v", info, err)
	}
	if info, err := os.Stat(r2.d.Socket); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("socket: %v %v", info, err)
	}
}

func TestOnlyThePersonsWindows(t *testing.T) {
	r := start(t, t.TempDir())
	r.d.mu.Lock()
	r.d.UID = os.Getuid() + 1
	r.d.mu.Unlock()
	w := connect(t, r)
	w.c.SetReadDeadline(time.Now().Add(time.Second))
	if w.sc.Scan() {
		t.Errorf("a window of another user got: %s", w.sc.Text())
	}
	// A second door does not take the socket of one that runs.
	d2, _ := New(t.TempDir())
	d2.Socket, d2.Log = r.d.Socket, io.Discard
	if err := d2.Run(context.Background(), strings.NewReader(""), io.Discard); err == nil || !strings.Contains(err.Error(), "another") {
		t.Errorf("a second door: %v", err)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Bike": "bike", "Vacances d'été !": "vacances-d-ete", "  ": "thread",
		"Œuvres -- complètes": "oeuvres-completes", strings.Repeat("a", 50): strings.Repeat("a", 40)} {
		if got := Slug(in); got != want || !door.ValidThread(got) {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestSetup(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, "config"))
	if err := Setup("/opt/my apps/assistant-door-desktop", []byte("<svg/>")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(h, "config", "autostart", "assistant-desktop.desktop"))
	if err != nil || !strings.Contains(string(b), `Exec="/opt/my apps/assistant-door-desktop"`) {
		t.Errorf("autostart: %s %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(h, "data", "applications", "assistant-desktop.desktop")); err != nil {
		t.Error(err)
	}
}

// What is said in another door reaches the window as a copy; a post shown again is shown once; a
// click made elsewhere is taken (#1).
func TestTheDoorKeepsTheCopies(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	d, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d.Log = io.Discard
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx, inR, outW); close(done) }()
	t.Cleanup(func() { cancel(); inW.Close(); outR.Close(); <-done })
	sc := bufio.NewScanner(outR)
	if !sc.Scan() {
		t.Fatal("the door said nothing")
	}
	var ready door.Event
	json.Unmarshal(sc.Bytes(), &ready)
	if ready.Type != door.Ready || !ready.Copies {
		t.Fatalf("ready: %+v", ready)
	}
	r := &running{d: d, engine: sc, toDoor: inW, inbox: filepath.Join(t.TempDir(), "inbox")}
	r.command(t, door.Command{Type: door.Hello, Inbox: r.inbox, Threads: map[string]door.ThreadInfo{"bike": {Title: "Bike"}}})
	w := connect(t, r)
	w.until(t, State)

	r.command(t, door.Command{Type: door.Post, ID: "c-1", Thread: "bike", Text: "And the L?", Copy: true, From: "slack", Yours: true, Label: "You, in Slack"})
	if it := w.until(t, Added).Item; it == nil || it.From != You || !it.Copy || it.In != "slack" || it.Label != "" || it.Text != "And the L?" {
		t.Fatalf("their message: %+v", it)
	}
	r.command(t, door.Command{Type: door.Post, ID: "p-1", Thread: "bike", Text: "Search?", Ask: "p-1", Copy: true, From: "slack",
		Buttons: []door.Button{{Choice: "do", Label: "Search"}}})
	if it := w.until(t, Added).Item; it == nil || it.From != Her || !it.Copy || it.In != "slack" || len(it.Buttons) != 1 {
		t.Fatalf("her card: %+v", it)
	}
	// Shown again (in the door the person came back to): not twice here.
	r.command(t, door.Command{Type: door.Post, ID: "p-1", Thread: "bike", Text: "Search?", Ask: "p-1", Copy: true, From: "slack",
		Buttons: []door.Button{{Choice: "do", Label: "Search"}}})
	r.command(t, door.Command{Type: door.Chosen, Thread: "bike", Ask: "p-1", Choice: "do", From: "slack"})
	v := w.until(t, Chosen)
	if v.Item == nil || v.Item.Chosen != "do" || v.Item.ChosenIn != "slack" {
		t.Fatalf("the click: %+v", v.Item)
	}
	n := 0
	for _, it := range d.st.Items {
		if it.ID == "p-1" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the card is kept %d times", n)
	}
}
