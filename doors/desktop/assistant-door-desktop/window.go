package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	fdesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/systray"

	desk "github.com/mattboll/hocus-ada/doors/desktop"
	"github.com/mattboll/hocus-ada/internal/door"
)

// cur is the theme in use; a new one replaces it when the desktop's accent changes.
var cur = &adaTheme{accent: fallback}

// mine is a message of the person's, from when it is written to when the door has carried it.
type mine struct {
	ref     string
	thread  string
	text    string
	files   []string
	replyTo string
	when    time.Time
	failed  bool
}

// ui is the window. It is touched only on Fyne's goroutine (fyne.Do).
type ui struct {
	a fyne.App
	w fyne.Window
	// ring shows a bubble: Fyne's own in tests, the desktop's in the window (notify.go).
	ring func(title, body string)

	threads  map[string]desk.Thread
	items    map[string][]desk.Item
	read     map[string]string    // thread → the last item seen
	busy     map[string]time.Time // where she is answering, since when
	sending  []*mine
	clickErr map[string]bool // decisions whose click could not leave

	current    string // the thread shown
	validating bool   // "To validate" is shown instead
	newFrom    string // the first unread item when the thread was opened
	target     string // an item to bring in view
	anchors    map[string]fyne.CanvasObject
	limit      int // how many of the thread's last items are shown
	reply      *desk.Item
	files      []string
	drafts     map[string]string
	archived   bool // the threads put away are unfolded

	conn      *desk.Lines
	connected bool
	ever      bool      // the door has answered once
	lost      time.Time // since when the door does not answer
	started   time.Time

	focused bool
	shown   bool
	// An update replaced the window's executable: it starts again on it once hidden.
	exe        string
	updated    bool
	restarting bool
	dnd        time.Time
	bubbles    map[string]*bubbles
	sentEver   int

	sidebar  *fyne.Container
	main     *fyne.Container
	thread   *fyne.Container
	scroll   *container.Scroll
	col      *column
	follow   bool
	composer *composerView
}

func window() {
	a := app.NewWithID("io.github.mattboll.hocus-ada.desktop")
	if c, ok := readAccent(); ok {
		cur = &adaTheme{accent: c}
	}
	a.Settings().SetTheme(cur)
	a.SetIcon(fyne.NewStaticResource("assistant.svg", appIcon))
	u := newUI(a)
	u.ring = desktopBubble(a)
	if d, ok := a.(fdesktop.App); ok {
		// A left click on the icon shows the window, as other apps' icons do; the right click
		// keeps the menu (docs/desktop.md § 4). Given before the tray starts, so the tray host
		// is told the icon is not a menu only. Fyne's own tap shows the window directly; ours
		// goes through show, so the thread in front counts as seen.
		d.SetSystemTrayWindow(u.w)
		systray.SetOnTapped(func() { fyne.Do(u.show) })
	}
	// After SetSystemTrayWindow, which sets its own: closing keeps the drafts, then hides.
	u.w.SetCloseIntercept(u.hide)
	a.Lifecycle().SetOnEnteredForeground(func() { u.focused = true; u.seen() })
	a.Lifecycle().SetOnExitedForeground(func() { u.focused = false })
	a.Lifecycle().SetOnStopped(u.keepDrafts)
	// The accent follows the desktop's, live; the light or dark scheme Fyne follows by itself.
	watchAccent(func(c color.NRGBA) {
		fyne.Do(func() {
			if c != cur.accent {
				cur = &adaTheme{accent: c}
				a.Settings().SetTheme(cur)
			}
		})
	})
	a.Settings().AddListener(func(fyne.Settings) { fyne.Do(u.restyle) })
	go u.connect()
	go func() {
		for range time.Tick(15 * time.Second) {
			fyne.Do(u.tick)
		}
	}()
	u.w.Resize(fyne.NewSize(1040, 700))
	u.watchUpdate()
	if startsHidden() {
		u.shown, u.focused = false, false
		a.Run()
	} else {
		u.w.ShowAndRun()
	}
	u.startAgain()
}

