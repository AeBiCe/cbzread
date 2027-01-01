package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"cbzread/internal/keys"
	"cbzread/internal/pix"
)

type mode int

const (
	paged mode = iota
	twoPages
	webtoon
	modes
)

func (m mode) String() string {
	return [...]string{"One page", "Two pages", "Webtoon"}[m]
}

// fit is how a page fills the window at 100% zoom, outside webtoon mode.
type fit int

const (
	fitPage fit = iota // all of it is visible
	fitWidth
	fitHeight
	fits
)

func (f fit) String() string {
	return [...]string{"Fit page", "Fit width", "Fit height"}[f]
}

// box is what a page has to fit in. A zero dimension is unlimited.
func (f fit) box(view image.Point) image.Point {
	switch f {
	case fitWidth:
		view.Y = 0
	case fitHeight:
		view.X = 0
	}
	return view
}

// column is how wide the pages of a webtoon are at 100% zoom.
type column int

const (
	columnNormal column = iota // comfortable to read, also in a wide window
	columnPage                 // all of a page is visible
	columnWidth
	columns
)

func (c column) String() string {
	return [...]string{"Narrow column", "Fit page", "Fit width"}[c]
}

const (
	stripWidth = unit.Dp(800) // of the normal column
	maxZoom    = 8
	zoomStep   = 1.25
	far        = 1e9 // a pan that is certain to be clamped to the edge
)

// reader shows one comic, a page at a time or as one long strip.
type reader struct {
	mode    mode
	fit     fit
	column  column  // the same for webtoon mode
	shifted bool    // two pages start with the cover instead of the page after it
	page    int     // the first on screen, if there are two
	at      float32 // how far through the comic, from 0 to 1
	showBar bool
	zoom    float32

	// pan moves the image from the middle of the window. room is how far it
	// can go in each direction before the image's edge shows. In webtoon mode
	// only X is used; the strip has its own position.
	pan   f32.Point
	room  f32.Point
	strip layout.List
	// Movement still to come after a key press or a notch of the mouse wheel.
	glideX, glideY glide
	clock          frameClock

	moved    time.Time // when the pointer last did
	press    f32.Point // where the pointer went down
	last     f32.Point
	pressed  bool
	dragging bool
	scrolled bool                     // the strip, in this frame
	wheel    float32                  // wheel movement towards the next page turn
	fingers  map[pointer.ID]f32.Point // on the screen
	spread   float32                  // how far two of them were apart
	hold     time.Time                // no page turns by wheel before this

	// What the strip was fitted to in the last frame.
	laidIn image.Point
	laidAs column

	showPane bool
	pane     grid // thumbnails beside the page

	top     int         // the height of the bar above the pages, if it is shown
	whole   image.Point // the window, with the bars
	card    bool        // the end card is shown
	cardTag bool
	ended   time.Time // when the user last tried to go past the end

	guide guide
	// failed is why there is no page to show, if that is so.
	failed error

	slider  gesture.Drag
	topTag  bool
	downTag bool
}

func newReader() reader {
	return reader{showBar: true, zoom: 1, strip: layout.List{Axis: layout.Vertical}, pane: grid{caption: 32, always: true}}
}

func (r *reader) stop() {
	r.glideX.stop()
	r.glideY.stop()
}

// jump goes to the start of a page.
func (r *reader) jump(page int) {
	r.page, r.wheel, r.card = page, 0, false
	r.stop()
	r.strip.Position = layout.Position{First: page, BeforeEnd: true}
	if r.mode == webtoon {
		return // Keep the column that the reader has chosen.
	}
	r.pan = f32.Pt(far, far)
}

func (r *reader) setMode(m mode) {
	r.mode, r.zoom, r.pan = m, 1, f32.Point{}
	r.jump(r.page)
}

func (r *reader) setFit(f fit) {
	r.fit, r.zoom = f, 1
	r.jump(r.page)
}

func (r *reader) setColumn(c column) {
	r.column, r.zoom, r.pan = c, 1, f32.Point{}
	if r.stop(); c == columnPage {
		r.jump(r.page)
	}
}

// zoomTo changes the zoom and keeps the point at, measured from the middle of
// the window, in place.
func (r *reader) zoomTo(zoom float32, at f32.Point) {
	zoom = min(max(zoom, 1), maxZoom)
	if r.mode == webtoon {
		zoom = min(max(zoom, 0.4), maxZoom)
	}
	by := zoom / r.zoom
	r.pan = at.Sub(at.Sub(r.pan).Mul(by))
	r.stop()
	r.zoom = zoom
}

