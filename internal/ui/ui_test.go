package ui

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// pageOf is a page with a number and a size.
type pageOf struct {
	i    int
	size image.Point
}

// drawn has the pages drawn before, as nearly all tests use the same.
var drawn sync.Map

func drawPage(p pageOf) []byte {
	if data, ok := drawn.Load(p); ok {
		return data.([]byte)
	}
	i, size := p.i, p.size
	img := image.NewRGBA(image.Rectangle{Max: size})
	c := color.RGBA{uint8(40 + i*67%200), uint8(200 - i*41%180), uint8(90 + i*23%160), 255}
	draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	// Panels, with a border showing where the page ends.
	for y := range 3 {
		for x := range 2 {
			r := image.Rect(x*size.X/2, y*size.Y/3, (x+1)*size.X/2, (y+1)*size.Y/3).Inset(size.X / 30)
			draw.Draw(img, r, image.NewUniform(color.RGBA{c.B, c.R, c.G, 255}), image.Point{}, draw.Src)
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, nil)
	drawn.Store(p, buf.Bytes())
	return buf.Bytes()
}

// makeComic writes a CBZ whose pages have distinct colors.
func makeComic(t testing.TB, path, info string, pages int, size image.Point) {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	if info != "" {
		f, _ := w.Create("ComicInfo.xml")
		fmt.Fprintf(f, "<ComicInfo>%s</ComicInfo>", info)
	}
	for i := range pages {
		f, _ := w.Create(fmt.Sprintf("p%d.jpg", i+1))
		f.Write(drawPage(pageOf{i, size}))
		io.WriteString(f, filepath.Base(path)) // No two comics are the same.
	}
	w.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// driver runs the UI without a window.
type driver struct {
	t      *testing.T
	a      *App
	router input.Router
	ops    op.Ops
	size   image.Point
	now    time.Time
	full   int
	layout func(layout.Context) // instead of a's
	quit   int
	still  bool // time does not pass
}

func newDriver(t *testing.T, roots ...string) *driver {
	return newDriverWith(t, func(h Host) Host { return h }, roots...)
}

// newDriverWith lets the test change the host before the UI uses it.
func newDriverWith(t *testing.T, change func(Host) Host, roots ...string) *driver {
	store, err := progress.Open(filepath.Join(t.TempDir(), "progress.json"))
	if err != nil {
		t.Fatal(err)
	}
	byKeys = true // Else the first key only shows the selection.
	d := &driver{t: t, size: image.Pt(1100, 800), now: time.Now()}
	d.a = New(roots, store, change(Host{
		Invalidate: func() {}, SetTitle: func(string) {},
		ToggleFullscreen: func() { d.full++ }, Quit: func() { d.quit++ },
	}))
	d.a.changeView(func(v *progress.View) { v.Explained = []string{"blur"} })
	d.a.find = nil // It is slow, and tests that need it have their own.
	t.Cleanup(d.a.Close)
	return d
}

func (d *driver) frame() {
	if !d.still {
		d.now = d.now.Add(16 * time.Millisecond)
	}
	d.ops.Reset()
	draw := d.a.Layout
	if d.layout != nil {
		draw = d.layout
	}
	draw(layout.Context{
		Ops: &d.ops, Now: d.now, Source: d.router.Source(),
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(d.size),
	})
	d.router.Frame(&d.ops)
}

// settle draws frames until nothing is loading.
func (d *driver) settle() {
	d.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		d.frame()
		time.Sleep(2 * time.Millisecond)
		d.a.mu.Lock()
		scanning := d.a.scanning
		d.a.mu.Unlock()
		saving := slices.ContainsFunc(d.a.servers, func(s *server) bool { return s.client != nil && s.client.Waiting() > 0 })
		if !scanning && !saving && d.a.pending.Load() == 0 && d.a.cache.Idle() && !d.gliding() {
			d.frame()
			d.frame()
			if d.a.cache.Idle() && d.a.pending.Load() == 0 {
				return
			}
		}
	}
	r := &d.a.reader
	d.t.Fatalf("never settled: cache idle %v, pending %d, gliding %v %v, %+v", d.a.cache.Idle(), d.a.pending.Load(), r.glideX.moving(), r.glideY.moving(), r.strip.Position)
}

// gliding reports whether anything is still scrolling.
func (d *driver) gliding() bool {
	a := d.a
	grids := []*grid{&a.covers, &a.issues.grid, &a.pages.grid, &a.reader.pane}
	for _, s := range a.servers {
		for _, f := range s.folders {
			grids = append(grids, &f.grid, &f.detail.grid)
		}
	}
	return a.reader.glideX.moving() || a.reader.glideY.moving() || slices.ContainsFunc(grids, func(g *grid) bool {
		return g.glide.moving() && !g.clock.last.Before(d.now) // It is on screen.
	})
}

// settlePicker draws frames until the picker has listed its folder.
func (d *driver) settlePicker(p *Picker) {
	d.t.Helper()
	d.size = image.Pt(760, 600)
	for range 1000 {
		d.frame()
		if !p.loading && !p.grid.glide.moving() {
			d.frame()
			d.frame()
			return
		}
		time.Sleep(time.Millisecond)
	}
	d.t.Fatal("still loading")
}

func (d *driver) queue(e event.Event) { d.router.Queue(e); d.frame() }

func (d *driver) press(names ...key.Name) {
	for _, n := range names {
		d.queue(key.Event{Name: n, State: key.Press})
		// Input only reaches widgets that were in the previous frame.
		d.frame()
	}
	d.settle()
}

// press0 does not wait until everything has loaded.
func (d *driver) press0(names ...key.Name) {
	for _, n := range names {
		d.queue(key.Event{Name: n, State: key.Press})
		d.frame()
	}
}

func (d *driver) click(x, y float32) {
	at := f32.Pt(x, y)
	d.queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at})
	d.queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at})
	d.queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
	d.settle()
}

