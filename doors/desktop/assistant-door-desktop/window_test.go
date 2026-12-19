package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fdesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	desk "github.com/mattboll/hocus-ada/doors/desktop"
	"github.com/mattboll/hocus-ada/internal/door"
)

func TestParseAccent(t *testing.T) {
	if c, ok := parseAccent([]any{0.498, 0.847, 1.0}); !ok || c != hex(0x7FD8FF) {
		t.Errorf("three numbers: %v %v", c, ok)
	}
	if c, ok := parseAccent([]float64{0, 0, 0, 1}); !ok || c != hex(0x000000) {
		t.Errorf("four numbers: %v %v", c, ok)
	}
	for _, bad := range []any{nil, "green", []any{1.0, 2.0, 0.0}, []any{0.5, 0.5}, []any{"a", "b", "c"}} {
		if c, ok := parseAccent(bad); ok || c != fallback {
			t.Errorf("%v: %v %v", bad, c, ok)
		}
	}
	if onAccent(hex(0x6CC287)) != hex(0x0B1020) || onAccent(hex(0x1D4ED8)) != hex(0xFFFFFF) {
		t.Error("the text on the accent is not readable")
	}
}

func TestHerHeadlineOnce(t *testing.T) {
	it := desk.Item{Headline: "Noted.", Text: "Noted.\n\nShall I add it?"}
	if got := shown(it); got != "Noted.\n\nShall I add it?" {
		t.Errorf("text: %q", got)
	}
	if got := shown(desk.Item{Headline: "Only a headline"}); got != "Only a headline" {
		t.Errorf("headline: %q", got)
	}
}

func TestTrayIcon(t *testing.T) {
	for _, n := range []int{0, 3, 12} {
		img, err := png.Decode(bytes.NewReader(trayIcon(fallback, n)))
		if err != nil || img.Bounds().Dx() != 64 {
			t.Fatalf("%d: %v", n, err)
		}
		_, _, _, a := img.At(47, 4).RGBA()
		if (n > 0) != (a > 0) {
			t.Errorf("%d decisions: the badge is %v", n, a > 0)
		}
	}
}

