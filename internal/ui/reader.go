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

	"cbzread/internal/pix"
)

type mode int

const (
	paged mode = iota
	webtoon
)

func (m mode) String() string {
	return [...]string{"Pages", "Webtoon"}[m]
}

// fit is how a page fills the window at 100% zoom, outside webtoon mode.
type fit int

const (
	fitPage fit = iota // all of it is visible
	fitWidth
	fitHeight
)

var fitNames = [...]string{"", "width", "height"} // as saved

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

const (
	stripWidth = unit.Dp(800) // of a webtoon at 100% zoom
	maxZoom    = 8
	zoomStep   = 1.25
	far        = 1e9 // a pan that is certain to be clamped to the edge
)

// reader shows one comic, a page at a time or as one long strip.
type reader struct {
	mode    mode
	fit     fit
	page    int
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

	press    f32.Point // where the pointer went down
	last     f32.Point
	pressed  bool
	dragging bool
	vim      vim
	wheel    float32   // wheel movement towards the next page turn
	hold     time.Time // no page turns by wheel before this

	base int // width of the strip at 100% zoom in the last frame

	showPane bool
	pane     grid // thumbnails beside the page

	slider  gesture.Drag
	topTag  bool
	downTag bool
}

func newReader() reader {
	return reader{showBar: true, zoom: 1, strip: layout.List{Axis: layout.Vertical}, pane: grid{caption: 32}}
}

func (r *reader) stop() {
	r.glideX.stop()
	r.glideY.stop()
}

// jump goes to the start of a page.
func (r *reader) jump(page int) {
	r.page, r.wheel = page, 0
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
		clicked := r.pane.layout(gtx, a.th, b.PageCount(), false, func(gtx layout.Context, i int) {
			img, err := a.cache.Get(pix.Key{Book: b.ID(), Page: i, Use: pix.Thumb}, thumbBox(gtx), b.fetch(i, thumbBox(gtx).X))
			a.thumbnail(gtx, img, err, fmt.Sprint(i+1), "")
		})
		if clicked >= 0 {
			r.jump(clicked)
			a.host.Invalidate()
		}
	})
}

func (r *reader) togglePane() {
	r.showPane = !r.showPane
	r.pane.sel(r.page)
}

func (a *App) layoutReading(gtx layout.Context) {
	r, b := &a.reader, a.book
	view := gtx.Constraints.Max
	a.readerKeys(gtx)
	a.readerPointer(gtx)
	a.sliderInput(gtx)

	area := clip.Rect{Max: view}.Push(gtx.Ops)
	a.animate(gtx)
	if r.mode == webtoon {
		a.layoutStrip(gtx)
	} else {
		a.layoutPage(gtx)
		r.at = 1
		if n := b.PageCount(); n > 1 {
			r.at = float32(r.page) / float32(n-1)
		}
	}
	// This goes on top, so that all input comes here and none to the list.
	event.Op(gtx.Ops, r)
	if r.room != (f32.Point{}) {
		pointer.CursorAllScroll.Add(gtx.Ops)
	}
	area.Pop()
	a.layoutNext(gtx)

	if !r.showBar {
		h := gtx.Dp(3)
		a.drawBar(gtx, image.Rect(0, view.Y-h, view.X, view.Y))
		return
	}
	a.layoutSlider(gtx)

	macro := op.Record(gtx.Ops)
	a.mode.label = r.mode.String()
	bar := gtx
	bar.Constraints.Min.Y = 0
	status := ""
	if r.zoom != 1 {
		status = fmt.Sprintf("%.0f%%", r.zoom*100)
	}
	var beside []*button
	previous, next := b.shelf.beside(-1) >= 0, b.shelf.beside(1) >= 0
	if previous {
		beside = append(beside, &a.previous)
	}
	if next {
		beside = append(beside, &a.next)
	}
	buttons := []*button{&a.back, &a.mode}
	if r.mode == paged {
		a.fit.label = r.fit.String()
		buttons = append(buttons, &a.fit)
	}
	dims := a.header(bar, b.Info().Name(), status, append(buttons, &a.thumbs), beside)
	call := macro.Stop()
	top := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &r.topTag) // Keep clicks from reaching the page.
	fillRect(gtx, image.Rectangle{Max: dims.Size}, colBg)
	call.Add(gtx.Ops)
	top.Pop()
	switch {
	case a.mode.clicked:
		a.setMode(1 - r.mode)
		a.host.Invalidate()
	case r.mode == paged && a.fit.clicked:
		a.nextFit()
	}
	if a.thumbs.clicked {
		r.togglePane()
		a.host.Invalidate()
	}
	switch {
	case a.back.clicked:
		a.goBack()
	case previous && a.previous.clicked:
		a.readBeside(-1)
	case next && a.next.clicked:
		a.readBeside(1)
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
	return gtx.Dp(110), max(gtx.Constraints.Max.X-gtx.Dp(24), gtx.Dp(110)+1)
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
		if page != r.page {
			r.jump(page)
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
		label := image.Rect(0, h/2-gtx.Dp(10), x0, h)
		a.textIn(gtx, label, fmt.Sprintf("%d / %d", r.page+1, a.book.PageCount()), 14, colText, 1)
		t := gtx.Dp(2)
		a.drawBar(gtx, image.Rect(x0, h/2-t, x1, h/2+t))
		x, knob := x0+int(r.at*float32(x1-x0)), gtx.Dp(7)
		circle := clip.Ellipse(image.Rect(x-knob, h/2-knob, x+knob, h/2+knob))
		fillShape(gtx, circle.Op(gtx.Ops), colAccent)
		pointer.CursorPointer.Add(gtx.Ops)
		r.slider.Add(gtx.Ops)
	})
}