// clickButton clicks a button of a detail page.
func (d *driver) clickButton(b *button) {
	d.t.Helper()
	d.tap(b)
}

// tap finds a button anywhere in the window and clicks it.
func (d *driver) tap(b *button) {
	d.t.Helper()
	try := func(x, y float32) bool {
		d.queue(mouse(pointer.Move, 0, x, y))
		d.frame()
		if !b.click.Hovered() {
			return false
		}
		d.still = false
		d.click(x, y)
		return true
	}
	d.still = true
	defer func() { d.still = false }()
	w, h := float32(d.size.X), float32(d.size.Y)
	for _, rows := range [][2]float32{{26, 27}, {h/2 - 50, h/2 + 110}, {h - 200, h}, {8, h}} {
		for y := rows[0]; y < rows[1]; y += 14 {
			for x := w - 8; x > 0; x -= 12 {
				if try(x, y) {
					return
				}
			}
		}
	}
	d.t.Fatalf("there is no button %q", b.label)
}

// chooseItem chooses an item of the open menu with the keyboard.
func (d *driver) chooseItem(label string) {
	d.t.Helper()
	if d.a.popup.items == nil {
		d.t.Fatal("there is no menu")
	}
	items := d.a.popup.items()
	d.a.popup.sel = -1
	for range items {
		d.press0(key.NameDownArrow)
		if items[d.a.popup.sel].label == label {
			d.press(key.NameReturn)
			return
		}
	}
	var all []string
	for _, it := range items {
		all = append(all, it.label)
	}
	d.t.Fatalf("there is no %q in the menu: %q", label, all)
}

// typeText sends text the way a window does: a key press, then the text.
func (d *driver) typeText(s string) {
	for _, r := range s {
		d.router.Queue(key.Event{Name: key.Name(strings.ToUpper(string(r))), State: key.Press})
		if d.router.Source().Focused(&d.a.search) {
			// As in Gio's Window.EditorInsert: replace the selection, then
			// put the caret after the new text.
			x, y := d.a.search.Selection()
			at := min(x, y)
			d.router.Queue(key.EditEvent{Range: key.Range{Start: at, End: max(x, y)}, Text: string(r)})
			d.router.Queue(key.SelectionEvent{Start: at + 1, End: at + 1})
		}
		d.frame()
		d.frame()
	}
	d.settle()
}

func (d *driver) drag(x0, y0, x1, y1 float32) {
	ev := func(k pointer.Kind, b pointer.Buttons, x, y float32) {
		d.queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(x, y)})
	}
	ev(pointer.Move, 0, x0, y0)
	ev(pointer.Press, pointer.ButtonPrimary, x0, y0)
	for i := float32(1); i <= 10; i++ {
		// The driver sends moves with a button down as drags.
		ev(pointer.Move, pointer.ButtonPrimary, x0+(x1-x0)*i/10, y0+(y1-y0)*i/10)
	}
	ev(pointer.Release, 0, x1, y1)
	d.settle()
}

func (d *driver) ctrlWheel(at f32.Point, dy float32) {
	d.queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, dy), Modifiers: key.ModCtrl})
	d.settle()
}

func (d *driver) wheel(dy float32) {
	d.queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(550, 400), Scroll: f32.Pt(0, dy)})
	d.now = d.now.Add(time.Second)
	d.settle()
}

func (d *driver) want(what string, v view, page int) {
	d.t.Helper()
	if d.a.view != v || (v == viewReader && d.a.reader.page != page) {
		d.t.Errorf("%s: view %d page %d, want view %d page %d", what, d.a.view, d.a.reader.page, v, page)
	}
}

// shot saves a screenshot if CBZREAD_SHOTS names a folder.
func (d *driver) shot(name string) {
	d.t.Helper()
	dir := os.Getenv("CBZREAD_SHOTS")
	if dir == "" {
		return
	}
	w, err := headless.NewWindow(d.size.X, d.size.Y)
	if err != nil {
		d.t.Fatal(err)
	}
	defer w.Release()
	if err := w.Frame(&d.ops); err != nil {
		d.t.Fatal(err)
	}
	img := image.NewRGBA(image.Rectangle{Max: d.size})
	if err := w.Screenshot(img); err != nil {
		d.t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		d.t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, img)
}

const summary = "A long story about two people from opposite sides of a war, and the child they are trying to keep safe from everybody who is after them.\n\nThis is the second paragraph."

// makeLibrary writes one long series, a one-shot, a plain file and a broken one.
func makeLibrary(t *testing.T) string {
	dir := t.TempDir()
	for i := range 12 {
		makeComic(t, filepath.Join(dir, fmt.Sprintf("c%d.cbz", i)), fmt.Sprintf(
			"<Title>Chapter %d</Title><Series>Long Series Name</Series><Number>%d</Number><Writer>A. Writer</Writer><Penciller>P. Artist</Penciller><Publisher>Publisher</Publisher><Year>2021</Year><Month>4</Month><Summary>%s</Summary>",
			i+1, i+1, summary), 9, image.Pt(600, 900))
	}
	makeComic(t, filepath.Join(dir, "m.cbz"), "<Title>One-shot</Title>", 5, image.Pt(600, 900))
	makeComic(t, filepath.Join(dir, "plain.cbz"), "", 3, image.Pt(600, 900))
	os.WriteFile(filepath.Join(dir, "x.cbz"), []byte("broken"), 0o600)
	return dir
}

