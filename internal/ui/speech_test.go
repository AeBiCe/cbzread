package ui

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"gioui.org/io/key"

	"cbzread/internal/bubbles"
)

func TestBubbles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.cbz")
	makeComic(t, p, "", 4, image.Pt(600, 900))
	d := newDriver(t, p)
	d.settle()
	d.press(key.NameHome)
	d.click(550, 400) // Hides the bars.
	d.a.find = func(context.Context, *image.RGBA, bool) ([]bubbles.Box, error) {
		return []bubbles.Box{{X0: 0.1, Y0: 0.1, X1: 0.3, Y1: 0.2}, {X0: 0.6, Y0: 0.5, X1: 0.9, Y1: 0.6}}, nil
	}
	g := &d.a.reader.guide
	want := func(what string, page, at int, open bool) {
		t.Helper()
		if d.want(what, viewReader, page); g.at != at || g.open() != open {
			t.Errorf("%s: at %d, open %v, want %d, %v", what, g.at, g.open(), at, open)
		}
	}
	step := func(n int) { d.a.stepBubble(n); d.later() }
	step(1)
	want("the first", 0, 0, true)
	d.shot("bubble")
	first := g.rect
	d.press(key.NameRightArrow)
	d.later()
	want("the second", 0, 1, true)
	if g.rect == first || !g.rect.In(image.Rectangle{Max: d.size}) {
		t.Errorf("it is at %v", g.rect)
	}
	step(1)
	want("the next page", 1, -1, false)
	step(1)
	want("its first", 1, 0, true)
	step(-1)
	want("the whole page", 1, -1, false)
	step(-1)
	want("the end of the page before", 0, pastLast, false)
	step(-1)
	want("its last", 0, 1, true)
	d.press(key.NameEscape)
	want("closed", 0, -1, false)
	d.press(key.NameRightArrow)
	want("arrows turn pages again", 1, -1, false)

	// The page is 533 px wide, in the middle of the window.
	d.click(283+0.2*533, 0.15*800)
	d.later()
	want("clicked", 1, 0, true)
	c := g.rect.Min.Add(g.rect.Max).Div(2)
	d.click(float32(c.X), float32(c.Y))
	d.later()
	want("clicked again", 1, 1, true)
	d.click(20, 780)
	want("clicked beside it", 1, -1, false)
	d.click(1000, 700)
	want("the page itself", 2, -1, false)
	d.press(key.NameEnd)
	step(1)
	step(1)
	step(1)
	want("the end", 3, 2, false)
}

func TestBubbleOrder(t *testing.T) {
	for manga, want := range map[string]bool{"": false, "Yes": false, "YesAndRightToLeft": true} {
		p := filepath.Join(t.TempDir(), "b.cbz")
		makeComic(t, p, "<Manga>"+manga+"</Manga>", 2, image.Pt(600, 900))
		d := newDriver(t, p)
		d.settle()
		var got []bool
		d.a.find = func(_ context.Context, _ *image.RGBA, rightToLeft bool) ([]bubbles.Box, error) {
			got = append(got, rightToLeft)
			return []bubbles.Box{{X0: 0.1, Y0: 0.1, X1: 0.3, Y1: 0.2}}, nil
		}
		last := func(what string, want bool) {
			t.Helper()
			got = nil
			d.press(key.NameHome)
			d.a.stepBubble(1)
			d.later()
			if len(got) == 0 || got[0] != want {
				t.Errorf("%q, %s: got %v, want %v", manga, what, got, want)
			}
		}
		last("automatic", want)
		d.a.setBubbleOrder("right-to-left")
		last("right to left", true)
		d.a.setBubbleOrder("left-to-right")
		last("left to right", false)
		d.a.setBubbleOrder("auto")
		last("automatic again", want)
	}
}

func TestParts(t *testing.T) {
	for _, h := range []int{100, 1600, 1601, 2000, 2001, 7777, 20000} {
		size, at := image.Pt(800, h), 0
		for i := range parts(size) {
			from, to, first, last := pagePart{0, i}.rows(size)
			if first != at || last <= first || from > first || to < last || to-from > 1200 {
				t.Errorf("height %d, part %d: %d-%d for %d-%d", h, i, from, to, first, last)
			}
			at = last
		}
		if (h > 1600) != (at == h) {
			t.Errorf("height %d: up to %d", h, at)
		}
	}
}

