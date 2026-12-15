package desktop

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mattboll/hocus-ada/internal/door"
)

// Kept is how many items the door keeps, all threads together: the oldest go first. The
// journals keep everything; the door keeps what a window shows.
const Kept = 5000

type state struct {
	Threads map[string]*Thread `json:"threads"`
	Items   []Item             `json:"items"`
	Read    map[string]string  `json:"read"` // thread → the last item the person saw
}

// Door is the desktop app's door: it carries the contract with the engine (docs/conversations.md
// § 4), keeps the conversation in its folder, and serves it to the windows that connect.
type Door struct {
	Dir    string // the door's folder: <config folder>/desktop
	Socket string // where the windows connect
	UID    int    // the only user whose windows it accepts
	Now    func() time.Time
	Log    io.Writer

	mu      sync.Mutex
	st      state
	inbox   string
	busy    map[string]bool // where she is answering
	engine  *Lines
	windows map[*Lines]bool
}

// New opens the door of the config folder dir, with the conversation it kept.
func New(dir string) (*Door, error) {
	d := &Door{Dir: filepath.Join(dir, "desktop"), Socket: Socket(), UID: os.Getuid(), Now: time.Now, Log: os.Stderr,
		windows: map[*Lines]bool{}, busy: map[string]bool{}}
	if err := os.MkdirAll(d.Dir, 0o700); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(d.path())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &d.st); err != nil {
			return nil, fmt.Errorf("%s: %w", d.path(), err)
		}
	}
	if d.st.Threads == nil {
		d.st.Threads = map[string]*Thread{}
	}
	if d.st.Read == nil {
		// A conversation kept before read marks: what is there has been seen.
		d.st.Read = map[string]string{}
		for _, it := range d.st.Items {
			d.st.Read[it.Thread] = it.ID
		}
	}
	d.thread(door.General, "General")
	return d, nil
}

func (d *Door) path() string { return filepath.Join(d.Dir, "state.json") }

func (d *Door) logf(format string, args ...any) { fmt.Fprintf(d.Log, "desktop: "+format+"\n", args...) }

// save writes the state; the caller holds mu.
func (d *Door) save() {
	if over := len(d.st.Items) - Kept; over > 0 {
		d.st.Items = slices.Delete(d.st.Items, 0, over)
	}
	b, _ := json.Marshal(d.st)
	tmp := d.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		d.logf("save: %v", err)
		return
	}
	if err := os.Rename(tmp, d.path()); err != nil {
		d.logf("save: %v", err)
	}
}

// thread returns the thread name, made if it is new; the caller holds mu (or is New).
func (d *Door) thread(name, title string) *Thread {
	t := d.st.Threads[name]
	if t == nil {
		if title == "" {
			title = name
		}
		t = &Thread{Name: name, Title: title}
		d.st.Threads[name] = t
	}
	return t
}

// broadcast sends v to every window; the caller holds mu.
func (d *Door) broadcast(v ToWindow) {
	for w := range d.windows {
		if w.Send(v) != nil {
			delete(d.windows, w)
		}
	}
}

func (d *Door) snapshot() ToWindow {
	v := ToWindow{Type: State, Items: slices.Clone(d.st.Items), Read: map[string]string{}}
	for t, id := range d.st.Read {
		v.Read[t] = id
	}
	for t, on := range d.busy {
		if on {
			v.Busy = append(v.Busy, t)
		}
	}
	slices.Sort(v.Busy)
	for _, t := range d.st.Threads {
		v.Threads = append(v.Threads, *t)
	}
	slices.SortFunc(v.Threads, func(a, b Thread) int { return strings.Compare(a.Name, b.Name) })
	return v
}

// Run carries the contract on in and out, and serves the windows, until the engine closes the
// door's standard input or ctx ends.
func (d *Door) Run(ctx context.Context, in io.Reader, out io.Writer) error {
	d.engine = NewLines(out)
	ln, err := d.listen()
	if err != nil {
		return err
	}
	defer func() { ln.Close(); os.Remove(d.Socket) }()
	go d.accept(ln)
	// It keeps the whole conversation: the engine copies to it what is said in the other doors.
	if err := d.engine.Send(door.Event{Type: door.Ready, Copies: true}); err != nil {
		return err
	}
	commands := make(chan door.Command)
	go func() {
		defer close(commands)
		sc := bufio.NewScanner(in)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			var c door.Command
			if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
				d.logf("bad command: %v", err)
				continue
			}
			commands <- c
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case c, ok := <-commands:
			if !ok {
				return nil
			}
			d.Command(c)
		}
	}
}

