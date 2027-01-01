package ui

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"cbzread/internal/comic"
	"cbzread/internal/progress"
)

// kept is the page that is remembered for an issue of the first series.
func (d *driver) kept(issue int) int {
	return d.a.readState(d.a.library[0].Issues[issue]).page
}

func TestLookingKeepsThePlace(t *testing.T) {
	d := openReader(t) // nine pages
	want := func(what string, page int) {
		t.Helper()
		if got := d.kept(0); got != page {
			t.Errorf("%s: page %d is remembered, want %d", what, got, page)
		}
	}
	d.press(key.NameRightArrow, key.NameRightArrow, key.NameRightArrow, key.NameRightArrow, "Q")
	want("reading", 4)

	// A look at the first page from the thumbnails.
	d.press(key.NameHome, key.NameReturn)
	d.want("a look", viewReader, 0)
	d.shot("back-to")
	d.press("Q")
	want("after a look", 4)
	d.press(key.NameHome, key.NameReturn)
	d.tap(&d.a.backTo)
	d.want("the way back", viewReader, 4)
	d.press("Q", key.NameEnd, key.NameReturn, "Q")
	want("after a look at the end", 4)

	// Who turns a page is reading.
	d.press(key.NameHome, key.NameReturn, key.NameRightArrow, "Q")
	want("reading again", 1)

	// The same within the reader.
	d.press("C")
	d.want("c", viewReader, 1)
	d.press(key.NameEnd)
	d.press("T")
	d.click(90, 300)
	d.press("Q")
	want("after jumping around", 1)
	d.press("C", key.NameEnd, key.NameLeftArrow, "Q")
	want("read on after a jump", 7)

	// In a webtoon, scrolling a little is not enough.
	d.press("C", "3", key.NameHome)
	d.wheel(40)
	d.press("Q")
	want("webtoon, a look", 7)
	d.press("C", key.NameHome)
	d.press(key.NameSpace, key.NameSpace, key.NameSpace)
	d.press("Q")
	if got := d.kept(0); got < 1 || got > 4 {
		t.Errorf("webtoon, read on: page %d", got)
	}
}

func TestFinishedStaysFinished(t *testing.T) {
	d := openReader(t)
	finished := func(what string, want bool) {
		t.Helper()
		if got := d.a.readState(d.a.library[0].Issues[0]).finished; got != want {
			t.Errorf("%s: finished is %v", what, got)
		}
	}
	d.press(key.NameEnd, "Q")
	finished("a look at the end", false)
	d.press("C", key.NameEnd, key.NameReturn)
	if d.a.book.Info().Number != "2" {
		t.Fatal("not in the next issue")
	}
	finished("went on from the end", true)
	d.chord(key.ModShift, "N")
	d.press(key.NameRightArrow, key.NameRightArrow)
	d.want("back in the first", viewReader, 2)
	d.press("Q")
	finished("after the previous issue", true)
	d.press("C", "Q")
	finished("only opened again", true)
	d.press("C", key.NameRightArrow, "Q")
	finished("reading again", false)
	if d.kept(0) != 1 {
		t.Errorf("page %d", d.kept(0))
	}
}

func TestUndoMarking(t *testing.T) {
	d := openReader(t)
	d.press(key.NameRightArrow, key.NameRightArrow, "Q", "Q")
	d.chord(key.ModShift, "U")
	if d.kept(0) != 8 || d.kept(5) != 8 || d.a.notice.text != "Marked 12 issues as read" {
		t.Fatalf("%d, %d, %q", d.kept(0), d.kept(5), d.a.notice.text)
	}
	d.shot("undo")
	d.tap(&d.a.notice.button)
	if d.kept(0) != 2 || d.kept(5) != -1 || d.a.notice.text != "" {
		t.Errorf("after undo: %d, %d", d.kept(0), d.kept(5))
	}
	d.press(key.NameHome, key.NameReturn, "U")
	if !d.a.finished() {
		t.Error("not marked")
	}
	d.chord(key.ModCtrl, "Z")
	if d.a.saved != 2 || d.kept(0) != 2 {
		t.Errorf("after undo on its page: %d, %d", d.a.saved, d.kept(0))
	}
	d.now = d.now.Add(2 * noticeTime)
	d.press("U")
	d.now = d.now.Add(2 * noticeTime)
	d.settle()
	if d.a.notice.text != "" {
		t.Error("the notice stays")
	}
}

func TestUndoMarkingOnServer(t *testing.T) {
	k := newKavita(t)
	k.elsewhere(20, 5)
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.press(key.NameRightArrow, key.NameReturn)
	d.chord(key.ModShift, "U")
	if !d.top().entries[0].Finished {
		t.Fatal("not marked")
	}
	d.chord(key.ModCtrl, "Z")
	if e := d.top().entries; e[0].Page != 5 || e[0].Finished || e[1].Finished {
		t.Errorf("%+v", e)
	}
	k.want(t, "undone", d, 20, 5)
	k.want(t, "undone", d, 21, 0)
}

