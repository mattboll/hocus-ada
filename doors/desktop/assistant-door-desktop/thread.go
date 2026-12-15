package main

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	desk "github.com/mattboll/hocus-ada/doors/desktop"
	"github.com/mattboll/hocus-ada/internal/door"
)

// renderMain draws the right side: a thread or "To validate". reset opens it anew (scrolled to
// the first unread message, or to the bottom); otherwise the scroll keeps its place, or follows
// the bottom when it was there. A target (the first unread message, earlier messages, a decision
// to see) holds the scroll only until the person scrolls, sends, or a message arrives.
func (u *ui) renderMain(reset bool) {
	if reset {
		u.target, u.follow = u.newFrom, u.newFrom == ""
	}
	header := u.header()
	var body []fyne.CanvasObject
	anchors := map[string]fyne.CanvasObject{}
	if u.validating {
		body = u.validateView()
	} else {
		body = u.messages(anchors)
	}
	u.anchors = anchors
	u.thread.Objects = body
	var top []fyne.CanvasObject
	top = append(top, header, rectH(cLine, 1))
	if b := u.banner(); b != nil {
		top = append(top, b)
	}
	var bottom fyne.CanvasObject
	switch {
	case u.validating:
	case u.threads[u.current].Archived:
		bottom = pad(10, 20, 16, 20, text(tr("This thread is put away: read only."), cText3, sMeta, false))
	default:
		bottom = u.composer.box
	}
	center := fyne.CanvasObject(u.scroll)
	if len(body) == 0 {
		center = u.empty()
	}
	u.main.Objects = []fyne.CanvasObject{rect(theme.ColorNameBackground, 0), container.NewBorder(container.NewVBox(top...), bottom, nil, nil, center)}
	u.main.Refresh()
	u.thread.Refresh()
	u.settle()
}

// settle puts the scroll where it should be once the messages know their heights.
func (u *ui) settle() {
	u.scroll.Refresh()
	view, content := u.scroll.Size().Height, u.scroll.Content.MinSize().Height
	maxY := max(0, content-view)
	switch {
	case u.target != "":
		if o, ok := u.anchors[u.target]; ok {
			u.scroll.ScrollToOffset(fyne.NewPos(0, min(maxY, max(0, o.Position().Y-8))))
		}
	case u.follow:
		u.scroll.ScrollToOffset(fyne.NewPos(0, maxY))
	}
}

func (u *ui) atBottom() bool {
	return u.scroll.Offset.Y >= u.scroll.Content.Size().Height-u.scroll.Size().Height-30
}

func rectH(c fyne.ThemeColorName, h float32) fyne.CanvasObject {
	r := rect(c, 0)
	r.SetMinSize(fyne.NewSize(1, h))
	return r
}

func (u *ui) header() fyne.CanvasObject {
	var left []fyne.CanvasObject
	var right fyne.CanvasObject
	if u.validating {
		d := u.decisions("")
		threads := map[string]bool{}
		for _, it := range d {
			threads[it.Thread] = true
		}
		sub := tr("Nothing waits for you.")
		switch {
		case len(d) == 1:
			sub = tr("1 decision")
		case len(d) > 1:
			sub = tr("%d decisions, in %d threads", len(d), len(threads))
		}
		left = append(left, text(tr("To validate"), theme.ColorNameForeground, sTitle, true), text(sub, cText3, sMeta, false))
	} else {
		left = append(left, text(u.title(u.current), theme.ColorNameForeground, sTitle, true))
		if items := u.items[u.current]; len(items) > 0 {
			left = append(left, text(tr("since %s", date(items[0].When, time.Now())), cText3, sMeta, false))
		}
		var more *button
		more = newButton(ghost, "", "dots", func() { u.threadMenu(more) })
		more.square = 34
		right = container.NewCenter(more)
	}
	row := container.NewBorder(nil, nil, container.NewHBox(left...), right)
	return container.New(fixedHeight(60), pad(0, 20, 0, 20, row))
}

func (u *ui) renderHeader() { u.renderMain(false) }

func (u *ui) threadMenu(at fyne.CanvasObject) {
	name := u.current
	items := []*fyne.MenuItem{
		fyne.NewMenuItem(tr("Rename…"), func() { u.rename(name) }),
		fyne.NewMenuItem(tr("Mark as read"), func() { u.seen() }),
	}
	if name != door.General && !u.threads[name].Archived {
		items = append(items, fyne.NewMenuItem(tr("Put away"), func() { u.putAway(name) }))
	}
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(at).Add(fyne.NewPos(0, at.Size().Height))
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("", items...), u.w.Canvas(), pos)
}

