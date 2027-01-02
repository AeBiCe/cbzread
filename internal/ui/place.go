package ui

import (
	"fmt"
	"image"
	"log"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
)

// Remembering the place is the main promise of the program. So a page only counts
// as read if the user came to it by reading: not if they jumped there to look at
// something, until they turn a page there. And a comic that is finished stays
// finished until the user asks to read it again.

// place is how the user came to the page on screen.
type place struct {
	looking  bool // they jumped there, and have not turned a page since
	scrolled bool // in webtoon mode, they have moved since
	at       int  // the page they jumped to
	back     int  // the page they came from, or -1
	again    bool // they want to read a finished comic again
}

// saveEvery is how often the page is saved while reading.
const saveEvery = 3 * time.Second

// startReading goes to a page to read on from there.
func (a *App) startReading(page int) {
	a.reader.jump(page)
	a.reader.moved, a.startPage = time.Now(), a.reader.page
	a.place = place{back: -1}
	a.view = viewReader
	a.host.Invalidate()
}

// readOn continues the open comic, or starts again if it is finished.
func (a *App) readOn() {
	again := a.finished()
	a.startReading(a.resumePage())
	a.place.again, a.place.looking, a.place.at = again, again, a.reader.page
}

// lookAt opens a page that the user picked. Unless they would have got there
// anyway, that is only a look.
func (a *App) lookAt(page int) {
	resume := a.resumePage()
	a.startReading(page)
	if page == resume && !a.finished() {
		return
	}
	a.place.looking, a.place.at = true, a.reader.page
	if a.saved >= 0 && !a.finished() {
		a.place.back = a.saved
	}
}

// jumpTo goes to a page of the comic that is being read.
func (a *App) jumpTo(page int) {
	p, r := &a.place, &a.reader
	if first, last := a.spread(r.page); page >= first && page <= last {
		r.jump(first)
		return
	}
	if !p.looking {
		a.saveProgress(time.Time{}, true)
		p.back = r.page
	}
	r.jump(page)
	first, last := a.spread(page)
	p.looking, p.scrolled, p.at = true, false, page
	if p.back >= first && p.back <= last { // Back again.
		p.looking, p.back = false, -1
	}
}

// goBackTo returns from a jump.
func (a *App) goBackTo() {
	page := a.place.back
	a.reader.jump(page)
	a.place.looking, a.place.back = false, -1
	a.host.Invalidate()
}

// finished reports whether the open comic has been read to the end.
func (a *App) finished() bool { return a.saved >= 0 && a.saved == a.book.PageCount()-1 }

// counts reports whether the page on screen is one that the user has read.
func (a *App) counts() bool {
	p := &a.place
	if p.looking && a.reader.mode == webtoon {
		if !p.scrolled {
			p.at = a.reached() // It can change while pages load.
		} else if a.reached() != p.at {
			p.looking = false
		}
	}
	return !p.looking && (!a.finished() || p.again)
}

// saveProgress records the page being read. While reading it writes only every
// few seconds, unless now is set.
func (a *App) saveProgress(at time.Time, now bool) {
	if a.book == nil || a.view != viewReader || !a.counts() || a.reached() == a.saved {
		return
	}
	if a.book.hold != nil && a.book.hold() && (!now || a.reader.page == a.startPage) {
		return // The server may be about to say that the user is further on.
	}
	if !now && at.Sub(a.savedAt) < saveEvery {
		return
	}
	a.saved, a.savedAt = a.reached(), at
	if a.finished() {
		a.place.again = false
	}
	a.progressSaved(a.book.save(a.saved))
}

// progressSaved tells the user if their place could not be saved. They would
// find out too late otherwise.
func (a *App) progressSaved(err error) {
	if err == nil {
		return
	}
	log.Print("could not save progress: ", err)
	p := problem{text: "Your reading progress could not be saved", detail: err.Error()}
	if a.addProblem(p) {
		a.offer(p.text, "Details", a.showProblems)
	}
}

// layoutBackTo puts a button in the corner after a jump, to return from it. Once
// the user reads on from there, it is a part of the bars.
func (a *App) layoutBackTo(gtx layout.Context) {
	p, r := &a.place, &a.reader
	first, last := a.spread(r.page)
	if p.back < 0 || !(p.looking || r.showBar) || r.guide.open() || r.card || (p.back >= first && p.back <= last) {
		a.backTo.clicked = false
		return
	}
	a.backTo.label = fmt.Sprintf("Back to page %d", p.back+1)
	view, margin := gtx.Constraints.Max, gtx.Dp(16)
	macro := op.Record(gtx.Ops)
	bgtx := gtx
	bgtx.Constraints = layout.Constraints{Max: image.Pt(max(min(view.X-2*margin, gtx.Dp(unit.Dp(300))), 1), view.Y)}
	size := a.backTo.layout(bgtx, a.th).Size
	call := macro.Stop()
	defer op.Offset(image.Pt(margin, view.Y-size.Y-margin-gtx.Dp(sliderHeight))).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	if a.backTo.clicked {
		a.backTo.clicked = false
		a.goBackTo()
	}
}
