package ui

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"cbzread/internal/progress"
	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

// asked records what the UI asks of the other process.
type asked struct {
	all   []string
	again bool // the answer: start again
	added Added
	err   error
}

func (q *asked) host(h Host) Host {
	f := func(what string) func(int) (bool, error) {
		return func(i int) (bool, error) {
			q.all = append(q.all, fmt.Sprint(what, " ", i))
			return q.again, q.err
		}
	}
	h.ForgetFolder, h.KeepFolder = f("forget folder"), f("keep folder")
	h.AddFolder = func() (Added, error) {
		q.all = append(q.all, "add folder")
		return q.added, q.err
	}
	h.AddServer, h.EditServer, h.ForgetServer, h.KeepServer = f("add server"), f("edit server"), f("forget server"), f("keep server")
	h.KeepShown, h.Restart = f("keep shown"), f("restart")
	return h
}

func (q *asked) want(t *testing.T, all ...string) {
	t.Helper()
	if !slices.Equal(q.all, all) {
		t.Errorf("asked for %q, want %q", q.all, all)
	}
	q.all = nil
}

func TestEmptyLibrary(t *testing.T) {
	q := &asked{}
	d := newDriverWith(t, q.host)
	d.a.SetLibrary(Library{ConfigPath: "/home/me/.config/cbzread/config.json"})
	d.settle()
	d.shot("setup")
	d.press(key.NameReturn) // The user changes their mind.
	q.want(t, "add folder")
	d.tap(&d.a.lib.addServer)
	if q.want(t, "add server 0"); d.quit != 0 {
		t.Error("it started again for nothing")
	}
	q.again = true
	d.tap(&d.a.lib.addServer)
	if q.want(t, "add server 0", "restart 0"); d.quit != 1 {
		t.Error("it did not start again")
	}
	q.err = errors.New("that is too much")
	d.press(key.NameReturn)
	if d.a.notice.text != "That is too much" {
		t.Errorf("notice %q", d.a.notice.text)
	}
	d.size = image.Pt(360, 480)
	d.settle()
	d.shot("setup-narrow")
}

func TestWrongConfig(t *testing.T) {
	q := &asked{}
	d := newDriverWith(t, q.host, makeLibrary(t))
	d.a.SetLibrary(Library{ConfigPath: "/home/me/.config/cbzread/config.json", Wrong: `line 3: unknown field "folder"`})
	d.settle()
	d.shot("wrong-config")
	d.press("R")
	if q.want(t, "restart 0"); d.quit != 1 {
		t.Error("it did not start again")
	}
	d.press(key.NameRightArrow, key.NameEscape)
	if d.a.covers.selected != 0 {
		t.Error("the library got the keys")
	}
	d.press(key.NameRightArrow)
	if d.a.covers.selected != 1 || len(d.a.problems) != 2 {
		t.Errorf("selected %d, problems %v", d.a.covers.selected, d.a.problems)
	}
}

