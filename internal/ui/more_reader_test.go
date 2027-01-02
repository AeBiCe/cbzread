package ui

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"cbzread/internal/bubbles"
	"cbzread/internal/comic"
	"cbzread/internal/settings"
)

// Everything in the menus can be chosen without a mouse.
func TestMenuKeys(t *testing.T) {
	d := openReader(t)
	m := &d.a.popup
	d.press(key.NameF10)
	items := m.items()
	two := slices.IndexFunc(items, func(it menuItem) bool { return it.short == "Two" })
	m.sel = two - 1
	d.press0(key.NameRightArrow)
	if m.sel != two {
		t.Errorf("right: %d, want %d", m.sel, two)
	}
	d.press0(key.NameLeftArrow, key.NameLeftArrow)
	if m.sel != two-1 {
		t.Errorf("left: %d", m.sel)
	}
	// The other keys for moving work too.
	d.press0("L")
	if m.sel != two {
		t.Errorf("l: %d", m.sel)
	}
	d.press0("H", "J", "K")
	if m.sel < 0 || m.sel >= len(items) {
		t.Errorf("sel %d", m.sel)
	}
	m.sel = two
	d.press(key.NameSpace)
	if d.a.popup.items != nil && d.a.reader.mode != twoPages {
		d.press(key.NameReturn)
	}
	if d.a.reader.mode != twoPages {
		t.Errorf("mode %v", d.a.reader.mode)
	}
	d.press(key.NameF10)
	d.chooseItem(fitWidth.String())
	if d.a.reader.fit != fitWidth {
		t.Errorf("fit %v", d.a.reader.fit)
	}
	d.press(key.NameF10)
	d.press("Q")
	if d.a.popup.items != nil || d.a.view != viewReader {
		t.Error("q did not only close the menu")
	}
}

