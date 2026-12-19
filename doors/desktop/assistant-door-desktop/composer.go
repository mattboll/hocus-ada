package main

import (
	"math"
	"os"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	fdesktop "fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// composer is where the person writes: Enter sends, Shift+Enter goes to the line, Esc stops
// replying; the window's shortcuts work from it too.
type composer struct {
	widget.Entry
	shift    bool
	onSend   func()
	onEsc    func()
	onFocus  func(bool)
	shortcut func(fyne.Shortcut) bool
}

func newEntry() *composer {
	c := &composer{}
	c.MultiLine = true
	c.Wrapping = fyne.TextWrapWord
	c.ExtendBaseWidget(c)
	return c
}

func shiftKey(k fyne.KeyName) bool { return k == fdesktop.KeyShiftLeft || k == fdesktop.KeyShiftRight }

func (c *composer) KeyDown(k *fyne.KeyEvent) {
	if shiftKey(k.Name) {
		c.shift = true
	}
	c.Entry.KeyDown(k)
}

func (c *composer) KeyUp(k *fyne.KeyEvent) {
	if shiftKey(k.Name) {
		c.shift = false
	}
	c.Entry.KeyUp(k)
}

func (c *composer) TypedKey(k *fyne.KeyEvent) {
	switch {
	case (k.Name == fyne.KeyReturn || k.Name == fyne.KeyEnter) && !c.shift:
		c.onSend()
		return
	case k.Name == fyne.KeyEscape:
		c.onEsc()
		return
	}
	c.Entry.TypedKey(k) // with Shift and no OnSubmitted, the entry goes to the line
}

func (c *composer) TypedShortcut(s fyne.Shortcut) {
	if c.shortcut != nil && c.shortcut(s) {
		return
	}
	// Ctrl+Shift+V pastes without style, as elsewhere on the desktop: the field takes text only,
	// so it pastes as Ctrl+V does.
	if k, ok := s.(*fdesktop.CustomShortcut); ok && k.KeyName == fyne.KeyV && k.Modifier == fyne.KeyModifierControl|fyne.KeyModifierShift {
		s = &fyne.ShortcutPaste{Clipboard: fyne.CurrentApp().Clipboard()}
	}
	c.Entry.TypedShortcut(s)
}

func (c *composer) FocusGained() {
	c.Entry.FocusGained()
	c.onFocus(true)
}

func (c *composer) FocusLost() {
	c.Entry.FocusLost()
	c.onFocus(false)
}

// composerView is the composer with what is around it: the reply strip, the files, the paper
// clip, Send and the hint.
type composerView struct {
	u       *ui
	entry   *composer
	box     *fyne.Container
	frame   *canvas.Rectangle
	extra   *fyne.Container // the reply strip and the files
	send    *button
	attach  *button
	hint    fyne.CanvasObject
	rows    int
	focused bool
	opening string // the title of a thread the person just opened, to show it when it comes
}

func (u *ui) newComposer() *composerView {
	c := &composerView{u: u, entry: newEntry(), rows: 1}
	c.entry.onSend = u.send
	c.entry.onEsc = func() {
		if u.reply != nil {
			u.reply = nil
			c.refresh()
		}
	}
	c.entry.onFocus = func(on bool) { c.focused = on; c.look() }
	c.entry.shortcut = u.typedShortcut
	c.entry.OnChanged = func(string) { c.grow(); c.look() }
	c.entry.SetMinRowsVisible(1)
	return c
}

// restyle builds the composer in the current theme.
func (c *composerView) restyle() {
	c.entry.SetPlaceHolder(tr("Write to %s…", tr("Assistant")))
	c.frame = rect(cSidebar, 12)
	c.frame.StrokeWidth = 1
	c.extra = container.NewVBox()
	c.attach = newButton(ghost, "", "clip", c.u.attachFile)
	c.attach.square = 38
	c.send = newButton(primary, "", "send", c.u.send)
	c.send.square = 38
	field := container.NewThemeOverride(c.entry, bare{cur})
	input := pad(4, 8, 4, 6, container.NewBorder(nil, nil, container.NewVBox(c.attach), container.NewVBox(c.send), field))
	framed := container.NewStack(c.frame, container.NewVBox(c.extra, input))
	c.hint = pad(6, 4, 0, 4, line(seg(tr("Enter to send · Shift + Enter for a new line · drop a file to give it to her"), cText3, sCaption, false, false)))
	c.box = pad(0, 20, 16, 20, container.NewVBox(framed, c.hint))
	c.refresh()
}

// refresh shows the reply strip, the files and the hint as they are.
func (c *composerView) refresh() {
	u := c.u
	c.extra.Objects = nil
	if u.reply != nil && u.reply.Thread == u.current {
		x := newButton(ghost, "", "close", func() { u.reply = nil; c.refresh() })
		x.square = 24
		words := line(seg(tr("In reply to "), cText2, sMeta, false, true), seg(firstLine(*u.reply), theme.ColorNameForeground, sMeta, true, false))
		strip := container.NewBorder(nil, nil, container.NewCenter(icon("reply", cText2, 14)), x, trimmed(words))
		c.extra.Add(container.NewVBox(pad(6, 8, 6, 12, strip), rectH(cLine, 1)))
	} else {
		u.reply = nil
	}
	if len(u.files) > 0 {
		c.extra.Add(pad(10, 12, 0, 12, chips(u.files, func(i int) {
			u.files = append(u.files[:i:i], u.files[i+1:]...)
			c.refresh()
		})))
	}
	c.extra.Refresh()
	if u.sentEver >= 10 {
		c.hint.Hide()
	} else {
		c.hint.Show()
	}
	c.look()
	c.box.Refresh()
}

// look dims Send while there is nothing to send or nobody to send it to, and rings the frame
// with the accent while the field has the focus.
func (c *composerView) look() {
	if c.send == nil {
		return
	}
	empty := strings.TrimSpace(c.entry.Text) == "" && len(c.u.files) == 0
	c.send.dim = empty || !c.u.connected
	c.send.Refresh()
	c.frame.StrokeColor = col(theme.ColorNameInputBorder)
	if c.focused {
		c.frame.StrokeColor = col(cAccentLine)
	}
	c.frame.Refresh()
}

// grow gives the field one line to eight, as its text needs; past eight, it scrolls.
func (c *composerView) grow() {
	w := c.entry.Size().Width - 2*theme.Size(theme.SizeNameInnerPadding)
	rows := 0
	for _, l := range strings.Split(c.entry.Text, "\n") {
		n := 1
		if w > 40 {
			n = max(1, int(math.Ceil(float64(fyne.MeasureText(l, 14, fyne.TextStyle{}).Width/w))))
		}
		rows += n
	}
	rows = min(max(rows, 1), 8)
	if rows != c.rows {
		c.rows = rows
		c.entry.SetMinRowsVisible(rows)
		c.u.main.Refresh()
	}
}

func (u *ui) attachFile() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		r.Close()
		u.files = append(u.files, r.URI().Path())
		u.composer.refresh()
	}, u.w)
	if home, err := os.UserHomeDir(); err == nil {
		if l, err := storage.ListerForURI(storage.NewFileURI(home)); err == nil {
			d.SetLocation(l)
		}
	}
	d.Resize(fyne.NewSize(720, 480))
	d.Show()
}