// paneWidth fits one column of thumbnails and a scroll bar.
const paneWidth = cellW + 20

// hideAfter is how long the mouse pointer stays on a page without moving.
const hideAfter = 1500 * time.Millisecond

// layoutReader shows the pages, with the thumbnail pane to their left if that
// is open.
func (a *App) layoutReader(gtx layout.Context) {
	r, b, view := &a.reader, a.book, gtx.Constraints.Max
	left := 0
	if r.showPane {
		left = min(gtx.Dp(paneWidth), view.X/2)
	}
	// The pages come first, so that they load before the thumbnails.
	within(gtx, image.Rect(left, 0, view.X, view.Y), a.layoutReading)
	if left == 0 || a.view != viewReader {
		return
	}
	if r.pane.selected != r.page {
		r.pane.sel(r.page)
	}
	within(gtx, image.Rect(0, 0, left, view.Y), func(gtx layout.Context) {
		line := gtx.Dp(1)
		fillRect(gtx, image.Rect(left-line, 0, left, view.Y), colPanel)
		clicked := r.pane.layout(gtx, a.th, b.PageCount(), nil, func(gtx layout.Context, i int) {
			img, err := a.cache.Get(pix.Key{Book: b.ID(), Page: i, Use: pix.Thumb}, thumbBox(gtx), b.fetch(i, thumbBox(gtx).X))
			a.thumbnail(gtx, img, err, fmt.Sprint(i+1), "")
		})
		if clicked >= 0 {
			a.jumpTo(clicked)
			a.host.Invalidate()
		}
	})
}

func (r *reader) togglePane() {
	r.showPane = !r.showPane
	r.pane.sel(r.page)
}

func (a *App) layoutReading(gtx layout.Context) {
	r := &a.reader
	view := gtx.Constraints.Max
	a.readerKeys(gtx)
	a.readerPointer(gtx)
	a.sliderInput(gtx)

	// The pages are between the bars, as long as those are there.
	bars := r.showBar
	var top op.CallOp
	var act func()
	height := 0
	if bars {
		macro := op.Record(gtx.Ops)
		height, act = a.layoutTools(gtx)
		top = macro.Stop()
	}
	r.setTop(height)
	pages := r.inner(gtx)

	area := clip.Rect{Max: view}.Push(gtx.Ops)
	a.animate(gtx)
	a.place.scrolled = a.place.scrolled || r.scrolled
	r.scrolled = false
	r.guide.areas, r.failed = r.guide.areas[:0], nil
	r.whole = view
	within(gtx, pages, func(gtx layout.Context) {
		if r.mode == webtoon {
			a.layoutStrip(gtx)
		} else {
			a.layoutPage(gtx)
			r.at = 1
			if n := a.book.PageCount(); n > 1 {
				r.at = float32(a.reached()) / float32(n-1)
			}
		}
		a.layoutGuide(gtx)
	})
	// This goes on top, so that all input comes here and none to the list.
	event.Op(gtx.Ops, r)
	if idle := gtx.Now.Sub(r.moved); idle >= hideAfter {
		pointer.CursorNone.Add(gtx.Ops)
	} else if gtx.Execute(op.InvalidateCmd{At: r.moved.Add(hideAfter)}); r.room != (f32.Point{}) {
		pointer.CursorAllScroll.Add(gtx.Ops)
	}
	area.Pop()
	if r.failed != nil {
		a.failure(gtx, fmt.Sprintf("Cannot show page %d", r.page+1), r.failed.Error(), &a.retry)
		if a.retry.clicked {
			a.retry.clicked = false
			a.cache.Retry()
			a.host.Invalidate()
		}
	}
	a.layoutBackTo(gtx)
	if r.card {
		a.layoutEnd(gtx)
	} else {
		a.layoutNext(gtx)
	}
	if !bars {
		a.drawBar(gtx, image.Rect(0, view.Y-gtx.Dp(3), view.X, view.Y))
		return
	}
	a.layoutSlider(gtx)
	top.Add(gtx.Ops)
	act()
}

// inner is the part of the window for the pages.
func (r *reader) inner(gtx layout.Context) image.Rectangle {
	view := gtx.Constraints.Max
	bottom := 0
	if r.top > 0 {
		bottom = gtx.Dp(sliderHeight)
	}
	return image.Rect(0, min(r.top, view.Y), view.X, max(view.Y-bottom, r.top, 1))
}

// middle is the middle of that.
func (r *reader) middle(gtx layout.Context) f32.Point {
	in := r.inner(gtx)
	return layout.FPt(in.Min.Add(in.Max)).Mul(0.5)
}

