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
	"gioui.org/op/clip"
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
	}
	return all
})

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
)

// headerHeight is how high the bar at the top of a page is.
func headerHeight(gtx layout.Context) int { return 2*gtx.Dp(barPad) + textDp(gtx, controlHeight) }

// floating draws the background of something that lies above the page, such as a
// menu: a soft shadow, a thin edge and the surface. It returns the surface's shape.
func floating(gtx layout.Context, r image.Rectangle, radius unit.Dp) clip.RRect {
	// Gio cannot blur, so the shadow is a pile of thin layers, each larger than
	// the one on top of it.
	const layers = 12
	strength := uint8(10)
	if contrast(colBg, rgb(0)) > contrast(colBg, rgb(0xffffff)) {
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
