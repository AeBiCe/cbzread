package ui

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"cbzread/internal/comic"
)

func TestSpreads(t *testing.T) {
	d := newDriver(t)
	narrow, wide := image.Pt(2, 3), image.Pt(4, 3)
	d.a.book = &openBook{sizes: []image.Point{narrow, narrow, narrow, narrow, wide, narrow, {}, narrow}}
	defer func() { d.a.book = nil }()
	check := func(shifted bool, want ...[2]int) {
		t.Helper()
		d.a.reader.mode, d.a.reader.shifted = twoPages, shifted
		for _, w := range want {
			for p := w[0]; p <= w[1]; p++ {
				if first, last := d.a.spread(p); first != w[0] || last != w[1] {
					t.Errorf("shifted %v: page %d is in %d-%d, want %v", shifted, p, first, last, w)
				}
			}
		}
	}
	check(false, [2]int{0, 0}, [2]int{1, 2}, [2]int{3, 3}, [2]int{4, 4}, [2]int{5, 6}, [2]int{7, 7})
	check(true, [2]int{0, 1}, [2]int{2, 3}, [2]int{4, 4}, [2]int{5, 6}, [2]int{7, 7})
	d.a.reader.mode = paged
	if first, last := d.a.spread(5); first != 5 || last != 5 {
		t.Error("two pages in the wrong mode")
	}
}

func TestTwoPages(t *testing.T) {
	d := openReader(t) // nine pages
	d.press("2")
	d.want("the cover is alone", viewReader, 0)
	d.press(key.NameRightArrow)
	d.want("first two", viewReader, 1)
	d.shot("two-pages")
	d.press(key.NameRightArrow)
	d.want("next two", viewReader, 3)
	d.press(key.NameLeftArrow)
	d.want("back", viewReader, 1)
	d.press("S")
	d.want("shifted", viewReader, 0)
	d.press(key.NameRightArrow, "S")
	d.want("and back", viewReader, 1)
	d.press("W", key.NameSpace)
	if d.want("wide pages scroll", viewReader, 1); d.a.reader.room.Y == 0 {
		t.Error("nothing to scroll")
	}
	d.press("W", key.NameEnd, key.NameRightArrow)
	d.want("end", viewReader, 7)
	d.press("Q")
	if d.a.saved != 8 || !d.a.readState(d.a.library[0].Issues[0]).finished {
		t.Errorf("saved page %d of the last two", d.a.saved)
	}
	d.press("Q", key.NameRightArrow, key.NameReturn, key.NameReturn)
	if d.a.reader.mode != twoPages {
		t.Error("the mode was forgotten")
	}
	d.press(key.NameRightArrow, "Q", key.NameReturn)
	d.want("continue with the same two", viewReader, 1)
}

func TestPointerHides(t *testing.T) {
	d := openReader(t)
	cursor := func() pointer.Cursor { return d.router.Cursor() }
	d.queue(mouse(pointer.Move, 0, 550, 400))
	d.frame()
	if cursor() == pointer.CursorNone {
		t.Error("hidden while moving")
	}
	d.now = d.now.Add(2 * time.Second)
	d.frame()
	d.frame()
	if cursor() != pointer.CursorNone {
		t.Errorf("not hidden: %v", cursor())
	}
	d.press(key.NameRightArrow)
	if cursor() != pointer.CursorNone {
		t.Error("turning a page showed it")
	}
	d.queue(mouse(pointer.Move, 0, 560, 400))
	d.frame()
	if cursor() == pointer.CursorNone {
		t.Error("still hidden after moving")
	}
	d.now = d.now.Add(2 * time.Second)
	d.press("Q")
	if cursor() == pointer.CursorNone {
		t.Error("hidden outside the reader")
	}
}

func TestMarkAsRead(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(key.NameReturn)
	issues := d.a.library[0].Issues
	d.press("U", key.NameRightArrow, "U")
	if !d.a.readState(issues[0]).finished || !d.a.readState(issues[1]).finished {
		t.Error("not marked as read")
	}
	d.press("U")
	if d.a.readState(issues[1]).page != -1 {
		t.Error("not marked as unread")
	}
	d.shot("mark-series")
	d.press(key.NameReturn)
	d.shot("mark-comic")
	d.tap(&d.a.mark)
	if d.want("the button", viewComic, 0); !d.a.readState(issues[1]).finished || d.a.pages.read.label != "Read again" {
		t.Errorf("%+v, %q", d.a.readState(issues[1]), d.a.pages.read.label)
	}
	d.press("U")
	if d.a.readState(issues[1]).page != -1 || d.a.pages.read.label != "Read" {
		t.Error("not unread")
	}
	d.press("Q")
	all := func() (n int) {
		for _, e := range issues {
			if d.a.readState(e).finished {
				n++
			}
		}
		return n
	}
	d.chord(key.ModShift, "U")
	d.settle()
	if all() != 12 {
		t.Errorf("%d are read", all())
	}
	d.tap(&d.a.markAll)
	if all() != 0 {
		t.Errorf("%d are still read", all())
	}
}