// sample is a conversation for the window: ASSISTANT_DESKTOP_STATE names a door's state file to
// show instead.
func sample(t *testing.T) desk.ToWindow {
	var st struct {
		Threads map[string]*desk.Thread
		Items   []desk.Item
		Read    map[string]string
	}
	if p := os.Getenv("ASSISTANT_DESKTOP_STATE"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatal(err)
		}
	} else {
		now := time.Now()
		day := func(d, h, m int) time.Time {
			y, mo, dd := now.AddDate(0, 0, -d).Date()
			return time.Date(y, mo, dd, h, m, 0, 0, time.Local)
		}
		st.Threads = map[string]*desk.Thread{"general": {Name: "general", Title: "General"}, "bike": {Name: "bike", Title: "Bike"},
			"trip": {Name: "trip", Title: "A trip to the sea"}, "home": {Name: "home", Title: "Home"},
			"old": {Name: "old", Title: "Moving out", Archived: true}}
		yesNo := []door.Button{{Choice: "yes", Label: "Yes"}, {Choice: "no", Label: "No"}}
		st.Items = []desk.Item{
			{ID: "g1", Thread: "general", From: desk.Her, Headline: "Your morning: 3 things today", Text: "The plumber comes at 10.\nA parcel arrives before noon.\nYou have an appointment at 6 pm.", When: day(0, 8, 12)},
			{ID: "h1", Thread: "home", From: desk.Her, Headline: "The heating engineer comes on Thursday between 8 and 10", When: day(8, 9, 30)},
			{ID: "h2", Thread: "home", From: desk.You, Text: "Perfect, thanks", When: day(8, 9, 41)},
			{ID: "b1", Thread: "bike", From: desk.Her, Headline: "I am watching the city bike, size M, at three shops.", Text: "I write to you here as soon as the price moves.", When: day(1, 18, 40)},
			{ID: "b2", Thread: "bike", From: desk.You, Text: "Tell me if it goes under 1,250.", When: day(1, 18, 42)},
			{ID: "b3", Thread: "bike", From: desk.Her, Label: "bike-watch · from outside", Headline: "The bike you are watching is 20% off until Sunday.",
				Text: "Size M goes from 1,490 to 1,190, assembly included. The offer holds in the shop too.\n\nShall I tell you if it drops again before Sunday?",
				Ask:  "b3", Buttons: yesNo, When: now.Add(-time.Hour)},
			// Said on the messaging app, copied here (#1); then back in the window.
			{ID: "b4", Thread: "bike", From: desk.You, Text: "And in size L?", Copy: true, In: "slack", When: now.Add(-40 * time.Minute)},
			{ID: "b5", Thread: "bike", From: desk.Her, Headline: "Size L is 1,240 at the second shop.", Text: "Size L is 1,240 at the second shop.\n\nShall I ask them to keep one until Saturday?",
				Ask: "b5", Buttons: yesNo, Chosen: "yes", ChosenAt: now.Add(-38 * time.Minute), ChosenIn: "slack", Copy: true, In: "slack", When: now.Add(-39 * time.Minute)},
			{ID: "b6", Thread: "bike", From: desk.You, Text: "Thanks, I'll go on Saturday.", When: now.Add(-10 * time.Minute)},
			{ID: "t1", Thread: "trip", From: desk.Her, Label: "Putting away · a file to put away", Headline: "Shall I put tickets.pdf (212 KB) in “Trips”?",
				Ask: "t1", Buttons: []door.Button{{Choice: "put", Label: "Put it there", Style: "primary"}, {Choice: "no", Label: "Do not"}}, When: day(1, 18, 5)},
			{ID: "g2", Thread: "general", From: desk.Her, Headline: "Add the cookbook to the gift ideas?", Ask: "g2", Buttons: yesNo,
				Chosen: "yes", ChosenAt: day(0, 9, 14), When: day(0, 9, 10)},
		}
		st.Read = map[string]string{"general": "g2", "home": "h2", "bike": "b2"}
	}
	v := desk.ToWindow{Type: desk.State, Items: st.Items, Read: st.Read}
	for _, th := range st.Threads {
		v.Threads = append(v.Threads, *th)
	}
	return v
}

