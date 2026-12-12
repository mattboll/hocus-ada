package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fdesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	desk "github.com/mattboll/hocus-ada/doors/desktop"
)

// trayIcon draws the tray's icon: her bubble in the accent, and the number of decisions waiting
// in amber (docs/desktop.md § 4). Drawn here, since an SVG's text does not render in Fyne.
func trayIcon(accent color.NRGBA, n int) []byte {
	const s = 64
	img := image.NewNRGBA(image.Rect(0, 0, s, s))
	fill := func(c color.Color, path func(r *vector.Rasterizer)) {
		r := vector.NewRasterizer(s, s)
		path(r)
		r.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{})
	}
	rounded := func(r *vector.Rasterizer, x0, y0, x1, y1, k float32) {
		r.MoveTo(x0+k, y0)
		r.LineTo(x1-k, y0)
		r.QuadTo(x1, y0, x1, y0+k)
		r.LineTo(x1, y1-k)
		r.QuadTo(x1, y1, x1-k, y1)
		r.LineTo(x0+k, y1)
		r.QuadTo(x0, y1, x0, y1-k)
		r.LineTo(x0, y0+k)
		r.QuadTo(x0, y0, x0+k, y0)
		r.ClosePath()
	}
	circle := func(r *vector.Rasterizer, cx, cy, rad float32) { rounded(r, cx-rad, cy-rad, cx+rad, cy+rad, rad) }
	fill(accent, func(r *vector.Rasterizer) {
		rounded(r, 4, 10, 60, 46, 11)
		r.MoveTo(14, 44)
		r.LineTo(14, 58)
		r.LineTo(30, 44)
		r.ClosePath()
	})
	for _, x := range []float32{20, 32, 44} {
		fill(onAccent(accent), func(r *vector.Rasterizer) { circle(r, x, 28, 3.6) })
	}
	if n > 0 {
		fill(hex(0xE8A13A), func(r *vector.Rasterizer) { circle(r, 47, 17, 16) })
		words := fmt.Sprint(n)
		if n > 9 {
			words = "9+"
		}
		if f, err := opentype.Parse(manropeBold); err == nil {
			pt := 24.0
			if len(words) > 1 {
				pt = 19
			}
			if face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: pt, DPI: 72, Hinting: font.HintingFull}); err == nil {
				d := &font.Drawer{Dst: img, Src: image.NewUniform(hex(0x0B1020)), Face: face}
				w := d.MeasureString(words)
				m := face.Metrics()
				d.Dot = fixed.Point26_6{X: fixed.I(47) - w/2, Y: fixed.I(17) + (m.Ascent-m.Descent)/2 - fixed.I(1)}
				d.DrawString(words)
			}
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// tray sets the tray's icon and menu as they are now.
func (u *ui) tray() {
	d, ok := u.a.(fdesktop.App)
	if !ok {
		return
	}
	n := len(u.decisions(""))
	a := cur.accent
	d.SetSystemTrayIcon(fyne.NewStaticResource(fmt.Sprintf("tray-%d-%02x%02x%02x.png", n, a.R, a.G, a.B), trayIcon(a, n)))
	items := []*fyne.MenuItem{fyne.NewMenuItem(tr("Open the Assistant"), u.show)}
	if n > 0 {
		items = append(items, fyne.NewMenuItem(tr("To validate (%d)", n), func() { u.show(); u.openValidate() }))
	}
	var news []*fyne.MenuItem
	for _, name := range u.order(false) {
		if c := u.unread(name); c > 0 {
			name := name
			news = append(news, fyne.NewMenuItem(tr("New: %s (%d)", u.title(name), c), func() { u.show(); u.open(name) }))
		}
	}
	if len(news) > 0 {
		items = append(items, fyne.NewMenuItemSeparator())
		items = append(items, news...)
	}
	items = append(items, fyne.NewMenuItemSeparator())
	if u.dnd.IsZero() {
		items = append(items, fyne.NewMenuItem(tr("Do not disturb for 1 hour"), func() { u.dnd = time.Now().Add(time.Hour); u.tray() }))
	} else {
		items = append(items, fyne.NewMenuItem(tr("Notifications off until %s · turn back on", hour(u.dnd)), func() { u.dnd = time.Time{}; u.tray() }))
	}
	items = append(items, fyne.NewMenuItemSeparator())
	ver := fyne.NewMenuItem(tr("Assistant %s", versionString()), nil)
	ver.Disabled = true
	items = append(items, ver)
	quit := fyne.NewMenuItem(tr("Quit the window"), func() { u.keepDrafts(); u.a.Quit() })
	quit.IsQuit = true
	items = append(items, quit)
	d.SetSystemTrayMenu(fyne.NewMenu(tr("Assistant"), items...))
}