// newUI builds the window, with nothing in it until the door speaks.
func newUI(a fyne.App) *ui {
	u := &ui{a: a, w: a.NewWindow(tr("Assistant")), threads: map[string]desk.Thread{}, items: map[string][]desk.Item{},
		read: map[string]string{}, busy: map[string]time.Time{}, clickErr: map[string]bool{}, drafts: map[string]string{},
		bubbles: map[string]*bubbles{}, current: door.General, focused: true, shown: true, limit: 300,
		started: time.Now(), lost: time.Now()}
	json.Unmarshal([]byte(a.Preferences().String("drafts")), &u.drafts)
	u.sentEver = a.Preferences().Int("sent")
	u.ring = func(title, body string) { a.SendNotification(fyne.NewNotification(title, body)) }
	u.composer = u.newComposer()
	u.build()
	u.shortcuts()
	return u
}

// build lays the window out: the sidebar, and the thread with its composer.
func (u *ui) build() {
	u.sidebar = container.NewStack()
	u.main = container.NewStack()
	u.col = &column{gap: 10, settled: u.settle}
	u.thread = container.New(u.col)
	u.scroll = container.NewVScroll(pad(8, 28, 12, 28, u.thread))
	// Only the person's scrolling calls it: from then on the scroll is theirs, no longer pulled to
	// the first unread message.
	u.scroll.OnScrolled = func(fyne.Position) { u.target, u.follow = "", u.atBottom() }
	u.restyle()
	u.w.SetOnDropped(func(_ fyne.Position, uris []fyne.URI) {
		for _, uri := range uris {
			if uri.Scheme() == "file" {
				u.files = append(u.files, uri.Path())
			}
		}
		u.composer.refresh()
	})
}

// restyle draws everything again: the theme changed, or the window is built.
func (u *ui) restyle() {
	side := container.New(fixedWidth(280), u.sidebar)
	u.w.SetContent(container.NewBorder(nil, nil, container.NewHBox(side, rectW(cLine, 1)), nil, u.main))
	u.composer.restyle()
	u.renderSidebar()
	u.renderMain(true)
	u.tray()
}

func rectW(c fyne.ThemeColorName, w float32) fyne.CanvasObject {
	r := rect(c, 0)
	r.SetMinSize(fyne.NewSize(w, 1))
	return r
}

// connect keeps a connection to the door, and gives each line to the window.
func (u *ui) connect() {
	for {
		c, err := desk.Dial()
		if err != nil {
			fyne.Do(func() { u.setConn(nil) })
			time.Sleep(2 * time.Second)
			continue
		}
		l := desk.NewLines(c)
		fyne.Do(func() { u.setConn(l) })
		sc := bufio.NewScanner(c)
		sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
		for sc.Scan() {
			var v desk.ToWindow
			if json.Unmarshal(sc.Bytes(), &v) == nil {
				fyne.Do(func() { u.apply(v) })
			}
		}
		c.Close()
		fyne.Do(func() { u.setConn(nil) })
		time.Sleep(time.Second)
	}
}

func (u *ui) setConn(l *desk.Lines) {
	was := u.connected
	u.conn, u.connected = l, l != nil
	u.ever = u.ever || u.connected
	if !u.connected && was {
		u.lost = time.Now()
	}
	if was != u.connected {
		u.renderSidebar()
		u.renderMain(false)
		u.composer.refresh()
	}
}

// state is how the door is reached: connected, reconnecting, or not reachable after 30 s.
func (u *ui) state() string {
	switch {
	case u.connected:
		return "connected"
	case !u.ever && time.Since(u.started) < 3*time.Second:
		return "starting"
	case time.Since(u.lost) < 30*time.Second:
		return "reconnecting"
	}
	return "lost"
}

func (u *ui) tick() {
	for t, since := range u.busy {
		if time.Since(since) > 2*time.Minute {
			delete(u.busy, t)
			if t == u.current {
				u.renderMain(false)
			}
		}
	}
	for _, m := range u.sending {
		if !m.failed && time.Since(m.when) > 10*time.Second {
			m.failed = true
			u.renderMain(false)
		}
	}
	if !u.connected {
		u.renderSidebar()
		u.renderMain(false)
	}
	if !u.dnd.IsZero() && time.Now().After(u.dnd) {
		u.dnd = time.Time{}
		u.tray()
	}
}

