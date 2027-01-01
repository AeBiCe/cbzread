package ui

import (
	"cmp"
	"fmt"
	"image"
	"slices"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/comic"
	"cbzread/internal/keys"
	"cbzread/internal/pix"
	"cbzread/internal/progress"
)

// detail is the page for a series or a comic. The top half of the window shows
// the cover and what is known about it, the bottom half a grid of what it
// contains: the issues of a series, or the pages of a comic.
type detail struct {
	read    button
	summary widget.List
	grid    grid
}

func newDetail(caption unit.Dp) detail {
	return detail{
		read:    button{primary: true},
		summary: widget.List{List: layout.List{Axis: layout.Vertical}},
		grid:    grid{caption: caption},
	}
}

// detailText is what a detail page says.
type detailText struct {
	title   string
	lines   []string
	summary string
	action  string    // on the main button; empty for none
	status  string    // in the corner
	buttons []*button // on the right
}

// layoutDetail draws a detail page. It returns the grid cell that was opened,
// or -1.
func (a *App) layoutDetail(gtx layout.Context, d *detail, text detailText,
	cover func(box image.Point) (*pix.Image, error), n int, cell func(gtx layout.Context, i int)) int {
	half, across := gtx.Constraints.Max.Y/2, 2
	if gtx.Constraints.Max.Y < gtx.Dp(620) {
		half = gtx.Constraints.Max.Y * 11 / 20 // The cover gets less, and what is below more.
	}
	if gtx.Constraints.Max.X < gtx.Dp(620) {
		across = 3
	}
	open := -1
	a.withHeader(gtx, "", text.status, []*button{&a.back}, text.buttons, func(gtx layout.Context) {
		view := gtx.Constraints.Max
		// The header is above, so the window's middle is less than half way.
		top := max(view.Y-half, 0)
		pad := gtx.Dp(16)

		if area := image.Rect(pad, 0, view.X/across-pad, top-pad); !area.Empty() {
			img, err := cover(area.Size())
			if img != nil {
				drawCover(gtx, img, area)
			} else if err != nil {
				a.textIn(gtx, area, "Cannot show the cover", 14, colDim, 2)
			}
		}
		// The text ends where the grid's last column does, apart from a margin
		// for the scroll bar.
		_, _, left := d.grid.columns(gtx)
		if area := image.Rect(view.X/across+pad, 0, view.X-max(left, gtx.Dp(8)), top-pad); !area.Empty() {
			within(gtx, area, func(gtx layout.Context) { a.layoutText(gtx, d, text) })
		}
		within(gtx, image.Rect(0, top, view.X, view.Y), func(gtx layout.Context) {
			open = d.grid.layout(gtx, a.th, n, &a.in, cell)
		})
	})
	return open
}

// coverShape is the shape that covers are shown in.
var coverShape = image.Pt(2, 3)

// nearCover reports whether an image can be cut to coverShape with little
// loss: at most a sixth of it.
func nearCover(size image.Point) bool {
	x, y := size.X*coverShape.Y, size.Y*coverShape.X
	return 6*min(x, y) >= 5*max(x, y)
}

// drawCover draws a cover in the middle of area. Nearly all get exactly the
// same size, so that nothing moves when a sharper image, which often has a
// slightly different shape, takes the place of the first.
func drawCover(gtx layout.Context, img *pix.Image, area image.Rectangle) {
	frame := coverFrame(img.Size, area)
	size := pix.Fit(img.Size, image.Pt(frame.Dx(), 0))
	if size.Y < frame.Dy() {
		size = pix.Fit(img.Size, image.Pt(0, frame.Dy()))
	}
	defer clip.Rect(frame).Push(gtx.Ops).Pop()
	drawImage(gtx, img, center(size, frame))
}

// coverFrame is the part of area that a cover of this size takes up.
func coverFrame(size image.Point, area image.Rectangle) image.Rectangle {
	if nearCover(size) {
		size = coverShape
	}
	return center(pix.Fit(size, area.Size()), area)
}