// bubbles are the notifications of one thread: the first rings at once, those that follow
// within a minute make one bubble together.
type bubbles struct {
	last  time.Time
	count int
	timer *time.Timer
}

// notify rings for one of her messages, unless the person is reading that thread or does not
// want to be disturbed. A click on a bubble cannot open the thread: Fyne does not say it.
func (u *ui) notify(it desk.Item) {
	if !u.dnd.IsZero() && time.Now().Before(u.dnd) {
		return
	}
	if u.focused && u.shown && !u.validating && u.current == it.Thread {
		return
	}
	b := u.bubbles[it.Thread]
	if b != nil && time.Since(b.last) < time.Minute {
		b.last = time.Now()
		b.count++
		if b.timer != nil {
			b.timer.Stop()
		}
		thread := it.Thread
		b.timer = time.AfterFunc(8*time.Second, func() {
			fyne.Do(func() {
				if b.count > 0 {
					u.ring(tr("%d new messages in %s", b.count, u.title(thread)), tr("Assistant · %s", u.title(thread)))
					b.count = 0
				}
			})
		})
		return
	}
	u.bubbles[it.Thread] = &bubbles{last: time.Now()}
	body := tr("Assistant · %s", u.title(it.Thread))
	if it.Label != "" {
		body += " · " + it.Label
	}
	if waiting(it) {
		body += "\n" + tr("A decision is waiting")
	}
	u.ring(firstLine(it), body)
}

// shortcuts are the window's keys (docs/desktop.md § 5); the composer hands them on too.
func (u *ui) shortcuts() {
	for _, s := range u.keys() {
		u.w.Canvas().AddShortcut(s.sc, func(fyne.Shortcut) { s.do() })
	}
}

type key struct {
	sc *fdesktop.CustomShortcut
	do func()
}

func (u *ui) keys() []key {
	ctrl, alt := fyne.KeyModifierControl, fyne.KeyModifierAlt
	return []key{
		{&fdesktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: ctrl}, u.jump},
		{&fdesktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: ctrl}, u.newThread},
		{&fdesktop.CustomShortcut{KeyName: fyne.KeyW, Modifier: ctrl}, u.hide},
		{&fdesktop.CustomShortcut{KeyName: fyne.KeyV, Modifier: ctrl | fyne.KeyModifierShift}, u.openValidate},
		{&fdesktop.CustomShortcut{KeyName: fyne.KeyUp, Modifier: alt}, func() { u.step(-1) }},
		{&fdesktop.CustomShortcut{KeyName: fyne.KeyDown, Modifier: alt}, func() { u.step(1) }},
	}
}

func (u *ui) typedShortcut(s fyne.Shortcut) bool {
	c, ok := s.(*fdesktop.CustomShortcut)
	if !ok {
		return false
	}
	for _, k := range u.keys() {
		if k.sc.KeyName == c.KeyName && k.sc.Modifier == c.Modifier {
			k.do()
			return true
		}
	}
	return false
}

// step goes to the thread above or below.
func (u *ui) step(d int) {
	names := u.order(false)
	i := -1
	for j, n := range names {
		if n == u.current {
			i = j
		}
	}
	if j := i + d; j >= 0 && j < len(names) {
		u.open(names[j])
	}
}

// jump goes to a thread by typing its name.
func (u *ui) jump() {
	var pop *widget.PopUp
	list := container.NewVBox()
	entry := widget.NewEntry()
	entry.SetPlaceHolder(tr("Go to a thread"))
	matches := func() []string {
		q := strings.ToLower(strings.TrimSpace(entry.Text))
		var out []string
		for _, n := range append(u.order(false), u.order(true)...) {
			if q == "" || strings.Contains(strings.ToLower(u.title(n)), q) {
				out = append(out, n)
			}
		}
		return out
	}
	fill := func() {
		list.Objects = nil
		for i, n := range matches() {
			if i == 8 {
				break
			}
			n := n
			list.Add(newArea(pad(7, 10, 7, 10, text(u.title(n), theme.ColorNameForeground, theme.SizeNameText, i == 0)), "", func() { pop.Hide(); u.open(n) }))
		}
		list.Refresh()
	}
	entry.OnChanged = func(string) { fill() }
	entry.OnSubmitted = func(string) {
		if m := matches(); len(m) > 0 {
			pop.Hide()
			u.open(m[0])
		}
	}
	fill()
	content := container.NewStack(rect(cFloat, 12), pad(10, 10, 10, 10, container.NewBorder(entry, nil, nil, nil, list)))
	pop = widget.NewModalPopUp(container.New(&capped{max: 420}, content), u.w.Canvas())
	pop.Resize(fyne.NewSize(420, 360))
	pop.Show()
	u.w.Canvas().Focus(entry)
}