func (u *ui) apply(v desk.ToWindow) {
	switch v.Type {
	case desk.State:
		u.threads, u.items, u.read, u.busy = map[string]desk.Thread{}, map[string][]desk.Item{}, map[string]string{}, map[string]time.Time{}
		for _, t := range v.Threads {
			u.threads[t.Name] = t
		}
		for _, it := range v.Items {
			u.items[it.Thread] = append(u.items[it.Thread], it)
			u.carried(it)
		}
		for t, id := range v.Read {
			u.read[t] = id
		}
		for _, t := range v.Busy {
			u.busy[t] = time.Now()
		}
		if _, ok := u.threads[u.current]; !ok {
			u.current = door.General
		}
		u.open(u.current)
	case desk.Change:
		for _, t := range v.Threads {
			old, had := u.threads[t.Name]
			u.threads[t.Name] = t
			if !had && u.composer.opening == t.Title {
				u.composer.opening = ""
				u.open(t.Name)
			}
			if t.Name == u.current && had && old.Archived != t.Archived {
				u.renderMain(false)
			}
		}
		u.renderSidebar()
		if u.current != "" {
			u.renderHeader()
		}
	case desk.Added:
		if v.Item == nil {
			return
		}
		it := *v.Item
		u.items[it.Thread] = append(u.items[it.Thread], it)
		u.carried(it)
		if it.From == desk.Her {
			delete(u.busy, it.Thread)
		}
		if it.From == desk.Her && !it.Copy { // a copy was seen in its own door (#1)
			u.notify(it)
		}
		if it.Thread == u.current && !u.validating {
			// A new message: the view stays where it is, or follows the bottom; it is no longer
			// pulled back to where the thread was opened. A target that left the view at the bottom
			// (the first unread message was the last one) hands the scroll to the bottom.
			if u.target != "" {
				u.target, u.follow = "", u.atBottom()
			}
			u.renderMain(false)
			u.seen()
		} else if u.validating && len(it.Buttons) > 0 {
			u.renderMain(false)
		}
		u.renderSidebar()
		u.tray()
	case desk.Typing:
		if v.On {
			u.busy[v.Thread] = time.Now()
		} else {
			delete(u.busy, v.Thread)
		}
		if v.Thread == u.current {
			u.renderMain(false)
		}
	case desk.Chosen:
		if v.Item == nil {
			return
		}
		items := u.items[v.Item.Thread]
		for i := range items {
			if items[i].ID == v.Item.ID {
				items[i].Chosen, items[i].ChosenAt = v.Item.Chosen, v.Item.ChosenAt
			}
		}
		delete(u.clickErr, v.Item.ID)
		if v.Item.Thread == u.current || u.validating {
			u.renderMain(false)
		}
		u.renderSidebar()
		u.tray()
	case desk.Seen:
		u.read[v.Thread] = v.ID
		u.renderSidebar()
		u.tray()
	}
}

// carried drops the person's message the door has just carried from those being sent.
func (u *ui) carried(it desk.Item) {
	if it.Ref == "" {
		return
	}
	u.sending = slices.DeleteFunc(u.sending, func(m *mine) bool { return m.ref == it.Ref })
}

// unread is how many of her messages in a thread came after the last one seen.
func (u *ui) unread(t string) int {
	items := u.items[t]
	from := 0
	if id := u.read[t]; id != "" {
		from = slices.IndexFunc(items, func(it desk.Item) bool { return it.ID == id }) + 1
	}
	n := 0
	for _, it := range items[from:] {
		if it.From == desk.Her && !it.Copy {
			n++
		}
	}
	return n
}

func waiting(it desk.Item) bool {
	return it.From == desk.Her && it.Ask != "" && len(it.Buttons) > 0 && it.Chosen == ""
}