// banner says the door does not answer: reconnecting, then not reachable with the command.
func (u *ui) banner() fyne.CanvasObject {
	switch u.state() {
	case "reconnecting":
		return container.NewStack(rect(cAmberSoft, 0), pad(9, 14, 9, 14, container.NewHBox(dot(cAmber, 7),
			text(tr("Reconnecting… her messages will come when she is back"), cAmberText, sMeta, true))))
	case "lost":
		cmd := canvas.NewText("systemctl --user restart assistant-doors", col(theme.ColorNameForeground))
		cmd.TextStyle.Monospace, cmd.TextSize = true, 12
		return container.NewStack(rect(cAmberSoft, 0), pad(10, 14, 10, 14, container.NewVBox(
			para(seg(tr("I am not reachable. My doors' service is not running; it usually restarts by itself, else in a terminal:"), cAmberText, sMeta, true, false)),
			container.NewHBox(container.NewStack(rect(cSidebar, 6), pad(6, 10, 6, 10, cmd))))))
	}
	return nil
}

// empty is a thread without a message: her square and what a thread is for.
func (u *ui) empty() fyne.CanvasObject {
	if u.validating {
		return container.NewCenter(text(tr("Nothing waits for you."), cText2, theme.SizeNameText, false))
	}
	say := tr("Tell me what it is about. I keep this thread for that topic and write to you here when I have news.")
	if u.current == door.General {
		say = tr("I write to you here. One thread per topic: open one with +, or let me do it when something comes up.")
	}
	words := widget.NewRichText(seg(say, cText2, theme.SizeNameText, false, false))
	words.Wrapping = fyne.TextWrapWord
	for _, s := range words.Segments {
		s.(*widget.TextSegment).Style.Alignment = fyne.TextAlignCenter
	}
	head := text(tr("Nothing here yet"), theme.ColorNameForeground, sHead, true)
	return container.NewCenter(container.New(&capped{max: 380}, container.NewVBox(
		container.NewCenter(avatar(44, 12)), container.NewCenter(head), words)))
}

// messages are the thread's items, with the day rules, the "New" rule, the messages being sent
// and her dots while she answers.
func (u *ui) messages(anchors map[string]fyne.CanvasObject) []fyne.CanvasObject {
	items := u.items[u.current]
	var out []fyne.CanvasObject
	start := 0
	if len(items) > u.limit {
		start = len(items) - u.limit
		more := newButton(ghost, tr("Earlier messages"), "", func() { u.limit += 300; u.target = items[start].ID; u.renderMain(false) })
		out = append(out, container.NewCenter(more))
	}
	now := time.Now()
	var prev *desk.Item
	for i := start; i < len(items); i++ {
		it := items[i]
		if prev == nil || !sameDay(prev.When.Local(), it.When.Local()) {
			out = append(out, newRule(dayName(it.When, now), cText3, cLine, false))
		}
		// Where the conversation moves from one door to another (#1).
		if prev != nil && sameDay(prev.When.Local(), it.When.Local()) && placeOf(*prev) != placeOf(it) {
			out = append(out, newRule(continued(placeOf(it)), cText3, cLine, false))
		}
		if it.ID == u.newFrom {
			r := newRule(tr("New"), cAccentText, cAccentLine, true)
			out = append(out, r)
			anchors[it.ID] = r
		}
		var o fyne.CanvasObject
		if it.From == desk.You {
			o = u.yours(it.Text, it.Files, it.ReplyTo, hour(it.When)+where(it), nil, it.Copy)
		} else {
			grouped := prev != nil && prev.From == desk.Her && prev.Label == "" && it.Label == "" &&
				it.When.Sub(prev.When) < 5*time.Minute && it.ID != u.newFrom && placeOf(*prev) == placeOf(it)
			o = u.hers(it, grouped)
		}
		if _, ok := anchors[it.ID]; !ok {
			anchors[it.ID] = o
		}
		out = append(out, o)
		prev = &items[i]
	}
	for _, m := range u.sending {
		if m.thread == u.current {
			out = append(out, u.yours(m.text, m.files, m.replyTo, "", m, false))
		}
	}
	if _, ok := u.busy[u.current]; ok {
		dots := container.NewHBox(dotA(1), dotA(0.7), dotA(0.4))
		out = append(out, container.NewHBox(avatar(28, 8), container.NewStack(rect(cRaised, 12), pad(11, 14, 11, 14, dots))))
	}
	return out
}