func TestContinueReading(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	if len(d.a.toResume()) != 0 {
		t.Fatal("something to continue in a new library")
	}
	d.press("C")
	d.want("nothing to continue", viewLibrary, 0)
	// Read the first series to page 3, then finish an issue of it.
	d.press(key.NameReturn, key.NameReturn, key.NameReturn, key.NameRightArrow, key.NameRightArrow, "Q", "Q", "Q")
	d.press(key.NameRightArrow)
	d.shot("continue")
	if all := d.a.toResume(); len(all) != 1 || all[0].issue != 0 {
		t.Fatalf("%+v", all)
	}
	d.press("C")
	d.want("c", viewReader, 2)
	d.press(key.NameEnd, key.NameRightArrow, "Q", "Q")
	d.want("back to the library", viewLibrary, 0)
	if all := d.a.toResume(); len(all) != 1 || all[0].issue != 1 {
		t.Fatalf("after finishing the first: %+v", all)
	}
	// The row can be reached with the keyboard.
	d.press(key.NameHome, "K")
	if !d.a.upper {
		t.Fatal("up did not go to the row")
	}
	d.press(key.NameReturn)
	if n := d.a.book.Info().Number; n != "2" {
		t.Errorf("opened number %s", n)
	}
	d.press("Q", "Q", "J")
	if d.a.upper {
		t.Error("down did not leave the row")
	}
	d.press(key.NameReturn)
	d.want("the grid", viewSeries, 0)
	d.press("Q")
	d.click(100, 120)
	d.want("click", viewReader, 0)
	d.press("Q", "Q", "/")
	d.typeText("one")
	d.shot("continue-search")
	if d.a.upper || len(d.a.shown) != 1 {
		t.Error("searching")
	}
}

func TestRescan(t *testing.T) {
	dir := makeLibrary(t)
	d := newDriver(t, dir)
	d.settle()
	d.press(key.NameReturn, key.NameReturn, key.NameReturn, key.NameRightArrow, "Q", "Q", "Q")
	if len(d.a.problems) != 1 {
		t.Fatalf("problems %v", d.a.problems)
	}
	// Move a comic that has been started, add one, and repair another.
	os.Mkdir(filepath.Join(dir, "sub"), 0o700)
	if err := os.Rename(filepath.Join(dir, "c0.cbz"), filepath.Join(dir, "sub", "renamed.cbz")); err != nil {
		t.Fatal(err)
	}
	makeComic(t, filepath.Join(dir, "new.cbz"), "<Title>Brand new</Title>", 2, image.Pt(60, 90))
	makeComic(t, filepath.Join(dir, "x.cbz"), "<Title>Repaired</Title>", 2, image.Pt(60, 90))
	d.press("R")
	if d.a.comics != 16 || len(d.a.problems) != 0 {
		t.Errorf("%d comics, problems %v", d.a.comics, d.a.problems)
	}
	if all := d.a.toResume(); len(all) != 1 || d.a.readState(d.a.library[all[0].series].Issues[all[0].issue]).page != 1 {
		t.Errorf("the moved comic lost its place: %+v", all)
	}

	// The open series disappears.
	d.a.openSeries(slices.IndexFunc(d.a.library, func(s comic.Series) bool { return len(s.Issues) > 1 }))
	d.settle()
	d.want("series", viewSeries, 0)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		os.RemoveAll(filepath.Join(dir, e.Name()))
	}
	d.a.rescan()
	d.settle()
	d.want("its comics are gone", viewLibrary, 0)
	if d.a.comics != 0 {
		t.Errorf("%d comics", d.a.comics)
	}
}

func TestOldProgressMoves(t *testing.T) {
	dir := makeLibrary(t)
	d := newDriver(t, dir)
	path := filepath.Join(dir, "m.cbz")
	d.a.progress.Set(path, 2)
	d.settle()
	if _, old := d.a.progress.Get(path); old {
		t.Error("it is still kept by path")
	}
	if all := d.a.toResume(); len(all) != 1 || d.a.library[all[0].series].Name != "One-shot" {
		t.Errorf("%+v", all)
	}
}

func TestChoose(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	more := t.TempDir()
	makeComic(t, filepath.Join(more, "another.cbz"), "<Title>Another</Title>", 2, image.Pt(60, 90))
	asked := 0
	d.a.host.Choose = func() (Added, error) {
		switch asked++; asked {
		case 1:
			return Added{}, nil
		case 2:
			return Added{}, errors.New("there is no picker")
		}
		return Added{Folder: more, Index: 0}, nil
	}
	d.settle()
	d.shot("open")
	d.press("O")
	d.click(1020, 26)
	if asked != 2 {
		t.Errorf("asked %d times", asked)
	}
	if d.a.notice.text != "There is no picker" {
		t.Errorf("notice %q", d.a.notice.text)
	}
	// A folder is there at once, in the same window.
	n := len(d.a.library)
	d.press("O")
	d.settle()
	if len(d.a.library) != n+1 || d.quit != 0 || !strings.HasPrefix(d.a.notice.text, "Added ") {
		t.Errorf("%d series, quit %d times, notice %q", len(d.a.library), d.quit, d.a.notice.text)
	}
	if s := d.a.library[d.a.shown[d.a.covers.selected]]; s.Name != "Another" {
		t.Errorf("at %s", s.Name)
	}
	d.press(key.NameReturn)
	d.want("open it", viewComic, 0)
}