func TestBrowsing(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.want("start", viewLibrary, 0)
	if len(d.a.library) != 4 || d.a.comics != 15 {
		t.Fatalf("found %d series, %d comics", len(d.a.library), d.a.comics)
	}
	d.shot("library")
	button := func(b *button, want string) {
		t.Helper()
		if b.label != want {
			t.Errorf("button says %q, want %q", b.label, want)
		}
	}
	issues, pages := &d.a.issues.read, &d.a.pages.read
	d.press(key.NameReturn)
	d.want("open series", viewSeries, 0)
	button(issues, "Read #1")
	d.shot("series-new")
	d.press(key.NameRightArrow, key.NameReturn)
	d.want("open issue", viewComic, 0)
	if n := d.a.book.Info().Number; n != "2" {
		t.Errorf("opened number %s", n)
	}
	button(pages, "Read")
	d.shot("comic")
	d.press(key.NameReturn)
	d.want("Enter reads", viewReader, 0)
	d.press(key.NameRightArrow, key.NameRightArrow, key.NameEscape)
	d.want("back", viewComic, 0)
	button(pages, "Continue from page 3")
	d.shot("comic-continue")
	d.clickButton(&d.a.pages.read)
	d.want("Continue button", viewReader, 2)
	d.press(key.NameEscape, key.NameEscape)
	d.want("back to the series", viewSeries, 0)

	// Finish the first issue; the series then continues with the second.
	d.press(key.NameHome, key.NameReturn, key.NameReturn, key.NameEnd, key.NameRightArrow, key.NameEscape)
	button(pages, "Read again")
	d.press(key.NameEscape)
	button(issues, "Continue #2")
	d.shot("series")
	d.clickButton(&d.a.issues.read)
	d.want("series button", viewReader, 2)
	if n := d.a.book.Info().Number; n != "2" {
		t.Errorf("continued with number %s", n)
	}
	d.press(key.NameEscape, key.NameEscape, key.NameEscape)
	d.want("back to the library", viewLibrary, 0)

	d.press(key.NameRightArrow, key.NameReturn)
	d.want("series with one comic", viewComic, 0)
	d.shot("comic-plain")
	d.press(key.NameEscape)
	d.want("and straight back", viewLibrary, 0)
	d.press(key.NameEnd, key.NameReturn)
	d.want("broken comic", viewLibrary, 0)
	if d.a.notice.text == "" {
		t.Error("no message for a broken comic")
	}
}

