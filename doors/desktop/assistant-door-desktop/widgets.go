package main

import (
	"fmt"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// col is a colour of the current theme.
func col(n fyne.ThemeColorName) color.Color {
	s := fyne.CurrentApp().Settings()
	return s.Theme().Color(n, s.ThemeVariant())
}

func size(n fyne.ThemeSizeName) float32 { return fyne.CurrentApp().Settings().Theme().Size(n) }

func nrgba(c color.Color) color.NRGBA { return color.NRGBAModel.Convert(c).(color.NRGBA) }

func rect(fill fyne.ThemeColorName, radius float32) *canvas.Rectangle {
	r := canvas.NewRectangle(col(fill))
	r.CornerRadius = radius
	return r
}

// text is one line of text, in a colour and size of the theme.
func text(s string, c fyne.ThemeColorName, sz fyne.ThemeSizeName, bold bool) *canvas.Text {
	t := canvas.NewText(s, col(c))
	t.TextSize = size(sz)
	t.TextStyle.Bold = bold
	return t
}

// seg is a piece of a rich text.
func seg(s string, c fyne.ThemeColorName, sz fyne.ThemeSizeName, bold, inline bool) *widget.TextSegment {
	return &widget.TextSegment{Text: s, Style: widget.RichTextStyle{ColorName: c, SizeName: sz, Inline: inline,
		TextStyle: fyne.TextStyle{Bold: bold}}}
}

// line is a rich text of one line, cut with an ellipsis when it does not fit.
func line(segs ...widget.RichTextSegment) *widget.RichText {
	r := widget.NewRichText(segs...)
	r.Truncation = fyne.TextTruncateEllipsis
	return r
}

// para is text that wraps, trimmed so it lines up with what is around it.
func para(segs ...widget.RichTextSegment) fyne.CanvasObject {
	r := widget.NewRichText(segs...)
	r.Wrapping = fyne.TextWrapWord
	return trimmed(r)
}

// label is wrapping text the person can select and copy.
func label(s string, bold bool) fyne.CanvasObject {
	l := widget.NewLabel(s)
	l.Wrapping, l.Selectable = fyne.TextWrapWord, true
	l.TextStyle.Bold = bold
	return trimmed(l)
}

// icon is one of the window's drawings, stroked in a colour of the theme.
func icon(name string, c fyne.ThemeColorName, px float32) fyne.CanvasObject {
	k := nrgba(col(c))
	h := fmt.Sprintf("#%02x%02x%02x", k.R, k.G, k.B)
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="%s" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" stroke-opacity="%.2f">%s</svg>`,
		h, float64(k.A)/255, drawings[name])
	img := canvas.NewImageFromResource(fyne.NewStaticResource(name+h+".svg", []byte(svg)))
	img.FillMode = canvas.ImageFillContain
	img.SetMinSize(fyne.NewSquareSize(px))
	return img
}

var drawings = map[string]string{
	"plus":   `<path d="M8 3v10M3 8h10"/>`,
	"clock":  `<circle cx="8" cy="8" r="6"/><path d="M8 5v3.5l2 1.5"/>`,
	"chev":   `<path d="M6 4l4 4-4 4"/>`,
	"down":   `<path d="M4 6l4 4 4-4"/>`,
	"dots":   `<circle cx="3.5" cy="8" r=".6"/><circle cx="8" cy="8" r=".6"/><circle cx="12.5" cy="8" r=".6"/>`,
	"globe":  `<circle cx="8" cy="8" r="6"/><path d="M2 8h12M8 2c2 2 2 10 0 12M8 2c-2 2-2 10 0 12"/>`,
	"reply":  `<path d="M6 4L2 8l4 4M2 8h7a5 5 0 0 1 5 5"/>`,
	"clip":   `<path d="M13 7.5l-5.2 5.2a3 3 0 0 1 -4.3 -4.3l5.6-5.6a2 2 0 0 1 2.9 2.9L6.4 11.3a1 1 0 0 1 -1.4 -1.4L10 4.9"/>`,
	"send":   `<path d="M2.5 8h10M8.5 4l4 4-4 4"/>`,
	"file":   `<path d="M4 1.5h5l3 3v10H4z"/><path d="M9 1.5v3h3"/>`,
	"close":  `<path d="M4 4l8 8M12 4l-8 8"/>`,
	"check":  `<path d="M3 8.5l3 3 7-7"/>`,
	"search": `<circle cx="7" cy="7" r="4.5"/><path d="M10.5 10.5L14 14"/>`,
}