// setTop makes room for the bars, or takes it away. What is on screen of a strip
// stays where it is, unless it is at the start.
func (r *reader) setTop(height int) {
	// Pages that fill the window get another size instead.
	if pos := &r.strip.Position; r.mode == webtoon && r.column != columnPage && height != r.top && (pos.First > 0 || pos.Offset > 0) {
		pos.Offset += height - r.top
		pos.BeforeEnd = true
	}
	r.top = height
}

// layoutTools draws the bar at the top. It returns its height, and what to do once
// everything is drawn.
func (a *App) layoutTools(gtx layout.Context) (int, func()) {
	r, b := &a.reader, a.book
	macro := op.Record(gtx.Ops)
	a.thumbs.active = r.showPane
	gtx.Constraints.Min.Y = 0
	status := ""
	if r.zoom != 1 {
		status = fmt.Sprintf("%.0f%%", r.zoom*100)
	}
	left := []*button{&a.back, &a.thumbs}
	if r.mode == twoPages {
		a.shift.active = r.shifted
		left = append(left, &a.shift)
	}
	var right []*button
	if b.shelf.beside(-1) >= 0 {
		right = append(right, &a.previous)
	}
	if b.shelf.beside(1) >= 0 {
		right = append(right, &a.next)
	}
	dims := a.headerWith(gtx, b.Info().Name(), status, true, left, append(right, &a.full, &a.menu))
	call := macro.Stop()
	top := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &r.topTag) // Keep clicks from reaching the page.
	fillRect(gtx, image.Rectangle{Max: dims.Size}, colBg)
	call.Add(gtx.Ops)
	top.Pop()
	return dims.Size.Y, func() {
		clicked := func(b *button) bool {
			on := b.clicked
			b.clicked = false
			return on
		}
		switch {
		case clicked(&a.shift):
			a.shiftPairs()
		case clicked(&a.thumbs):
			r.togglePane()
			a.host.Invalidate()
		case clicked(&a.full):
			a.host.ToggleFullscreen()
		case clicked(&a.back):
			a.goBack()
		case clicked(&a.previous):
			a.readBeside(-1)
		case clicked(&a.next):
			a.readBeside(1)
		}
	}
}

// drawBar draws the progress bar in rect.
func (a *App) drawBar(gtx layout.Context, rect image.Rectangle) {
	fillRect(gtx, rect, color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0x60})
	rect.Max.X = rect.Min.X + int(a.reader.at*float32(rect.Dx()))
	fillRect(gtx, rect, colAccent)
}

const sliderHeight = unit.Dp(44)

// sliderTrack is the horizontal range of the slider.
func sliderTrack(gtx layout.Context) (x0, x1 int) {
	return textDp(gtx, 110), max(gtx.Constraints.Max.X-gtx.Dp(24), textDp(gtx, 110)+1)
}

func (a *App) sliderInput(gtx layout.Context) {
	r := &a.reader
	for {
		e, ok := r.slider.Update(gtx.Metric, gtx.Source, gesture.Horizontal)
		if !ok {
			return
		}
		if e.Kind != pointer.Press && e.Kind != pointer.Drag {
			continue
		}
		x0, x1 := sliderTrack(gtx)
		at := (e.Position.X - float32(x0)) / float32(x1-x0)
		n := a.book.PageCount()
		page := int(min(max(at, 0), 1)*float32(n-1) + 0.5)
		if first, last := a.spread(r.page); page < first || page > last {
			a.jumpTo(page)
		}
	}
}

// layoutSlider draws the progress bar with a handle and the page number.
func (a *App) layoutSlider(gtx layout.Context) {
	r, view, h := &a.reader, gtx.Constraints.Max, gtx.Dp(sliderHeight)
	within(gtx, image.Rect(0, view.Y-h, view.X, view.Y), func(gtx layout.Context) {
		event.Op(gtx.Ops, &r.downTag)
		fillRect(gtx, image.Rect(0, 0, view.X, h), colBg)
		x0, x1 := sliderTrack(gtx)
		label := image.Rect(0, h/2-textDp(gtx, 10), x0, h)
		page := fmt.Sprint(r.page + 1)
		if last := a.reached(); last != r.page {
			page += fmt.Sprintf("–%d", last+1)
		}
		a.textIn(gtx, label, fmt.Sprintf("%s / %d", page, a.book.PageCount()), 14, colText, 1)
		t := gtx.Dp(2)
		a.drawBar(gtx, image.Rect(x0, h/2-t, x1, h/2+t))
		x, knob := x0+int(r.at*float32(x1-x0)), gtx.Dp(7)
		fillShape(gtx, corners(gtx, image.Rect(x-knob, h/2-knob, x+knob, h/2+knob), 7).Op(gtx.Ops), colAccent)
		pointer.CursorPointer.Add(gtx.Ops)
		r.slider.Add(gtx.Ops)
	})
}