func TestSearch(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	shown := func(want ...string) {
		t.Helper()
		var got []string
		for _, i := range d.a.shown {
			got = append(got, d.a.library[i].Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("searching for %q shows %q, want %q", d.a.search.Text(), got, want)
		}
	}
	d.typeText("/")
	if !d.router.Source().Focused(&d.a.search) || d.a.search.Text() != "" {
		t.Fatalf("slash: text %q", d.a.search.Text())
	}
	// These letters are also shortcuts, which must not work now.
	d.typeText("fhl")
	if d.full != 0 || d.a.search.Text() != "fhl" {
		t.Errorf("fullscreen %d, text %q", d.full, d.a.search.Text())
	}
	shown()
	d.shot("search-none")
	d.press(key.NameDeleteBackward, key.NameDeleteBackward, key.NameDeleteBackward)
	shown("Long Series Name", "One-shot", "plain", "x")
	d.typeText("one")
	shown("One-shot")
	d.shot("search")
	d.press(key.NameReturn)
	d.want("Enter opens the match", viewComic, 0)
	if got := d.a.library[d.a.series].Name; got != "One-shot" {
		t.Errorf("opened %q", got)
	}
	d.press(key.NameEscape)
	d.want("back", viewLibrary, 0)
	shown("One-shot")
	d.press("F")
	if d.full != 1 {
		t.Error("shortcuts do not work after a search")
	}
	d.press(key.NameEscape)
	shown("Long Series Name", "One-shot", "plain", "x")
	if got := d.a.covers.selected; got != 1 {
		t.Errorf("selected %d after clearing, want the same series", got)
	}

	// The mouse works too, and Down moves from the bar into the results.
	d.click(850, 26)
	d.typeText("writer")
	shown("Long Series Name")
	d.press(key.NameDownArrow, key.NameReturn)
	d.want("Down, then Enter", viewSeries, 0)
}

// openReader opens the first issue of the first series.
func openReader(t *testing.T) *driver {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(key.NameReturn, key.NameReturn, key.NameReturn)
	d.want("reader", viewReader, 0)
	return d
}

func TestReading(t *testing.T) {
	d := openReader(t)
	d.shot("reader-bars")
	d.press(key.NameRightArrow, key.NameRightArrow, key.NameRightArrow)
	d.want("right", viewReader, 3)
	d.shot("reader")
	d.press(key.NameLeftArrow, key.NameLeftArrow)
	d.want("left", viewReader, 1)
	d.click(1000, 400)
	d.want("click right", viewReader, 2)
	d.click(100, 400)
	d.want("click left", viewReader, 1)
	d.wheel(100)
	d.want("wheel down", viewReader, 2)
	d.wheel(-100)
	d.want("wheel up", viewReader, 1)

	d.press(key.NameEnd, key.NameSpace)
	d.want("stops at the end", viewReader, 8)
	d.press(key.NameHome, key.NameUpArrow)
	d.want("stops at the start", viewReader, 0)

	before := d.a.reader.showBar
	d.click(550, 400)
	if d.a.reader.showBar == before {
		t.Error("middle click did not toggle the bar")
	}
	d.press("F")
	d.queue(key.Event{Name: "Q", Modifiers: key.ModCtrl, State: key.Press})
	if d.full != 1 || d.quit != 1 {
		t.Errorf("fullscreen %d, quit %d", d.full, d.quit)
	}
}

func TestBars(t *testing.T) {
	d := openReader(t)
	d.press("1")
	d.a.reader.showBar = true
	d.settle()
	// Neither bar may pass clicks on to the page.
	d.click(1000, 20)
	d.want("top bar", viewReader, 0)
	d.click(20, 790)
	d.want("bottom bar", viewReader, 0)
	d.click(1075, 778)
	d.want("end of the slider", viewReader, 8)
	d.click(593, 778)
	d.want("middle of the slider", viewReader, 4)
	d.shot("slider")
	d.drag(593, 778, 1070, 778)
	d.want("dragged to the end", viewReader, 8)
	if !d.a.reader.showBar {
		t.Error("the slider went away while in use")
	}
	d.click(35, 30)
	d.want("Back button", viewComic, 0)
}

func TestZoom(t *testing.T) {
	d := openReader(t)
	r := &d.a.reader
	d.press("+", "+", "+", "+", key.NameRightArrow)
	if r.zoom < 2.4 || r.zoom > 2.5 {
		t.Fatalf("zoom = %v", r.zoom)
	}
	d.want("arrow pans when zoomed", viewReader, 0)
	d.shot("zoomed")

	// Dragging moves the image with the pointer and does not turn the page.
	before := r.pan
	d.drag(1000, 400, 1020, 460)
	if got := r.pan.Sub(before); got != f32.Pt(20, 60) {
		t.Errorf("drag moved by %v", got)
	}
	d.want("drag", viewReader, 0)

	// Scrolling down reaches the bottom and then the top of the next page.
	d.press(key.NameHome)
	if r.pan.Y != r.room.Y || r.pan.X != r.room.X {
		t.Errorf("page starts at %v of %v", r.pan, r.room)
	}
	turns := 0
	for ; r.page == 0 && turns < 10; turns++ {
		d.press(key.NameSpace)
	}
	if turns != 3 || r.pan.Y != r.room.Y {
		t.Errorf("next page after %d screens, at %v of %v", turns, r.pan, r.room)
	}
	d.press(key.NameUpArrow)
	d.want("back up", viewReader, 0)
	if r.pan.Y != -r.room.Y {
		t.Errorf("previous page shows %v of %v", r.pan, r.room)
	}
	d.press("0")
	if r.zoom != 1 || r.pan != (f32.Point{}) {
		t.Errorf("reset to %v at %v", r.zoom, r.pan)
	}

	// Zooming with the wheel keeps the point under the pointer still.
	at := f32.Pt(400, 300)
	point := func() f32.Point { return at.Sub(f32.Pt(550, 400)).Sub(r.pan).Div(r.zoom) }
	d.ctrlWheel(at, -200)
	d.ctrlWheel(at, -200)
	d.ctrlWheel(at, -200)
	first := point()
	d.ctrlWheel(at, -200)
	if diff := point().Sub(first); r.zoom < 1.5 || diff.X*diff.X+diff.Y*diff.Y > 1 {
		t.Errorf("at zoom %v the point moved by %v", r.zoom, diff)
	}
	for range 40 {
		d.ctrlWheel(at, -200)
	}
	if r.zoom != maxZoom {
		t.Errorf("largest zoom = %v", r.zoom)
	}
	for range 40 {
		d.ctrlWheel(at, 200)
	}
	if r.zoom != 1 {
		t.Errorf("smallest zoom = %v", r.zoom)
	}
	d.want("wheel zoom", viewReader, 0)
}

func TestOpenFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.cbz")
	makeComic(t, p, "", 6, image.Pt(400, 600))
	d := newDriver(t, p)
	d.settle()
	d.want("a file", viewReader, 0)
	d.press(key.NameRightArrow, key.NameRightArrow)
	d.want("two pages on", viewReader, 2)
	d.press(key.NameEscape, key.NameDeleteBackward)
	if d.want("no way back", viewReader, 2); d.quit != 0 {
		t.Error("it is too easy to quit")
	}
	d.press("Q")
	if d.want("q", viewReader, 2); d.quit != 1 {
		t.Errorf("q quit %d times", d.quit)
	}
	d.a.reader.showBar = true
	d.settle()
	d.shot("only")
	d.tap(&d.a.exit)
	if d.quit != 2 {
		t.Error("Exit did not quit")
	}
	d.a.Close() // As the window does; it keeps the place.

	open := func(root string) *driver {
		again := newDriver(t, root)
		again.a.Close()
		again.a = New([]string{root}, d.a.progress, d.a.host)
		t.Cleanup(again.a.Close)
		again.settle()
		return again
	}
	again := open(p)
	again.want("continues", viewReader, 2)
	again.press(key.NameEnd)
	again.press(key.NameRightArrow)
	again.tap(&again.a.leave)
	if again.want("the end", viewReader, 5); d.quit != 3 {
		t.Error("Exit at the end did not quit")
	}
	open(dir).want("a folder with one comic", viewComic, 0)

	broken := filepath.Join(dir, "b.cbz")
	if err := os.WriteFile(broken, []byte("not a comic"), 0o600); err != nil {
		t.Fatal(err)
	}
	if d := open(broken); d.a.view == viewReader || len(d.a.problems) == 0 {
		t.Errorf("a broken file: view %d, problems %v", d.a.view, d.a.problems)
	}
}

