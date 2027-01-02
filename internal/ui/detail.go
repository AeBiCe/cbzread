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
	what    string    // is in the grid
	status  string    // next to that
	buttons []*button // after the main one
	right   []*button // in the header
	part    float32   // how much has been downloaded, for a bar on the cover
}

// layoutDetail draws a detail page. It returns the grid cell that was opened,
// or -1.
func (a *App) layoutDetail(gtx layout.Context, d *detail, text detailText,
	cover func(box image.Point) (*pix.Image, error), n int, cell func(gtx layout.Context, i int) cellSpot) int {
	half := gtx.Constraints.Max.Y / 2
	if gtx.Constraints.Max.Y < gtx.Dp(620) {
		half = gtx.Constraints.Max.Y * 11 / 20 // The cover gets less, and what is below more.
	}
	open := -1
	a.back.named, a.back.label = true, a.backName()
	a.withHeader(gtx, "", "", []*button{&a.back}, text.right, func(gtx layout.Context) {
		view, margin := gtx.Constraints.Max, pageMargin(gtx)
		// The header is above, so the window's middle is less than half way.
		top := max(view.Y-half, 0)
		pad := min(gtx.Dp(28), margin)
		// Until the cover is there, this is the size that it will most likely have.
		box := pix.Fit(coverShape, image.Pt(max(view.X/3, 1), max(top-pad, 1)))
		img, err := cover(box)
		if img != nil && !nearCover(img.Size) {
			box = pix.Fit(img.Size, image.Pt(max(view.X*2/5, 1), box.Y))
		}
		area := image.Rectangle{Max: box}.Add(image.Pt(margin, pad))
		shown := area
		if img != nil {
			shown = drawCover(gtx, img, area)
		} else {
			fillShape(gtx, corners(gtx, area, coverRadius).Op(gtx.Ops), colPanel)
			if err != nil {
				a.textIn(gtx, area.Inset(gtx.Dp(8)), "Cannot show the cover", 14, colDim, 2)
			}
		}
		drawPart(gtx, shown, text.part)
		if area := image.Rect(area.Max.X+margin, pad, view.X-margin, top); !area.Empty() {
			within(gtx, area, func(gtx layout.Context) { a.layoutText(gtx, d, text) })
		}
		title := textDp(gtx, 48)
		within(gtx, image.Rect(margin, top, view.X-margin, top+title), func(gtx layout.Context) {
			gtx.Constraints.Min = image.Point{}
			defer op.Offset(image.Pt(0, textDp(gtx, 21))).Push(gtx.Ops).Pop()
			layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(heading(a.th, text.what).Layout),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Label(a.th, 13, text.status)
					l.Color, l.MaxLines = colDim, 1
					return l.Layout(gtx)
				}),
			)
		})
		within(gtx, image.Rect(0, min(top+title, view.Y), view.X, view.Y), func(gtx layout.Context) {
			open = d.grid.layout(gtx, a.th, n, &a.in, cell)
		})
	})
	a.back.named, a.back.label = false, "Back"
	return open
}

// backName is where the button at the top left leads.
func (a *App) backName() string {
	from := a.view
	if from == viewComic {
		from = a.from
		if from == viewSeries {
			return a.library[a.series].Name
		}
	} else if from == viewSeries {
		from = viewLibrary
	}
	if from == viewServer {
		s := a.servers[a.source]
		n := len(s.folders) - 1
		if a.view == viewServer || (n > 0 && s.folders[n].single) {
			n--
		}
		if n > 0 && s.folders[n].title != "" {
			return s.folders[n].title
		}
		return s.Name
	}
	return "Library"
}

// coverShape is the shape that covers are shown in.
var coverShape = image.Pt(2, 3)

// nearCover reports whether an image can be cut to coverShape with little
// loss: at most a sixth of it.
func nearCover(size image.Point) bool {
	x, y := size.X*coverShape.Y, size.Y*coverShape.X
	return 6*min(x, y) >= 5*max(x, y)
}