// spread returns the first and last page of those shown together with page p.
// They are the same outside two-page mode. The cover and pages that are wider
// than high stand alone; pages of an unknown size count as narrow.
func (a *App) spread(p int) (first, last int) {
	if a.reader.mode != twoPages {
		return p, p
	}
	b := a.book
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(b.sizes)
	wide := func(i int) bool { return b.sizes[i].X > b.sizes[i].Y }
	for first = 0; first < n; first = last + 1 {
		last = first
		cover := first == 0 && !a.reader.shifted
		if !cover && first+1 < n && !wide(first) && !wide(first+1) {
			last++
		}
		if p <= last {
			return first, last
		}
	}
	return p, p
}

// reached is the last page on screen.
func (a *App) reached() int {
	_, last := a.spread(a.reader.page)
	return last
}

// layoutPage shows one page, or two next to each other. At 100% zoom their size
// depends on the fit.
func (a *App) layoutPage(gtx layout.Context) {
	r, b := &a.reader, a.book
	view := gtx.Constraints.Max
	// While zooming, load only every doubling and let the GPU do the rest.
	full := r.fit.box(view)
	// It is loaded for the whole window, so that it need not be again when the
	// bars go away.
	box := r.fit.box(r.whole)
	if r.zoom > 1 {
		box = box.Mul(1 << int(math.Ceil(math.Log2(float64(r.zoom)))))
	}
	get := func(i int) (*pix.Image, error) {
		box := box
		if first, last := a.spread(i); first != last {
			box.X /= 2
		}
		img, err := a.cache.Get(pix.Key{Book: b.ID(), Page: i}, box, b.fetch(i, box.X))
		if _, known := b.size(i); !known && img != nil {
			b.setSize(i, img.Size)
			a.host.Invalidate() // It may be a wide page.
		}
		return img, err
	}
	first, last := a.spread(r.page)
	r.page = first
	img, err := get(first)
	var img2 *pix.Image
	var err2 error
	if last != first {
		img2, err2 = get(last)
	}
	switch {
	case img == nil && img2 == nil && err != nil:
		r.failed = err
	case img == nil && img2 == nil:
		a.centered(gtx, fmt.Sprintf("Loading page %d", first+1))
	case last == first:
		area := r.place(pix.Fit(img.Size, full), view)
		drawImage(gtx, img, area)
		r.guide.areas = append(r.guide.areas, pageArea{first, area})
	default:
		// Both get the same height.
		shape := func(i int, img, other *pix.Image) float64 {
			size, known := b.size(i)
			if img != nil {
				size = img.Size
			} else if !known {
				size = other.Size
			}
			return float64(size.X) / float64(size.Y)
		}
		w1, w2 := shape(first, img, img2), shape(last, img2, img)
		both := r.place(pix.Fit(image.Pt(int((w1+w2)*10000), 10000), full), view)
		left, right := both, both
		left.Max.X = both.Min.X + int(math.Round(float64(both.Dx())*w1/(w1+w2)))
		right.Min.X = left.Max.X
		a.halfPage(gtx, img, err, first, left)
		a.halfPage(gtx, img2, err2, last, right)
		r.guide.areas = append(r.guide.areas, pageArea{first, left}, pageArea{last, right})
	}
	for _, i := range []int{last + 1, last + 2, first - 1, first - 2} {
		if i >= 0 && i < b.PageCount() && (r.mode == twoPages || i != first-2) {
			get(i)
		}
	}
}

// place returns where to draw something that has this size at 100% zoom.
func (r *reader) place(fit, view image.Point) image.Rectangle {
	size := image.Pt(int(float32(fit.X)*r.zoom), int(float32(fit.Y)*r.zoom))
	r.clamp(size, view)
	return center(size, image.Rectangle{Max: view}).Add(r.pan.Round())
}

// halfPage shows one of two pages, which may still be loading.
func (a *App) halfPage(gtx layout.Context, img *pix.Image, err error, i int, area image.Rectangle) {
	if img != nil {
		drawImage(gtx, img, area)
		return
	}
	fillRect(gtx, area, colPanel)
	msg := fmt.Sprintf("Loading page %d", i+1)
	if err != nil {
		msg = fmt.Sprintf("Cannot show page %d: %v", i+1, err)
	}
	a.textIn(gtx, area.Inset(gtx.Dp(16)), msg, 14, colDim, 4)
}

