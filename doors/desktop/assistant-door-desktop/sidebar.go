package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"

	desk "github.com/mattboll/hocus-ada/doors/desktop"
	"github.com/mattboll/hocus-ada/internal/door"
)

// avatar is her square: her initial on the accent's tint.
func avatar(px, radius float32) fyne.CanvasObject {
	name := []rune(tr("Assistant"))
	t := text(string(name[0]), cAccentText, theme.SizeNameText, true)
	t.TextSize = px * 0.46
	return box(px, px, rect(cAccentSoft, radius), t)
}

func dot(c fyne.ThemeColorName, px float32) fyne.CanvasObject {
	d := canvas.NewCircle(col(c))
	return box(px, px, box(px, px), d)
}

func badge(n int, fill, fg fyne.ThemeColorName) fyne.CanvasObject {
	s := fmt.Sprint(n)
	t := text(s, fg, sCaption, true)
	t.TextSize = 11
	w := max(18, t.MinSize().Width+10)
	return box(w, 18, rect(fill, 9), t)
}

// order is the threads shown: General first, then by their last message, newest first.
func (u *ui) order(archived bool) []string {
	var names []string
	for name, t := range u.threads {
		if t.Archived == archived && (archived || name != door.General) {
			names = append(names, name)
		}
	}
	last := func(n string) time.Time {
		if items := u.items[n]; len(items) > 0 {
			return items[len(items)-1].When
		}
		return time.Time{}
	}
	slices.SortFunc(names, func(a, b string) int {
		if c := last(b).Compare(last(a)); c != 0 {
			return c
		}
		return strings.Compare(u.threads[a].Title, u.threads[b].Title)
	})
	if !archived {
		names = append([]string{door.General}, names...)
	}
	return names
}

func (u *ui) title(name string) string {
	if t, ok := u.threads[name]; ok && t.Title != "" {
		return t.Title
	}
	return name
}

func firstLine(it desk.Item) string {
	s := it.Headline
	if s == "" {
		s, _, _ = strings.Cut(strings.TrimSpace(it.Text), "\n")
	}
	if s == "" && len(it.Files) > 0 {
		s = tr("File: ") + baseName(it.Files[0])
	}
	return s
}

func (u *ui) renderSidebar() {
	// Her header: her square, her name, how she is reached; + opens a thread.
	status, dotC := tr("connected"), fyne.ThemeColorName(theme.ColorNamePrimary)
	switch u.state() {
	case "reconnecting", "starting":
		status, dotC = tr("reconnecting…"), cAmber
	case "lost":
		status, dotC = tr("not reachable"), cText3
	}
	plus := newButton(outline, "", "plus", u.newThread)
	plus.square = 34
	who := container.NewVBox(text(tr("Assistant"), theme.ColorNameForeground, sHead, true),
		container.NewHBox(dot(dotC, 7), text(status, cText2, sCaption, false)))
	head := pad(16, 14, 12, 14, container.NewBorder(nil, nil, container.NewHBox(avatar(32, 9), who), container.NewCenter(plus)))

	top := container.NewVBox(head)
	if n := len(u.decisions("")); n > 0 {
		row := container.NewBorder(nil, nil, container.NewHBox(icon("clock", cAmberText, 16), text(tr("To validate"), cAmberText, theme.SizeNameText, true)),
			container.NewCenter(badge(n, cAmber, theme.ColorNameForegroundOnPrimary)))
		v := newArea(pad(10, 12, 10, 12, row), cAmberSoft, u.openValidate)
		v.stroke = cAmberLine
		v.selected = false
		top.Add(pad(4, 10, 10, 10, v))
	}
	caps := text(strings.ToUpper(tr("Threads")), cText3, sCaption, true)
	caps.TextSize = 11
	top.Add(pad(6, 14, 6, 14, caps))

	rows := container.NewVBox()
	for _, name := range u.order(false) {
		rows.Add(u.row(name))
	}
	put := u.order(true)
	if len(put) > 0 && u.archived {
		for _, name := range put {
			rows.Add(u.row(name))
		}
	}
	var bottom fyne.CanvasObject
	if len(put) > 0 {
		draw := "chev"
		if u.archived {
			draw = "down"
		}
		b := newButton(ghost, tr("Put away (%d)", len(put)), draw, func() { u.archived = !u.archived; u.renderSidebar() })
		b.bold = true
		bottom = pad(8, 8, 8, 8, container.NewHBox(b))
	}
	bg := rect(cSidebar, 0)
	u.sidebar.Objects = []fyne.CanvasObject{bg, container.NewBorder(top, bottom, nil, nil, container.NewVScroll(pad(0, 8, 0, 8, rows)))}
	u.sidebar.Refresh()
}

// row is a thread in the sidebar: its title, its last time, its last message, what waits.
func (u *ui) row(name string) fyne.CanvasObject {
	items := u.items[name]
	n := u.unread(name)
	decision := len(u.decisions(name)) > 0
	selected := name == u.current && !u.validating
	timeC := fyne.ThemeColorName(cText3)
	when, preview := "", ""
	if len(items) > 0 {
		last := items[len(items)-1]
		when, preview = rowTime(last.When, time.Now()), firstLine(last)
		if last.From == desk.You {
			preview = tr("You: ") + preview
		}
	}
	if n > 0 {
		timeC = cAccentText
	}
	title := line(seg(u.title(name), theme.ColorNameForeground, theme.SizeNameText, n > 0 || decision || selected, false))
	t := text(when, timeC, sCaption, n > 0)
	top := container.NewBorder(nil, nil, nil, container.NewCenter(t), trimmed(title))
	previewC := fyne.ThemeColorName(cText2)
	if n > 0 || decision {
		previewC = theme.ColorNameForeground
	}
	var marks []fyne.CanvasObject
	if decision {
		marks = append(marks, dot(cAmber, 8))
	}
	if n > 0 {
		marks = append(marks, badge(n, theme.ColorNamePrimary, theme.ColorNameForegroundOnPrimary))
	}
	var lines fyne.CanvasObject = top
	if preview != "" {
		p := trimmed(line(seg(preview, previewC, sMeta, false, false)))
		lines = container.NewVBox(top, container.NewBorder(nil, nil, nil, container.NewHBox(marks...), p))
	} else if len(marks) > 0 {
		lines = container.NewBorder(nil, nil, nil, container.NewHBox(marks...), top)
	}
	a := newArea(pad(7, 10, 7, 10, lines), "", func() { u.open(name) })
	a.selected = selected
	return pad(1, 0, 1, 0, a)
}

func (u *ui) openValidate() {
	u.keepDraft()
	u.validating, u.current = true, ""
	u.renderSidebar()
	u.renderMain(true)
	u.composer.refresh()
}

// spacer keeps a place of a given height.
func spacer(h float32) fyne.CanvasObject {
	s := layout.NewSpacer()
	return box(1, h, s)
}
