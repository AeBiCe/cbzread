package ui

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"log"
	"slices"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"cbzread/internal/bubbles"
	"cbzread/internal/pix"
)

const (
	bubbleZoom   = 2.2                    // how much larger a bubble gets, if there is room
	bubbleGrows  = 140 * time.Millisecond // how long that takes
	bubbleMargin = unit.Dp(8)             // of the page around a bubble
	// bubbleWait keeps the detector from running for pages that are only
	// passed by.
	bubbleWait = 300 * time.Millisecond
	// bubbleSource is the most that a page is scaled down to for the detector.
	bubbleSource = 1280
	// partWidth is the same for the parts of a high page.
	partWidth = 800
	pastLast  = 1 << 20
)

// guide goes through the speech bubbles of a page and shows them enlarged. It
// starts at the whole page, and after the last bubble comes the next page. In
// webtoon mode it scrolls to the bubbles instead; see moveInStrip.
type guide struct {
	on    bool     // the movement keys go from bubble to bubble
	at    int      // -1 before the first one, pastLast or so after the last
	step  int      // to take once the bubbles are known: -1, 0 or 1
	page  int      // that at is for
	part  pagePart // the same in webtoon mode
	away  int      // the strip went on from that bubble, in this direction; or 0
	since time.Time
	shown time.Time       // when the bubble began to grow
	rect  image.Rectangle // where the enlarged bubble is, if there is one

	areas []pageArea // the pages in the latest frame
	first int        // where the strip was then
	off   int
}

// pagePart is what the detector looks at in one go. Pages of webtoons can be too
// high for it, and only the part of them on screen matters.
type pagePart struct{ page, n int }

const whole = -1 // the n of a page that is not divided

type pageArea struct {
	pagePart
	rect image.Rectangle // of the whole page
}

// parts returns how many parts a page has, or 0 if it is not divided.
func parts(size image.Point) int {
	if size.Y <= 2*size.X {
		return 0
	}
	return (2*size.Y-3*size.X+2*size.X-1)/(2*size.X) + 1
}

// rows returns the rows of a page that the detector looks at for a part, and those
// whose bubbles it then keeps. The former overlap, so that bubbles are complete.
func (p pagePart) rows(size image.Point) (from, to, first, last int) {
	from = p.n * size.X
	to = min(from+size.X*3/2, size.Y)
	first, last = from+size.X/4, from+size.X+size.X/4
	if p.n == 0 {
		first = 0
	}
	if p.n == parts(size)-1 {
		to, last = size.Y, size.Y
	}
	return from, to, first, last
}

// partsIn returns the parts of a page in a strip that are on screen.
func (a *App) partsIn(page int, area image.Rectangle, height int) []pageArea {
	size, known := a.book.size(page)
	n := parts(size)
	if !known || n == 0 {
		return []pageArea{{pagePart{page, whole}, area}}
	}
	var all []pageArea
	for i := max((-area.Min.Y)/max(area.Dx(), 1)-2, 0); i < n; i++ {
		p := pagePart{page, i}
		_, _, first, last := p.rows(size)
		scale := float32(area.Dy()) / float32(size.Y)
		if top := area.Min.Y + int(float32(first)*scale); top >= height {
			break
		}
		if area.Min.Y+int(float32(last)*scale) > 0 {
			all = append(all, pageArea{p, area})
		}
	}
	return all
}

// spot is a bubble in the window.
type spot struct {
	pageArea
	i   int // among those of the page or part
	box image.Rectangle
}

type findFunc func(context.Context, *image.RGBA, bool) ([]bubbles.Box, error)

// spots are the bubbles on screen, in reading order. They are not ok if some are
// not known yet, and then only webtoon mode gets the others.
func (a *App) spots() (all []spot, ok bool) {
	ok = len(a.reader.guide.areas) > 0
	for _, p := range a.reader.guide.areas {
		boxes, known := a.book.bubbles[p.pagePart]
		if !known {
			if ok = false; a.reader.mode != webtoon {
				return nil, false
			}
		}
		w, h := float32(p.rect.Dx()), float32(p.rect.Dy())
		for i, b := range boxes {
			r := image.Rect(int(b.X0*w), int(b.Y0*h), int(b.X1*w), int(b.Y1*h)).Add(p.rect.Min)
			all = append(all, spot{p, i, r})
		}
	}
	return all, ok
}