// clamp keeps the edges of an image out of the window, or centers it if it is
// smaller than the window.
func (r *reader) clamp(size, view image.Point) {
	limit := func(pan, size, view float32) (float32, float32) {
		room := max((size-view)/2, 0)
		return min(max(pan, -room), room), room
	}
	r.pan.X, r.room.X = limit(r.pan.X, float32(size.X), float32(view.X))
	r.pan.Y, r.room.Y = limit(r.pan.Y, float32(size.Y), float32(view.Y))
}

// pageIn is the size of page i in a strip with the given column.
func (a *App) pageIn(gtx layout.Context, i int, c column, view image.Point, zoom float32) image.Point {
	box := image.Pt(view.X, 0)
	switch c {
	case columnNormal:
		box.X = min(gtx.Dp(stripWidth), view.X)
	case columnPage:
		box.Y = max(int(float32(view.Y)*zoom), 1)
	}
	box.X = max(int(float32(box.X)*zoom), 1)
	return a.pageSize(i, box)
}

// pageSize is the size of page i if it has to fit in box.
func (a *App) pageSize(i int, box image.Point) image.Point {
	size, known := a.book.size(i)
	if !known {
		size = image.Pt(2, 3) // The usual shape of a comic page.
	}
	return pix.Fit(size, box)
}

// layoutStrip shows the pages below each other without gaps.
func (a *App) layoutStrip(gtx layout.Context) {
	r, b := &a.reader, a.book
	view := gtx.Constraints.Max
	if pos := &r.strip.Position; r.laidIn != (image.Point{}) && (r.laidIn != view || r.laidAs != r.column) {
		// The window, the thumbnail pane or the column changed size; keep the place.
		before := a.pageIn(gtx, pos.First, r.laidAs, r.laidIn, 1).Y
		pos.Offset = pos.Offset * a.pageIn(gtx, pos.First, r.column, view, 1).Y / before
	}
	r.laidIn, r.laidAs = view, r.column
	size := func(i int) image.Point { return a.pageIn(gtx, i, r.column, view, r.zoom) }
	widest := 0
	for i := r.strip.Position.First; i < b.PageCount() && i <= r.strip.Position.First+max(r.strip.Position.Count, 1); i++ {
		widest = max(widest, size(i).X)
	}
	r.clamp(image.Pt(widest, 0), view)
	get := func(i int) (*pix.Image, error) {
		box := image.Pt(size(i).X, 0)
		if r.column == columnPage {
			// As in the other modes, it need not be loaded again without the bars.
			box = layout.FPt(image.Pt(view.X, r.whole.Y)).Mul(r.zoom).Round()
		}
		img, err := a.cache.Get(pix.Key{Book: b.ID(), Page: i}, box, b.fetch(i, box.X))
		// Knowing the shape before a page comes into view keeps it from
		// pushing others around.
		if _, known := b.size(i); !known && img != nil {
			b.setSize(i, img.Size)
		}
		return img, err
	}
	last := 0
	r.strip.Layout(gtx, b.PageCount(), func(gtx layout.Context, i int) layout.Dimensions {
		last = max(last, i)
		img, err := get(i)
		size := size(i)
		area := image.Rectangle{Max: size}.Add(image.Pt((view.X-size.X)/2+r.pan.Round().X, 0))
		if img != nil {
			drawImage(gtx, img, area)
		} else {
			fillRect(gtx, area, colPanel)
			msg := fmt.Sprintf("Loading page %d", i+1)
			if err != nil {
				msg = fmt.Sprintf("Cannot show page %d: %v", i+1, err)
			}
			a.textIn(gtx, area.Inset(gtx.Dp(16)), msg, 14, colDim, 4)
		}
		return layout.Dimensions{Size: image.Pt(view.X, size.Y)}
	})

	// The current page is the one in the middle of the window, unless the end
	// has been reached.
	pos := r.strip.Position
	y := -pos.Offset
	for i := pos.First; i < b.PageCount() && y <= view.Y/2; i++ {
		h := size(i).Y
		r.page = i
		r.at = (float32(i) + min(max(float32(view.Y/2-y)/float32(h), 0), 1)) / float32(b.PageCount())
		y += h
	}
	if pos.First+pos.Count == b.PageCount() && pos.OffsetLast >= 0 {
		r.page, r.at = b.PageCount()-1, 1
	} else if pos.First == 0 && pos.Offset == 0 {
		r.at = 0
	}
	// Load a few screens ahead, so that fast scrolling does not catch up, and
	// one page behind.
	for i, ahead := last+1, 0; i < b.PageCount() && i <= last+10 && (ahead < 4*view.Y || i <= last+2); i++ {
		ahead += size(i).Y
		get(i)
	}
	if pos.First > 0 {
		get(pos.First - 1)
	}
}