// sharper returns the first page once it is there, and until then the early
// image. If the page would get another size, as with a cover that spans two
// pages, the early image stays.
func sharper(page, early *pix.Image) *pix.Image {
	if page == nil || early == nil {
		return cmp.Or(page, early)
	}
	if nearCover(page.Size) != nearCover(early.Size) {
		// Not if only rounding makes the difference.
		x, y := page.Size.X*early.Size.Y, page.Size.Y*early.Size.X
		if 20*min(x, y) < 19*max(x, y) {
			return early
		}
	}
	return page
}

// layoutText puts the title, details and button level with the middle of the
// cover, and the summary below them.
func (a *App) layoutText(gtx layout.Context, d *detail, text detailText) {
	size := gtx.Constraints.Max
	top := gtx
	top.Constraints.Min.Y = 0
	top.Constraints.Max.X = max(size.X-gtx.Dp(gap), 0)
	top.Constraints.Min.X = top.Constraints.Max.X
	macro := op.Record(gtx.Ops)
	h := a.layoutFacts(top, d, text).Size.Y
	call := macro.Stop()
	y := max((size.Y-h)/2, 0)
	at := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	at.Pop()

	below := image.Rect(0, y+h, size.X, size.Y)
	if text.summary == "" || below.Empty() {
		return
	}
	within(gtx, below, func(gtx layout.Context) {
		list := scrolling(a.th, &d.summary)
		list.AnchorStrategy = material.Overlay
		list.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
			l := material.Label(a.th, 14, text.summary)
			l.Color = colDim
			return layout.Inset{Right: gap}.Layout(gtx, l.Layout)
		})
	})
}