// layoutPage shows a single page. At 100% zoom its size depends on the fit.
func (a *App) layoutPage(gtx layout.Context) {
	r, b := &a.reader, a.book
	view := gtx.Constraints.Max
	// While zooming, load only every doubling and let the GPU do the rest.
	full := r.fit.box(view)
	box := full
	if r.zoom > 1 {
		box = full.Mul(1 << int(math.Ceil(math.Log2(float64(r.zoom)))))
	}
	get := func(i int) (*pix.Image, error) {
		return a.cache.Get(pix.Key{Book: b.ID(), Page: i}, box, b.fetch(i, box.X))
	}
	img, err := get(r.page)
	switch {
	case err != nil:
		a.centered(gtx, fmt.Sprintf("Cannot show page %d\n%v", r.page+1, err))
	case img == nil:
		a.centered(gtx, fmt.Sprintf("Loading page %d", r.page+1))
	default:
		fit := pix.Fit(img.Size, full)
		size := image.Pt(int(float32(fit.X)*r.zoom), int(float32(fit.Y)*r.zoom))
		r.clamp(size, view)
		drawImage(gtx, img, center(size, image.Rectangle{Max: view}).Add(r.pan.Round()))
	}
	for _, i := range []int{r.page + 1, r.page + 2, r.page - 1} {
		if i >= 0 && i < b.PageCount() {
			get(i)
		}
	}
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

// pageSize is the size of page i in a strip of the given width.
func (a *App) pageSize(i, width int) image.Point {
	size, known := a.book.size(i)
	if !known {
		size = image.Pt(2, 3) // The usual shape of a comic page.
	}
	return pix.Fit(size, image.Pt(width, 0))
}

// layoutStrip shows the pages below each other without gaps.
func (a *App) layoutStrip(gtx layout.Context) {
	r, b := &a.reader, a.book
	view := gtx.Constraints.Max
	base := max(min(gtx.Dp(stripWidth), view.X), 1)
	if r.base != 0 && r.base != base {
		// The window or the thumbnail pane changed size; keep the place.
		r.strip.Position.Offset = r.strip.Position.Offset * base / r.base
	}
	r.base = base
	width := max(int(float32(base)*r.zoom), 1)
	r.clamp(image.Pt(width, 0), view)
	left := (view.X-width)/2 + r.pan.Round().X
	get := func(i int) (*pix.Image, error) {
		img, err := a.cache.Get(pix.Key{Book: b.ID(), Page: i}, image.Pt(width, 0), b.fetch(i, width))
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
		size := a.pageSize(i, width)
		area := image.Rectangle{Max: size}.Add(image.Pt(left, 0))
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
		h := a.pageSize(i, width).Y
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
		ahead += a.pageSize(i, width).Y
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

// turn moves by n pages in reading order. Going back when zoomed in starts at
// the end of the page if fromEnd is set.
func (a *App) turn(n int, fromEnd bool) {
	r := &a.reader
	to := min(max(r.page+n, 0), a.book.PageCount()-1)
	if to == r.page {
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
	if r.mode != webtoon && atEdge(r.pan.Y, r.room.Y, d) {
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
		name, mods, ok := pressed(gtx, vimFilters(
			key.Filter{Name: key.NameLeftArrow}, key.Filter{Name: key.NameRightArrow},
			key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: "H"}, key.Filter{Name: "J"}, key.Filter{Name: "K"}, key.Filter{Name: "L"},
			key.Filter{Name: key.NameSpace, Optional: key.ModShift},
			key.Filter{Name: key.NamePageUp}, key.Filter{Name: key.NamePageDown},
			key.Filter{Name: key.NameHome}, key.Filter{Name: key.NameEnd},
			key.Filter{Name: "1"}, key.Filter{Name: "2"},
			key.Filter{Name: "M"}, key.Filter{Name: "I"}, key.Filter{Name: "T"}, key.Filter{Name: "W"},
			key.Filter{Name: "N", Optional: key.ModShift}, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter}, key.Filter{Name: key.NameF9}, key.Filter{Name: "0", Optional: key.ModCtrl},
			key.Filter{Name: "+", Optional: key.ModShift | key.ModCtrl},
			key.Filter{Name: "=", Optional: key.ModCtrl}, key.Filter{Name: "-", Optional: key.ModCtrl})...)
		if !ok {
			return
		}
		height := float32(gtx.Constraints.Max.Y)
		screen := height * 0.85
		line := float32(gtx.Dp(120))
		switch r.vim.translate(gtx.Now, name, mods) {
		case key.NameRightArrow, "L":
			a.scrollX(line)
		case key.NameLeftArrow, "H":
			a.scrollX(-line)
		case key.NameDownArrow, "J":
			a.scrollY(line)
		case key.NameUpArrow, "K":
			a.scrollY(-line)
		case key.NameSpace:
			if mods.Contain(key.ModShift) {
				screen = -screen
			}
			a.scrollY(screen)
		case halfDown:
			a.scrollY(height / 2)
		case halfUp:
			a.scrollY(-height / 2)
		case key.NamePageDown:
			a.scrollY(screen)
		case key.NamePageUp:
			a.scrollY(-screen)
		case key.NameHome:
			r.jump(0)
		case key.NameEnd:
			r.jump(a.book.PageCount() - 1)
		case "1":
			a.setMode(paged)
		case "2":
			a.setMode(webtoon)
		case "M":
			a.setMode(1 - r.mode)
		case "W":
			if r.mode == paged {
				a.nextFit()
			}
		case "I":
			r.showBar = !r.showBar
		case "N":
			if mods.Contain(key.ModShift) {
				a.readBeside(-1)
			} else {
				a.readBeside(1)
			}
		case key.NameReturn, key.NameEnter:
			if a.atEnd() {
				a.readBeside(1)
			}
		case "T", key.NameF9:
			r.togglePane()
		case "+", "=":
			a.zoomBy(gtx, zoomStep, f32.Point{})
		case "-":
			a.zoomBy(gtx, 1/zoomStep, f32.Point{})
		case "0":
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
		y := at.Y + float32(gtx.Constraints.Max.Y)/2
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
			Kinds:   pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll,
			ScrollX: everything, ScrollY: everything,
		})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			r.pressed = e.Source == pointer.Touch || e.Buttons.Contain(pointer.ButtonPrimary)
			r.dragging, r.press, r.last = false, e.Position, e.Position
			r.stop()
		case pointer.Drag:
			// Without anything to move, a shaky click is still a click.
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
			if r.pressed && !r.dragging {
				a.clickPage(e.Position.X / view.X)
			}
			r.pressed, r.dragging = false, false
		case pointer.Cancel:
			r.pressed, r.dragging = false, false
		case pointer.Scroll:
			a.wheel(gtx, e)
		}
	}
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
		middle := layout.FPt(gtx.Constraints.Max).Mul(0.5)
		a.zoomBy(gtx, float32(min(max(by, 0.8), 1.25)), e.Position.Sub(middle))
		return
	}
	if e.Scroll.X != 0 {
		a.scrollWheel(gtx, &r.glideX, e.Scroll.X, func(n int) { r.move(n, 0) })
	}
	if r.mode == webtoon || !atEdge(r.pan.Y, r.room.Y, e.Scroll.Y) {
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