// move scrolls by whole pixels: right and down for positive distances.
func (r *reader) move(x, y int) {
	r.pan.X -= float32(x)
	if r.mode == webtoon {
		r.scrolled = r.scrolled || y != 0
		r.strip.Position.Offset += y
		r.strip.Position.BeforeEnd = true
	} else {
		r.pan.Y -= float32(y)
	}
}

// animate continues any gliding movement.
func (a *App) animate(gtx layout.Context) {
	r := &a.reader
	moving := r.glideX.moving() || r.glideY.moving()
	dt := r.clock.tick(gtx.Now, moving)
	if !moving {
		return
	}
	r.move(r.glideX.step(dt), r.glideY.step(dt))
	gtx.Execute(op.InvalidateCmd{})
}

// turn goes to the next page or pages, or back if n is negative. Going back
// when zoomed in starts at the end of the page if fromEnd is set.
func (a *App) turn(n int, fromEnd bool) {
	r := &a.reader
	a.place.looking = false
	first, last := a.spread(r.page)
	to := last + 1
	if n < 0 {
		to, _ = a.spread(max(first-1, 0))
	}
	if r.card && n < 0 {
		r.card = false
		return
	}
	if to >= a.book.PageCount() {
		if rest := -r.strip.Position.OffsetLast; r.mode == webtoon && !a.atEnd() && rest > 0 {
			r.glideY.add(float32(rest))
		} else {
			a.pastEnd()
		}
		return
	}
	if to == first {
		return
	}
	r.jump(to)
	r.showBar = false
	if fromEnd && n < 0 && r.mode != webtoon {
		r.pan = f32.Pt(-r.pan.X, -r.pan.Y)
	}
}

// atEdge reports whether a pan cannot move further by d. A few pixels do not
// count: when a page has loaded at a new size, its shape is rounded differently.
func atEdge(pan, room, d float32) bool {
	const slack = 4
	return (d > 0 && pan <= slack-room) || (d < 0 && pan >= room-slack)
}

// scrollY scrolls, or turns the page if there is nothing left to scroll.
func (a *App) scrollY(d float32) {
	r := &a.reader
	if r.card || (r.mode == webtoon && d > 0 && a.atEnd()) || (r.mode != webtoon && atEdge(r.pan.Y, r.room.Y, d)) {
		a.turn(sign(d), true)
		return
	}
	r.glideY.add(d)
	r.showBar = false
}

// scrollX is scrollY for the horizontal direction.
func (a *App) scrollX(d float32) {
	r := &a.reader
	if r.room.X == 0 || (r.mode != webtoon && atEdge(r.pan.X, r.room.X, d)) {
		a.turn(sign(d), true)
		return
	}
	r.glideX.add(d)
}

func sign(d float32) int {
	if d < 0 {
		return -1
	}
	return 1
}