func TestSwipe(t *testing.T) {
	d := openReader(t)
	d.drag(800, 400, 300, 420)
	d.want("to the left", viewReader, 1)
	d.drag(300, 400, 800, 420)
	d.want("to the right", viewReader, 0)
	d.drag(740, 400, 725, 395) // Shaky, over the edge of the middle.
	d.want("a click counts where it began", viewReader, 1)
	d.drag(800, 200, 790, 500)
	d.want("down", viewReader, 1)

	// A page that only moves up and down can be swiped as well.
	d.press("W")
	d.drag(800, 400, 300, 420)
	d.want("fit width", viewReader, 2)
	d.press("3")
	d.drag(800, 400, 300, 420)
	d.want("webtoon", viewReader, 2)
}

func TestPinch(t *testing.T) {
	d := openReader(t)
	touch := func(k pointer.Kind, id pointer.ID, x float32) {
		d.queue(pointer.Event{Kind: k, Source: pointer.Touch, PointerID: id, Position: f32.Pt(x, 400)})
		d.frame()
	}
	touch(pointer.Press, 1, 500)
	touch(pointer.Press, 2, 600)
	for i := range 21 {
		touch(pointer.Move, 2, 600+float32(i)*5)
	}
	touch(pointer.Release, 2, 700)
	touch(pointer.Release, 1, 500)
	d.settle()
	if z := d.a.reader.zoom; z < 1.9 || z > 2.1 {
		t.Errorf("zoom %v", z)
	}
	d.want("no page was turned", viewReader, 0)
}

func TestBackspaceNeverQuits(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(key.NameReturn, key.NameDeleteBackward)
	d.want("back", viewLibrary, 0)
	d.press(key.NameDeleteBackward, key.NameDeleteBackward)
	if d.quit != 0 {
		t.Error("it quit")
	}
}

func TestProgressNotSaved(t *testing.T) {
	d := openReader(t)
	d.a.book.save = func(int) error { return errors.New("the disk is full") }
	d.press(key.NameRightArrow, "Q")
	if len(d.a.problems) != 2 || d.a.notice.do == nil {
		t.Fatalf("problems %v, notice %q", d.a.problems, d.a.notice.text)
	}
	d.shot("not-saved")
	d.chord(key.ModCtrl, "Z")
	d.want("details", viewProblems, 0)
	d.press("Q")
	d.want("back", viewComic, 0)
}

func TestProblemTexts(t *testing.T) {
	dir := t.TempDir()
	broken, empty, secret := filepath.Join(dir, "x.cbz"), filepath.Join(dir, "empty.cbz"), filepath.Join(dir, "secret.cbz")
	os.WriteFile(broken, []byte("x"), 0o600)
	makeComic(t, empty, "", 0, image.Point{})
	makeComic(t, secret, "", 1, image.Pt(2, 3))
	os.Chmod(secret, 0)
	for path, want := range map[string]string{
		broken:                     "x.cbz is damaged, or not a CBZ file",
		empty:                      "empty.cbz has no pages that cbzread can show",
		secret:                     "You have no permission to read secret.cbz",
		filepath.Join(dir, "gone"): "gone does not exist, or not any more",
	} {
		if _, err := comic.Open(path); err == nil {
			t.Errorf("%s was opened", path)
		} else if got := comicProblem(err).text; got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}

	d := newDriver(t, dir)
	d.settle()
	n := len(d.a.problems)
	d.press("E")
	d.tap(d.a.hide[0])
	if len(d.a.problems) != n-1 || len(d.a.progress.View().Dismissed) != 1 {
		t.Errorf("hid one of %d, %d are left", n, len(d.a.problems))
	}
	d.chord(key.ModCtrl, "Z")
	if len(d.a.problems) != n || len(d.a.progress.View().Dismissed) != 0 {
		t.Error("not undone")
	}
}

func TestSnapshot(t *testing.T) {
	s, _ := progress.Open(filepath.Join(t.TempDir(), "p.json"))
	s.Set("a", 3)
	before := s.Snapshot("a", "b")
	s.Finish(map[string]int{"a": 9, "b": 9})
	if err := s.Restore(before); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Page("a"); p != 3 {
		t.Errorf("a is at %d", p)
	}
	if _, ok := s.Page("b"); ok {
		t.Error("b is still known")
	}
}

func TestTryAgain(t *testing.T) {
	k := newKavita(t)
	k.down = true
	d := openKavita(t, k)
	up := func(down bool) {
		k.mu.Lock()
		k.down = down
		k.mu.Unlock()
	}
	up(false)
	d.tap(&d.a.retry)
	if f := d.top(); f.err != nil || len(f.entries) != 3 {
		t.Fatalf("after trying again: %v", f.err)
	}
	d.press(key.NameEnd, key.NameReturn)
	d.press(key.NameReturn)
	up(true)
	d.press(key.NameReturn)
	d.want("issue", viewComic, 0)
	d.press(key.NameReturn)
	if d.a.reader.failed == nil {
		d.shot("page-failed")
		t.Fatalf("the page was shown: view %d, page %d, notice %q", d.a.view, d.a.reader.page, d.a.notice.text)
	}
	d.shot("page-failed")
	up(false)
	d.tap(&d.a.retry)
	if d.a.reader.failed != nil {
		t.Errorf("still: %v", d.a.reader.failed)
	}
}
