package ui

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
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

// gear is the sign for the settings.
func gear(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	const teeth = 8
	middle, radius := layout.FPt(r.Min.Add(r.Max)).Mul(0.5), float32(r.Dx())/2
	at := func(turn, distance float64) f32.Point {
		sin, cos := math.Sincos(turn * 2 * math.Pi)
		return middle.Add(f32.Pt(float32(cos*distance), float32(sin*distance)).Mul(radius))
	}
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(at(-0.3/teeth, 0.72))
	for i := range teeth {
		// Each tooth is narrower at its end.
		for _, corner := range [][2]float64{{-0.3, 0.72}, {-0.19, 1}, {0.19, 1}, {0.3, 0.72}} {
			p.LineTo(at((float64(i)+corner[0])/teeth, corner[1]))
		}
	}
	p.Close()
	// The hole goes around the other way, so that it is left out.
	const steps = 32
	p.MoveTo(at(0, 0.34))
	for i := range steps {
		p.LineTo(at(-float64(i+1)/steps, 0.34))
	}
	p.Close()
	fillShape(gtx, clip.Outline{Path: p.End()}.Op(), c)
}
