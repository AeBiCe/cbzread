package ui

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// rounded is whether corners are round. Like the colors, it is the same for the
// whole window.
var rounded = true

// useCorners takes the setting, which is nil if the user has not chosen.
func useCorners(setting *bool) { rounded = setting == nil || *setting }

// corners is a rectangle that has round corners unless the user wants none.
func corners(gtx layout.Context, r image.Rectangle, radius unit.Dp) clip.RRect {
	if !rounded {
		radius = 0
	}
	return clip.UniformRRect(r, gtx.Dp(radius))
}

// scrolling is a list with a scroll bar.
func scrolling(th *material.Theme, list *widget.List) material.ListStyle {
	l := material.List(th, list)
	if !rounded {
		l.Indicator.CornerRadius = 0
	}
	return l
}

// bars is the sign for the settings.
func bars(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	thick, step := max(gtx.Dp(2), 1), gtx.Dp(5)
	y := (r.Min.Y + r.Max.Y - thick) / 2
	for _, at := range []int{y - step, y, y + step} {
		fillRect(gtx, image.Rect(r.Min.X, at, r.Max.X, at+thick), c)
	}
}

// line draws a line of the given thickness.
func line(gtx layout.Context, c color.NRGBA, width float32, points ...f32.Point) {
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(points[0])
	for _, to := range points[1:] {
		p.LineTo(to)
	}
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: width}.Op())
}

// drawCross is the sign for removing something.
func drawCross(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	a, b := layout.FPt(r.Min), layout.FPt(r.Max)
	w := float32(max(gtx.Dp(2), 1)) * 0.8
	line(gtx, c, w, a, b)
	line(gtx, c, w, f32.Pt(a.X, b.Y), f32.Pt(b.X, a.Y))
}

// arrowRound is the sign for loading something again: most of a circle, which ends
// in an arrowhead at the top right.
func arrowRound(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	mid, size := layout.FPt(r.Min.Add(r.Max)).Mul(0.5), float32(r.Dx())
	radius := size * 0.4
	// Clockwise from the right, which is how angles go if y points down.
	const from, to = 0.25, 1.75 * math.Pi
	var points []f32.Point
	for i := range 33 {
		sin, cos := math.Sincos(from + (to-from)*float64(i)/32)
		points = append(points, mid.Add(f32.Pt(float32(cos), float32(sin)).Mul(radius)))
	}
	line(gtx, c, float32(gtx.Dp(2))*0.9, points...)
	// The head fills the corner that the circle leaves.
	corner := mid.Add(f32.Pt(radius*1.1, -radius*1.1))
	side := size * 0.42
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(corner)
	p.LineTo(corner.Add(f32.Pt(0, side)))
	p.LineTo(corner.Add(f32.Pt(-side, side)))
	p.Close()
	paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
}

// fourCorners is the sign for full screen.
func fourCorners(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	r = r.Inset(gtx.Dp(1))
	w, arm := float32(gtx.Dp(2))*0.9, float32(r.Dx())*0.32
	for _, x := range []float32{-1, 1} {
		for _, y := range []float32{-1, 1} {
			at := layout.FPt(r.Min.Add(r.Max)).Mul(0.5).Add(f32.Pt(x*float32(r.Dx())/2, y*float32(r.Dy())/2))
			line(gtx, c, w, at.Sub(f32.Pt(x*arm, 0)), at, at.Sub(f32.Pt(0, y*arm)))
		}
	}
}

// drawFolder is the sign for opening a comic or a folder.
func drawFolder(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	w := float32(gtx.Dp(2)) * 0.8
	x0, x1, y0, y1 := float32(r.Min.X), float32(r.Max.X), float32(r.Min.Y+gtx.Dp(2)), float32(r.Max.Y-gtx.Dp(1))
	step := float32(gtx.Dp(2))
	line(gtx, c, w, f32.Pt(x0, y0), f32.Pt(x0+3*step, y0), f32.Pt(x0+4*step, y0+step), f32.Pt(x1, y0+step), f32.Pt(x1, y1), f32.Pt(x0, y1), f32.Pt(x0, y0-w/2))
}