func TestLibrarySettings(t *testing.T) {
	k := newKavita(t)
	root, more := makeLibrary(t), t.TempDir()
	makeComic(t, filepath.Join(more, "another.cbz"), "<Title>Another</Title>", 2, image.Pt(60, 90))
	q := &asked{}
	d := newDriverWith(t, q.host, root, more)
	d.a.progress.ChangeView(func(v *progress.View) {
		v.Pins = []settings.Pin{{Server: "Kavita", Title: "Comics", Page: "/api/opds/{key0}/libraries"}}
	})
	other := k.source()
	other.Name, other.Fixed = "Fixed", true
	d.a.SetSources([]Source{other, k.source()}, true, true)
	d.a.SetLibrary(Library{Folders: []string{root, more}, Fixed: 1})
	d.settle()
	if len(d.a.library) != 5 {
		t.Fatalf("%d series", len(d.a.library))
	}
	d.press(",")
	d.a.showSettings(libraryTab, 0)
	d.settle()
	d.shot("settings-library")
	for _, r := range d.a.libraryRows() {
		if (r.note == root || r.title == "Fixed") && len(r.chips) != 0 {
			t.Errorf("%s can be changed", r.title)
		}
	}
	d.choose(filepath.Base(more), 1)
	if q.want(t, "forget folder 1"); len(d.a.library) != 4 {
		t.Errorf("%d series without the folder", len(d.a.library))
	}
	d.chord(key.ModCtrl, "Z")
	if q.want(t, "keep folder 1"); len(d.a.library) != 5 {
		t.Errorf("%d series with it again", len(d.a.library))
	}
	d.a.showSettings(libraryTab, 0)
	d.choose("Kavita", 0)
	q.want(t, "edit server 1")
	d.choose("Kavita", 1)
	if q.want(t, "forget server 1"); len(d.a.servers) != 1 {
		t.Errorf("%d tabs, want only the fixed server", len(d.a.servers))
	}
	d.chord(key.ModCtrl, "Z")
	if q.want(t, "keep server 1"); len(d.a.servers) != 3 {
		t.Errorf("%d tabs after undoing", len(d.a.servers))
	}

	// Pins can be renamed.
	d.choose("Comics", 0)
	d.shot("rename-pin")
	if !d.router.Source().Focused(&d.a.panel.field) {
		t.Fatal("cannot type a name")
	}
	d.press("Q") // This is text.
	if d.a.panel.kind != settingsPanel {
		t.Fatal("typing closed the settings")
	}
	d.a.panel.field.SetText("My comics")
	d.press(key.NameReturn)
	if got := d.a.progress.View().Pins[0].Title; got != "My comics" || d.a.servers[2].tab.label != got {
		t.Errorf("called %q", got)
	}
	d.choose("Start with", 2)
	if got := d.a.progress.View().StartTab; got != "Fixed" {
		t.Errorf("starts with %q", got)
	}
	d.choose("My comics", 1)
	if len(d.a.servers) != 2 || len(d.a.progress.View().Pins) != 0 {
		t.Error("still pinned")
	}
}

func TestKeepShown(t *testing.T) {
	q := &asked{}
	d := newDriverWith(t, q.host, makeLibrary(t))
	d.a.SetLibrary(Library{Keep: true, Named: true})
	d.settle()
	d.shot("keep-folder")
	d.press(key.NameF10)
	d.chooseItem("Add this folder to the library")
	if q.want(t, "keep shown 0"); d.a.lib.Keep {
		t.Error("offered again")
	}
}

func TestBeside(t *testing.T) {
	dir := t.TempDir()
	var all []string
	for _, name := range []string{"c10", "c2", "c1"} {
		all = append(all, filepath.Join(dir, name+".cbz"))
		makeComic(t, all[len(all)-1], "", 2, image.Pt(60, 90))
	}
	d := newDriver(t, all[1])
	d.a.SetLibrary(Library{Beside: all, Named: true})
	d.settle()
	d.want("opened by name", viewReader, 0)
	d.press("N")
	if d.want("the next in the folder", viewReader, 0); d.a.book.Info().Name() != "c10" {
		t.Errorf("went to %s", d.a.book.Info().Name())
	}
	d.chord(key.ModShift, "N")
	d.chord(key.ModShift, "N")
	if got := d.a.book.Info().Name(); got != "c1" {
		t.Errorf("went back to %s", got)
	}
}

func TestOrderAndUnread(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	first := func() string { return d.a.library[d.a.shown[0]].Name }
	old := time.Now().Add(-time.Hour)
	for _, s := range d.a.library {
		for _, e := range s.Issues {
			if s.Name != "plain" {
				os.Chtimes(e.Path, old, old)
			}
		}
	}
	d.press("R")
	d.press(key.NameF10)
	d.shot("menu-library")
	d.chooseItem("Newly added")
	if first() != "plain" {
		t.Errorf("newest: %s", first())
	}
	i := slices.IndexFunc(d.a.shown, func(i int) bool { return d.a.library[i].Name == "One-shot" })
	d.a.openSeries(d.a.shown[i])
	d.press(key.NameReturn, key.NameEnd, key.NameLeftArrow, key.NameRightArrow, "Q", "Q")
	d.press(key.NameF10)
	d.chooseItem("Last read")
	if first() != "One-shot" {
		t.Errorf("last read: %s", first())
	}
	d.shot("library-read")
	n := len(d.a.shown)
	d.press(key.NameF10)
	d.chooseItem("Only unread")
	if len(d.a.shown) != n-1 || first() == "One-shot" {
		t.Errorf("unread: %d of %d, first %s", len(d.a.shown), n, first())
	}
	if v := d.a.progress.View(); v.Sort != "last-read" || v.UnreadOnly == nil {
		t.Errorf("stored %+v", v.Settings)
	}
}