// TestScreens builds the window on a conversation and checks what it counts; with
// ASSISTANT_DESKTOP_SHOTS, it saves each screen there, to look at.
func TestScreens(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	a.Settings().SetTheme(cur)
	u := newUI(a)
	u.w.Resize(fyne.NewSize(1040, 700))
	u.connected, u.ever = true, true
	u.apply(sample(t))
	shots := os.Getenv("ASSISTANT_DESKTOP_SHOTS")
	shot := func(name string) {
		if shots == "" {
			return
		}
		f, err := os.Create(filepath.Join(shots, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, u.w.Canvas().Capture().(image.Image))
	}
	if os.Getenv("ASSISTANT_DESKTOP_STATE") == "" {
		if n := u.unread("bike"); n != 1 {
			t.Errorf("bike unread: %d", n)
		}
		if u.unread("bike") != 1 {
			t.Error("a copy counts as unread")
		}
		if d := u.decisions(""); len(d) != 2 || d[0].ID != "t1" {
			t.Errorf("decisions: %v", d)
		}
		if o := u.order(false); len(o) != 4 || o[0] != "general" || o[1] != "bike" {
			t.Errorf("order: %v", o)
		}
	}
	shot("1-general")
	for _, name := range u.order(false)[1:] {
		u.open(name)
		if u.read[name] != u.items[name][len(u.items[name])-1].ID {
			t.Errorf("%s: not marked as seen", name)
		}
		shot("2-thread-" + name)
	}
	// The thread with a decision, replying to it, with a file, a message that did not leave and
	// her answering.
	d := u.decisions("")
	if len(d) == 0 {
		return
	}
	u.open(d[len(d)-1].Thread)
	u.reply = &d[len(d)-1]
	f := filepath.Join(t.TempDir(), "quote.pdf")
	os.WriteFile(f, make([]byte, 86000), 0o600)
	u.files = []string{f}
	u.composer.entry.SetText("No, but tell me if the shop does better than this quote.")
	u.sending = append(u.sending, &mine{ref: "w-1", thread: u.current, text: "Can you check the shop on Saturday?", when: time.Now(), failed: true})
	u.busy[u.current] = time.Now()
	u.composer.refresh()
	u.renderMain(false)
	shot("3-composer")
	u.openValidate()
	shot("4-validate")
	u.sending, u.files, u.reply = nil, nil, nil
	u.setConn(nil)
	if u.state() != "reconnecting" {
		t.Errorf("just lost: %s", u.state())
	}
	u.lost = time.Now().Add(-time.Minute)
	u.open(door.General)
	if u.state() != "lost" {
		t.Errorf("lost for a minute: %s", u.state())
	}
	shot("5-lost")
}

// Fyne loads every font again for each theme override, and the window draws a thread again at
// each change: an override per message grew the window by gigabytes. The composer's field is the
// only one.
func TestAThreadHasNoThemeOverride(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	a.Settings().SetTheme(cur)
	u := newUI(a)
	u.w.Resize(fyne.NewSize(1040, 700))
	u.connected, u.ever = true, true
	u.apply(sample(t))
	for _, name := range u.order(false) {
		u.open(name)
		n := 0
		for _, o := range test.LaidOutObjects(u.w.Content()) {
			if _, ok := o.(*container.ThemeOverride); ok {
				n++
			}
		}
		if n > 1 {
			t.Errorf("%s: %d theme overrides", name, n)
		}
	}
}

// TestTheComposerShowsItsCursor: Fyne draws the text cursor as wide as the field's border; the
// composer's border is unseen, but it must keep its width, or the cursor is not drawn.
func TestTheComposerShowsItsCursor(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	a.Settings().SetTheme(cur)
	u := newUI(a)
	u.w.Resize(fyne.NewSize(1040, 700))
	u.connected, u.ever = true, true
	u.apply(sample(t))
	accent := func() int {
		img := u.w.Canvas().Capture()
		n := 0
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				ar, ag, ab, _ := cur.accent.RGBA()
				if r == ar && g == ag && b == ab {
					n++
				}
			}
		}
		return n
	}
	before := accent()
	u.w.Canvas().Focus(u.composer.entry)
	if after := accent(); after <= before {
		t.Errorf("no cursor in the composer: %d accent pixels, then %d", before, after)
	}
}

