package ui

import (
	"image/color"
	"math"

	"gioui.org/widget/material"

	"cbzread/internal/theme"
)

// colors has one for each purpose.
type colors struct {
	bg, panel, hover, title, text, dim color.NRGBA
	accent, accentHover, onAccent      color.NRGBA
}

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

var (
	darkColors = colors{
		bg: rgb(0x18181b), panel: rgb(0x27272a), hover: rgb(0x37373d), title: rgb(0xffffff), text: rgb(0xe4e4e7), dim: rgb(0xa1a1aa),
		accent: rgb(0xf59e0b), accentHover: rgb(0xfbbf24), onAccent: rgb(0x18181b),
	}
	lightColors = colors{
		bg: rgb(0xfafafa), panel: rgb(0xe9e9ec), hover: rgb(0xd4d4d8), title: rgb(0x09090b), text: rgb(0x27272a), dim: rgb(0x5b5b64),
		accent: rgb(0xb45309), accentHover: rgb(0x92400e), onAccent: rgb(0xffffff),
	}
)

// These are the colors in use.
var (
	colBg, colPanel, colHover, colTitle, colText, colDim color.NRGBA
	colAccent, colAccentHover, colOnAccent, colSelection color.NRGBA
	colActive                                            color.NRGBA // a button for what is being shown
)

func (c colors) use(th *material.Theme) {
	colBg, colPanel, colHover, colTitle, colText, colDim = c.bg, c.panel, c.hover, c.title, c.text, c.dim
	colAccent, colAccentHover, colOnAccent, colSelection = c.accent, c.accentHover, c.onAccent, c.accent
	colSelection.A = 0x60
	// The text on it must stay readable.
	for part := 0.35; part > 0; part -= 0.05 {
		if colActive = mix(c.panel, c.accent, part); contrast(c.text, colActive) >= 4.5 {
			break
		}
	}
	th.Palette = material.Palette{Bg: c.bg, Fg: c.text, ContrastBg: c.accent, ContrastFg: c.onAccent}
}

// fromScheme chooses from the colors of a scheme, in the way that its guidelines
// describe them. Some schemes have too little contrast for text; that is raised.
func fromScheme(p theme.Palette) colors {
	base := func(i int) color.NRGBA {
		return color.NRGBA{R: p.Colors[i][0], G: p.Colors[i][1], B: p.Colors[i][2], A: 0xff}
	}
	black, white := rgb(0), rgb(0xffffff)
	better := func(on, a, b color.NRGBA) color.NRGBA {
		if contrast(on, a) >= contrast(on, b) {
			return a
		}
		return b
	}
	c := colors{bg: base(0), panel: base(1), hover: base(2)}
	far := better(c.bg, black, white)
	c.text = readable(base(5), c.bg, far, 7)
	c.title = c.text
	c.dim = readable(readable(base(4), c.bg, c.text, 4.5), c.hover, far, 4.5)
	c.accent = readable(base(13), c.bg, c.text, 3)
	c.accentHover = mix(c.accent, c.text, 0.25)
	if c.onAccent = better(c.accent, c.bg, c.text); contrast(c.accent, c.onAccent) < 4.5 {
		c.onAccent = better(c.accent, black, white)
	}
	return c
}

// readable moves c towards another color until it stands out enough on bg.
func readable(c, bg, towards color.NRGBA, enough float64) color.NRGBA {
	for step := 0; step <= 10; step++ {
		if m := mix(c, towards, float64(step)/10); contrast(m, bg) >= enough {
			return m
		}
	}
	return towards
}

func mix(a, b color.NRGBA, part float64) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(math.Round(float64(x)*(1-part) + float64(y)*part)) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 0xff}
}

// contrast is the ratio that WCAG defines, from 1 to 21.
func contrast(a, b color.NRGBA) float64 {
	light := func(c color.NRGBA) float64 {
		part := func(v uint8) float64 {
			if x := float64(v) / 255; x <= 0.04045 {
				return x / 12.92
			} else {
				return math.Pow((x+0.055)/1.055, 2.4)
			}
		}
		return 0.2126*part(c.R) + 0.7152*part(c.G) + 0.0722*part(c.B) + 0.05
	}
	x, y := light(a), light(b)
	return max(x, y) / min(x, y)
}

// Schemes are the color schemes to choose from. Any may be nil.
type Schemes struct {
	Tinty  *theme.Palette // what tinty applied last
	Config *theme.Palette // the one named in the config file
	Chosen *theme.Palette // the one that the user chose in the program

	name string // what the config file calls its theme
}

// colors returns those of a theme. What is not available looks as by default.
func (s Schemes) colors(name string) colors {
	switch {
	case name == "light":
		return lightColors
	case name == "tinty" && s.Tinty != nil:
		return fromScheme(*s.Tinty)
	case name == "" || name == "default" || name == "tinty":
	case name == s.name && s.Config != nil:
		return fromScheme(*s.Config)
	case s.Chosen != nil:
		return fromScheme(*s.Chosen)
	}
	return darkColors
}