// TestBubblesInStrip goes through a whole comic in webtoon mode. Every bubble has
// to come up once, in order and in the window, and nothing may be skipped.
func TestBubblesInStrip(t *testing.T) {
	for name, size := range map[string]image.Point{"pages": {600, 900}, "high": {300, 4000}} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "b.cbz")
			makeComic(t, p, "", 3, size)
			d := newDriver(t, p)
			d.settle()
			d.a.find = func(_ context.Context, img *image.RGBA, _ bool) ([]bubbles.Box, error) {
				if h := img.Rect.Dy(); h > 2*img.Rect.Dx() {
					t.Errorf("looks at %v at once", img.Rect)
				}
				return []bubbles.Box{{X0: 0.1, Y0: 0.3, X1: 0.3, Y1: 0.35}, {X0: 0.6, Y0: 0.5, X1: 0.9, Y1: 0.55}}, nil
			}
			d.press("3", key.NameHome)
			d.a.setBookFit(fitWidth)
			d.settle()
			r := &d.a.reader
			g := &r.guide
			// depth is how far down in the comic the top of the window is.
			depth := func() int {
				y := r.strip.Position.Offset
				for i := range r.strip.Position.First {
					y += d.a.pageIn(i, r.fit, d.size, r.zoom).Y
				}
				return y
			}
			type place struct {
				p pagePart
				i int
			}
			var seen []place
			before := depth()
			for n := 0; !r.card; n++ {
				if n > 200 {
					t.Fatal("no end")
				}
				d.a.stepBubble(1)
				d.later()
				if now := depth(); now < before || now > before+d.size.Y {
					t.Fatalf("from %d to %d", before, now)
				} else {
					before = now
				}
				if r.card || !g.open() {
					continue
				}
				if !g.rect.In(image.Rectangle{Max: d.size}) {
					t.Errorf("out of the window: %v", g.rect)
				}
				seen = append(seen, place{g.part, g.at})
				if len(seen) == 2 {
					d.shot("strip-bubble-" + name)
				}
			}
			want := 0
			for i := range 3 {
				want += 2 * max(1, parts(size))
				if size.Y > 2*size.X {
					for k := range parts(size) {
						want += len(d.a.book.bubbles[pagePart{i, k}]) - 2
					}
				}
			}
			if len(seen) != want {
				t.Errorf("%d bubbles, want %d: %v", len(seen), want, seen)
			}
			for i := 1; i < len(seen); i++ {
				a, b := seen[i-1], seen[i]
				if b.p.page < a.p.page || b.p.page == a.p.page && (b.p.n < a.p.n || b.p.n == a.p.n && b.i <= a.i) {
					t.Errorf("%v after %v", b, a)
				}
			}

			// The same way back, and then out.
			d.a.stepBubble(1) // The end card may still be open.
			back, top := 0, 0
			for top < 3 && back < 200 {
				d.a.stepBubble(-1)
				d.later()
				if g.open() {
					back++
				}
				if depth() == 0 && !g.open() {
					top++
				}
			}
			if back < want-1 || back > want {
				t.Errorf("%d bubbles on the way back", back)
			}
			d.a.stepBubble(1)
			d.later()
			if !g.open() || g.at != 0 || g.part.page != 0 || g.part.n > 0 {
				t.Fatalf("at the start: %v %d", g.part, g.at)
			}
			c := g.rect.Min.Add(g.rect.Max).Div(2)
			at := g.at
			d.click(float32(c.X), float32(c.Y))
			d.later()
			if g.at == at && g.away == 0 {
				t.Error("a click does not go to the next")
			}
			d.wheel(200)
			d.later()
			if g.open() {
				t.Error("still open after scrolling")
			}
			d.a.stepBubble(1)
			d.later()
			if !g.on {
				t.Error("off after scrolling")
			}
			d.press(key.NameEscape)
			if g.on || d.a.view != viewReader {
				t.Error("Escape does not end it")
			}
		})
	}
}

// later lets a bubble finish growing.
func (d *driver) later() {
	d.settle()
	d.now = d.now.Add(time.Second)
	d.settle()
}

// TestRealBubbles reads the comic named by CBZREAD_BUBBLES with the real detector.
func TestRealBubbles(t *testing.T) {
	path := os.Getenv("CBZREAD_BUBBLES")
	if path == "" || !bubbles.Available {
		t.Skip("needs CBZREAD_BUBBLES and the tag bubbles")
	}
	d := newDriver(t, path)
	d.a.find = bubbles.Find
	d.settle()
	d.press(key.NameRightArrow)
	d.shot("real-0")
	for i, name := range []string{"real-1", "real-2", "real-3"} {
		d.press("Z")
		d.later()
		if d.a.reader.guide.at != i {
			t.Errorf("at %d", d.a.reader.guide.at)
		}
		d.shot(name)
	}
	for range 40 {
		d.press("Z")
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("page %d, in use %d MB, from the system %d MB", d.a.reader.page, m.HeapInuse>>20, m.Sys>>20)
	runtime.GC()
	runtime.ReadMemStats(&m)
	t.Logf("live %d MB", m.HeapAlloc>>20)
}