func TestWebtoon(t *testing.T) {
	p := filepath.Join(t.TempDir(), "w.cbz")
	makeComic(t, p, "", 6, image.Pt(400, 3000))
	d := newDriver(t, p)
	d.size.X = 800
	d.settle()
	d.want("a comic opened by name", viewReader, 0)
	d.press("3", "W")
	d.want("start", viewReader, 0)
	d.shot("webtoon-top")
	r := &d.a.reader
	d.press(key.NameSpace)
	if got := r.strip.Position.Offset; got < 600 || got > 760 {
		t.Errorf("space scrolled %d px", got)
	}
	// The wheel eases in: a notch must not move everything in one frame.
	start := r.strip.Position.Offset
	d.queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(550, 400), Scroll: f32.Pt(0, 200)})
	if got := r.strip.Position.Offset - start; got > 40 {
		t.Errorf("one notch jumped %d px in a frame", got)
	}
	d.settle()
	if got := r.strip.Position.Offset; got < 800 || got > 960 {
		t.Errorf("after the wheel, offset is %d px", got)
	}
	d.press(key.NameRightArrow)
	d.want("next page", viewReader, 1)
	// Scroll until two pages are visible; there must be no gap.
	for range 9 {
		d.press(key.NameSpace)
	}
	d.want("scrolled", viewReader, 2)
	d.shot("webtoon-mid")
	d.press("-", "-")
	d.want("narrower", viewReader, 2)
	d.press("0", "+", "+", "+", "+")
	d.want("wider", viewReader, 2)
	d.shot("webtoon-wide")
	before := r.strip.Position.Offset
	d.drag(600, 400, 500, 300)
	if got := r.strip.Position.Offset - before; got != 100 || r.pan.X != -100 {
		t.Errorf("drag scrolled %d px, pan %v", got, r.pan)
	}
	d.ctrlWheel(f32.Pt(550, 400), 200)
	d.want("wheel zoom", viewReader, 2)
	d.press("1")
	d.want("back to pages", viewReader, 2)
	d.shot("tall-page")
	d.press("3", key.NameEnd)
	d.want("end", viewReader, 5)
	d.press(key.NameUpArrow, key.NameUpArrow, key.NameUpArrow, key.NameUpArrow)
	d.want("scroll up", viewReader, 4)
}

func TestEmpty(t *testing.T) {
	d := newDriver(t, t.TempDir())
	d.settle()
	d.press(key.NameReturn, key.NameDownArrow, key.NameEscape)
	d.want("empty", viewLibrary, 0)
	d.shot("empty")
}

func TestPane(t *testing.T) {
	d := openReader(t)
	r := &d.a.reader
	if r.showPane {
		t.Fatal("the pane must start hidden")
	}
	d.press("T")
	d.want("open", viewReader, 0)
	d.shot("pane")
	// The second thumbnail; cells are 280 px high.
	d.click(90, 400)
	d.want("click a thumbnail", viewReader, 1)
	// The page now starts to the right of the pane.
	d.click(1050, 400)
	d.want("click right", viewReader, 2)
	d.click(250, 400)
	d.want("click left", viewReader, 1)

	// The wheel scrolls the pane without turning pages, and turning pages
	// brings the current one back into view.
	d.queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(90, 400), Scroll: f32.Pt(0, 1500)})
	d.settle()
	d.want("wheel over the pane", viewReader, 1)
	if r.pane.list.Position.First < 4 {
		t.Errorf("pane shows %d", r.pane.list.Position.First)
	}
	d.press(key.NameRightArrow)
	d.want("arrows still turn pages", viewReader, 2)
	if first := r.pane.list.Position.First; first > 2 || r.pane.selected != 2 {
		t.Errorf("pane shows %d, selected %d", first, r.pane.selected)
	}

	// The strip must keep its place when it gets narrower.
	d.size.X = 900
	d.press("3", "W", key.NameF9)
	d.want("webtoon, closed", viewReader, 2)
	d.press(key.NameSpace)
	width := func() int { return r.laidIn.X }
	place := func() float32 {
		return float32(r.strip.Position.First) + float32(r.strip.Position.Offset)/float32(d.a.pageSize(0, image.Pt(width(), 0)).Y)
	}
	before, base := place(), width()
	d.press("T")
	d.shot("pane-webtoon")
	if diff := place() - before; width() == base || diff < -0.01 || diff > 0.01 {
		t.Errorf("width %d to %d moved from %v to %v", base, width(), before, place())
	}
	d.press(key.NameEscape)
	d.want("Escape leaves the reader", viewComic, 0)
}

func TestBlurSwitch(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.a.Blur = false
	d.settle()
	d.press(key.NameReturn, key.NameReturn)
	d.want("comic", viewComic, 0)
	d.shot("comic-sharp")
	d.press("B")
	if !d.a.Blur {
		t.Error("b did not blur")
	}
	d.press("B")
	if d.a.Blur {
		t.Error("b did not unblur")
	}
}

func (d *driver) chord(m key.Modifiers, n key.Name) {
	d.queue(key.Event{Name: n, Modifiers: m, State: key.Press})
	d.frame()
	d.settle()
}

