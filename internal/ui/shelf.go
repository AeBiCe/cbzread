package ui

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"cbzread/internal/pix"
)

// shelf is the series or list that the open comic is part of.
type shelf struct {
	at   int // index of the open comic
	len  func() int
	name func(i int) string
	// cover is small at first. The number of pages is 0 if it is not known.
	cover func(i int, box image.Point) *pix.Image
	pages func(i int) int
	// readable reports whether comic i can be opened.
	readable func(i int) bool
	open     func(i int) bool
}

// beside finds the nearest readable comic after the open one, or before it if
// step is -1. It returns -1 if there is none.
func (s *shelf) beside(step int) int {
	if s == nil {
		return -1
	}
	for i := s.at + step; i >= 0 && i < s.len(); i += step {
		if s.readable(i) {
			return i
		}
	}
	return -1
}

// readBeside goes on reading in the next comic, or the previous one if step is
// -1. This happens between frames, because it replaces the open comic.
func (a *App) readBeside(step int) {
	a.post(func() {
		if a.view != viewReader {
			return
		}
		s, pane := a.book.shelf, a.reader.showPane
		i := s.beside(step)
		if i < 0 {
			return
		}
		if step > 0 && a.atEnd() {
			a.place.looking = false // Who goes on from the end has read it.
		}
		if !s.open(i) {
			return
		}
		a.startReading(a.resumePage())
		if step < 0 {
			a.place.looking, a.place.at = true, a.reader.page
		}
		if pane {
			a.reader.togglePane()
		}
	})
}

// atEnd reports whether the end of the comic is on screen.
func (a *App) atEnd() bool {
	if a.reader.mode == webtoon {
		return a.reader.at >= 1
	}
	return a.reached() == a.book.PageCount()-1
}

// layoutNext puts a button for the next comic in the corner at the end.
func (a *App) layoutNext(gtx layout.Context) {
	next := a.book.shelf.beside(1)
	if next < 0 || !a.atEnd() {
		return
	}
	view, margin := gtx.Constraints.Max, gtx.Dp(16)
	a.nextIssue.wide, a.nextIssue.hint = false, ""
	a.nextIssue.label = "Next: " + a.book.shelf.name(next)
	macro := op.Record(gtx.Ops)
	bgtx := gtx
	bgtx.Constraints = layout.Constraints{Max: image.Pt(min(view.X-2*margin, gtx.Dp(unit.Dp(480))), view.Y)}
	size := a.nextIssue.layout(bgtx, a.th).Size
	call := macro.Stop()
	// It stays in place when the slider comes and goes.
	at := view.Sub(size).Sub(image.Pt(margin, margin+gtx.Dp(sliderHeight)))
	defer op.Offset(at).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	if a.nextIssue.clicked {
		a.readBeside(1)
	}
}