// listen opens the socket in a folder only the person can reach; a socket left by a door that
// stopped is removed, one a running door answers on is not taken.
func (d *Door) listen() (net.Listener, error) {
	dir := filepath.Dir(d.Socket)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	if c, err := net.Dial("unix", d.Socket); err == nil {
		c.Close()
		return nil, fmt.Errorf("another desktop door answers on %s", d.Socket)
	}
	os.Remove(d.Socket)
	ln, err := net.Listen("unix", d.Socket)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(d.Socket, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

func (d *Door) accept(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go d.serve(c)
	}
}

// PeerUID is the user of the process on the other end of a unix connection, as the kernel says.
func PeerUID(c net.Conn) (int, error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return -1, errors.New("not a unix connection")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return -1, err
	}
	var cred *syscall.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return -1, err
	}
	if cerr != nil {
		return -1, cerr
	}
	return int(cred.Uid), nil
}

// serve is one window: only a process of the person's own user; it gets the whole conversation,
// then each change.
func (d *Door) serve(c net.Conn) {
	defer c.Close()
	d.mu.Lock()
	want := d.UID
	d.mu.Unlock()
	if uid, err := PeerUID(c); err != nil || uid != want {
		d.logf("a window of another user refused (%d, %v)", uid, err)
		return
	}
	w := NewLines(c)
	d.mu.Lock()
	err := w.Send(d.snapshot())
	if err == nil {
		d.windows[w] = true
	}
	d.mu.Unlock()
	if err != nil {
		return
	}
	defer func() { d.mu.Lock(); delete(d.windows, w); d.mu.Unlock() }()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var f FromWindow
		if err := json.Unmarshal(sc.Bytes(), &f); err != nil {
			d.logf("bad line from the window: %v", err)
			continue
		}
		if err := d.FromWindow(f); err != nil {
			d.logf("%v", err)
		}
	}
}

// Command is what the engine tells the door.
func (d *Door) Command(c door.Command) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch c.Type {
	case door.Hello:
		d.inbox = c.Inbox
		for name, info := range c.Threads {
			if door.ValidThread(name) {
				t := d.thread(name, info.Title)
				t.Title, t.Archived = info.Title, info.Archived && name != door.General
			}
		}
		d.save()
		d.broadcast(d.snapshot())
	case door.Post:
		name := c.Thread
		if !door.ValidThread(name) {
			name = door.General
		}
		// A post shown again (a card, in the door the person came back to) is shown once.
		if c.ID != "" && slices.ContainsFunc(d.st.Items, func(it Item) bool { return it.ID == c.ID }) {
			return
		}
		t := d.thread(name, c.Title)
		t.Archived = false
		it := Item{ID: c.ID, Thread: name, From: Her, Label: c.Label, Headline: c.Headline, Text: c.Text,
			Buttons: c.Buttons, Ask: c.Ask, When: d.Now(), Copy: c.Copy, In: c.From}
		if c.Yours {
			it.From, it.Label, it.Buttons, it.Ask = You, "", nil, ""
		}
		d.st.Items = append(d.st.Items, it)
		if !c.Yours {
			d.busy[name] = false
		}
		d.save()
		d.broadcast(ToWindow{Type: Change, Threads: []Thread{*t}})
		d.broadcast(ToWindow{Type: Added, Item: &it})
	case door.Chosen:
		for i := len(d.st.Items) - 1; i >= 0; i-- {
			it := &d.st.Items[i]
			if it.From != Her || it.Ask != c.Ask || c.Ask == "" {
				continue
			}
			if it.Chosen == "" {
				it.Chosen, it.ChosenAt, it.ChosenIn = c.Choice, d.Now(), c.From
				d.save()
				d.broadcast(ToWindow{Type: Chosen, Item: it})
			}
			return
		}
	case door.Typing:
		if door.ValidThread(c.Place) {
			d.busy[c.Place] = c.On != nil && *c.On
			d.broadcast(ToWindow{Type: Typing, Thread: c.Place, On: d.busy[c.Place]})
		}
	case door.Open:
		if door.ValidThread(c.Thread) {
			t := d.thread(c.Thread, c.Title)
			t.Archived = false
			if c.Title != "" {
				t.Title = c.Title
			}
			d.save()
			d.broadcast(ToWindow{Type: Change, Threads: []Thread{*t}})
		}
	case door.Close:
		if t := d.st.Threads[c.Thread]; t != nil && c.Thread != door.General {
			t.Archived = true
			d.save()
			d.broadcast(ToWindow{Type: Change, Threads: []Thread{*t}})
		}
	case door.Rename:
		if t := d.st.Threads[c.Thread]; t != nil && c.Title != "" {
			t.Title = c.Title
			d.save()
			d.broadcast(ToWindow{Type: Change, Threads: []Thread{*t}})
		}
	}
}

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "m-" + hex.EncodeToString(b)
}