func dotA(a float64) fyne.CanvasObject {
	d := canvas.NewCircle(alpha(nrgba(col(cText2)), a))
	return box(6, 6, box(6, 6), d)
}

// hers is one of her messages: her square, her name and the hour, the first line in bold, the
// rest in full, its buttons; outside content in its amber frame. Text only: nothing in it is
// fetched or opened.
func (u *ui) hers(it desk.Item, grouped bool) fyne.CanvasObject {
	outside := it.Label != ""
	var parts []fyne.CanvasObject
	if !grouped {
		var meta *widget.RichText
		if outside {
			meta = line(seg(it.Label, cAmberText, sCaption, true, true), seg(" · "+hour(it.When)+where(it), cText3, sCaption, false, false))
		} else {
			meta = line(seg(tr("Assistant"), theme.ColorNameForeground, sCaption, true, true), seg(" · "+hour(it.When)+where(it), cText3, sCaption, false, false))
		}
		parts = append(parts, trimmed(meta))
	}
	var body []fyne.CanvasObject
	if s := shown(it); s != "" {
		body = append(body, label(s, false))
	}
	if len(it.Files) > 0 {
		body = append(body, chips(it.Files, nil))
	}
	var reply *button
	h := newHover(nil, func(on bool) {
		if reply != nil {
			if on {
				reply.Show()
			} else {
				reply.Hide()
			}
		}
	})
	if b := u.buttons(it, h); b != nil {
		body = append(body, pad(4, 0, 0, 0, b))
	}
	content := container.NewVBox(body...)
	if outside {
		frame := rect(cAmberSoft, 12)
		frame.StrokeColor, frame.StrokeWidth = col(cAmberLine), 1
		parts = append(parts, container.NewStack(frame, pad(12, 14, 12, 14, content)))
	} else {
		parts = append(parts, content)
	}
	var left fyne.CanvasObject = box(28, 28)
	switch {
	case grouped:
	case outside:
		left = box(28, 28, rect(cAmberSoft, 8), icon("globe", cAmberText, 15))
	default:
		left = avatar(28, 8)
	}
	msg := container.NewBorder(nil, nil, container.NewVBox(left, layout.NewSpacer()), nil, container.NewVBox(parts...))
	reply = newButton(floating, tr("Reply"), "reply", func() {
		r := it
		u.reply = &r
		u.composer.refresh()
		u.w.Canvas().Focus(u.composer.entry)
	})
	reply.height, reply.bold = 28, true
	reply.onHover = func(on bool) { h.touch(on) }
	reply.Hide()
	h.content = container.NewStack(msg, container.NewVBox(container.NewHBox(layout.NewSpacer(), reply)))
	h.ExtendBaseWidget(h)
	return container.New(&capped{max: 660}, h)
}

// shown is what a message of hers says: its text, which begins with its headline; the headline
// alone when there is no text. The headline is for the notification and the sidebar.
func shown(it desk.Item) string {
	if strings.TrimSpace(it.Text) != "" {
		return strings.TrimSpace(it.Text)
	}
	return strings.TrimSpace(it.Headline)
}

// buttons are a decision's buttons, or what was chosen once it was.
func (u *ui) buttons(it desk.Item, h *hover) fyne.CanvasObject {
	if len(it.Buttons) == 0 {
		return nil
	}
	if it.Chosen != "" {
		label := it.Chosen
		for _, b := range it.Buttons {
			if b.Choice == it.Chosen {
				label = b.Label
			}
		}
		who := tr("you, %s", hour(it.ChosenAt))
		if it.ChosenAt.IsZero() {
			who = strings.TrimSuffix(tr("you, %s", ""), ", ")
		}
		if it.ChosenIn != "" {
			who += ", " + place(it.ChosenIn)
		}
		return container.NewBorder(nil, nil, container.NewCenter(icon("check", cAccentText, 14)), nil, trimmed(line(seg(label, theme.ColorNameForeground, sMeta, true, true), seg(" · "+who, cText2, sMeta, false, false))))
	}
	if it.Ask == "" {
		return nil
	}
	hasPrimary := false
	for _, b := range it.Buttons {
		hasPrimary = hasPrimary || b.Style == "primary"
	}
	row := container.New(&flow{gap: 8})
	for i, b := range it.Buttons {
		kind := outline
		switch {
		case b.Style == "primary", !hasPrimary && i == 0 && b.Style != "danger":
			kind = primary
		case b.Style == "danger":
			kind = danger
		}
		choice := b.Choice
		btn := newButton(kind, b.Label, "", func() { u.click(it, choice) })
		btn.onHover = func(on bool) { h.touch(on) }
		row.Add(btn)
	}
	if !u.clickErr[it.ID] {
		return row
	}
	return container.NewVBox(row, text(tr("Not connected: your choice did not leave."), cDanger, sMeta, true))
}

