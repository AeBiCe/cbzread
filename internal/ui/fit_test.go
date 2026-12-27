package ui

import (
	"image"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"cbzread/internal/pix"
)

func TestFit(t *testing.T) {
	d := openReader(t)
	r := &d.a.reader
	d.press("W")
	d.shot("fit-width")
	if r.fit != fitWidth || r.room.X != 0 || r.room.Y < 100 || r.pan.Y != r.room.Y {
		t.Fatalf("fit width: %v, room %v, pan %v", r.fit, r.room, r.pan)
	}
	// Scroll to the end of the page before turning it.
	d.press(key.NameSpace)
	d.want("scrolled", viewReader, 0)
	for range 5 {
		if r.page == 0 {
			d.press(key.NameSpace)
		}
	}
	d.want("then turned", viewReader, 1)
	if r.pan.Y != r.room.Y {
		t.Errorf("the next page starts at %v of %v", r.pan, r.room)
	}
	d.press(key.NameUpArrow)
	d.want("back", viewReader, 0)
	if r.pan.Y != -r.room.Y {
		t.Errorf("going back ends up at %v of %v", r.pan, r.room)
	}
	d.press(key.NameRightArrow)
	d.want("right turns at once", viewReader, 1)

	// It is kept for the next comic, and has no effect on webtoons.
	d.press("Q", "Q", key.NameReturn, key.NameReturn)
	if r.fit != fitWidth || r.room.Y == 0 {
		t.Errorf("another comic has %v, room %v", r.fit, r.room)
	}
	d.press("M", "M", "W", "M")
	if r.fit != fitWidth {
		t.Errorf("changed to %v in webtoon mode", r.fit)
	}
	d.press("W")
	if r.fit != fitHeight || r.room != (f32.Point{}) {
		t.Errorf("%v, room %v", r.fit, r.room)
	}
	d.press("W")
	if r.fit != fitPage || r.room != (f32.Point{}) || d.a.progress.View().Fit != "page" {
		t.Errorf("%v, room %v", r.fit, r.room)
	}
}

func TestFitHeightOfWidePage(t *testing.T) {
	dir := t.TempDir()
	makeComic(t, filepath.Join(dir, "wide.cbz"), "", 2, image.Pt(1600, 600))
	d := newDriver(t, dir)
	d.settle()
	d.press(key.NameReturn, "W", "W")
	r := &d.a.reader
	if r.room.Y != 0 || r.room.X < 100 || !atEdge(r.pan.X, r.room.X, -1) {
		t.Fatalf("room %v, pan %v", r.room, r.pan)
	}
	d.press(key.NameRightArrow)
	d.want("scrolls sideways first", viewReader, 0)
	d.press(key.NameEnd, key.NameLeftArrow)
	d.want("turns back at once", viewReader, 0)
}

func TestMouseBack(t *testing.T) {
	d := openReader(t)
	back := func() {
		at := f32.Pt(550, 400)
		d.queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at})
		d.queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonQuaternary, Position: at})
		d.queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
		d.settle()
	}
	for _, v := range []view{viewComic, viewSeries, viewLibrary, viewLibrary} {
		back()
		d.want("back", v, 0)
	}
	if d.quit != 0 {
		t.Error("the back button quit")
	}
	// Other presses still reach what is under the pointer.
	d.press(key.NameReturn, key.NameReturn, key.NameReturn)
	d.click(1000, 400)
	d.want("click", viewReader, 1)
}

func TestCoverKeepsItsSize(t *testing.T) {
	img := func(x, y int) *pix.Image { return &pix.Image{Size: image.Pt(x, y)} }
	small, page, wide := img(320, 455), img(1988, 3057), img(3976, 3057)
	area := image.Rect(16, 0, 534, 334)
	if a, b := coverFrame(small.Size, area), coverFrame(page.Size, area); a != b {
		t.Errorf("%v became %v", a, b)
	}
	for _, c := range []struct{ page, early, want *pix.Image }{
		{nil, nil, nil}, {nil, small, small}, {page, nil, page}, {page, small, page},
		{wide, small, small}, {wide, nil, wide}, {wide, img(398, 306), wide},
	} {
		if got := sharper(c.page, c.early); got != c.want {
			t.Errorf("sharper(%v, %v) = %v", c.page, c.early, got)
		}
	}
}