// FromWindow is what the window tells the door: carried to the engine as the person's own events.
func (d *Door) FromWindow(f FromWindow) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch f.Type {
	case Write:
		name := f.Thread
		if d.st.Threads[name] == nil {
			name = door.General
		}
		text := strings.TrimSpace(f.Text)
		files, err := d.receive(f.Files)
		if err != nil {
			return err
		}
		if text == "" && len(files) == 0 {
			return nil
		}
		now := d.Now()
		it := Item{ID: newID(), Thread: name, From: You, Text: text, Files: files, ReplyTo: f.ReplyTo, When: now, Ref: f.Ref}
		ev := door.Event{Type: door.Message, Thread: name, Place: name, Ref: it.ID, When: now.Format(time.RFC3339Nano),
			Text: text, Files: files, ReplyTo: f.ReplyTo}
		// Kept before it is carried: a door stopped in between still shows what the person wrote.
		d.st.Items = append(d.st.Items, it)
		d.save()
		if err := d.engine.Send(ev); err != nil {
			return err
		}
		d.broadcast(ToWindow{Type: Added, Item: &it})
	case Click:
		for i := len(d.st.Items) - 1; i >= 0; i-- {
			it := &d.st.Items[i]
			if it.From != Her || it.Ask != f.Ask || f.Ask == "" {
				continue
			}
			if it.Chosen != "" || !slices.ContainsFunc(it.Buttons, func(b door.Button) bool { return b.Choice == f.Choice }) {
				return nil
			}
			it.Chosen, it.ChosenAt = f.Choice, d.Now()
			d.save()
			if err := d.engine.Send(door.Event{Type: door.Answer, Ask: f.Ask, Choice: f.Choice}); err != nil {
				return err
			}
			d.broadcast(ToWindow{Type: Chosen, Item: it})
			return nil
		}
	case Look:
		if d.st.Threads[f.Thread] == nil || !slices.ContainsFunc(d.st.Items, func(it Item) bool { return it.ID == f.ID && it.Thread == f.Thread }) {
			return nil
		}
		d.st.Read[f.Thread] = f.ID
		d.save()
		d.broadcast(ToWindow{Type: Seen, Thread: f.Thread, ID: f.ID})
	case Rework:
		var t *Thread
		switch f.Action {
		case "created":
			title := strings.TrimSpace(f.Title)
			if title == "" {
				return nil
			}
			name, base := Slug(title), Slug(title)
			if len(base) > 36 {
				base = strings.Trim(base[:36], "-")
			}
			for n := 2; d.st.Threads[name] != nil; n++ {
				name = fmt.Sprintf("%s-%d", base, n)
			}
			t = d.thread(name, title)
		case "renamed":
			if t = d.st.Threads[f.Thread]; t == nil || strings.TrimSpace(f.Title) == "" {
				return nil
			}
			t.Title = strings.TrimSpace(f.Title)
		case "archived":
			if t = d.st.Threads[f.Thread]; t == nil || f.Thread == door.General {
				return nil
			}
			t.Archived = true
		default:
			return fmt.Errorf("a thread's action %q", f.Action)
		}
		d.save()
		if err := d.engine.Send(door.Event{Type: door.ThreadEv, Action: f.Action, Thread: t.Name, Title: t.Title}); err != nil {
			return err
		}
		d.broadcast(ToWindow{Type: Change, Threads: []Thread{*t}})
	}
	return nil
}

// receive copies the files the person gave to her inbox, each under a name of its own, and
// returns their paths there. A path that is not a regular file is refused.
func (d *Door) receive(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if d.inbox == "" {
		return nil, errors.New("no inbox yet: the engine has not said hello")
	}
	if err := os.MkdirAll(d.inbox, 0o700); err != nil {
		return nil, err
	}
	var out []string
	for _, p := range paths {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(real)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a file", p)
		}
		dst, err := copyIn(real, d.inbox, filepath.Base(p))
		if err != nil {
			return nil, err
		}
		out = append(out, dst)
	}
	return out, nil
}

func copyIn(src, dir, name string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for n := 1; ; n++ {
		dst := filepath.Join(dir, name)
		if n > 1 {
			dst = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, n, ext))
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			os.Remove(dst)
			return "", err
		}
		return dst, out.Close()
	}
}

var plain = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "å", "a", "ç", "c", "é", "e", "è", "e",
	"ê", "e", "ë", "e", "î", "i", "ï", "i", "í", "i", "ì", "i", "ñ", "n", "ô", "o", "ö", "o", "ó", "o", "ò", "o", "õ", "o",
	"ù", "u", "û", "u", "ü", "u", "ú", "u", "ÿ", "y", "œ", "oe", "æ", "ae", "ß", "ss")

// Slug is a thread's name made from its title: lower case, plain letters, digits and dashes.
func Slug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range plain.Replace(strings.ToLower(title)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	n := strings.Trim(b.String(), "-")
	if len(n) > 40 {
		n = strings.Trim(n[:40], "-")
	}
	if n == "" {
		return "thread"
	}
	return n
}