func TestShowAllToContinue(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.size = image.Pt(500, 700)
	for _, s := range d.a.library {
		if e := s.Issues[0]; e.Err == nil {
			d.a.progress.Set(e.ID, 1)
		}
	}
	d.settle()
	d.shot("continue-narrow")
	d.tap(&d.a.allTiles)
	d.shot("continue-all")
	if !d.a.resumeAll || d.a.atTop() {
		t.Fatal("not all are shown")
	}
	d.press(key.NameEscape)
	if d.a.resumeAll || !d.a.atTop() || d.a.upper {
		t.Error("Escape did not go back")
	}
	d.press(key.NameUpArrow)
	d.tap(&d.a.allTiles)
	d.press(key.NameEnd, key.NameReturn)
	d.want("the last of them", viewReader, 1)
}

func TestNarrow(t *testing.T) {
	_, d := pinned(t, settings.Settings{})
	d.a.host.Choose = func() (Added, error) { return Added{}, nil }
	for _, w := range []int{300, 480, 700, 1100} {
		d.size = image.Pt(w, 700)
		d.a.show(-1)
		d.settle()
		d.shot(fmt.Sprint("narrow-", w))
		for what, b := range map[string]*button{"menu": &d.a.menu, "first": &d.a.local} {
			if what == "first" && w < 480 {
				b = &d.a.tabList
			}
			d.tap(b)
			if what == "menu" {
				labels := ""
				for _, it := range d.a.popup.items() {
					labels += it.label + ","
				}
				if got := strings.Contains(labels, "Look for changes"); got == d.a.refreshing.seen.Equal(d.a.now) {
					t.Errorf("%d wide, the menu has %s", w, labels)
				}
				d.press(key.NameEscape)
			} else {
				d.press(key.NameEscape)
			}
		}
	}
	d.size = image.Pt(300, 700)
	d.settle()
	d.tap(&d.a.tabList)
	d.chooseItem("Kavita")
	if d.a.source != 0 {
		t.Errorf("in tab %d", d.a.source)
	}
	d.press(key.NameEnd, key.NameReturn)
	d.shot("narrow-server")
}

func TestTextSize(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(",")
	d.choose("Size of the text", 2)
	d.choose("Size of the text", 2)
	if got := d.a.progress.View().TextSize; got == nil || *got != 120 {
		t.Fatalf("text size %v", got)
	}
	d.a.setTextSize(999)
	if got := *d.a.prefs.TextSize; got != settings.MaxTextSize {
		t.Errorf("text size %d", got)
	}
	d.settle()
	d.shot("settings-large-text")
	d.press(key.NameEscape)
	d.shot("library-large-text")
}

func TestChooseScheme(t *testing.T) {
	defer darkColors.use(newDriver(t).a.th)
	p := readScheme(t, gruvbox)
	d := newDriverWith(t, func(h Host) Host {
		h.Schemes = func() ([]string, error) { return []string{"base16-gruvbox", "base16-nord", "base24-nord"}, nil }
		h.Scheme = func(name string) (*theme.Palette, error) {
			if name != "base16-gruvbox" {
				return nil, errors.New("there is no such scheme")
			}
			return &p, nil
		}
		h.SchemeFile = func() (*theme.Palette, error) { return nil, nil }
		return h
	}, makeLibrary(t))
	d.a.SetLibrary(Library{Schemes: true})
	d.settle()
	d.press(",")
	d.choose("Color scheme", 0)
	d.shot("schemes")
	d.press(key.NameDownArrow, key.NameReturn)
	if v := d.a.progress.View(); v.Theme != "base16-gruvbox" || v.Scheme == nil || colBg != rgb(0x1d2021) {
		t.Errorf("theme %q, background %v", v.Theme, colBg)
	}
	d.press(key.NameDownArrow, key.NameReturn)
	if d.a.prefs.Theme != "base16-gruvbox" || d.a.notice.text == "" {
		t.Error("a scheme that is not there was used")
	}
	d.press(key.NameEscape)
	if d.a.panel.schemes != nil || d.a.panel.kind != settingsPanel {
		t.Error("Escape did not go back to the settings")
	}
	// It is there again the next time.
	darkColors.use(d.a.th)
	d.a.Configure(settings.Settings{}, Schemes{}, nil)
	if colBg != rgb(0x1d2021) {
		t.Errorf("forgotten: %v", colBg)
	}
}

