package main

import (
	_ "embed"
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"github.com/rymdport/portal/settings"
)

// Manrope (SIL Open Font License, fonts/Manrope-OFL.txt).
var (
	//go:embed fonts/Manrope-Regular.ttf
	manropeRegular []byte
	//go:embed fonts/Manrope-Bold.ttf
	manropeBold []byte

	fontRegular = fyne.NewStaticResource("Manrope-Regular.ttf", manropeRegular)
	fontBold    = fyne.NewStaticResource("Manrope-Bold.ttf", manropeBold)
)

// fallback is the accent when the desktop gives none.
var fallback = color.NRGBA{R: 0x6C, G: 0xC2, B: 0x87, A: 0xFF}

// The window's own colour names, beside Fyne's.
const (
	cSidebar    fyne.ThemeColorName = "ada-sidebar"
	cText2      fyne.ThemeColorName = "ada-text2"
	cText3      fyne.ThemeColorName = "ada-text3"
	cAccentText fyne.ThemeColorName = "ada-accent-text" // the accent, readable as text
	cAccentSoft fyne.ThemeColorName = "ada-accent-soft" // the accent, as a tint
	cAccentLine fyne.ThemeColorName = "ada-accent-line"
	cAmber      fyne.ThemeColorName = "ada-amber"
	cAmberText  fyne.ThemeColorName = "ada-amber-text"
	cAmberSoft  fyne.ThemeColorName = "ada-amber-soft"
	cAmberLine  fyne.ThemeColorName = "ada-amber-line"
	cDanger     fyne.ThemeColorName = "ada-danger"
	cLine       fyne.ThemeColorName = "ada-line"    // a separator
	cRaised     fyne.ThemeColorName = "ada-raised"  // a card on the window
	cOutline    fyne.ThemeColorName = "ada-outline" // an outlined control's border
	cFloat      fyne.ThemeColorName = "ada-float"   // something floating over the thread
)

// The window's own text sizes.
const (
	sCaption fyne.ThemeSizeName = "ada-caption" // 12: meta, times
	sMeta    fyne.ThemeSizeName = "ada-meta"    // 12.5: previews, hints
	sHead    fyne.ThemeSizeName = "ada-head"    // 15: her name, a card's title
	sTitle   fyne.ThemeSizeName = "ada-title"   // 17: a thread's title
)

type palette struct {
	bg, sidebar, float, fg, text2, text3, amber, amberText, danger, ink color.NRGBA
}

var (
	dark = palette{bg: hex(0x141926), sidebar: hex(0x0E121B), float: hex(0x1C2232), fg: hex(0xEEF1F6), text2: hex(0xA9B2C2),
		text3: hex(0x8C96A8), amber: hex(0xE8A13A), amberText: hex(0xF5C46E), danger: hex(0xF0837C), ink: hex(0xFFFFFF)}
	light = palette{bg: hex(0xFFFFFF), sidebar: hex(0xF3F5F8), float: hex(0xFFFFFF), fg: hex(0x1A1F2B), text2: hex(0x4B5565),
		text3: hex(0x5B6576), amber: hex(0xD97706), amberText: hex(0x92400E), danger: hex(0xC0362C), ink: hex(0x101828)}
)

// adaTheme is the window's look: dark by default, light when the desktop asks, the accent the
// desktop gives (docs/desktop.md § 6).
type adaTheme struct{ accent color.NRGBA }

func (t *adaTheme) palette(v fyne.ThemeVariant) (palette, bool) {
	if v == theme.VariantLight {
		return light, false
	}
	return dark, true
}