func (a *App) readerKeys(gtx layout.Context) {
	r := &a.reader
	for {
		action, ok := a.in.next(gtx, keys.Left, keys.Right, keys.Up, keys.Down, keys.PageUp, keys.PageDown,
			keys.HalfUp, keys.HalfDown, keys.First, keys.Last, keys.Select,
			keys.OnePage, keys.TwoPages, keys.Webtoon, keys.NextMode, keys.ShiftPairs, keys.Fit, keys.NextIssue, keys.PreviousIssue,
			keys.Thumbnails, keys.Bars, keys.ZoomIn, keys.ZoomOut, keys.ZoomReset, keys.NextBubble, keys.PreviousBubble)
		if !ok {
			return
		}
		if r.guide.on {
			switch action {
			case keys.Right, keys.Down, keys.PageDown, keys.Select:
				action = keys.NextBubble
			case keys.Left, keys.Up, keys.PageUp:
				action = keys.PreviousBubble
			}
		}
		height := float32(gtx.Constraints.Max.Y)
		screen := height * 0.85
		if r.mode == webtoon && r.column == columnPage && r.zoom == 1 {
			screen = height // From page to page.
		}
		line := float32(gtx.Dp(120))
		switch action {
		case keys.Right:
			a.scrollX(line)
		case keys.Left:
			a.scrollX(-line)
		case keys.Down:
			a.scrollY(line)
		case keys.Up:
			a.scrollY(-line)
		case keys.HalfDown:
			a.scrollY(height / 2)
		case keys.HalfUp:
			a.scrollY(-height / 2)
		case keys.PageDown:
			a.scrollY(screen)
		case keys.PageUp:
			a.scrollY(-screen)
		case keys.First:
			a.jumpTo(0)
		case keys.Last:
			a.jumpTo(a.book.PageCount() - 1)
		case keys.OnePage:
			a.setBookMode(paged)
		case keys.TwoPages:
			a.setBookMode(twoPages)
		case keys.Webtoon:
			a.setBookMode(webtoon)
		case keys.NextMode:
			a.setBookMode((r.mode + 1) % modes)
		case keys.ShiftPairs:
			a.shiftPairs()
		case keys.Fit:
			if r.mode == webtoon {
				a.setBookColumn((r.column + 1) % columns)
			} else {
				a.setBookFit((r.fit + 1) % fits)
			}
		case keys.Bars:
			r.showBar = !r.showBar
		case keys.NextIssue:
			a.readBeside(1)
		case keys.PreviousIssue:
			a.readBeside(-1)
		case keys.Select:
			if a.atEnd() {
				a.readBeside(1)
			}
		case keys.NextBubble:
			a.stepBubble(1)
		case keys.PreviousBubble:
			a.stepBubble(-1)
		case keys.Thumbnails:
			r.togglePane()
		case keys.ZoomIn:
			a.zoomBy(gtx, zoomStep, f32.Point{})
		case keys.ZoomOut:
			a.zoomBy(gtx, 1/zoomStep, f32.Point{})
		case keys.ZoomReset:
			a.zoomBy(gtx, 1/r.zoom, f32.Point{})
		}
	}
}

// zoomBy zooms around at, which is measured from the middle of the window.
func (a *App) zoomBy(gtx layout.Context, by float32, at f32.Point) {
	r := &a.reader
	old := r.zoom
	zoom := old * by
	if zoom > 0.99 && zoom < 1.01 {
		zoom = 1 // Rounding errors must not leave the page slightly zoomed.
	}
	r.zoomTo(zoom, at)
	if r.mode == webtoon {
		// Keep the part of the strip under the pointer in place.
		y := at.Y + float32(r.inner(gtx).Dy())/2
		pos := &r.strip.Position
		pos.Offset = int((float32(pos.Offset)+y)*r.zoom/old - y)
		pos.BeforeEnd = true
	}
}

func (a *App) readerPointer(gtx layout.Context) {
	r := &a.reader
	view := layout.FPt(gtx.Constraints.Max)
	everything := pointer.ScrollRange{Min: -1e6, Max: 1e6}
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  r,
			Kinds:   pointer.Move | pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll,
			ScrollX: everything, ScrollY: everything,
		})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		if e.Kind != pointer.Scroll {
			r.moved = gtx.Now
		}
		switch e.Kind {
		case pointer.Press:
			r.pressed = e.Source == pointer.Touch || e.Buttons.Contain(pointer.ButtonPrimary)
			r.dragging, r.press, r.last = false, e.Position, e.Position
			r.stop()
			if e.Source == pointer.Touch {
				if r.fingers == nil {
					r.fingers = map[pointer.ID]f32.Point{}
				}
				if r.fingers[e.PointerID] = e.Position; len(r.fingers) > 1 {
					r.pressed, r.spread = false, 0 // Two fingers zoom.
				}
			}
		case pointer.Drag:
			if r.pinch(e) {
				a.zoomPinch(gtx)
				continue
			}
			// Without anything to move, this may be a swipe or a shaky click.
			if !r.pressed || (r.mode != webtoon && r.room == f32.Point{}) {
				continue
			}
			moved, slop := e.Position.Sub(r.press), float32(gtx.Dp(6))
			if !r.dragging && moved.X*moved.X+moved.Y*moved.Y > slop*slop {
				r.dragging = true
				gtx.Execute(pointer.GrabCmd{Tag: r, ID: e.PointerID})
			}
			if r.dragging {
				d := r.last.Sub(e.Position).Round()
				r.move(d.X, d.Y)
				r.last = r.last.Sub(layout.FPt(d))
			}
		case pointer.Release:
			delete(r.fingers, e.PointerID)
			moved := e.Position.Sub(r.press)
			switch {
			case !r.pressed:
			case r.isSwipe(gtx, moved):
				a.turn(-sign(moved.X), false)
			case r.dragging || moved.X*moved.X+moved.Y*moved.Y > float32(gtx.Dp(24)*gtx.Dp(24)):
			case !a.clickBubble(gtx, r.press.Round().Sub(image.Pt(0, r.top))):
				a.clickPage(r.press.X / view.X)
			}
			r.pressed, r.dragging = false, false
		case pointer.Cancel:
			clear(r.fingers)
			r.pressed, r.dragging = false, false
		case pointer.Scroll:
			a.wheel(gtx, e)
		}
	}
}

