package ui

import (
	"image"
	"image/color"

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