// Or with one.
func TestMenuMouse(t *testing.T) {
	d := openReader(t)
	d.press(key.NameF10)
	d.size = image.Pt(1100, 300) // It has to scroll.
	d.settle()
	d.press0(key.NameDownArrow, key.NameDownArrow, key.NameDownArrow, key.NameDownArrow, key.NameDownArrow, key.NameDownArrow,
		key.NameDownArrow, key.NameDownArrow, key.NameUpArrow, key.NameUpArrow, key.NameUpArrow, key.NameUpArrow, key.NameUpArrow, key.NameUpArrow, key.NameUpArrow)
	d.size = image.Pt(1100, 800)
	d.settle()
	for _, want := range []string{"Two", "Settings"} {
		if d.a.popup.items == nil {
			d.press(key.NameF10)
		}
		items := d.a.popup.items()
		at := slices.IndexFunc(items, func(it menuItem) bool { return it.short == want || it.label == want })
		found := false
		for y := float32(60); y < 780 && !found; y += 8 {
			for x := float32(800); x < 1080 && !found; x += 20 {
				d.queue(mouse(pointer.Move, 0, x, y))
				if c := d.a.popup.clicks; len(c) > at && c[at].Hovered() {
					d.click(x, y)
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("cannot point at %q", want)
		}
	}
	if d.a.reader.mode != twoPages || d.a.panel.kind != settingsPanel {
		t.Errorf("mode %v, panel %v", d.a.reader.mode, d.a.panel.kind)
	}
	// No room for it at all.
	d.press(key.NameEscape, key.NameF10)
	d.size = image.Pt(1100, 70)
	d.settle()
}

func TestReaderMenu(t *testing.T) {
	d := openReader(t)
	d.size = image.Pt(250, 600)
	d.settle()
	item := func(label string) {
		t.Helper()
		d.press(key.NameF10)
		d.chooseItem(label)
	}
	number := func() string { return d.a.book.Info().Number }
	first := number()
	item("Next issue")
	if number() == first {
		t.Error("the same issue")
	}
	item("Previous issue")
	if number() != first {
		t.Errorf("issue %s", number())
	}
	item("Full screen")
	if d.full != 1 {
		t.Error("no full screen")
	}
	item("Thumbnails")
	if !d.a.reader.showPane {
		t.Error("no thumbnails")
	}
	d.press("T")
	item("Two pages")
	item("Shift pairs")
	if !d.a.reader.shifted {
		t.Error("not shifted")
	}
	d.press("1", "Q")
	item("Do not blur unread pages")
	if d.a.Blur {
		t.Error("still blurred")
	}
	d.press("Q", "Q")
	item("Look for changes")
	d.press(key.NameF10)
	d.chooseItem("Keys")
	if d.a.panel.kind != helpPanel {
		t.Error("no help")
	}
	d.press(key.NameEscape, key.NameF10)
	d.chooseItem("Settings")
	if d.a.panel.kind != settingsPanel {
		t.Error("no settings")
	}
}

// The buttons above a page.
func TestReaderButtons(t *testing.T) {
	d := openReader(t)
	d.a.reader.showBar = true
	d.settle()
	d.press("2")
	bar := func() {
		d.a.reader.showBar = true
		d.settle()
	}
	bar()
	d.tap(&d.a.shift)
	if !d.a.reader.shifted {
		t.Error("the pairs are not shifted")
	}
	bar()
	d.tap(&d.a.thumbs)
	if !d.a.reader.showPane {
		t.Error("no thumbnails")
	}
	d.press("T")
	before := d.a.book.Info().Number
	bar()
	d.tap(&d.a.next)
	bar()
	d.tap(&d.a.previous)
	if got := d.a.book.Info().Number; got != before {
		t.Errorf("issue %s", got)
	}
	bar()
	d.tap(&d.a.full)
	if d.full != 1 {
		t.Error("no full screen")
	}
	bar()
	d.tap(&d.a.back)
	d.want("back", viewComic, 0)
}

func TestReaderScrollKeys(t *testing.T) {
	d := openReader(t)
	d.press("3", "W") // A strip that is as wide as the window.
	r := &d.a.reader
	at := func() int { return r.strip.Position.First*100000 + r.strip.Position.Offset }
	start := at()
	d.chord(key.ModCtrl, "D")
	d.chord(key.ModCtrl, "D")
	down := at()
	d.chord(key.ModCtrl, "U")
	if up := at(); down <= start || up >= down || up <= start {
		t.Errorf("half a page at a time: %d, %d, %d", start, down, up)
	}
	d.press(key.NamePageDown, key.NamePageDown, key.NamePageUp, key.NamePageUp, key.NamePageUp, key.NamePageUp)
	if at() != start {
		t.Errorf("back at %d, want %d", at(), start)
	}
	// At the end of the strip, going on first shows what is left.
	d.press(key.NameEnd)
	d.press(key.NameUpArrow)
	d.a.turn(1, false)
	d.settle()
	if !d.a.atEnd() {
		t.Error("not at the end")
	}
	// The mouse can move a page sideways.
	d.press("1", "+", "+", "+", "+")
	d.queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(550, 400), Scroll: f32.Pt(60, 0)})
	d.settle()
	if r.pan.X >= 0 {
		t.Errorf("moved to %v", r.pan)
	}
}

// The card after the last page goes away by wheel, but does not go on.
func TestEndCardWheel(t *testing.T) {
	d := openReader(t)
	d.press(key.NameEnd, key.NameRightArrow)
	r := &d.a.reader
	if !r.card {
		t.Fatal("no card")
	}
	wheel := func(dy float32) {
		d.now = d.now.Add(time.Second)
		d.queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(100, 400), Scroll: f32.Pt(0, dy)})
		d.settle()
	}
	wheel(60)
	wheel(60)
	if !r.card {
		t.Error("the wheel went on")
	}
	wheel(-60)
	if r.card {
		t.Error("the wheel does not go back")
	}
	number := d.a.book.Info().Number
	d.now = d.now.Add(time.Second)
	d.press(key.NameRightArrow)
	d.tap(&d.a.nextIssue)
	if d.want("the button", viewReader, 0); d.a.book.Info().Number == number {
		t.Error("the same issue")
	}
}

