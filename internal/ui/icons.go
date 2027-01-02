package ui

import (
	"image"
	"image/color"
	"math"
	"slices"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// icon draws a sign in r.
type icon func(gtx layout.Context, r image.Rectangle, c color.NRGBA)

// iconGrid is the size of the square that icons are drawn on.
const iconGrid = 20

// strokes makes an icon of lines, which all have the same width. Each has the x and
// y of its points, on the grid.
func strokes(lines ...[]float32) icon {
	return func(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
		scale, from := float32(r.Dx())/iconGrid, layout.FPt(r.Min)
		for _, l := range lines {
			var p clip.Path
			p.Begin(gtx.Ops)
			for i := 0; i+1 < len(l); i += 2 {
				if at := from.Add(f32.Pt(l[i], l[i+1]).Mul(scale)); i == 0 {
					p.MoveTo(at)
				} else {
					p.LineTo(at)
				}
			}
			paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: 1.6 * scale}.Op())
		}
	}
}

// square is a rectangle for strokes. It starts on a side, so that all of its corners
// are joined.
func square(x0, y0, x1, y1 float32) []float32 {
	return []float32{x0 + 1, y0, x1, y0, x1, y1, x0, y1, x0, y0, x0 + 1, y0}
}

// pin is a pushpin from the side.
var pin = [][]float32{{6.5, 3, 13.5, 3}, {7.75, 3, 7.75, 8.5, 5, 12, 15, 12, 12.25, 8.5, 12.25, 3}, {10, 12, 10, 17.5}}

var (
	iconBack     = strokes([]float32{12, 4, 6, 10, 12, 16})
	iconMenu     = strokes([]float32{3, 6, 17, 6}, []float32{3, 10, 17, 10}, []float32{3, 14, 17, 14})
	iconPages    = strokes(square(3.5, 3.5, 8.5, 8.5), square(11.5, 3.5, 16.5, 8.5), square(3.5, 11.5, 8.5, 16.5), square(11.5, 11.5, 16.5, 16.5))
	iconPrevious = strokes([]float32{13, 4.5, 7.5, 10, 13, 15.5}, []float32{5, 4.5, 5, 15.5})
	iconNext     = strokes([]float32{7, 4.5, 12.5, 10, 7, 15.5}, []float32{15, 4.5, 15, 15.5})
	iconFull     = strokes([]float32{3.5, 7.5, 3.5, 3.5, 7.5, 3.5}, []float32{12.5, 3.5, 16.5, 3.5, 16.5, 7.5}, []float32{16.5, 12.5, 16.5, 16.5, 12.5, 16.5}, []float32{7.5, 16.5, 3.5, 16.5, 3.5, 12.5})
	iconFolder   = strokes([]float32{3, 4.5, 7.5, 4.5, 9.5, 6.5, 17.5, 6.5, 17.5, 15.5, 2.5, 15.5, 2.5, 4.5, 3, 4.5})
	iconCheck    = strokes([]float32{4.5, 10.5, 8.5, 14.5, 15.5, 6})
	iconPage     = strokes([]float32{11.5, 2.5, 4.5, 2.5, 4.5, 17.5, 15.5, 17.5, 15.5, 6.5, 11.5, 2.5, 11.5, 6.5, 15.5, 6.5})
	iconClose    = strokes([]float32{5, 5, 15, 15}, []float32{15, 5, 5, 15})
	iconServer   = strokes(square(3, 3.5, 17, 9), square(3, 11, 17, 16.5), []float32{6, 6.25, 6.5, 6.25}, []float32{6, 13.75, 6.5, 13.75})
	iconPin      = strokes(pin...)
	iconUnpin    = strokes(append(slices.Clone(pin), []float32{3, 3, 17, 17})...)
	iconDownload = strokes([]float32{10, 3, 10, 12.5}, []float32{6, 8.5, 10, 12.5, 14, 8.5}, []float32{3.5, 13.5, 3.5, 17, 16.5, 17, 16.5, 13.5})
	iconFilter   = strokes([]float32{4, 4, 17, 4, 11.75, 10.5, 11.75, 16.5, 8.25, 14.5, 8.25, 10.5, 3, 4, 4, 4})
	iconSearch   = strokes(circle(9, 9, 5.5, 2), []float32{13, 13, 17, 17})
	iconRefresh  = strokes(circle(10, 10, 6, 1.76), []float32{16, 3, 16, 6.5, 12.5, 6.5})
)

// circle goes clockwise from the right, for so many times pi.
func circle(x, y, radius float32, part float64) []float32 {
	const n = 40
	var l []float32
	for i := range n + 1 {
		sin, cos := math.Sincos(part * math.Pi * float64(i) / n)
		l = append(l, x+radius*float32(cos), y+radius*float32(sin))
	}
	return l
}