func (t *adaTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	p, isDark := t.palette(v)
	ink := func(a float64) color.NRGBA { return alpha(p.ink, a) }
	switch n {
	case theme.ColorNameBackground:
		return p.bg
	case theme.ColorNameForeground:
		return p.fg
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		if n == theme.ColorNameHyperlink {
			return t.accentText(isDark)
		}
		return t.accent
	case theme.ColorNameForegroundOnPrimary:
		return onAccent(t.accent)
	case theme.ColorNameFocus:
		return alpha(t.accent, 0.45)
	case theme.ColorNameSelection:
		return alpha(t.accent, 0.30)
	case theme.ColorNameHover:
		return ink(0.06)
	case theme.ColorNamePressed:
		return ink(0.10)
	case theme.ColorNameButton:
		return ink(0.08)
	case theme.ColorNameDisabledButton:
		return ink(0.05)
	case theme.ColorNameDisabled, theme.ColorNamePlaceHolder, cText3:
		return p.text3
	case theme.ColorNameInputBackground, theme.ColorNameHeaderBackground, cSidebar:
		return p.sidebar
	case theme.ColorNameInputBorder:
		return ink(0.12)
	case theme.ColorNameSeparator, cLine:
		return ink(0.07)
	case theme.ColorNameScrollBar:
		return ink(0.22)
	case theme.ColorNameScrollBarBackground:
		return color.Transparent
	case theme.ColorNameShadow:
		if isDark {
			return color.NRGBA{A: 0x70}
		}
		return color.NRGBA{A: 0x26}
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground, cFloat:
		return p.float
	case theme.ColorNameError, cDanger:
		return p.danger
	case theme.ColorNameWarning, cAmber:
		return p.amber
	case theme.ColorNameSuccess:
		return fallback
	case cText2:
		return p.text2
	case cAccentText:
		return t.accentText(isDark)
	case cAccentSoft:
		return alpha(t.accent, 0.16)
	case cAccentLine:
		return alpha(t.accent, 0.55)
	case cAmberText:
		return p.amberText
	case cAmberSoft:
		if isDark {
			return alpha(p.amber, 0.07)
		}
		return alpha(p.amber, 0.10)
	case cAmberLine:
		return alpha(p.amber, 0.32)
	case cRaised:
		return ink(0.04)
	case cOutline:
		return ink(0.18)
	}
	return theme.DefaultTheme().Color(n, v)
}

// accentText is the accent where it is text: lighter on dark, darker on light, to stay readable.
func (t *adaTheme) accentText(isDark bool) color.NRGBA {
	if isDark {
		return mix(t.accent, hex(0xFFFFFF), 0.2)
	}
	return mix(t.accent, hex(0x000000), 0.45)
}

func (t *adaTheme) Font(s fyne.TextStyle) fyne.Resource {
	switch {
	case s.Monospace, s.Symbol:
		return theme.DefaultTheme().Font(s)
	case s.Bold:
		return fontBold
	}
	return fontRegular
}

func (t *adaTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }

func (t *adaTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameText:
		return 14
	case theme.SizeNameCaptionText, sCaption:
		return 12
	case sMeta:
		return 12.5
	case sHead, theme.SizeNameSubHeadingText:
		return 15
	case sTitle, theme.SizeNameHeadingText:
		return 17
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNameLineSpacing:
		return 5
	}
	return theme.DefaultTheme().Size(n)
}

// bare is the theme of the composer's field: its frame is drawn around it, not by it. The
// field's border keeps its width, unseen: Fyne draws the text cursor that wide.
type bare struct{ fyne.Theme }

func (t bare) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if n == theme.ColorNameInputBackground || n == theme.ColorNameInputBorder {
		return color.Transparent
	}
	return t.Theme.Color(n, v)
}

// readAccent is the desktop's accent, from the portal its settings are read through; false when
// it gives none.
func readAccent() (color.NRGBA, bool) {
	v, err := settings.ReadOne("org.freedesktop.appearance", "accent-color")
	if err != nil {
		return fallback, false
	}
	return parseAccent(v)
}

// parseAccent reads the portal's accent-color: three numbers from 0 to 1; out of that, it is not set.
func parseAccent(v any) (color.NRGBA, bool) {
	var f []float64
	switch x := v.(type) {
	case []float64:
		f = x
	case []any:
		for _, e := range x {
			n, ok := e.(float64)
			if !ok {
				return fallback, false
			}
			f = append(f, n)
		}
	}
	if len(f) < 3 {
		return fallback, false
	}
	var c [3]uint8
	for i := range c {
		if f[i] < 0 || f[i] > 1 || math.IsNaN(f[i]) {
			return fallback, false
		}
		c[i] = uint8(math.Round(f[i] * 255))
	}
	return color.NRGBA{R: c[0], G: c[1], B: c[2], A: 0xFF}, true
}

// watchAccent calls changed with the desktop's accent each time it changes; it returns at once.
func watchAccent(changed func(color.NRGBA)) {
	go settings.OnSignalSettingChanged(func(c settings.Changed) {
		if c.Namespace == "org.freedesktop.appearance" && c.Key == "accent-color" {
			a, _ := parseAccent(c.Value)
			changed(a)
		}
	})
}

func hex(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF}
}

func alpha(c color.NRGBA, a float64) color.NRGBA {
	c.A = uint8(math.Round(a * 255))
	return c
}

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(math.Round(float64(x)*(1-t) + float64(y)*t)) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 0xFF}
}

// onAccent is the text on the accent: dark on a light accent, white on a dark one.
func onAccent(c color.NRGBA) color.NRGBA {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	if 0.2126*lin(c.R)+0.7152*lin(c.G)+0.0722*lin(c.B) > 0.3 {
		return hex(0x0B1020)
	}
	return hex(0xFFFFFF)
}