func TestBlurIsExplainedOnce(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.a.changeView(func(v *progress.View) { v.Explained = nil })
	d.settle()
	d.press(key.NameReturn, key.NameReturn)
	d.shot("blur-explained")
	if !strings.Contains(d.a.notice.text, "blurred") {
		t.Fatalf("notice %q", d.a.notice.text)
	}
	d.chord(key.ModCtrl, "Z")
	if d.a.Blur {
		t.Error("still blurred")
	}
	d.a.setBlur(true)
	d.press(key.NameEscape, key.NameReturn)
	if d.a.notice.text != "" {
		t.Error("explained again")
	}
}

func TestServerForm(t *testing.T) {
	d := newDriver(t)
	d.size = image.Pt(600, 560)
	var got []ServerDraft
	result, closed := ServerResult{}, 0
	f := NewServerForm(ServerDraft{}, func() {}, func(s ServerDraft) ServerResult {
		got = append(got, s)
		return result
	}, func() { closed++ })
	store, _ := progress.Open("")
	f.Configure(settings.Settings{}, store.View(), Schemes{})
	d.layout = f.Layout
	frames := func() {
		for range 20 {
			d.frame()
			time.Sleep(time.Millisecond)
		}
	}
	frames()
	d.shot("form")
	f.name.SetText("Home")
	f.address.SetText("http://kavita.lan/api/opds/KEY")
	frames()
	result = ServerResult{Err: "the server did not answer", Unreachable: true}
	d.press0(key.NameReturn)
	frames()
	d.shot("form-failed")
	if len(got) != 1 || got[0].Name != "Home" || got[0].Address == "" || got[0].AllowHTTP || got[0].Anyway || closed != 0 {
		t.Fatalf("saved %+v, closed %d", got, closed)
	}
	d.tap(&f.http)
	f.submit(true)
	frames()
	if last := got[len(got)-1]; !last.AllowHTTP || !last.Anyway {
		t.Errorf("saved %+v", last)
	}
	result = ServerResult{Found: "Found Kavita with Comics, Manga"}
	f.submit(false)
	frames()
	d.shot("form-done")
	d.press0(key.NameReturn)
	if closed != 1 {
		t.Errorf("closed %d times", closed)
	}
}

func TestSections(t *testing.T) {
	base := t.TempDir()
	dir := func(name string, comics int) string {
		p := filepath.Join(base, name)
		os.MkdirAll(p, 0o700)
		for i := range comics {
			makeComic(t, filepath.Join(p, fmt.Sprintf("%s %c.cbz", filepath.Base(name), 'a'+i)), "", 2, image.Pt(60, 90))
		}
		return p
	}
	roots := []string{dir("x/Comics", 7), dir("Empty", 0), dir("y/Comics", 3), dir("Manga", 9)}
	q := &asked{}
	d := newDriverWith(t, q.host, roots...)
	d.a.SetLibrary(Library{Folders: roots, Fixed: 1})
	d.a.newRoot = roots[3]
	d.settle()
	g := &d.a.covers
	var titles []string
	for _, s := range g.sections {
		titles = append(titles, fmt.Sprint(s.title, ":", s.n))
	}
	want := []string{"Comics (" + base + "/x):7", "Empty – no comics in this folder:0", "Comics (" + base + "/y):3", "Manga:9"}
	if !slices.Equal(titles, want) {
		t.Fatalf("sections %q", titles)
	}
	// The one that was just added is on screen.
	if g.selected != 10 || g.list.Position.First == 0 {
		t.Errorf("selected %d, %+v", g.selected, g.list.Position)
	}
	d.shot("sections-new")
	cols := g.cols
	if cols < 4 || cols > 6 {
		t.Fatalf("%d columns", cols)
	}
	at := func(what string, want int) {
		t.Helper()
		if g.selected != want {
			t.Errorf("%s: %d, want %d", what, g.selected, want)
		}
	}
	d.press(key.NameHome)
	d.shot("sections")
	if g.list.Position.First != 0 || g.list.Position.Offset != 0 {
		t.Errorf("the first title is off screen: %+v", g.list.Position)
	}
	d.press(key.NameRightArrow, key.NameRightArrow, key.NameRightArrow)
	at("right", 3)
	d.press(key.NameDownArrow)
	at("down to a shorter row", 6)
	d.press(key.NameDownArrow)
	at("down past an empty section", 7+6-cols)
	d.press(key.NameDownArrow, key.NameDownArrow, key.NameDownArrow)
	at("down to the end", 18)
	d.press(key.NameUpArrow)
	at("up", 10+18-10-cols)
	d.press(key.NamePageUp, key.NamePageUp, key.NamePageUp)
	at("page up", 0)
	// Every cell opens what it shows.
	d.a.covers.sel(8)
	d.press(key.NameReturn)
	if d.want("open", viewComic, 0); d.a.book.Info().Name() != "Comics b" {
		t.Errorf("opened %s", d.a.book.Info().Name())
	}
	d.press("Q")
	// The place stays when the window gets narrower.
	d.press(key.NameEnd)
	d.size.X = 420
	d.settle()
	at("narrow", 18)
	if p := g.list.Position; p.First+p.Count != len(g.rows) {
		t.Errorf("the last one is not on screen: %+v of %d", p, len(g.rows))
	}
	d.shot("sections-narrow")
	d.a.search.SetText("manga")
	d.a.filter()
	if len(g.sections) != 1 || g.sections[0].n != 9 {
		t.Errorf("search: %+v", g.sections)
	}
	d.a.clearSearch()
	d.chord(key.ModCtrl, "Z")
	q.want(t, "forget folder 3")
}

