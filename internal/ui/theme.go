package ui

import (
	"embed"
	"fmt"
	"image"
	"image/color"
	"sync"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

// Inter is under the SIL Open Font License; see fonts/OFL.txt.
//
//go:embed fonts/*.ttf
var fontFiles embed.FS

// inter has the weights of Inter that the interface uses. Fonts of the system are
// used for what is not in it, such as Japanese.
var inter = sync.OnceValue(func() []font.FontFace {
	var all []font.FontFace
	for _, weight := range []string{"Regular", "Medium", "SemiBold", "Bold"} {
		data, err := fontFiles.ReadFile("fonts/Inter-" + weight + ".ttf")
		if err != nil {
			panic(err)
		}
		faces, err := opentype.ParseCollection(data)
		if err != nil {
			panic(fmt.Errorf("the font Inter %s: %w", weight, err))
		}
		all = append(all, faces...)
		// Dark text on a light page looks thinner than the other way around, so there
		// each weight is replaced by the next one.
		for _, f := range faces {
			f.Font.Typeface = interOnLight
			switch weight {
			case "Regular":
				continue
			case "Medium":
				f.Font.Weight = font.Normal
			case "SemiBold":
				f.Font.Weight = font.Medium
				all = append(all, f)
				f.Font.Weight = font.SemiBold
			}
			all = append(all, f)
		}
	}
	return all
})

// interOnLight is what Inter is called for light pages.
const interOnLight = "Inter on light"

// newTheme returns what all windows of the program start with.
func newTheme() *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(inter()))
	th.Face = "Inter"
	return th
}

const (
	controlHeight = unit.Dp(36) // of buttons and fields
	mainHeight    = unit.Dp(40) // of the main button of a page
	iconSize      = unit.Dp(18)
	barPad        = unit.Dp(10) // above and below the buttons of a header
	barSide       = unit.Dp(20) // next to them; what they show starts at the margin
	coverRadius   = unit.Dp(4)
)

// headerHeight is how high the bar at the top of a page is.
func headerHeight(gtx layout.Context) int { return 2*gtx.Dp(barPad) + textDp(gtx, controlHeight) }

// pageMargin is the room on both sides of what a page shows. Everything starts there.
func pageMargin(gtx layout.Context) int {
	if gtx.Constraints.Max.X < gtx.Dp(620) {
		return gtx.Dp(16)
	}
	return gtx.Dp(32)
}

// barSides is the room next to the buttons of a header.
func barSides(gtx layout.Context) unit.Dp {
	if gtx.Constraints.Max.X < gtx.Dp(620) {
		return 4
	}
	return barSide
}

// barLine divides a header from the page.
func barLine(gtx layout.Context, height int) {
	fillRect(gtx, image.Rect(0, height-max(gtx.Dp(1), 1), gtx.Constraints.Max.X, height), colLine)
}

// isLight reports whether the page is light, with dark text.
func isLight() bool { return contrast(colBg, rgb(0)) > contrast(colBg, rgb(0xffffff)) }

// ring draws a line around r, for what the user points at or has selected.
func ring(gtx layout.Context, r image.Rectangle, radius, gap unit.Dp, c color.NRGBA) {
	width := gtx.Dp(2)
	out := gtx.Dp(gap) + width/2
	shape := corners(gtx, r.Inset(-out), radius+gap+1)
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(width)}.Op())
}

// coverEdge is a faint line inside a cover, so that it stands out from a page of
// the same color.
func coverEdge(gtx layout.Context, r image.Rectangle) {
	c := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1a}
	if isLight() {
		c = color.NRGBA{A: 0x1f}
	}
	outline(gtx, r, coverRadius, c)
}

// heading is the title of a part of a page.
func heading(th *material.Theme, s string) material.LabelStyle {
	l := material.Label(th, 14, s)
	l.Color, l.Font.Weight, l.MaxLines = colTitle, font.SemiBold, 1
	return l
}

// keycap shows a key. Without one, it takes no room.
func keycap(gtx layout.Context, th *material.Theme, name string, back, c color.NRGBA) layout.Dimensions {
	if name == "" {
		return layout.Dimensions{}
	}
	l := material.Label(th, 11, name)
	l.MaxLines, l.Font.Weight, l.Color = 1, font.Medium, c
	gtx.Constraints.Min = image.Point{}
	macro := op.Record(gtx.Ops)
	dims := l.Layout(gtx)
	call := macro.Stop()
	h := textDp(gtx, 20)
	size := image.Pt(max(dims.Size.X+gtx.Dp(10), h), h)
	fillShape(gtx, corners(gtx, image.Rectangle{Max: size}, 4).Op(gtx.Ops), back)
	defer op.Offset(size.Sub(dims.Size).Div(2)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

// segment is one of a few choices next to each other, of which one is active.
// Around all of them there is a background; see segments.
func segment(gtx layout.Context, th *material.Theme, r image.Rectangle, label string, active, hovered, selected bool) {
	c := colDim
	if active {
		fillShape(gtx, corners(gtx, r, 6).Op(gtx.Ops), colChosen)
	}
	if active || hovered {
		c = colTitle
	}
	if selected {
		ring(gtx, r.Inset(gtx.Dp(2)), 4, 0, colAccent)
	}
	l := material.Label(th, 13, label)
	l.MaxLines, l.Font.Weight, l.Color = 1, font.Medium, c
	gtx.Constraints = layout.Constraints{Max: r.Size()}
	macro := op.Record(gtx.Ops)
	dims := l.Layout(gtx)
	call := macro.Stop()
	defer op.Offset(center(dims.Size, r).Min).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

// segments divides the room for n segments, and draws what is behind them.
func segments(gtx layout.Context, r image.Rectangle, n int) []image.Rectangle {
	fillShape(gtx, corners(gtx, r, 8).Op(gtx.Ops), colWell)
	r = r.Inset(gtx.Dp(2))
	all := make([]image.Rectangle, n)
	for i := range all {
		all[i] = image.Rect(r.Min.X+r.Dx()*i/n, r.Min.Y, r.Min.X+r.Dx()*(i+1)/n, r.Max.Y)
	}
	return all
}

// floating draws the background of something that lies above the page, such as a
// menu: a soft shadow, a thin edge and the surface. It returns the surface's shape.
func floating(gtx layout.Context, r image.Rectangle, radius unit.Dp) clip.RRect {
	// Gio cannot blur, so the shadow is a pile of thin layers, each larger than
	// the one on top of it.
	const layers = 12
	strength := uint8(10)
	if isLight() {
		strength = 4 // On a light page, a shadow needs much less.
	}
	for i := unit.Dp(layers); i > 0; i-- {
		grow := gtx.Dp(2 * i)
		layer := r.Add(image.Pt(0, gtx.Dp(8))).Inset(-grow)
		fillShape(gtx, clip.UniformRRect(layer, gtx.Dp(radius)+grow).Op(gtx.Ops), color.NRGBA{A: strength})
	}
	fillShape(gtx, corners(gtx, r.Inset(-max(gtx.Dp(1), 1)), radius+1).Op(gtx.Ops), colChosen)
	shape := corners(gtx, r, radius)
	fillShape(gtx, shape.Op(gtx.Ops), colRaised)
	return shape
}
