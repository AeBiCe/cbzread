package ui

import (
	"image"
	"time"

	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
)

// noticeTime is how long a notice stays, which is enough to read it and to
// reach its button.
const noticeTime = 10 * time.Second

// notice is a short message at the bottom of the window, wherever the user is.
// It may offer something, usually to undo what was just done.
type notice struct {
	text   string
	button button
	do     func() // nil if there is nothing to offer
	until  time.Time
	tag    bool
}

// notify shows a message in place of the one before.
func (a *App) notify(text string) { a.offer(text, "", nil) }

// offer shows a message with a button that calls do.
func (a *App) offer(text, label string, do func()) {
	a.notice = notice{text: text, button: button{label: label, action: keys.Undo, small: true}, do: do}
	a.host.Invalidate()
}

// layoutNotice draws the message over everything else.
func (a *App) layoutNotice(gtx layout.Context) {
	n := &a.notice
	if n.text == "" {
		return
	}
	if n.until.IsZero() {
		n.until = gtx.Now.Add(noticeTime)
	}
	if !gtx.Now.Before(n.until) {
		*n = notice{}
		return
	}
	gtx.Execute(op.InvalidateCmd{At: n.until})
	undo := false
	for n.do != nil && !a.typing(gtx) {
		if _, ok := a.in.next(gtx, keys.Undo); !ok {
			break
		}
		undo = true
	}

	view, margin := gtx.Constraints.Max, gtx.Dp(16)
	bgtx := gtx
	bgtx.Constraints = layout.Constraints{Max: image.Pt(max(min(view.X-2*margin, gtx.Dp(unit.Dp(560))), 1), view.Y)}
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: 16, Right: 8, Top: 6, Bottom: 6}.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = 0
				l := material.Label(a.th, 14, n.text)
				l.MaxLines = 3
				return layout.Inset{Top: 6, Bottom: 6, Right: 8}.Layout(gtx, l.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if n.do == nil {
					return layout.Dimensions{}
				}
				n.button.accent = true
				return n.button.layout(gtx, a.th)
			}),
		)
	})
	call := macro.Stop()
	at := image.Pt((view.X-dims.Size.X)/2, view.Y-dims.Size.Y-margin-gtx.Dp(sliderHeight))
	defer op.Offset(at).Push(gtx.Ops).Pop()
	shape := corners(gtx, image.Rectangle{Max: dims.Size}, 8)
	fillShape(gtx, shape.Op(gtx.Ops), colPanel)
	paint.FillShape(gtx.Ops, colDim, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
	area := shape.Push(gtx.Ops)
	event.Op(gtx.Ops, &n.tag) // Keep clicks from reaching what is below.
	call.Add(gtx.Ops)
	area.Pop()
	if do := n.do; do != nil && (undo || n.button.clicked) {
		*n = notice{}
		do()
		a.host.Invalidate()
	}
}

// typing reports whether key presses are text.
func (a *App) typing(gtx layout.Context) bool { return gtx.Focused(&a.search) }