// TestFolderTools pins and removes folders with the buttons at their names.
func TestFolderTools(t *testing.T) {
	roots := []string{makeLibrary(t), t.TempDir()}
	makeComic(t, filepath.Join(roots[1], "another.cbz"), "<Title>Another</Title>", 2, image.Pt(60, 90))
	q := &asked{}
	d := newDriverWith(t, q.host, roots...)
	d.a.SetLibrary(Library{Folders: roots, Fixed: 1})
	d.settle()
	missing := func(b *button) bool { return !b.seen.Equal(d.now) }
	over := func(root string) *folderTools {
		t.Helper()
		for y := float32(50); y < float32(d.size.Y); y += 10 {
			d.queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(600, y)})
			d.frame()
			d.frame()
			if tools := d.a.tools[root]; tools != nil && !missing(&tools.pin) {
				return tools
			}
		}
		t.Fatalf("no buttons for %s", root)
		return nil
	}
	if !missing(&over(roots[0]).remove) {
		t.Error("a folder from the config file can be removed")
	}
	tools := over(roots[1])
	d.shot("folder-tools")
	if missing(&tools.remove) {
		t.Error("the folder cannot be removed")
	}
	d.tap(&tools.pin)
	if len(d.a.folderPins) != 1 || d.a.source != -1 {
		t.Fatalf("%d pins, at tab %d", len(d.a.folderPins), d.a.source)
	}
	if p := d.a.progress.View().Pins; len(p) != 1 || p[0].Folder != roots[1] || (settings.Settings{Pins: p}).Check() != nil {
		t.Errorf("saved %+v", p)
	}

	// Its tab has only what is in the folder, and its own button to unpin.
	d.press(key.NameTab)
	d.shot("folder-tab")
	if d.a.pinnedRoot() != roots[1] || len(d.a.shown) != 1 || len(d.a.covers.sections) != 0 {
		t.Errorf("tab of %q with %d series, %d sections", d.a.pinnedRoot(), len(d.a.shown), len(d.a.covers.sections))
	}
	d.press("P")
	if len(d.a.folderPins) != 0 || d.a.source != -1 || len(d.a.shown) != 5 {
		t.Errorf("%d pins, at tab %d with %d series", len(d.a.folderPins), d.a.source, len(d.a.shown))
	}
	d.chord(key.ModCtrl, "Z")
	if len(d.a.folderPins) != 1 {
		t.Error("not pinned again")
	}

	// Removing it takes the tab along, and undoing brings back both.
	d.a.show(pinTab(0))
	d.settle()
	d.a.show(-1)
	d.settle()
	d.tap(&over(roots[1]).remove)
	if q.want(t, "forget folder 1"); len(d.a.folderPins) != 0 || len(d.a.library) != 4 {
		t.Errorf("%d pins, %d series", len(d.a.folderPins), len(d.a.library))
	}
	over(roots[0]) // A single folder has its name and buttons as well.
	d.chord(key.ModCtrl, "Z")
	if q.want(t, "keep folder 1"); len(d.a.folderPins) != 1 || len(d.a.library) != 5 {
		t.Errorf("%d pins, %d series after undoing", len(d.a.folderPins), len(d.a.library))
	}
}