func TestVimKeys(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(key.NameReturn) // The series has 12 issues, in rows of 6.
	g := &d.a.issues.grid
	at := func(what string, want int) {
		t.Helper()
		if g.selected != want {
			t.Errorf("%s: selected %d, want %d", what, g.selected, want)
		}
	}
	d.chord(key.ModShift, "G")
	at("G", 11)
	d.press("G")
	at("one g", 11)
	d.press("G")
	at("gg", 0)
	d.press("G", "L", "G")
	at("g, l, g", 1)
	d.press("L")
	d.chord(key.ModShift, "$")
	at("$", 5)
	d.chord(key.ModCtrl, "D")
	at("Ctrl+D", 11)
	d.press("0")
	at("0", 6)
	d.chord(key.ModCtrl, "U")
	at("Ctrl+U", 0)
	d.chord(key.ModCtrl, "F")
	at("Ctrl+F", 6)
	d.chord(key.ModCtrl, "B")
	at("Ctrl+B", 0)

	d.press(key.NameReturn, key.NameReturn)
	d.chord(key.ModShift, "G")
	d.want("G in the reader", viewReader, 8)
	d.press("G", "G")
	d.want("gg in the reader", viewReader, 0)
	d.chord(key.ModCtrl, "F")
	d.want("Ctrl+F in the reader", viewReader, 1)
	d.press("3")
	d.chord(key.ModCtrl, "D")
	if got := d.a.reader.strip.Position.Offset; got != 400 {
		t.Errorf("Ctrl+D scrolled %d px", got)
	}

	// q leaves one view at a time.
	d.press("Q")
	d.want("q in the reader", viewComic, 0)
	d.press("Q")
	d.want("q in a comic", viewSeries, 0)
	d.press("Q")
	d.want("q in a series", viewLibrary, 0)
	d.chord(key.ModCtrl, "F")
	if !d.router.Source().Focused(&d.a.search) {
		t.Error("Ctrl+F does not search the library")
	}
	d.typeText("q")
	if d.quit != 0 || d.a.search.Text() != "q" {
		t.Errorf("typed q: quit %d, text %q", d.quit, d.a.search.Text())
	}
	d.press(key.NameEscape, "Q")
	if d.quit != 1 {
		t.Errorf("q in the library: quit %d", d.quit)
	}
}

func TestSharpOnHover(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.a.SharpOnHover = true
	d.settle()
	d.press(key.NameReturn, key.NameReturn)
	d.queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(300, 500)})
	d.settle()
	if !d.a.pages.grid.clicks[1].Hovered() {
		t.Error("not hovered")
	}
	d.shot("comic-hover")
}

func TestCoverSize(t *testing.T) {
	dir := t.TempDir()
	for i := range 30 {
		makeComic(t, filepath.Join(dir, fmt.Sprintf("c%02d.cbz", i)), fmt.Sprintf("<Series>S%02d</Series>", i), 1, image.Pt(600, 900))
	}
	d := newDriver(t, dir)
	d.settle()
	g := &d.a.covers
	want := func(what string, level, cols int) {
		t.Helper()
		if g.level != level || g.cols != cols {
			t.Errorf("%s: level %d with %d columns, want %d with %d", what, g.level, g.cols, level, cols)
		}
	}
	want("start", 0, 6)
	d.press("+", "+", "+")
	want("+", 3, 3)
	d.shot("library-large")
	d.press("-")
	want("-", 2, 4)
	d.ctrlWheel(f32.Pt(550, 400), -120)
	want("Ctrl with the wheel", 3, 3)
	if g.list.Position.Offset != 0 || g.list.Position.First != 0 {
		t.Error("zooming scrolled")
	}
	d.wheel(100)
	want("wheel", 3, 3)
	if g.list.Position.Offset != 100 {
		t.Errorf("the wheel scrolled %d px", g.list.Position.Offset)
	}
	d.wheel(-500)
	if g.list.Position.Offset != 0 || g.list.Position.First != 0 {
		t.Errorf("scrolled up to %v", g.list.Position)
	}

	// The selection stays in view.
	d.press(key.NameEnd)
	for range 12 {
		d.press("-")
	}
	want("smallest", settings.MinCoverSize, 9)
	d.shot("library-small")
	for range 12 {
		d.press("+")
	}
	want("largest", settings.MaxCoverSize-1, 2) // The next one would look the same.
	pos := g.list.Position
	if row := g.selected / g.cols; g.selected != 29 || row < pos.First || row >= pos.First+pos.Count {
		t.Errorf("selected %d, showing %v", g.selected, pos)
	}
	d.chord(key.ModCtrl, "0")
	want("Ctrl+0", 0, 6)
	d.press("+")

	// It is remembered, and clicks still reach the covers.
	if got := *d.a.progress.View().CoverSize; got != 1 {
		t.Errorf("remembered %d", got)
	}
	d.press(key.NameHome)
	d.click(550, 300)
	d.want("click", viewComic, 0)
	// The other grids keep their size.
	if d.a.issues.grid.level != 0 {
		t.Error("the issues changed size too")
	}
}

func TestModeIsKeptPerSeries(t *testing.T) {
	d := openReader(t)
	mode := func(what string, want mode) {
		t.Helper()
		if d.a.view != viewReader || d.a.reader.mode != want {
			t.Errorf("%s: view %d, mode %v", what, d.a.view, d.a.reader.mode)
		}
	}
	d.press("3", "Q", "Q", key.NameRightArrow, key.NameReturn, key.NameReturn)
	mode("the same series", webtoon)
	d.press("Q", "Q", "Q", key.NameEnd, key.NameLeftArrow, key.NameReturn, key.NameReturn)
	if d.a.view != viewReader {
		d.press(key.NameReturn)
	}
	mode("another series", paged)
	if all := d.a.progress.View().Series; len(all) != 1 || all[0].Series != "local: Long Series Name" || all[0].ReadingMode != "webtoon" {
		t.Errorf("stored %+v", all)
	}
	// It can be used for all, and that undone.
	d.press("2", "W")
	d.shot("view-menu-before")
	d.tap(&d.a.menu)
	d.shot("view-menu")
	d.chooseItem("Use this for all series")
	if v := d.a.progress.View(); len(v.Series) != 0 || v.ReadingMode != "two-pages" || v.Fit != "width" {
		t.Errorf("for all: %+v", v)
	}
	d.chord(key.ModCtrl, "Z")
	if v := d.a.progress.View(); len(v.Series) != 2 || d.a.readingMode() != paged {
		t.Errorf("undone: %+v", v)
	}
	// The settings count for the open one as well.
	d.press(",")
	d.choose("Pages", 2)
	d.press(key.NameEscape)
	mode("settings", webtoon)
	if d.a.own().ReadingMode != "" {
		t.Error("it still has its own")
	}
}