// drawCover draws a cover in the middle of area, and returns where. Nearly all get
// exactly the same size, so that nothing moves when a sharper image, which often has
// a slightly different shape, takes the place of the first.
func drawCover(gtx layout.Context, img *pix.Image, area image.Rectangle) image.Rectangle {
	frame := coverFrame(img.Size, area)
	size := pix.Fit(img.Size, image.Pt(frame.Dx(), 0))
	if size.Y < frame.Dy() {
		size = pix.Fit(img.Size, image.Pt(0, frame.Dy()))
	}
	shape := corners(gtx, frame, coverRadius).Push(gtx.Ops)
	drawImage(gtx, img, center(size, frame))
	shape.Pop()
	coverEdge(gtx, frame)
	return frame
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

// layoutText puts the title, details, summary and buttons level with the middle of
// the cover. The summary scrolls if there is not enough room for it.
func (a *App) layoutText(gtx layout.Context, d *detail, text detailText) {
	size, gap := gtx.Constraints.Max, gtx.Dp(16)
	record := func(w layout.Widget) (int, op.CallOp) {
		gtx := gtx
		gtx.Constraints = layout.Constraints{Max: image.Pt(size.X, 1e6)}
		macro := op.Record(gtx.Ops)
		h := w(gtx).Size.Y
		return h, macro.Stop()
	}
	facts, drawFacts := record(func(gtx layout.Context) layout.Dimensions { return a.layoutFacts(gtx, text) })
	buttons, drawButtons := record(func(gtx layout.Context) layout.Dimensions { return a.layoutActions(gtx, d, text) })
	summary := material.Label(a.th, 14, text.summary)
	summary.LineHeight = 22
	wide := min(size.X, textDp(gtx, 560)) // Longer lines are hard to read.
	h := 0
	if text.summary != "" {
		mgtx := gtx
		mgtx.Constraints.Max.X = wide
		size.X, wide = wide, size.X
		h, _ = record(summary.Layout)
		size.X, wide = wide, size.X
		if h = min(h, size.Y-facts-buttons-2*gap); h < textDp(gtx, 22) {
			h = 0
		}
	}
	all := facts + gap + buttons
	if h > 0 {
		all += gap + h
	}
	y := max((size.Y-all)/2, 0)
	draw := func(h int, call op.CallOp) {
		at := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		at.Pop()
		y += h + gap
	}
	draw(facts, drawFacts)
	if h > 0 {
		within(gtx, image.Rect(0, y, wide, y+h), func(gtx layout.Context) {
			list := scrolling(a.th, &d.summary)
			list.AnchorStrategy = material.Overlay
			list.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions { return summary.Layout(gtx) })
		})
		y += h + gap
	}
	draw(buttons, drawButtons)
}

func (a *App) layoutFacts(gtx layout.Context, text detailText) layout.Dimensions {
	title := material.Label(a.th, 30, text.title)
	if gtx.Constraints.Max.X < textDp(gtx, 340) {
		title.TextSize = 22
	}
	title.Color, title.Font.Weight, title.MaxLines = colTitle, font.Bold, 2
	rows := []layout.FlexChild{layout.Rigid(title.Layout), layout.Rigid(layout.Spacer{Height: 6}.Layout)}
	for _, line := range text.lines {
		l := material.Label(a.th, 14, line)
		l.Color, l.MaxLines = colDim, 2
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 3}.Layout(gtx, l.Layout)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

// issueCount is next to the word "Issues", so it does not repeat that.
func issueCount(read, all int) string {
	if read == 0 {
		return fmt.Sprint(all)
	}
	return readCount(read, all)
}

// layoutActions has the main button, and the others next to it or else below it.
func (a *App) layoutActions(gtx layout.Context, d *detail, text detailText) layout.Dimensions {
	d.read.label, d.read.clicked = text.action, false
	all := text.buttons
	if text.action != "" {
		all = append([]*button{&d.read}, all...)
	}
	x, y, line, gap := 0, 0, 0, gtx.Dp(10)
	for _, b := range all {
		if w := b.width(gtx, a.th); x > 0 && x+w > gtx.Constraints.Max.X {
			x, y = 0, y+line+gap
		}
		at := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		gtx := gtx
		gtx.Constraints.Min.Y = textDp(gtx, mainHeight) // All are as high as the main one.
		size := b.layout(gtx, a.th).Size
		at.Pop()
		x, line = x+size.X+gap, size.Y
	}
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, y+line)}
}

func (a *App) layoutSeries(gtx layout.Context) {
	s := a.library[a.series]
	next, started, read := nextUnread(len(s.Issues), a.stateOf(s))
	text := detailText{title: s.Name, lines: s.Details(), what: "Issues", status: issueCount(read, len(s.Issues))}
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
	}, len(s.Issues), func(gtx layout.Context, i int) cellSpot {
		e := s.Issues[i]
		state := a.readState(e)
		return a.comicThumb(gtx, e, e.Info.IssueName(), readStatus(state, e.Pages), state.part(e.Pages))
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
		action, ok := a.in.next(gtx, keys.Blur, keys.Mark, keys.Continue, keys.Download)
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
		if action == keys.Download {
			a.get.clicked = true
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
	if a.get.clicked {
		a.get.clicked = false
		if b.get != nil {
			b.get()
		}
		if a.book != b || a.view != viewComic {
			return // It went to the one in the library.
		}
	}
	info := b.Info()
	text := detailText{
		title: info.Name(), lines: info.Details(), summary: info.Summary,
		action: "Read", what: "Pages", status: fmt.Sprint(b.PageCount()),
		buttons: []*button{&a.mark},
	}
	if b.get != nil {
		text.part, _ = a.downloadPart(b.entry())
		if a.get.label = a.downloadLabel(b.entry()); a.get.label != "" {
			text.buttons = append(text.buttons, &a.get)
		}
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
	}, b.PageCount(), func(gtx layout.Context, i int) cellSpot {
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
		return a.thumbnail(gtx, img, err, fmt.Sprint(i+1), "")
	})
	switch {
	case open >= 0:
		a.lookAt(open)
	case a.mark.clicked || a.get.clicked:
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