// Kinds of buttons.
const (
	primary = iota
	outline
	danger
	ghost
	floating
)

// button is the window's button: drawn as the mockups draw it, clicked, hovered and focused.
type button struct {
	widget.BaseWidget
	kind     int
	label    string
	draw     string // a drawing's name, beside or instead of the label
	square   float32
	height   float32
	bold     bool
	dim      bool // shown dim, still clickable (Send with nothing to send)
	onTap    func()
	onHover  func(bool)
	hovered  bool
	focused  bool
	bg       *canvas.Rectangle
	txt      *canvas.Text
	img      fyne.CanvasObject
	children []fyne.CanvasObject
}

func newButton(kind int, label, draw string, onTap func()) *button {
	b := &button{kind: kind, label: label, draw: draw, onTap: onTap, height: 36, bold: kind != ghost}
	b.ExtendBaseWidget(b)
	return b
}

func (b *button) colors() (fill, stroke, fg fyne.ThemeColorName) {
	switch b.kind {
	case primary:
		return theme.ColorNamePrimary, "", theme.ColorNameForegroundOnPrimary
	case outline:
		return "", cOutline, theme.ColorNameForeground
	case danger:
		return "", cDanger, cDanger
	case floating:
		return cFloat, cOutline, cText2
	}
	return "", "", cText2
}

func (b *button) CreateRenderer() fyne.WidgetRenderer {
	b.bg = canvas.NewRectangle(color.Transparent)
	b.bg.CornerRadius = 8
	b.txt = canvas.NewText(b.label, nil)
	b.refreshLook()
	return &buttonRenderer{b}
}

func (b *button) refreshLook() {
	fill, stroke, fg := b.colors()
	b.bg.FillColor = color.Transparent
	if fill != "" {
		b.bg.FillColor = col(fill)
	}
	if b.hovered && b.kind != primary {
		b.bg.FillColor = col(theme.ColorNameHover)
		if b.kind == floating {
			b.bg.FillColor = mix(nrgba(col(cFloat)), nrgba(col(theme.ColorNameForeground)), 0.08)
		}
	} else if b.hovered {
		b.bg.FillColor = mix(nrgba(col(fill)), nrgba(col(theme.ColorNameForeground)), 0.12)
	}
	b.bg.StrokeWidth, b.bg.StrokeColor = 0, color.Transparent
	if stroke != "" {
		b.bg.StrokeWidth, b.bg.StrokeColor = 1, col(stroke)
	}
	if b.focused {
		b.bg.StrokeWidth, b.bg.StrokeColor = 2, col(theme.ColorNameFocus)
	}
	c := nrgba(col(fg))
	if b.dim {
		b.bg.FillColor = col(theme.ColorNameButton)
		c = nrgba(col(cText3))
	}
	b.txt.Color, b.txt.Text = c, b.label
	b.txt.TextSize, b.txt.TextStyle.Bold = 13.5, b.bold
	if b.draw != "" {
		name := fg
		if b.dim {
			name = cText3
		}
		b.img = icon(b.draw, name, 16)
	}
	b.children = []fyne.CanvasObject{b.bg}
	if b.img != nil {
		b.children = append(b.children, b.img)
	}
	if b.label != "" {
		b.children = append(b.children, b.txt)
	}
}

func (b *button) Tapped(*fyne.PointEvent) {
	if b.onTap != nil {
		b.onTap()
	}
}

func (b *button) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (b *button) MouseIn(*desktop.MouseEvent)    { b.setHover(true) }
func (b *button) MouseMoved(*desktop.MouseEvent) {}
func (b *button) MouseOut()                      { b.setHover(false) }

func (b *button) setHover(on bool) {
	b.hovered = on
	if b.onHover != nil {
		b.onHover(on)
	}
	b.Refresh()
}

func (b *button) FocusGained() {
	b.focused = true
	if b.onHover != nil {
		b.onHover(true)
	}
	b.Refresh()
}

