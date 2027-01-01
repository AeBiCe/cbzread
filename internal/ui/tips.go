package ui

import (
	"image"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
)

// tipAfter is how long the pointer has to rest on a button for its tip.
const tipAfter = 500 * time.Millisecond

// tipKeys are the keys to show in tips. Like the colors, they are the same for
// the whole window.
var tipKeys *keys.Map

// withKey adds the key for an action to a text, such as "Next issue (n)".
func withKey(text string, action keys.Action) string {
	if k := firstKey(action); k != "" {
		return text + " (" + k + ")"
	}
	return text
}

func firstKey(action keys.Action) string {
	if tipKeys == nil || action == "" {
		return ""
	}
	if all := tipKeys.Keys(action); len(all) > 0 {
		return shown(all[0])
	}
	return ""
}

// showTip says what the button does, and with which key. That teaches the keys
// better than a list of them.
func (b *button) showTip(gtx layout.Context, th *material.Theme, size image.Point) {
	text := b.label
	if b.tip != "" {
		text = b.tip
	}
	// Below a panel or a menu, the button no longer hears that the pointer left.
	if k := firstKey(b.action); !gtx.Enabled() || text == "" || (k == "" && b.tip == "") || !b.click.Hovered() || b.click.Pressed() {
		b.hovered = time.Time{}
		return
	}
	if b.hovered.IsZero() {
		b.hovered = gtx.Now
	}
	if at := b.hovered.Add(tipAfter); gtx.Now.Before(at) {
		gtx.Execute(op.InvalidateCmd{At: at})
		return
	}
	gtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(320), gtx.Dp(200))}
	macro := op.Record(gtx.Ops)
	l := material.Label(th, 12, withKey(text, b.action))
	inner := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 5, Bottom: 5, Left: 9, Right: 9}.Layout(gtx, l.Layout)
	label := inner.Stop()
	at := image.Pt(0, size.Y+gtx.Dp(5))
	if b.end {
		at.X = size.X - dims.Size.X
	}
	move := op.Offset(at).Push(gtx.Ops)
	shape := corners(gtx, image.Rectangle{Max: dims.Size}, 5)
	fillShape(gtx, shape.Op(gtx.Ops), colPanel)
	paint.FillShape(gtx.Ops, colDim, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
	label.Add(gtx.Ops)
	move.Pop()
	op.Defer(gtx.Ops, macro.Stop())
}