func (a *App) layoutFacts(gtx layout.Context, d *detail, text detailText) layout.Dimensions {
	rows := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(a.th, 24, text.title)
			l.Color, l.Font.Weight, l.MaxLines = colTitle, font.Bold, 3
			return layout.Inset{Bottom: 8}.Layout(gtx, l.Layout)
		}),
	}
	for _, line := range text.lines {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(a.th, 14, line)
			l.Color, l.MaxLines = colDim, 2
			return layout.Inset{Bottom: 2}.Layout(gtx, l.Layout)
		}))
	}
	d.read.label, d.read.clicked = text.action, false
	if text.action != "" {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 12, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return d.read.layout(gtx, a.th)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (a *App) layoutSeries(gtx layout.Context) {
	s := a.library[a.series]
	next, started, read := nextUnread(len(s.Issues), a.stateOf(s))
	text := detailText{title: s.Name, lines: s.Details(), status: readCount(read, len(s.Issues))}
	if next >= 0 {
		text.action = readAction(started, read == len(s.Issues))
		if number := s.Issues[next].Info.Number; number != "" && len(s.Issues) > 1 {
			text.action += " #" + number
		}
	}
	a.markAll.label = markLabel("all ", read == len(s.Issues))
	if next >= 0 {
		text.buttons = []*button{&a.markAll}
	}
	marking, reading := a.markAll.clicked && next >= 0, false
	for {
		action, ok := a.in.next(gtx, keys.Mark, keys.MarkAll, keys.Continue)
		if !ok {
			break
		}
		if action == keys.Continue {
			reading = true
			continue
		}
		if action == keys.Mark && !byKeys {
			byKeys = true // First show which one it would be.
			continue
		}
		if e := s.Issues[a.issues.grid.selected]; action == keys.Mark {
			a.markLocal(!a.readState(e).finished, e)
		} else {
			marking = true
		}
	}
	a.markAll.clicked = false
	if marking {
		a.markLocal(read != len(s.Issues), s.Issues...)
		a.host.Invalidate()
	}
	cover := s.Cover()
	open := a.layoutDetail(gtx, &a.issues, text, func(box image.Point) (*pix.Image, error) {
		if cover.Err != nil {
			return nil, cover.Err
		}
		img, err := a.cache.Get(pix.Key{Book: cover.Path, Use: pix.Cover}, box, coverFetch(cover.Path))
		if img == nil && err == nil {
			img = a.cache.Peek(thumbKey(cover.Path))
		}
		return img, err
	}, len(s.Issues), func(gtx layout.Context, i int) {
		e := s.Issues[i]
		state := a.readState(e)
		a.comicThumb(gtx, e, e.Info.IssueName(), readStatus(state, e.Pages), state.part(e.Pages))
	})
	switch {
	case open >= 0:
		a.openComic(s, open)
	case a.markAll.clicked:
		a.host.Invalidate() // It is handled in the next frame.
	case (a.issues.read.clicked || reading) && next >= 0:
		a.issues.grid.sel(next)
		if a.openComic(s, next) {
			a.readOn()
		}
	case a.back.clicked:
		a.goBack()
	}
}

// reading is how far a comic has been read.
type reading struct {
	readable bool
	page     int // the last one read, or -1
	finished bool
}

// part is how much of a comic with so many pages has been read, from 0 to 1.
func (r reading) part(pages int) float32 {
	switch {
	case r.finished:
		return 1
	case r.page < 0 || pages == 0:
		return 0
	}
	return float32(r.page+1) / float32(pages)
}

func (a *App) readState(e comic.Entry) reading {
	page, ok := a.progress.Page(e.ID)
	if !ok || e.Pages == 0 || e.ID == "" {
		return reading{e.Err == nil, -1, false}
	}
	page = min(page, e.Pages-1)
	return reading{e.Err == nil, page, page == e.Pages-1}
}

// markLocal marks comics as read, or as never opened, and offers to undo that.
func (a *App) markLocal(read bool, es ...comic.Entry) {
	last, ids := map[string]int{}, []string{}
	what := ""
	for _, e := range es {
		if state := a.readState(e); e.ID != "" && (state.finished != read || (!read && state.page >= 0)) {
			last[e.ID] = e.Pages - 1
			ids = append(ids, e.ID)
			what = e.Info.IssueName()
		}
	}
	if len(ids) == 0 {
		return
	}
	before := a.progress.Snapshot(ids...)
	err := error(nil)
	if read {
		err = a.progress.Finish(last)
	} else {
		err = a.progress.Clear(ids...)
	}
	a.offer(markedText(len(ids), what, read), "Undo", func() {
		a.progressSaved(a.progress.Restore(before))
		a.updatePlace()
	})
	a.updatePlace()
	a.progressSaved(err)
	a.host.Invalidate()
}

// updatePlace takes over what is known about the open comic.
func (a *App) updatePlace() {
	if a.book != nil && a.view == viewComic {
		a.saved = a.book.known()
	}
}

// markedText says what was marked. The name is for a single one.
func markedText(n int, name string, read bool) string {
	if n != 1 {
		name = count(n, "issue")
	}
	if read {
		return "Marked " + name + " as read"
	}
	return "Marked " + name + " as unread"
}

func markLabel(what string, read bool) string {
	if read {
		return "Mark " + what + "as unread"
	}
	return "Mark " + what + "as read"
}

func (a *App) stateOf(s comic.Series) func(int) reading {
	return func(i int) reading { return a.readState(s.Issues[i]) }
}

// nextUnread finds the first of n comics that can be read and is not finished,
// or the first of all if there is none. It is -1 if nothing can be read. started
// says whether any has been opened before, and read how many are finished.
func nextUnread(n int, state func(int) reading) (next int, started bool, read int) {
	next, first := -1, -1
	for i := range n {
		r := state(i)
		if r.finished {
			read++
		}
		if !r.readable {
			continue
		}
		if first < 0 {
			first = i
		}
		started = started || r.page >= 0
		if next < 0 && !r.finished {
			next = i
		}
	}
	if next < 0 {
		next = first
	}
	return next, started, read
}

func readAction(started, finished bool) string {
	switch {
	case finished:
		return "Read again"
	case started:
		return "Continue"
	}
	return "Read"
}

func readStatus(r reading, pages int) string {
	switch {
	case r.finished:
		return "Read"
	case r.page >= 0:
		return fmt.Sprintf("Page %d of %d", r.page+1, pages)
	}
	return ""
}

func readCount(read, all int) string {
	if read == 0 {
		return count(all, "issue")
	}
	return fmt.Sprintf("%d of %d issues read", read, all)
}

// explainBlur says once why pages are blurred, since that can look broken.
func (a *App) explainBlur() {
	const name = "blur"
	if !a.Blur || a.prefs.config.BlurThumbnails != nil || a.notice.text != "" || a.book.PageCount() < max(a.saved, 0)+2 ||
		slices.Contains(a.progress.View().Explained, name) {
		return
	}
	a.changeView(func(v *progress.View) { v.Explained = append(slices.Clone(v.Explained), name) })
	a.offer("Pages that you have not read are blurred, to give nothing away", "Show them", func() { a.setBlur(false) })
}

func (a *App) layoutComic(gtx layout.Context) {
	for {
		action, ok := a.in.next(gtx, keys.Blur, keys.Mark, keys.Continue)
		if !ok {
			break
		}
		if action == keys.Continue {
			a.readOn()
			return
		}
		if action == keys.Mark {
			a.mark.clicked = true
			continue
		}
		a.Blur = !a.Blur
	}
	b := a.book
	a.explainBlur()
	if a.mark.clicked {
		a.mark.clicked = false
		b.mark(!a.finished())
	}
	a.mark.label = markLabel("", a.finished())
	info := b.Info()
	text := detailText{
		title: info.Name(), lines: info.Details(), summary: info.Summary,
		action: "Read", status: count(b.PageCount(), "page"),
		buttons: []*button{&a.mark},
	}
	if b.parent != "" { // It is all that there is of a series.
		if text.title != b.parent {
			text.lines = append([]string{text.title}, text.lines...)
		}
		text.title, text.summary = b.parent, cmp.Or(text.summary, b.summary)
	}
	if a.saved >= 0 {
		text.action = fmt.Sprintf("Continue from page %d", a.saved+1)
		if a.finished() {
			text.action = "Read again"
		}
	}
	open := a.layoutDetail(gtx, &a.pages, text, func(box image.Point) (*pix.Image, error) {
		img, err := a.cache.Get(pix.Key{Book: b.ID(), Use: pix.Cover}, box, b.fetch(0, box.X))
		if b.preview != nil {
			img = sharper(img, b.preview(box))
		}
		return img, err
	}, b.PageCount(), func(gtx layout.Context, i int) {
		get := func(use pix.Use) (*pix.Image, error) {
			return a.cache.Get(pix.Key{Book: b.ID(), Page: i, Use: use}, thumbBox(gtx), b.fetch(i, thumbBox(gtx).X))
		}
		var img *pix.Image
		var err error
		// Pages read before are no secret, and the first is shown above.
		blurred := a.Blur && i > max(a.saved, 0)
		if !blurred || (a.SharpOnHover && a.pages.grid.clicks[i].Hovered()) {
			img, err = get(pix.Thumb)
		}
		if blurred && img == nil {
			img, err = get(pix.Blurred) // Also until the sharp one has loaded.
		}
		a.thumbnail(gtx, img, err, fmt.Sprint(i+1), "")
	})
	switch {
	case open >= 0:
		a.lookAt(open)
	case a.mark.clicked:
		a.host.Invalidate() // It is handled in the next frame.
	case a.pages.read.clicked:
		a.readOn()
	case a.back.clicked:
		a.goBack()
	}
}

// within lays out w in r.
func within(gtx layout.Context, r image.Rectangle, w func(gtx layout.Context)) {
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	defer clip.Rect{Max: r.Size()}.Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(r.Size())
	w(gtx)
}
