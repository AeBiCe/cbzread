package ui

import (
	"context"
	"image"
	"image/color"
	"log"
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
	pastLast     = 1 << 20
)

// guide goes through the speech bubbles of a page and shows them enlarged. It
// starts at the whole page, and after the last bubble comes the next page.
type guide struct {
	on    bool // the movement keys go from bubble to bubble
	at    int  // -1 before the first one, pastLast or so after the last
	step  int  // to take once the bubbles are known: -1, 0 or 1
	page  int  // that at is for
	since time.Time
	shown time.Time       // when the bubble began to grow
	rect  image.Rectangle // where the enlarged bubble is, if there is one

	areas []pageArea // the pages in the latest frame
}

type pageArea struct {
	page int
	rect image.Rectangle
}

// spot is a bubble in the window.
type spot struct {
	pageArea
	box image.Rectangle
}

type findFunc func(context.Context, *image.RGBA, bool) ([]bubbles.Box, error)

// spots are the bubbles on screen, in reading order. They are not ok if some are
// not known yet.
func (a *App) spots() (all []spot, ok bool) {
	for _, p := range a.reader.guide.areas {
		boxes, known := a.book.bubbles[p.page]
		if !known {
			return nil, false
		}
		w, h := float32(p.rect.Dx()), float32(p.rect.Dy())
		for _, b := range boxes {
			r := image.Rect(int(b.X0*w), int(b.Y0*h), int(b.X1*w), int(b.Y1*h)).Add(p.rect.Min)
			all = append(all, spot{p, r})
		}
	}
	return all, len(a.reader.guide.areas) > 0
}

func (a *App) canGuide() bool { return a.find != nil && a.reader.mode != webtoon }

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

func (g *guide) stop() { g.on, g.at, g.step, g.rect = false, -1, 0, image.Rectangle{} }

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
			g.on, g.at, g.step, g.shown = true, i, 0, gtx.Now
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
	var want []int
	for _, p := range g.areas {
		want = append(want, p.page)
	}
	if next := want[len(want)-1] + 1; g.on && next < b.PageCount() {
		want = append(want, next)
	}
	for _, i := range want {
		if _, known := b.bubbles[i]; known {
			continue
		}
		a.finding = true
		find, rightToLeft, known := a.find, a.rightToLeft(b), b.bubbles
		a.async(func() func() {
			box := image.Pt(bubbleSource, bubbleSource)
			img, err := a.cache.Decode(b.ctx, b.fetch(i, box.X), box)
			var found []bubbles.Box
			if err == nil {
				found, err = find(b.ctx, img, rightToLeft)
			}
			if err != nil && b.ctx.Err() == nil {
				log.Printf("cannot look for bubbles on page %d: %v", i+1, err)
			}
			return func() {
				a.finding = false
				known[i] = found
			}
		})
		return
	}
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
	a.moveGuide(gtx)
	a.findBubbles(gtx)
	if !g.on {
		return
	}
	spots, known := a.spots()
	if !known {
		if g.step != 0 {
			h := gtx.Dp(28)
			pill := center(image.Pt(gtx.Dp(200), h), image.Rect(0, view.Y-3*h, view.X, view.Y-h))
			fillShape(gtx, corners(gtx, pill, 14).Op(gtx.Ops), colPanel)
			a.textIn(gtx, pill.Inset(gtx.Dp(5)).Add(image.Pt(gtx.Dp(12), 0)), "Looking for bubbles…", 14, colText, 1)
		}
		return
	}
	// Enlarging needs more of the page than what fits in the window. Load it
	// before it is needed.
	large := map[int]*pix.Image{}
	for _, p := range g.areas {
		box := r.whole.Mul(3)
		img, _ := a.cache.Get(pix.Key{Book: a.book.ID(), Page: p.page, Use: pix.Large}, box, a.book.fetch(p.page, box.X))
		if img == nil {
			img = a.cache.Peek(pix.Key{Book: a.book.ID(), Page: p.page})
		}
		large[p.page] = img
	}
	if g.at < 0 || g.at >= len(spots) {
		return
	}
	s := spots[g.at]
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
	whole := image.Rectangle{Max: image.Pt(int(float32(s.rect.Dx())*zoom), int(float32(s.rect.Dy())*zoom))}
	from := layout.FPt(src.Min.Sub(s.rect.Min)).Mul(zoom).Round()
	drawImage(gtx, img, whole.Add(dst.Min).Sub(from))
	area.Pop()
}

// inside is how far to move something of a size to get it into the window.
func inside(at, size, view int) int {
	return max(min(at, view-size), 0) - at
}