func TestEndCard(t *testing.T) {
	d := openReader(t)
	d.press(key.NameEnd)
	d.drag(800, 400, 300, 400)
	if !d.a.reader.card || d.a.reader.page != 8 {
		t.Fatalf("no card: page %d", d.a.reader.page)
	}
	d.shot("end-card")
	d.press(key.NameLeftArrow)
	if d.a.reader.card || d.a.reader.page != 8 {
		t.Error("left did not put it away")
	}
	d.now = d.now.Add(time.Second)
	d.wheel(100)
	d.wheel(100)
	if !d.a.reader.card || d.a.book.Info().Number != "1" {
		t.Error("the wheel must not go on")
	}
	d.press0(key.NameLeftArrow, key.NameRightArrow, key.NameRightArrow, key.NameRightArrow)
	if d.a.book.Info().Number != "1" {
		t.Error("a key held down went on")
	}
	d.now = d.now.Add(time.Second)
	d.press(key.NameRightArrow)
	if d.want("next issue", viewReader, 0); d.a.book.Info().Number != "2" {
		t.Errorf("in %s", d.a.book.Info().Number)
	}
	d.press("3", key.NameEnd)
	d.press(key.NameRightArrow) // To the bottom of the page.
	d.press(key.NameRightArrow)
	if !d.a.reader.card {
		t.Error("no card in a webtoon")
	}
	d.tap(&d.a.leave)
	d.want("back to the series", viewSeries, 0)
	if !d.a.readState(d.a.library[0].Issues[1]).finished {
		t.Error("not finished")
	}
	d.press(key.NameEnd, key.NameReturn, key.NameReturn, key.NameEnd)
	d.press(key.NameRightArrow, key.NameRightArrow)
	d.shot("end-card-last")
	if d.want("the last one", viewReader, 8); d.a.book.Info().Number != "12" {
		t.Errorf("in %s", d.a.book.Info().Number)
	}
}

func TestBarsAreOnTop(t *testing.T) {
	d := openReader(t)
	r := &d.a.reader
	if !r.showBar {
		t.Fatal("no bars")
	}
	area := r.guide.areas[0].rect
	if area.Dy() != 800 {
		t.Errorf("the page takes %v", area)
	}
	d.click(550, 400)
	if got := r.guide.areas[0].rect; r.showBar || got != area {
		t.Errorf("bars %v, the page moved from %v to %v", r.showBar, area, got)
	}
	d.press("3", key.NameSpace)
	before := r.strip.Position
	d.click(550, 400)
	if got := r.strip.Position; !r.showBar || got.First != before.First || got.Offset != before.Offset {
		t.Errorf("bars %v, the strip moved from %+v to %+v", r.showBar, before, got)
	}
	d.press(key.NameSpace)
	if r.showBar {
		t.Error("the bars stay while scrolling")
	}
}

func TestTips(t *testing.T) {
	d := openReader(t)
	d.queue(mouse(pointer.Move, 0, 983, 26))
	d.now = d.now.Add(time.Second)
	d.frame()
	d.frame()
	d.shot("tip")
	if got := withKey("Next issue", d.a.next.action); got != "Next issue (n)" || d.a.next.hovered.IsZero() {
		t.Errorf("%q, hovered %v", got, d.a.next.hovered)
	}
}

// What covers or hides a button must not leave it as if the pointer were there.
func TestHoverEnds(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	over := func(x, y float32) {
		d.queue(mouse(pointer.Move, 0, x, y))
		d.now = d.now.Add(time.Second)
		d.frame()
		d.frame()
	}
	over(1062, 26)
	if d.a.menu.hovered.IsZero() {
		t.Fatal("no tip")
	}
	d.click(1062, 26)
	if d.a.popup.items == nil {
		t.Fatal("no menu")
	}
	d.click(600, 600) // Away from the button, and that closes the menu.
	d.now = d.now.Add(time.Second)
	d.frame()
	if d.a.popup.items != nil || d.a.menu.click.Hovered() || !d.a.menu.hovered.IsZero() {
		t.Error("the tip is still there after the menu")
	}
	// The pointer can also come back while the button is there again.
	if over(1062, 26); d.a.menu.hovered.IsZero() {
		t.Error("no tip any more")
	}

	openReader := func() { d.press(key.NameReturn, key.NameReturn, key.NameReturn) }
	openReader()
	over(1018, 26)
	if !d.a.full.click.Hovered() {
		t.Fatal("not on the button")
	}
	d.press("I") // The bars go away.
	over(500, 400)
	d.press("I")
	if d.a.full.click.Hovered() {
		t.Error("the button is still lit up after the bars were hidden")
	}
}

func TestMenu(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(key.NameF10)
	d.shot("menu-library")
	d.press(key.NameDownArrow, key.NameUpArrow, key.NameEscape)
	d.want("closed", viewLibrary, 0)
	if d.a.popup.items != nil {
		t.Error("still open")
	}
	d.press(key.NameReturn, key.NameReturn, key.NameReturn)
	d.tap(&d.a.menu)
	d.shot("menu-reader")
	for _, it := range d.a.popup.items() {
		switch it.label {
		case "Next issue", "Thumbnails", "Full screen", "1 problem":
			t.Errorf("%q is in the menu, and has a button", it.label)
		}
	}
	d.chooseItem("Two pages")
	if d.a.reader.mode != twoPages {
		t.Error("not two pages")
	}
	// All buttons stay reachable in a narrow window.
	d.size = image.Pt(360, 500)
	d.settle()
	d.shot("reader-narrow")
	d.tap(&d.a.menu)
	d.chooseItem("Next issue")
	if d.a.book.Info().Number != "2" {
		t.Error("not the next one")
	}
}