// yours is a message of the person's: on the right, tinted with the accent, the hour under it;
// faded while the door has not carried it; outlined instead of tinted when written in another
// door (#1).
func (u *ui) yours(body string, files []string, replyTo, when string, m *mine, elsewhere bool) fyne.CanvasObject {
	var parts []fyne.CanvasObject
	if replyTo != "" {
		if r := u.find(replyTo); r != nil {
			parts = append(parts, trimmed(line(seg("↳ "+tr("In reply to ")+firstLine(*r), cText2, sCaption, false, false))))
		}
	}
	want := float32(0)
	if body != "" {
		parts = append(parts, label(body, false))
		for _, l := range strings.Split(body, "\n") {
			want = max(want, fyne.MeasureText(l, 14, fyne.TextStyle{}).Width)
		}
	}
	if len(files) > 0 {
		parts = append(parts, chips(files, nil))
		want = max(want, 220)
	}
	var foot fyne.CanvasObject
	switch {
	case m == nil:
		foot = text(when, cText2, sCaption, false)
	case m.failed:
		retry := newButton(ghost, tr("Try again"), "", func() { u.transmit(m); u.renderMain(false) })
		retry.height, retry.bold = 24, true
		foot = container.NewHBox(text(tr("Not sent"), cDanger, sCaption, true), retry)
		want = max(want, 200)
	default:
		foot = text(tr("Sending…"), cText3, sCaption, false)
	}
	parts = append(parts, container.NewHBox(layout.NewSpacer(), foot))
	bg := rect(cAccentSoft, 0)
	bg.TopLeftCornerRadius, bg.TopRightCornerRadius, bg.BottomLeftCornerRadius, bg.BottomRightCornerRadius = 12, 12, 12, 4
	if m != nil {
		bg.FillColor = alpha(nrgba(col(theme.ColorNamePrimary)), 0.07)
	}
	if elsewhere {
		bg.FillColor = color.Transparent
		bg.StrokeColor, bg.StrokeWidth = col(cAccentLine), 1
	}
	bubble := container.NewStack(bg, pad(9, 13, 8, 13, container.NewVBox(parts...)))
	return container.New(&capped{max: 520, want: want + 26 + 8, right: true}, bubble)
}

// placeOf is the door an item was said in: "" for the window itself.
func placeOf(it desk.Item) string {
	if it.Copy {
		return it.In
	}
	return ""
}

// place names a door the way a copy shows it: on Slack, in the terminal.
func place(door string) string {
	if door == "terminal" {
		return tr("in the terminal")
	}
	return tr("on %s", titled(door))
}

func titled(door string) string {
	if door == "" {
		return ""
	}
	return strings.ToUpper(door[:1]) + door[1:]
}

// where is what follows a copy's hour: " · on Slack".
func where(it desk.Item) string {
	if p := placeOf(it); p != "" {
		return " · " + place(p)
	}
	return ""
}

// continued is the rule where the conversation moves to another door, or back here.
func continued(door string) string {
	switch door {
	case "":
		return tr("Continued here")
	case "terminal":
		return tr("Continued in the terminal")
	}
	return tr("Continued on %s", titled(door))
}

func (u *ui) find(id string) *desk.Item {
	for _, items := range u.items {
		for i := range items {
			if items[i].ID == id {
				return &items[i]
			}
		}
	}
	return nil
}

func baseName(p string) string { return filepath.Base(p) }