// A thread opened at its first unread message holds there only until the person scrolls or a
// message arrives: a new message never pulls the view back up, follows the bottom when the view
// was there, and one the person sends goes to the bottom.
func TestTheScrollIsThePersons(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	a.Settings().SetTheme(cur)
	u := newUI(a)
	u.w.Resize(fyne.NewSize(1040, 500))
	u.connected, u.ever = true, true
	now := time.Now().Add(-time.Hour)
	var items []desk.Item
	for i := range 40 {
		from := desk.Her
		if i%2 == 1 {
			from = desk.You
		}
		items = append(items, desk.Item{ID: fmt.Sprintf("m%d", i), Thread: "general", From: from,
			Text: fmt.Sprintf("Message %d\nwith a second line", i), When: now.Add(time.Duration(i) * time.Minute)})
	}
	u.apply(desk.ToWindow{Type: desk.State, Threads: []desk.Thread{{Name: "general", Title: "General"}}, Items: items,
		Read: map[string]string{"general": "m19"}})
	if u.target != "m20" {
		t.Fatalf("opened at %q, not the first unread message", u.target)
	}
	at := u.scroll.Offset.Y
	// The person scrolls up a little: the target is theirs no longer.
	u.scroll.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.NewDelta(0, 120)})
	if u.target != "" || u.scroll.Offset.Y >= at {
		t.Fatalf("after scrolling: target %q, offset %v (was %v)", u.target, u.scroll.Offset.Y, at)
	}
	mine := u.scroll.Offset.Y
	for i := range 3 {
		u.apply(desk.ToWindow{Type: desk.Added, Item: &desk.Item{ID: fmt.Sprintf("n%d", i), Thread: "general", From: desk.Her,
			Text: "One more\nand more", When: time.Now()}})
		if u.scroll.Offset.Y != mine {
			t.Fatalf("a new message moved the view from %v to %v", mine, u.scroll.Offset.Y)
		}
	}
	// Opened again at an unread message, a message arriving drops the target without moving.
	u.read["general"] = "m29"
	u.open("general")
	if u.target != "m30" || u.atBottom() {
		t.Fatalf("opened at %q, at the bottom: %v", u.target, u.atBottom())
	}
	held := u.scroll.Offset.Y
	u.apply(desk.ToWindow{Type: desk.Added, Item: &desk.Item{ID: "n9", Thread: "general", From: desk.Her, Text: "Again", When: time.Now()}})
	if u.target != "" || u.scroll.Offset.Y != held {
		t.Errorf("a message arriving: target %q, offset %v (was %v)", u.target, u.scroll.Offset.Y, held)
	}
	// Opened at an unread message that is the last one, the view is at the bottom: it follows
	// the messages that arrive.
	u.read["general"] = "n2"
	u.open("general")
	if u.target != "n9" || !u.atBottom() {
		t.Fatalf("opened at %q, at the bottom: %v", u.target, u.atBottom())
	}
	for i := range 3 {
		u.apply(desk.ToWindow{Type: desk.Added, Item: &desk.Item{ID: fmt.Sprintf("p%d", i), Thread: "general", From: desk.Her,
			Text: "Still more\nand more", When: time.Now()}})
		if !u.atBottom() {
			t.Fatalf("a new message left the view above the bottom: offset %v of %v", u.scroll.Offset.Y, u.scroll.Content.Size().Height-u.scroll.Size().Height)
		}
	}
	// What the person sends goes to the bottom.
	u.composer.entry.SetText("Thanks")
	u.send()
	u.settle()
	if !u.atBottom() {
		t.Errorf("after sending: offset %v of %v", u.scroll.Offset.Y, u.scroll.Content.Size().Height-u.scroll.Size().Height)
	}
}

// Ctrl+Shift+V pastes without style in the composer, as elsewhere on the desktop; To validate is
// Ctrl+Shift+D.
func TestPasteWithoutStyleAndToValidate(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	a.Settings().SetTheme(cur)
	u := newUI(a)
	u.w.Resize(fyne.NewSize(1040, 700))
	u.connected, u.ever = true, true
	u.apply(sample(t))
	a.Clipboard().SetContent("pasted text")
	cs := fyne.KeyModifierControl | fyne.KeyModifierShift
	u.composer.entry.TypedShortcut(&fdesktop.CustomShortcut{KeyName: fyne.KeyV, Modifier: cs})
	if u.validating || u.composer.entry.Text != "pasted text" {
		t.Errorf("Ctrl+Shift+V: validating %v, composer %q", u.validating, u.composer.entry.Text)
	}
	u.composer.entry.TypedShortcut(&fdesktop.CustomShortcut{KeyName: fyne.KeyD, Modifier: cs})
	if !u.validating {
		t.Errorf("Ctrl+Shift+D did not open To validate")
	}
}

func TestWhereACopyWasSaid(t *testing.T) {
	was := lang
	lang = "fr_FR.UTF-8"
	defer func() { lang = was }()
	slack := desk.Item{Copy: true, In: "slack"}
	if got := where(slack); got != " · sur Slack" {
		t.Errorf("where: %q", got)
	}
	if got := where(desk.Item{Copy: true, In: "terminal"}); got != " · dans le terminal" {
		t.Errorf("the terminal: %q", got)
	}
	if got := where(desk.Item{In: "slack"}); got != "" {
		t.Errorf("not a copy: %q", got)
	}
	if continued("slack") != "Suite sur Slack" || continued("") != "Suite ici" {
		t.Errorf("rules: %q, %q", continued("slack"), continued(""))
	}
}