// current returns the index of the bubble that the guide is at, or -1.
func (a *App) current(spots []spot) int {
	g := &a.reader.guide
	if a.reader.mode == webtoon {
		return slices.IndexFunc(spots, func(s spot) bool { return s.pagePart == g.part && s.i == g.at })
	}
	if g.at >= len(spots) {
		return -1
	}
	return g.at
}

func (a *App) canGuide() bool { return a.find != nil }

// stepBubble goes to the next bubble, or to the previous one if n is -1.
func (a *App) stepBubble(n int) {
	if !a.canGuide() {
		return
	}
	g := &a.reader.guide
	if !g.on {
		g.on, g.at = true, -1
	}
	g.step = n
	a.host.Invalidate()
}

// lose is for when the user moves the page. The guide goes on from what is on screen.
func (g *guide) lose() { g.at, g.away, g.step = -1, 0, 0 }

func (g *guide) stop() { g.on, g.at, g.step, g.away, g.rect = false, -1, 0, 0, image.Rectangle{} }

// loseBubble is for when the user scrolls a strip.
func (r *reader) loseBubble() {
	if r.mode == webtoon {
		r.guide.lose()
	}
}

// open reports whether a bubble is enlarged.
func (g *guide) open() bool { return !g.rect.Empty() }

// clickBubble handles a click if that was for a bubble.
func (a *App) clickBubble(gtx layout.Context, at image.Point) bool {
	g := &a.reader.guide
	if !a.canGuide() {
		return false
	}
	if g.open() && at.In(g.rect) {
		a.stepBubble(1)
		return true
	}
	spots, _ := a.spots()
	for i, s := range spots {
		if at.In(s.box) {
			g.on, g.at, g.step, g.away, g.shown = true, i, 0, 0, gtx.Now
			if a.reader.mode == webtoon {
				g.part, g.at = s.pagePart, s.i
			}
			a.reader.showBar = false
			return true
		}
	}
	if g.open() {
		g.stop()
		return true
	}
	return false
}

