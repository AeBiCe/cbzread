package ui

import (
	"image"
	"image/color"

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

// bars is the sign for the settings.
func bars(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	thick, step := max(gtx.Dp(2), 1), gtx.Dp(5)
	y := (r.Min.Y + r.Max.Y - thick) / 2
	for _, at := range []int{y - step, y, y + step} {
		fillRect(gtx, image.Rect(r.Min.X, at, r.Max.X, at+thick), c)
	}
}