// A search for bubbles can fail, which only means that there are none.
func TestBubblesFail(t *testing.T) {
	d := openReader(t)
	calls := 0
	d.a.find = func(context.Context, *image.RGBA, bool) ([]bubbles.Box, error) {
		calls++
		return nil, errors.New("out of memory")
	}
	d.press("B")
	d.later()
	if calls == 0 {
		t.Error("did not look")
	}
	d.press("B")
	d.chord(key.ModShift, "B")
	if d.a.view != viewReader {
		t.Error("left the comic")
	}
	d.a.find = nil
	d.a.stepBubble(1)
	d.press(key.NameRightArrow)
	if d.a.reader.guide.on {
		t.Error("the guide is on without a way to find bubbles")
	}
}

func TestFindPartOutside(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	if all, err := findPart(context.Background(), nil, img, pagePart{0, 7}, false); all != nil || err != nil {
		t.Errorf("%v, %v", all, err)
	}
}

// Progress that comes from elsewhere while the user only looks at a page.
func TestContinueWhileLooking(t *testing.T) {
	d := openReader(t)
	d.press(key.NameRightArrow, key.NameRightArrow, key.NameEscape)
	d.want("the comic", viewComic, 0)
	d.a.lookAt(5)
	d.settle()
	if !d.a.place.looking {
		t.Fatal("not only looking")
	}
	d.a.continueAt(3)
	if d.a.place.back != 3 || d.a.saved != 3 || d.a.reader.page != 5 {
		t.Errorf("back %d, saved %d, page %d", d.a.place.back, d.a.saved, d.a.reader.page)
	}
}

func TestProblemPage(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	for i := range 40 {
		d.a.addProblem(problem{text: strings.Repeat("x", i+1)})
	}
	d.settle()
	d.size = image.Pt(400, 500)
	d.settle()
	d.tap(&d.a.problemsTab)
	d.want("problems", viewProblems, 0)
	list := &d.a.problemList.Position
	d.press("J", "J")
	down := list.First*1000 + list.Offset
	d.press("K")
	if up := list.First*1000 + list.Offset; down == 0 || up >= down {
		t.Errorf("scrolled to %d and then %d", down, up)
	}
	n := len(d.a.problems)
	d.a.problemList.Position.First, d.a.problemList.Position.Offset = 0, 0
	d.settle()
	d.tap(d.a.hide[0])
	if len(d.a.problems) != n-1 {
		t.Errorf("%d problems", len(d.a.problems))
	}
	d.tap(&d.a.back)
	d.want("back", viewLibrary, 0)
	if p := comicProblem(errors.New("odd")); p.text != "Something could not be read" {
		t.Errorf("%+v", p)
	}
	if p := comicProblem(&comic.Error{Path: "/x/a.cbz", Err: errors.New("odd")}); p.text != "a.cbz cannot be opened" {
		t.Errorf("%+v", p)
	}
}

// Everything has been read, and only unread series are shown.
func TestAllRead(t *testing.T) {
	dir := t.TempDir()
	makeComic(t, filepath.Join(dir, "a.cbz"), "", 2, image.Pt(60, 90))
	makeComic(t, filepath.Join(dir, "b1.cbz"), "<Series>B</Series><Number>1</Number>", 2, image.Pt(60, 90))
	makeComic(t, filepath.Join(dir, "b2.cbz"), "<Series>B</Series><Number>2</Number>", 2, image.Pt(60, 90))
	d := newDriver(t, dir)
	d.settle()
	for _, s := range d.a.library {
		d.a.markLocal(true, s.Issues...)
		if part, sub := d.a.seriesPart(s); part != 1 || sub != "Read" {
			t.Errorf("%s: %v, %q", s.Name, part, sub)
		}
	}
	d.settle()
	d.tap(&d.a.onlyUnread)
	d.shot("all-read")
	if len(d.a.shown) != 0 {
		t.Fatalf("%d are shown", len(d.a.shown))
	}
	d.tap(&d.a.showAll)
	if len(d.a.shown) != 2 {
		t.Errorf("%d are shown", len(d.a.shown))
	}
	d.tap(&d.a.order)
	d.chooseItem("Newly added")
	if d.a.sortBy() != settings.Sorts[1] && d.a.sortBy() != settings.Sorts[2] {
		t.Errorf("order %q", d.a.sortBy())
	}
}

