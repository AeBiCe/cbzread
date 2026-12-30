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