func TestNextIssue(t *testing.T) {
	d := openReader(t)
	number := func(what, want string) {
		t.Helper()
		d.settle()
		if n := d.a.book.Info().Number; n != want || d.a.view != viewReader {
			t.Errorf("%s: view %d, issue %s, want %s", what, d.a.view, n, want)
		}
	}
	d.press("T", key.NameReturn)
	number("Enter does nothing before the end", "1")
	d.press(key.NameEnd)
	d.shot("next-issue")
	d.tap(&d.a.next)
	number("Next in the bar", "2")
	d.shot("bar-both")
	d.press("N")
	d.chord(key.ModShift, "N")
	d.chord(key.ModShift, "N")
	number("back to the first", "1")
	d.press(key.NameEnd)
	d.press(key.NameReturn)
	number("Enter at the end", "2")
	if d.a.reader.page != 0 || !d.a.reader.showPane {
		t.Errorf("page %d, pane %v", d.a.reader.page, d.a.reader.showPane)
	}
	d.press("T", key.NameRightArrow, "N")
	number("n", "3")
	d.chord(key.ModShift, "N")
	number("N", "2")
	d.want("goes on where it was", viewReader, 1)
	d.press(key.NameEnd)
	d.click(1040, 725)
	number("the button", "3")
	d.press("N", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N")
	number("stops at the last", "12")
	d.press(key.NameEnd, key.NameReturn)
	number("Enter at the very end", "12")
	d.press("Q", "Q")
	d.want("back to the series", viewSeries, 0)
	if g := d.a.issues.grid.selected; g != 11 {
		t.Errorf("selected %d in the series", g)
	}
	if r := d.a.readState(d.a.library[0].Issues[1]); !r.finished {
		t.Error("the second issue is not finished")
	}

	// In webtoon mode the button waits for the end as well.
	d.press(key.NameHome, key.NameReturn, key.NameReturn, "3", key.NameReturn)
	number("webtoon, before the end", "1")
	d.press(key.NameEnd, key.NameSpace, key.NameSpace)
	d.settle()
	d.press(key.NameReturn)
	number("webtoon, at the end", "2")
}

func TestProblems(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	d := newDriver(t, makeLibrary(t), missing)
	d.settle()
	if len(d.a.problems) != 2 {
		t.Fatalf("problems: %v", d.a.problems)
	}
	d.shot("problems-library")
	d.press("E")
	d.want("e", viewProblems, 0)
	d.shot("problems")
	d.press("Q")
	d.want("q", viewLibrary, 0)
	if d.quit != 0 {
		t.Error("q quit")
	}
	d.press("E", "D")
	d.want("dismissed", viewLibrary, 0)
	if len(d.a.problems) != 0 {
		t.Errorf("still there: %v", d.a.problems)
	}
	// They stay away the next time, unless there is a new one.
	again := &driver{t: t, size: d.size, now: d.now}
	again.a = New([]string{missing, filepath.Join(dir, "new")}, d.a.progress, d.a.host)
	defer again.a.Close()
	again.settle()
	if p := again.a.problems; len(p) != 1 || !strings.Contains(p[0].text, "new") {
		t.Errorf("the next time: %v", p)
	}
}

func TestWebtoonFit(t *testing.T) {
	d := openReader(t)
	r := &d.a.reader
	d.press("3", key.NameRightArrow, key.NameRightArrow)
	d.want("webtoon", viewReader, 2)
	fits := func(what string) {
		t.Helper()
		pos := r.strip.Position
		size := d.a.pageIn(r.page, r.fit, r.laidIn, 1)
		if r.fit != fitPage || pos.Offset != 0 || pos.First != r.page || size.Y != r.laidIn.Y {
			t.Errorf("%s: %v, page %d, %+v, size %v in %v", what, r.fit, r.page, pos, size, r.laidIn)
		}
	}
	d.want("fit page", viewReader, 2)
	fits("fit page")
	d.shot("webtoon-page")
	// It stays that way with the bars, when turning pages and by the screen.
	shown := r.showBar
	d.press("I")
	if r.showBar == shown {
		t.Error("the bars are as before")
	}
	fits("with other bars")
	d.press("I", key.NameRightArrow)
	d.want("next", viewReader, 3)
	fits("next")
	d.press(key.NameSpace)
	d.want("a screen further", viewReader, 4)
	fits("a screen further")
	d.press("+", "+", "0")
	d.press("W")
	d.want("fit width", viewReader, 4)
	if r.fit != fitWidth {
		t.Errorf("%v", r.fit)
	}
	d.shot("webtoon-width")
	d.press("W")
	if own := d.a.own(); own.Fit != "page" {
		t.Errorf("stored %+v", own)
	}
	// It is there again the next time.
	page := r.page
	d.press("Q")
	d.press(key.NameReturn)
	d.want("again", viewReader, page)
	fits("again")
	d.press(",")
	d.choose("Size of the pages", 1)
	d.press(key.NameEscape)
	if r.fit != fitWidth || d.a.progress.View().Fit != "width" || d.a.own().Fit != "" {
		t.Errorf("settings: %v, %+v", r.fit, d.a.own())
	}
}