// chips are files, each with its name and size; remove, when given, takes one away.
func chips(files []string, remove func(int)) fyne.CanvasObject {
	row := container.New(&flow{gap: 8})
	for i, f := range files {
		parts := []fyne.CanvasObject{icon("file", cText2, 14), text(baseName(f), theme.ColorNameForeground, sMeta, false)}
		if st, err := os.Stat(f); err == nil && remove != nil {
			parts = append(parts, text(sizeOf(st.Size()), cText3, sMeta, false))
		}
		if remove != nil {
			i := i
			x := newButton(ghost, "", "close", func() { remove(i) })
			x.square = 22
			parts = append(parts, x)
		}
		row.Add(container.NewStack(rect(cRaised, 8), pad(6, 8, 6, 10, container.NewHBox(parts...))))
	}
	return row
}

func sizeOf(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f Mo", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d Ko", n>>10)
	}
	return fmt.Sprintf("%d o", n)
}

// validateView is every decision waiting, oldest first, then those taken today.
func (u *ui) validateView() []fyne.CanvasObject {
	var out []fyne.CanvasObject
	now := time.Now()
	for _, it := range u.decisions("") {
		meta := []widget.RichTextSegment{seg(u.title(it.Thread), cText2, sCaption, true, true),
			seg(" · "+when(it.When, now), cText3, sCaption, false, it.Label != "")}
		if it.Label != "" {
			meta = append(meta, seg(" · "+it.Label, cAmberText, sCaption, false, false))
		}
		th := it.Thread
		id := it.ID
		see := newButton(ghost, tr("See in the thread"), "", func() { u.open(th); u.target = id; u.settle() })
		see.height = 30
		b := u.buttons(it, newHover(nil, func(bool) {}))
		row := container.NewBorder(nil, nil, nil, container.NewVBox(see), b)
		card := container.NewVBox(trimmed(line(meta...)),
			para(seg(firstLine(it), theme.ColorNameForeground, theme.SizeNameText, true, false)), pad(6, 0, 0, 0, row))
		out = append(out, container.New(&capped{max: 720}, container.NewStack(rect(cRaised, 10), pad(12, 14, 12, 14, card))))
	}
	for _, items := range u.items {
		for _, it := range items {
			if it.Chosen == "" || !sameDay(it.ChosenAt.Local(), now) {
				continue
			}
			chosen := it.Chosen
			for _, b := range it.Buttons {
				if b.Choice == it.Chosen {
					chosen = b.Label
				}
			}
			out = append(out, container.NewBorder(nil, nil, container.NewVBox(icon("check", cAccentText, 14)), nil,
				para(seg(tr("Decided today: "), cText3, sMeta, false, true),
					seg(tr("%s to “%s” · %s", chosen, firstLine(it), tr("you, %s", hour(it.ChosenAt))), cText2, sMeta, false, false))))
		}
	}
	return out
}

func (u *ui) newThread() {
	title := widget.NewEntry()
	d := dialog.NewForm(tr("New thread"), tr("Open"), tr("Cancel"), []*widget.FormItem{widget.NewFormItem(tr("Title"), title)},
		func(ok bool) {
			if t := strings.TrimSpace(title.Text); ok && t != "" {
				u.composer.opening = t
				u.sendLine(desk.FromWindow{Type: desk.Rework, Action: "created", Title: t})
			}
		}, u.w)
	d.Resize(fyne.NewSize(380, 160))
	d.Show()
	u.w.Canvas().Focus(title)
}

func (u *ui) rename(name string) {
	title := widget.NewEntry()
	title.SetText(u.title(name))
	d := dialog.NewForm(tr("Rename the thread"), tr("Rename…"), tr("Cancel"), []*widget.FormItem{widget.NewFormItem(tr("Title"), title)},
		func(ok bool) {
			if t := strings.TrimSpace(title.Text); ok && t != "" {
				u.sendLine(desk.FromWindow{Type: desk.Rework, Action: "renamed", Thread: name, Title: t})
			}
		}, u.w)
	d.Resize(fyne.NewSize(380, 160))
	d.Show()
}

func (u *ui) putAway(name string) {
	dialog.ShowConfirm(tr("Put away"), tr("Put this thread away?")+"\n"+u.title(name), func(ok bool) {
		if ok {
			u.sendLine(desk.FromWindow{Type: desk.Rework, Action: "archived", Thread: name})
		}
	}, u.w)
}

// when is a decision's time: the hour today, else the day and the hour.
func when(t, now time.Time) string {
	if sameDay(t.Local(), now.Local()) {
		return hour(t)
	}
	return rowTime(t, now) + " " + hour(t)
}