func TestClearSearch(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.typeText("/")
	d.typeText("long")
	if len(d.a.shown) != 1 {
		t.Fatalf("%d found", len(d.a.shown))
	}
	for x := float32(1090); x > 100; x -= 6 {
		d.queue(mouse(pointer.Move, 0, x, 28))
		if d.a.clear.Hovered() {
			d.shot("search-clear")
			d.click(x, 28)
			if len(d.a.shown) != len(d.a.library) || d.a.search.Text() != "" {
				t.Errorf("%d shown, %q", len(d.a.shown), d.a.search.Text())
			}
			return
		}
	}
	t.Error("there is no ×")
}

// The key pins the folder of the selected series.
func TestPinKey(t *testing.T) {
	roots := []string{makeLibrary(t), t.TempDir()}
	makeComic(t, filepath.Join(roots[1], "z.cbz"), "", 2, image.Pt(60, 90))
	q := &asked{}
	d := newDriverWith(t, q.host, roots...)
	d.a.SetLibrary(Library{Folders: roots})
	d.settle()
	d.press(key.NameEnd, "P")
	if len(d.a.folderPins) != 1 || d.a.folderPins[0].Folder != roots[1] {
		t.Fatalf("pins %+v", d.a.folderPins)
	}
	// It goes away while its tab is open.
	d.a.show(pinTab(0))
	d.settle()
	d.a.forgetFolder(1)
	d.settle()
	if d.a.source != -1 || len(d.a.folderPins) != 0 {
		t.Errorf("source %d, %d pins", d.a.source, len(d.a.folderPins))
	}
}

// In a low window, the page of a series still has room for what is in it.
func TestLowWindow(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	for _, size := range []image.Point{{360, 320}, {500, 420}, {1100, 330}, {20, 20}} {
		d.size = size
		d.settle()
		d.press(key.NameHome, key.NameReturn)
		d.shot("low-series")
		d.press(key.NameReturn)
		d.shot("low-comic")
		d.press(key.NameEscape, key.NameEscape)
	}
	d.want("back", viewLibrary, 0)
}

// The last comic that cannot be read still has a page with its name.
func TestBrokenSeries(t *testing.T) {
	dir := t.TempDir()
	makeComic(t, filepath.Join(dir, "s1.cbz"), "<Series>S</Series><Number>1</Number>", 2, image.Pt(60, 90))
	makeComic(t, filepath.Join(dir, "s2.cbz"), "<Series>S</Series><Number>2</Number>", 2, image.Pt(60, 90))
	d := newDriver(t, dir)
	d.settle()
	s := &d.a.library[0]
	for i := range s.Issues {
		s.Issues[i].Err = errors.New("damaged")
	}
	d.press(key.NameReturn)
	d.shot("broken-series")
	d.press("C", "U")
	byKeys = false
	d.press("U")
	if d.want("the series", viewSeries, 0); !byKeys {
		t.Error("the key did not show the selection")
	}
	d.tap(&d.a.back)
	d.want("back", viewLibrary, 0)
}

func TestMouseSelection(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(key.NameReturn, key.NameReturn)
	d.press("D", "U") // There is nothing to download here.
	if !d.a.finished() {
		t.Error("not marked")
	}
	d.press("U", key.NameEscape, key.NameEscape)
	// After scrolling with the mouse, the keys go on from what is on screen.
	d.size = image.Pt(400, 400)
	d.settle()
	g := &d.a.covers
	d.press(key.NameHome)
	d.queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(200, 350), Scroll: f32.Pt(0, 600)})
	d.now = d.now.Add(time.Second)
	d.settle()
	byKeys = false
	d.press(key.NameRightArrow)
	if g.selected == 0 {
		t.Errorf("selected %d, first row %d", g.selected, g.list.Position.First)
	}
}

func TestTintyColors(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	p := readScheme(t, latte)
	defer darkColors.use(d.a.th)
	p.Name = "Latte"
	d.a.SetTinty(p)
	d.a.setTheme("tinty")
	d.settle()
	if d.a.prefs.schemes.Tinty == nil || colBg != rgb(0xeff1f5) {
		t.Error("tinty's colors are not used")
	}
	if onCoverAccent() != rgb(0xf59e0b) {
		t.Error("the accent on a cover depends on a light theme")
	}
}