// decisions are the posts with buttons not yet answered, oldest first; of one thread, or of all.
func (u *ui) decisions(thread string) []desk.Item {
	var out []desk.Item
	for t, items := range u.items {
		if thread != "" && t != thread {
			continue
		}
		for _, it := range items {
			if waiting(it) {
				out = append(out, it)
			}
		}
	}
	slices.SortFunc(out, func(a, b desk.Item) int { return a.When.Compare(b.When) })
	return out
}

// open shows a thread, scrolled to its first unread message.
func (u *ui) open(name string) {
	if name != u.current {
		u.keepDraft()
		u.reply = nil
	}
	u.current, u.validating, u.limit, u.target = name, false, 300, ""
	u.newFrom = ""
	items := u.items[name]
	from := 0
	if id := u.read[name]; id != "" {
		from = slices.IndexFunc(items, func(it desk.Item) bool { return it.ID == id }) + 1
	}
	for _, it := range items[from:] {
		if it.From == desk.Her {
			u.newFrom = it.ID
			break
		}
	}
	u.composer.entry.SetText(u.drafts[name])
	u.renderSidebar()
	u.renderMain(true)
	u.composer.refresh()
	u.seen()
}

// seen tells the door the person has seen the thread in front of them.
func (u *ui) seen() {
	if u.validating || !u.focused || !u.shown {
		return
	}
	items := u.items[u.current]
	if len(items) == 0 {
		return
	}
	last := items[len(items)-1].ID
	if u.read[u.current] == last {
		return
	}
	u.read[u.current] = last
	u.sendLine(desk.FromWindow{Type: desk.Look, Thread: u.current, ID: last})
	u.renderSidebar()
	u.tray()
}

func (u *ui) sendLine(f desk.FromWindow) bool {
	if u.conn == nil || u.conn.Send(f) != nil {
		return false
	}
	return true
}

func (u *ui) send() {
	text := strings.TrimSpace(u.composer.entry.Text)
	if (text == "" && len(u.files) == 0) || !u.connected || u.current == "" || u.threads[u.current].Archived {
		return
	}
	m := &mine{ref: newRef(), thread: u.current, text: text, files: u.files, when: time.Now()}
	if u.reply != nil {
		m.replyTo = u.reply.ID
	}
	u.sending = append(u.sending, m)
	u.transmit(m)
	u.composer.entry.SetText("")
	u.files, u.reply = nil, nil
	delete(u.drafts, u.current)
	u.sentEver++
	u.a.Preferences().SetInt("sent", u.sentEver)
	u.target, u.follow = "", true
	u.composer.refresh()
	u.renderMain(false)
}

func (u *ui) transmit(m *mine) {
	m.failed, m.when = false, time.Now()
	if !u.sendLine(desk.FromWindow{Type: desk.Write, Thread: m.thread, Text: m.text, Files: m.files, ReplyTo: m.replyTo, Ref: m.ref}) {
		m.failed = true
	}
}

func (u *ui) click(it desk.Item, choice string) {
	if !u.sendLine(desk.FromWindow{Type: desk.Click, Ask: it.Ask, Choice: choice}) {
		u.clickErr[it.ID] = true
		u.renderMain(false)
	}
}

func (u *ui) keepDraft() {
	if u.current == "" {
		return
	}
	if t := u.composer.entry.Text; strings.TrimSpace(t) != "" {
		u.drafts[u.current] = t
	} else {
		delete(u.drafts, u.current)
	}
}

func (u *ui) keepDrafts() {
	u.keepDraft()
	b, _ := json.Marshal(u.drafts)
	u.a.Preferences().SetString("drafts", string(b))
}

func (u *ui) hide() {
	u.keepDrafts()
	u.shown = false
	u.w.Hide()
	if u.updated {
		u.restart()
	}
}

func (u *ui) show() {
	u.shown = true
	u.w.Show()
	u.w.RequestFocus()
	u.seen()
}

func newRef() string {
	b := make([]byte, 8)
	rand.Read(b)
	return fmt.Sprintf("w-%x", b)
}