// moveGuide takes the step that was asked for, if it can.
func (a *App) moveGuide(gtx layout.Context) {
	r := &a.reader
	g := &r.guide
	if g.page != r.page {
		g.page, g.at, g.since = r.page, -1, gtx.Now
	}
	spots, ok := a.spots()
	if g.step == 0 || !ok {
		return
	}
	n := g.step
	g.at, g.step = min(g.at, len(spots))+n, 0
	switch {
	case g.at >= 0 && g.at < len(spots):
		g.shown, r.showBar = gtx.Now, false
	case g.at == -1 && n < 0: // Back at the whole page.
	default:
		a.turn(n, true)
		if g.page != r.page {
			g.page, g.since, g.at = r.page, gtx.Now, -1
			if n < 0 {
				g.at = pastLast
			}
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	g.at = max(g.at, -1)
}

// moveInStrip is moveGuide for webtoon mode, where bubbles can be out of sight. It
// scrolls to the next one if that is near, and else by a screen, so that the user
// gets to see everything in between.
func (a *App) moveInStrip(gtx layout.Context) {
	r := &a.reader
	g, height := &r.guide, gtx.Constraints.Max.Y
	if pos := r.strip.Position; g.first != pos.First || g.off != pos.Offset {
		g.first, g.off, g.since = pos.First, pos.Offset, gtx.Now
	}
	if g.step == 0 {
		return
	}
	n := g.step
	if r.card {
		g.step = 0
		a.turn(n, true)
		return
	}
	spots, known := a.spots()
	if !known {
		return
	}
	g.step = 0
	gtx.Execute(op.InvalidateCmd{})
	to := a.current(spots)
	if to >= 0 && g.away != -n { // Else the user turned around, and that one is next.
		to += n
	} else if to >= 0 {
	} else if n > 0 {
		to = slices.IndexFunc(spots, func(s spot) bool { return s.box.Min.Y+s.box.Max.Y >= 0 })
	} else {
		for i, s := range spots {
			if s.box.Min.Y+s.box.Max.Y <= 2*height {
				to = i
			}
		}
	}
	screen := height * 85 / 100
	if to >= 0 && to < len(spots) {
		s, d := spots[to], 0
		if s.box.Min.Y < 0 || s.box.Max.Y > height {
			d = (s.box.Min.Y+s.box.Max.Y)/2 - height/2
		}
		if max(d, -d) <= screen {
			r.glideY.stop()
			r.glideY.add(float32(d))
			g.part, g.at, g.away, g.shown, r.showBar = s.pagePart, s.i, 0, gtx.Now, false
			return
		}
	}
	g.away = n
	if n > 0 && a.atEnd() {
		a.turn(n, true)
		return
	}
	r.glideY.stop()
	r.glideY.add(float32(n * screen))
	r.showBar = false
}

// findBubbles looks for the bubbles on the pages in view, and on the next one if
// those are being used.
func (a *App) findBubbles(gtx layout.Context) {
	b, g := a.book, &a.reader.guide
	if a.finding || len(g.areas) == 0 {
		return
	}
	if at := g.since.Add(bubbleWait); !g.on && gtx.Now.Before(at) {
		gtx.Execute(op.InvalidateCmd{At: at})
		return
	}
	var want []pagePart
	for _, p := range g.areas {
		want = append(want, p.pagePart)
	}
	if g.on {
		next := want[len(want)-1]
		if size, _ := b.size(next.page); next.n != whole && next.n+1 < parts(size) {
			next.n++
		} else if next = (pagePart{next.page + 1, whole}); a.reader.mode == webtoon && next.page < b.PageCount() {
			if size, _ := b.size(next.page); parts(size) > 0 {
				next.n = 0
			}
		}
		if next.page < b.PageCount() {
			want = append(want, next)
		}
	}
	for _, p := range want {
		if _, known := b.bubbles[p]; known {
			continue
		}
		i := p.page
		if _, known := b.size(i); !known && a.reader.mode == webtoon {
			continue // It may have to be divided.
		}
		a.finding = true
		find, rightToLeft, known := a.find, a.rightToLeft(b), b.bubbles
		a.async(func() func() {
			box := image.Pt(bubbleSource, bubbleSource)
			if p.n != whole {
				box = image.Pt(partWidth, 0)
			}
			img, err := a.cache.Decode(b.ctx, b.fetch(i, box.X), box)
			var found []bubbles.Box
			if err == nil && p.n != whole {
				found, err = findPart(b.ctx, find, img, p, rightToLeft)
			} else if err == nil {
				found, err = find(b.ctx, img, rightToLeft)
			}
			if err != nil && b.ctx.Err() == nil {
				log.Printf("cannot look for bubbles on page %d: %v", i+1, err)
			}
			return func() {
				a.finding = false
				known[p] = found
			}
		})
		return
	}
}

// findPart looks for the bubbles in a part of a page. They are for the whole page.
func findPart(ctx context.Context, find findFunc, page *image.RGBA, p pagePart, rightToLeft bool) ([]bubbles.Box, error) {
	size := page.Rect.Size()
	if p.n >= max(parts(size), 1) { // Scaling has rounded the size.
		return nil, nil
	}
	from, to, first, last := p.rows(size)
	part := image.NewRGBA(image.Rect(0, 0, size.X, to-from))
	draw.Draw(part, part.Rect, page, page.Rect.Min.Add(image.Pt(0, from)), draw.Src)
	all, err := find(ctx, part, rightToLeft)
	var found []bubbles.Box
	for _, b := range all {
		y := func(v float32) float32 { return float32(from) + v*float32(to-from) }
		if mid := y((b.Y0 + b.Y1) / 2); mid >= float32(first) && mid < float32(last) {
			b.Y0, b.Y1 = y(b.Y0)/float32(size.Y), y(b.Y1)/float32(size.Y)
			found = append(found, b)
		}
	}
	return found, err
}

// layoutGuide shows the enlarged bubble over the page.
func (a *App) layoutGuide(gtx layout.Context) {
	r := &a.reader
	g, view := &r.guide, gtx.Constraints.Max
	g.rect = image.Rectangle{}
	if !a.canGuide() {
		g.stop()
		return
	}
	strip := r.mode == webtoon
	if strip {
		a.moveInStrip(gtx)
	} else {
		a.moveGuide(gtx)
	}
	a.findBubbles(gtx)
	if !g.on {
		return
	}
	spots, known := a.spots()
	if !known && g.step != 0 {
		defer func() {
			h := gtx.Dp(28)
			pill := center(image.Pt(gtx.Dp(200), h), image.Rect(0, view.Y-3*h, view.X, view.Y-h))
			fillShape(gtx, corners(gtx, pill, 14).Op(gtx.Ops), colPanel)
			a.textIn(gtx, pill.Inset(gtx.Dp(5)).Add(image.Pt(gtx.Dp(12), 0)), "Looking for bubbles…", 14, colText, 1)
		}()
	}
	if !known && !strip {
		return
	}
	// Enlarging needs more of the page than what fits in the window. Load it
	// before it is needed.
	large := map[int]*pix.Image{}
	for _, p := range g.areas {
		box := r.whole.Mul(3)
		if strip {
			box = image.Pt(2*p.rect.Dx(), 0)
		}
		var img *pix.Image
		if p.n == whole { // The others would take too much memory.
			img, _ = a.cache.Get(pix.Key{Book: a.book.ID(), Page: p.page, Use: pix.Large}, box, a.book.fetch(p.page, box.X))
		}
		if img == nil {
			img = a.cache.Peek(pix.Key{Book: a.book.ID(), Page: p.page})
		}
		large[p.page] = img
	}
	at := a.current(spots)
	if at < 0 || g.away != 0 {
		return
	}
	s := spots[at]
	img := large[s.page]
	src := s.box.Inset(-gtx.Dp(bubbleMargin)).Intersect(s.rect)
	if img == nil || src.Empty() {
		return
	}
	t := float32(1)
	if since := gtx.Now.Sub(g.shown); since < bubbleGrows {
		t = float32(since) / float32(bubbleGrows)
		t = 1 - (1-t)*(1-t)
		gtx.Execute(op.InvalidateCmd{})
	}
	most := min(bubbleZoom, 0.94*float32(view.X)/float32(src.Dx()), 0.94*float32(view.Y)/float32(src.Dy()))
	zoom := 1 + (max(most, 1)-1)*t
	size := image.Pt(int(float32(src.Dx())*zoom), int(float32(src.Dy())*zoom))
	dst := center(size, src)
	dst = dst.Add(image.Pt(inside(dst.Min.X, size.X, view.X), inside(dst.Min.Y, size.Y, view.Y)))
	g.rect = dst

	fillRect(gtx, image.Rectangle{Max: view}, color.NRGBA{A: uint8(110 * t)})
	line := max(gtx.Dp(2), 1)
	fillShape(gtx, corners(gtx, dst.Inset(-line), 16).Op(gtx.Ops), colAccent)
	area := corners(gtx, dst, 14).Push(gtx.Ops)
	full := image.Rectangle{Max: image.Pt(int(float32(s.rect.Dx())*zoom), int(float32(s.rect.Dy())*zoom))}
	from := layout.FPt(src.Min.Sub(s.rect.Min)).Mul(zoom).Round()
	drawImage(gtx, img, full.Add(dst.Min).Sub(from))
	area.Pop()
}

// inside is how far to move something of a size to get it into the window.
func inside(at, size, view int) int {
	return max(min(at, view-size), 0) - at
}