func (b *button) FocusLost() {
	b.focused = false
	if b.onHover != nil {
		b.onHover(false)
	}
	b.Refresh()
}

func (b *button) TypedRune(rune) {}

func (b *button) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeySpace || k.Name == fyne.KeyReturn || k.Name == fyne.KeyEnter {
		b.Tapped(nil)
	}
}

type buttonRenderer struct{ b *button }

func (r *buttonRenderer) MinSize() fyne.Size {
	b := r.b
	if b.square > 0 {
		return fyne.NewSquareSize(b.square)
	}
	w := float32(0)
	if b.label != "" {
		w = fyne.MeasureText(b.label, 13.5, fyne.TextStyle{Bold: b.bold}).Width
	}
	if b.draw != "" {
		w += 16
		if b.label != "" {
			w += 6
		}
	}
	pad := float32(18)
	if b.kind == ghost || b.kind == floating {
		pad = 10
	}
	return fyne.NewSize(w+2*pad, b.height)
}

func (r *buttonRenderer) Layout(s fyne.Size) {
	b := r.b
	b.bg.Resize(s)
	tw := float32(0)
	if b.label != "" {
		tw = fyne.MeasureText(b.label, 13.5, fyne.TextStyle{Bold: b.bold}).Width
	}
	w := tw
	if b.draw != "" {
		w += 16
		if b.label != "" {
			w += 6
		}
	}
	x := (s.Width - w) / 2
	if b.img != nil {
		b.img.Resize(fyne.NewSquareSize(16))
		b.img.Move(fyne.NewPos(x, (s.Height-16)/2))
		x += 22
	}
	th := b.txt.MinSize().Height
	b.txt.Resize(fyne.NewSize(tw, th))
	b.txt.Move(fyne.NewPos(x, (s.Height-th)/2))
}

func (r *buttonRenderer) Refresh() {
	r.b.refreshLook()
	r.Layout(r.b.Size())
	canvas.Refresh(r.b)
}

func (r *buttonRenderer) Objects() []fyne.CanvasObject { return r.b.children }
func (r *buttonRenderer) Destroy()                     {}

// area is a part of the window that can be clicked (a thread's row, "To validate"): its content
// on a background that shows hover and selection.
type area struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	bg       *canvas.Rectangle
	fill     fyne.ThemeColorName // at rest; "" for none
	stroke   fyne.ThemeColorName
	selected bool
	hovered  bool
	onTap    func()
}

func newArea(content fyne.CanvasObject, fill fyne.ThemeColorName, onTap func()) *area {
	a := &area{content: content, fill: fill, onTap: onTap}
	a.ExtendBaseWidget(a)
	return a
}

func (a *area) CreateRenderer() fyne.WidgetRenderer {
	a.bg = canvas.NewRectangle(color.Transparent)
	a.bg.CornerRadius = 8
	a.look()
	return widget.NewSimpleRenderer(container.NewStack(a.bg, a.content))
}

func (a *area) look() {
	a.bg.FillColor = color.Transparent
	switch {
	case a.selected:
		a.bg.FillColor = col(cAccentSoft)
	case a.fill != "":
		a.bg.FillColor = col(a.fill)
	}
	if a.hovered && !a.selected {
		a.bg.FillColor = mix(nrgba(col(cSidebar)), nrgba(col(theme.ColorNameForeground)), 0.06)
		if a.fill != "" {
			a.bg.FillColor = mix(nrgba(col(a.fill)), nrgba(col(theme.ColorNameForeground)), 0.06)
		}
	}
	if a.stroke != "" {
		a.bg.StrokeWidth, a.bg.StrokeColor = 1, col(a.stroke)
	}
	a.bg.Refresh()
}

func (a *area) Tapped(*fyne.PointEvent) {
	if a.onTap != nil {
		a.onTap()
	}
}

func (a *area) Cursor() desktop.Cursor         { return desktop.PointerCursor }
func (a *area) MouseIn(*desktop.MouseEvent)    { a.hovered = true; a.look() }
func (a *area) MouseMoved(*desktop.MouseEvent) {}
func (a *area) MouseOut()                      { a.hovered = false; a.look() }

