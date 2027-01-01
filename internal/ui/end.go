package ui

import (
	"image"
	"time"

	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
)

// endPause has to pass before going on, so that a key held down stops at the end.
const endPause = 150 * time.Millisecond

// pastEnd is called when the user turns the last page. The first time it says
// that this is the end, and then it goes on to the next issue.
func (a *App) pastEnd() {
	r := &a.reader
	again := a.now.Sub(r.ended) > endPause
	r.ended = a.now
	switch {
	case !r.card:
		r.card = true
	case again && a.book.shelf.beside(1) >= 0:
		a.readBeside(1)
	}
	a.host.Invalidate()
}

// layoutEnd shows what the user can do at the end of a comic.
func (a *App) layoutEnd(gtx layout.Context) {
	s, next := a.book.shelf, a.book.shelf.beside(1)
	name := a.book.Info().Name()
	if s != nil {
		name = s.name(s.at)
	}
	title, hint := "The end of "+name, ""
	if next >= 0 {
		a.nextIssue.label = "Next: " + s.name(next)
		if k := firstKey(keys.Right); k != "" {
			hint = "or press " + k + " again"
		}
	} else if s != nil && s.len() > 1 {
		hint = "That was the last one."
	}
	a.leave.label = "Back to the series"
	if a.from == viewLibrary {
		a.leave.label = "Back to the library"
	}
	if a.only {
		a.leave.label = "Exit"
	}
	view := gtx.Constraints.Max
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Max: image.Pt(max(min(view.X-gtx.Dp(32), gtx.Dp(420)), 1), view.Y)}
	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(24).Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
		row := func(w layout.Widget) layout.FlexChild {
			return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Inset{Bottom: 12}.Layout(gtx, w) })
		}
		rows := []layout.FlexChild{row(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(a.th, 18, title)
			l.Alignment, l.Color, l.MaxLines = text.Middle, colTitle, 3
			return l.Layout(gtx)
		})}
		if next >= 0 {
			rows = append(rows, row(func(gtx layout.Context) layout.Dimensions { return a.nextIssue.layout(gtx, a.th) }))
		}
		if hint != "" {
			rows = append(rows, row(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 13, hint)
				l.Color = colDim
				return l.Layout(gtx)
			}))
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.leave.layout(gtx, a.th) }))
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, rows...)
	})
	call := macro.Stop()
	defer op.Offset(view.Sub(dims.Size).Div(2)).Push(gtx.Ops).Pop()
	shape := corners(gtx, image.Rectangle{Max: dims.Size}, 10)
	fillShape(gtx, shape.Op(gtx.Ops), colBg)
	paint.FillShape(gtx.Ops, colDim, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
	area := shape.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.reader.cardTag) // Keep clicks from reaching the page.
	call.Add(gtx.Ops)
	area.Pop()
	switch {
	case next >= 0 && a.nextIssue.clicked:
		a.readBeside(1)
	case a.leave.clicked && a.only:
		a.host.Quit()
	case a.leave.clicked:
		// This closes the comic, so not while it is being drawn.
		a.post(func() {
			a.reader.guide.stop()
			for a.view == viewReader || a.view == viewComic {
				a.goBack()
			}
		})
	}
}