// isSwipe reports whether a movement turns the page: sideways, if the page itself
// cannot move that way.
func (r *reader) isSwipe(gtx layout.Context, moved f32.Point) bool {
	x, y := max(moved.X, -moved.X), max(moved.Y, -moved.Y)
	return r.mode != webtoon && r.room.X == 0 && x > float32(gtx.Dp(40)) && x > 2*y
}

// pinch notes where a finger is, and reports whether there are two.
func (r *reader) pinch(e pointer.Event) bool {
	if _, ok := r.fingers[e.PointerID]; !ok || e.Source != pointer.Touch {
		return false
	}
	r.fingers[e.PointerID] = e.Position
	return len(r.fingers) == 2
}

// zoomPinch zooms by how far the two fingers moved apart.
func (a *App) zoomPinch(gtx layout.Context) {
	r := &a.reader
	var at []f32.Point
	for _, p := range r.fingers {
		at = append(at, p)
	}
	d := at[0].Sub(at[1])
	apart := float32(math.Hypot(float64(d.X), float64(d.Y)))
	if by := apart / max(r.spread, 1); r.spread > 0 {
		if by > 0.98 && by < 1.02 {
			return // Collect small movements.
		}
		a.zoomBy(gtx, apart/r.spread, at[0].Add(at[1]).Mul(0.5).Sub(r.middle(gtx)))
	}
	r.spread = apart
}

// clickPage handles a click at x, from 0 at the left edge to 1 at the right.
func (a *App) clickPage(x float32) {
	r := &a.reader
	switch {
	case r.mode == webtoon || (x >= 1.0/3 && x < 2.0/3):
		r.showBar = !r.showBar
	case x < 1.0/3:
		a.turn(-1, false)
	default:
		a.turn(1, false)
	}
}

func (a *App) wheel(gtx layout.Context, e pointer.Event) {
	r := &a.reader
	if e.Modifiers.Contain(key.ModCtrl) {
		// A notch of a mouse wheel is much more than a touchpad movement.
		by := math.Exp(-float64(e.Scroll.Y) / float64(gtx.Dp(400)))
		a.zoomBy(gtx, float32(min(max(by, 0.8), 1.25)), e.Position.Sub(r.middle(gtx)))
		return
	}
	if e.Scroll.X != 0 {
		a.scrollWheel(gtx, &r.glideX, e.Scroll.X, func(n int) { r.move(n, 0) })
	}
	if r.card {
		// Going on by wheel would be too easy to do by accident.
		if e.Scroll.Y < 0 && !gtx.Now.Before(r.hold) {
			a.turn(-1, true)
			r.hold = gtx.Now.Add(300 * time.Millisecond)
		}
		return
	}
	if (r.mode == webtoon && !(e.Scroll.Y > 0 && a.atEnd())) || (r.mode != webtoon && !atEdge(r.pan.Y, r.room.Y, e.Scroll.Y)) {
		a.scrollWheel(gtx, &r.glideY, e.Scroll.Y, func(n int) { r.move(0, n) })
		// Stop at the edge for a moment before turning the page.
		r.wheel, r.hold = 0, gtx.Now.Add(300*time.Millisecond)
		return
	}
	// Touchpads send many small movements, so collect them, and wait a moment
	// after each turn so one swipe does not skip several pages.
	if gtx.Now.Before(r.hold) {
		return
	}
	r.wheel += e.Scroll.Y
	if limit := float32(gtx.Dp(40)); r.wheel >= limit || r.wheel <= -limit {
		r.hold = gtx.Now.Add(200 * time.Millisecond)
		a.turn(sign(r.wheel), true)
		r.wheel = 0
	}
}

// wheelNotch is the least that Gio reports for one step of a mouse wheel.
// Touchpads send smaller movements, many times a second.
const wheelNotch = 60

// scrollWheel scrolls by d. A mouse wheel moves in steps, which are eased. A
// touchpad must follow the fingers directly.
func (a *App) scrollWheel(gtx layout.Context, g *glide, d float32, move func(int)) {
	// Gio reports distances without the display's scale.
	px := d * gtx.Metric.PxPerDp
	if d >= wheelNotch || d <= -wheelNotch {
		g.add(px)
		return
	}
	move(g.direct(px))
}