// hover is a message that knows when the pointer is over it or over one of its buttons, to show
// its Reply only then (docs/desktop.md § 2.2). Fyne gives the pointer to the deepest object, so
// the buttons tell it too, and it waits a moment before deciding.
type hover struct {
	widget.BaseWidget
	content fyne.CanvasObject
	in      int
	show    func(bool)
}

func newHover(content fyne.CanvasObject, show func(bool)) *hover {
	h := &hover{content: content, show: show}
	h.ExtendBaseWidget(h)
	return h
}

func (h *hover) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(h.content) }
func (h *hover) MouseIn(*desktop.MouseEvent)         { h.touch(true) }
func (h *hover) MouseMoved(*desktop.MouseEvent)      {}
func (h *hover) MouseOut()                           { h.touch(false) }

func (h *hover) touch(on bool) {
	if on {
		h.in++
	} else if h.in > 0 {
		h.in--
	}
	time.AfterFunc(150*time.Millisecond, func() { fyne.Do(func() { h.show(h.in > 0) }) })
}

// trimmed is text without the padding Fyne puts around a label, but 1: it lines up with what is
// around it. It is a layout, not a theme: Fyne loads every font again for each theme override, and
// the window draws a thread again at each change, which grew it by gigabytes.
func trimmed(o fyne.CanvasObject) fyne.CanvasObject { return container.New(trim{}, o) }

type trim struct{}

func (trim) cut() float32 { return max(theme.InnerPadding()-1, 0) }

func (t trim) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var m fyne.Size
	for _, o := range objs {
		m = m.Max(o.MinSize())
	}
	c := 2 * t.cut()
	return fyne.NewSize(max(m.Width-c, 0), max(m.Height-c, 0))
}

func (t trim) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	c := t.cut()
	for _, o := range objs {
		o.Move(fyne.NewPos(-c, -c))
		o.Resize(fyne.NewSize(sz.Width+2*c, sz.Height+2*c))
	}
}

// sized gives its content a fixed size, centred.
type sized struct{ w, h float32 }

func (s sized) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(s.w, s.h) }
func (s sized) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	for _, o := range objs {
		m := o.MinSize()
		w, h := max(m.Width, s.w), max(m.Height, s.h)
		if _, ok := o.(*canvas.Text); ok {
			w, h = m.Width, m.Height
		}
		o.Resize(fyne.NewSize(w, h))
		o.Move(fyne.NewPos((sz.Width-w)/2, (sz.Height-h)/2))
	}
}

func box(w, h float32, objs ...fyne.CanvasObject) *fyne.Container {
	return container.New(sized{w, h}, objs...)
}

// fixedHeight lays its content out at its full width and a fixed height (a header).
type fixedHeight float32

func (f fixedHeight) MinSize(objs []fyne.CanvasObject) fyne.Size {
	w := float32(0)
	for _, o := range objs {
		w = max(w, o.MinSize().Width)
	}
	return fyne.NewSize(w, float32(f))
}

func (f fixedHeight) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	for _, o := range objs {
		o.Resize(sz)
		o.Move(fyne.NewPos(0, 0))
	}
}

// fixedWidth lays its content out at a fixed width (the sidebar).
type fixedWidth float32

func (f fixedWidth) MinSize(objs []fyne.CanvasObject) fyne.Size {
	h := float32(0)
	for _, o := range objs {
		h = max(h, o.MinSize().Height)
	}
	return fyne.NewSize(float32(f), h)
}

func (f fixedWidth) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	for _, o := range objs {
		o.Resize(sz)
		o.Move(fyne.NewPos(0, 0))
	}
}

// capped lays its one object out at most max wide (or want, when narrower), on the left or the
// right: a message never spans a wide window.
type capped struct {
	max, want float32
	right     bool
}

func (c *capped) MinSize(objs []fyne.CanvasObject) fyne.Size {
	m := objs[0].MinSize()
	return fyne.NewSize(min(m.Width, c.max), m.Height)
}

func (c *capped) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	w := min(sz.Width, c.max)
	if c.want > 0 {
		w = min(w, c.want)
	}
	x := float32(0)
	if c.right {
		x = sz.Width - w
	}
	objs[0].Resize(fyne.NewSize(w, sz.Height))
	objs[0].Move(fyne.NewPos(x, 0))
}

