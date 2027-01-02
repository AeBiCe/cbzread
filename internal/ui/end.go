package ui

import (
	"image"
	"image/color"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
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
	title, before, after := "The end of "+name, "", ""
	if next >= 0 {
		title, before = s.name(next), title+". Next:"
		if n := s.pages(next); n > 0 {
			after = count(n, "page")
		}
		a.nextIssue.label, a.nextIssue.wide, a.nextIssue.hint = "Read on", true, firstKey(keys.Right)
	} else if s != nil && s.len() > 1 {
		after = "That was the last one."
	}
	a.leave.label = "Back to the series"
	if a.from == viewLibrary {
		a.leave.label = "Back to the library"
	}
	if a.only {
		a.leave.label = "Exit"
	}
	view := gtx.Constraints.Max
	dim := color.NRGBA{R: 0x0e, G: 0x0e, B: 0x10, A: 0xb8}
	if isLight() {
		dim.A = 0x70
	}
	paint.Fill(gtx.Ops, dim)
	pad := gtx.Dp(24)
	wide := gtx.Dp(360)
	if next >= 0 {
		wide = gtx.Dp(460)
	}
	wide = max(min(wide, view.X-gtx.Dp(32)), 1)
	macro := op.Record(gtx.Ops)
	dims := func() layout.Dimensions {
		left, least := pad, 0
		if next >= 0 && wide > gtx.Dp(340) {
			box := image.Pt(gtx.Dp(132), gtx.Dp(198))
			area := image.Rectangle{Min: image.Pt(pad, pad), Max: image.Pt(pad, pad).Add(box)}
			if img := s.cover(next, box); img != nil {
				drawCover(gtx, img, area)
			} else {
				fillShape(gtx, corners(gtx, area, coverRadius).Op(gtx.Ops), colPanel)
			}
			left, least = area.Max.X+pad, box.Y
		}
		tgtx := gtx
		tgtx.Constraints = layout.Constraints{Min: image.Pt(0, least), Max: image.Pt(max(wide-left-pad, 1), max(view.Y, least))}
		at := op.Offset(image.Pt(left, pad)).Push(gtx.Ops)
		h := a.endText(tgtx, before, title, after, next >= 0).Size.Y
		at.Pop()
		return layout.Dimensions{Size: image.Pt(wide, h+2*pad)}
	}()
	call := macro.Stop()
	defer op.Offset(view.Sub(dims.Size).Div(2)).Push(gtx.Ops).Pop()
	shape := floating(gtx, image.Rectangle{Max: dims.Size}, 12)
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

// endText has the text at the top, and the buttons at the bottom.
func (a *App) endText(gtx layout.Context, before, title, after string, next bool) layout.Dimensions {
	least := gtx.Constraints.Min.Y
	gtx.Constraints.Min = image.Point{}
	record := func(rows ...layout.FlexChild) (int, op.CallOp) {
		macro := op.Record(gtx.Ops)
		h := layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...).Size.Y
		return h, macro.Stop()
	}
	small := func(s string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if s == "" {
				return layout.Dimensions{}
			}
			l := material.Label(a.th, 13, s)
			l.Color, l.MaxLines = colDim, 2
			return layout.Inset{Bottom: 4}.Layout(gtx, l.Layout)
		})
	}
	l := material.Label(a.th, 20, title)
	l.Color, l.Font.Weight, l.MaxLines = colTitle, font.SemiBold, 3
	name := layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Inset{Bottom: 4}.Layout(gtx, l.Layout) })
	textHeight, drawText := record(small(before), name, small(after))
	button := func(b *button) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = textDp(gtx, mainHeight)
			return b.layout(gtx, a.th)
		})
	}
	buttons := []layout.FlexChild{button(&a.leave)}
	if next {
		buttons = append([]layout.FlexChild{button(&a.nextIssue), layout.Rigid(layout.Spacer{Height: 8}.Layout)}, buttons...)
	}
	h, drawButtons := record(buttons...)
	y := max(textHeight+gtx.Dp(16), least-h)
	drawText.Add(gtx.Ops)
	defer op.Offset(image.Pt(0, y)).Push(gtx.Ops).Pop()
	drawButtons.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, y+h)}
}