// column stacks its objects at its full width, each as tall as its text needs at that width:
// wrapped text only knows its height once it knows its width, so each one is laid out twice.
// When the height changes, settled is called, for the scroll around it to follow.
type column struct {
	gap     float32
	width   float32
	last    float32
	settled func()
}

func (c *column) heights(objs []fyne.CanvasObject, w float32) (float32, float32) {
	var mw, h float32
	n := 0
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		if w > 0 {
			o.Resize(fyne.NewSize(w, o.Size().Height))
		}
		m := o.MinSize()
		mw, h = max(mw, m.Width), h+m.Height
		n++
	}
	if n > 1 {
		h += c.gap * float32(n-1)
	}
	return mw, h
}

func (c *column) MinSize(objs []fyne.CanvasObject) fyne.Size {
	w, h := c.heights(objs, c.width)
	return fyne.NewSize(min(w, 200), h)
}

func (c *column) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	c.width = sz.Width
	y := float32(0)
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		o.Resize(fyne.NewSize(sz.Width, o.Size().Height))
		h := o.MinSize().Height
		o.Resize(fyne.NewSize(sz.Width, h))
		o.Move(fyne.NewPos(0, y))
		y += h + c.gap
	}
	if y > 0 {
		y -= c.gap
	}
	if y != c.last && c.settled != nil {
		c.last = y
		fyne.Do(c.settled)
	}
}

// flow lays its objects out in rows, going to the next row when one is full (buttons, chips).
type flow struct {
	gap   float32
	width float32
}

func (f *flow) place(objs []fyne.CanvasObject, w float32, move bool) fyne.Size {
	var x, y, rowH, mw float32
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		mw = max(mw, m.Width)
		if x > 0 && w > 0 && x+m.Width > w {
			x, y, rowH = 0, y+rowH+f.gap, 0
		}
		if move {
			o.Resize(m)
			o.Move(fyne.NewPos(x, y))
		}
		x += m.Width + f.gap
		rowH = max(rowH, m.Height)
	}
	return fyne.NewSize(mw, y+rowH)
}

func (f *flow) MinSize(objs []fyne.CanvasObject) fyne.Size { return f.place(objs, f.width, false) }
func (f *flow) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	f.width = sz.Width
	f.place(objs, sz.Width, true)
}

// rule is a line across with words in it: a day, "New".
type rule struct{ leading bool }

func (r rule) MinSize(objs []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(objs[1].MinSize().Width+40, objs[1].MinSize().Height+4)
}

func (r rule) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	left, txt, right := objs[0], objs[1], objs[2]
	tw, th := txt.MinSize().Width, txt.MinSize().Height
	y := sz.Height / 2
	if r.leading {
		left.Hide()
		txt.Move(fyne.NewPos(0, (sz.Height-th)/2))
		txt.Resize(fyne.NewSize(tw, th))
		right.Move(fyne.NewPos(tw+12, y))
		right.Resize(fyne.NewSize(sz.Width-tw-12, 1))
		return
	}
	side := (sz.Width - tw - 24) / 2
	left.Move(fyne.NewPos(0, y))
	left.Resize(fyne.NewSize(side, 1))
	txt.Move(fyne.NewPos(side+12, (sz.Height-th)/2))
	txt.Resize(fyne.NewSize(tw, th))
	right.Move(fyne.NewPos(side+24+tw, y))
	right.Resize(fyne.NewSize(side, 1))
}

func newRule(words string, c, lineC fyne.ThemeColorName, leading bool) fyne.CanvasObject {
	return container.New(rule{leading}, rect(lineC, 0), text(words, c, sCaption, true), rect(lineC, 0))
}

// padded puts space around its content: top, right, bottom, left.
type padded struct{ t, r, b, l float32 }

func (p padded) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var m fyne.Size
	for _, o := range objs {
		m = m.Max(o.MinSize())
	}
	return m.Add(fyne.NewSize(p.l+p.r, p.t+p.b))
}

func (p padded) Layout(objs []fyne.CanvasObject, sz fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(p.l, p.t))
		o.Resize(fyne.NewSize(sz.Width-p.l-p.r, sz.Height-p.t-p.b))
	}
}

func pad(t, r, b, l float32, o fyne.CanvasObject) *fyne.Container {
	return container.New(padded{t, r, b, l}, o)
}
