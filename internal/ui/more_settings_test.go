package ui

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"cbzread/internal/bubbles"
	"cbzread/internal/keys"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

func TestPanelKeys(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	kind := func(what string, want panelKind) {
		t.Helper()
		if d.a.panel.kind != want {
			t.Errorf("%s: panel %v, want %v", what, d.a.panel.kind, want)
		}
	}
	d.chord(key.ModShift, "H")
	d.shot("help-before")
	d.press("J", "K", key.NameEnd, key.NameHome)
	d.press(",")
	kind("the key for the other one", settingsPanel)
	d.press(",")
	kind("the same key again", noPanel)
	d.press(",")
	d.chord(key.ModShift, "H")
	kind("and back", helpPanel)
	d.tap(&d.a.panel.other)
	kind("the button", settingsPanel)
	d.press("F")
	if d.full != 1 {
		t.Error("no full screen")
	}
	d.tap(&d.a.panel.close)
	kind("the close button", noPanel)
	d.press(",")
	d.chord(key.ModCtrl, "Q")
	if d.quit != 1 {
		t.Error("the key to quit does nothing")
	}
	d.press(key.NameTab, key.NameTab, key.NameTab, key.NameTab)
	d.tap(&d.a.panel.other)
	kind("show all keys", helpPanel)
	// The mouse's button to go back closes it as well.
	d.queue(mouse(pointer.Press, pointer.ButtonQuaternary, 500, 400))
	d.queue(mouse(pointer.Release, 0, 500, 400))
	d.settle()
	kind("the back button of the mouse", noPanel)
	d.press(key.NameF10)
	d.queue(mouse(pointer.Press, pointer.ButtonQuaternary, 500, 400))
	d.queue(mouse(pointer.Release, 0, 500, 400))
	d.settle()
	if d.a.popup.items != nil {
		t.Error("the menu is still open")
	}
}

func TestMoveInSettings(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(",")
	d.a.showSettings(keysTab, 0)
	d.settle()
	p := &d.a.panel
	at := func(what string, want int) {
		t.Helper()
		if p.row != want {
			t.Errorf("%s: row %d, want %d", what, p.row, want)
		}
	}
	rows := len(d.a.settingsRows())
	d.press("J", "J", "K")
	at("down twice and up", 1)
	d.press(key.NameEnd)
	at("the end", rows-1)
	d.press(key.NameHome, key.NamePageDown)
	at("a page down", min(8, rows-1))
	d.press(key.NamePageUp)
	at("a page up", 0)
	byKeys = false
	d.press("J")
	if at("the first key only shows where it is", 0); !byKeys {
		t.Error("it does not show it")
	}
}

// Two keys after each other.
func TestKeyPairs(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(",")
	d.choose("Next way to show pages", 1) // Add two
	if p := &d.a.panel; !p.pair || !strings.Contains(p.message, "two keys") {
		t.Fatalf("%+v", p.message)
	}
	d.press(key.NameShift) // Not a key of its own.
	d.press("Z")
	if d.a.panel.message != "Now press the second one" {
		t.Errorf("message %q", d.a.panel.message)
	}
	d.press("X")
	all := d.a.in.keys.Keys(keys.NextMode)
	if i := slices.IndexFunc(all, func(k keys.Key) bool { return shown(k) == "z x" }); i < 0 {
		t.Errorf("the keys are %v", all)
	}
	d.choose("Next way to show pages", 2) // Reset
	if d.a.in.keys.Changed(keys.NextMode) {
		t.Error("not reset")
	}
	d.a.notice.do()
	if !d.a.in.keys.Changed(keys.NextMode) {
		t.Error("undoing does nothing")
	}
	// The chip that says to press a key stops that.
	d.choose("Next way to show pages", 0)
	for _, r := range d.a.settingsRows() {
		if r.title == "Next way to show pages" {
			r.chips[0].run()
		}
	}
	if d.a.panel.asking != "" {
		t.Error("still asking")
	}
}

// Clicking the × of a key removes it.
func TestRemoveKeyWithMouse(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(",")
	d.a.showSettings(keysTab, 0)
	d.settle()
	for y := float32(150); y < 680; y += 10 {
		for x := float32(930); x > 700; x -= 8 {
			d.queue(mouse(pointer.Move, 0, x, y))
			for id, c := range d.a.panel.clicks {
				if id[1] < 0 && c.Hovered() {
					d.frame()
					d.shot("settings-key-remove")
					d.click(x, y)
					if d.a.progress.View().Keys == nil || !strings.Contains(d.a.notice.text, "no longer does this") {
						t.Errorf("notice %q", d.a.notice.text)
					}
					return
				}
			}
		}
	}
	t.Error("there is no ×")
}

func TestLookSettings(t *testing.T) {
	defer useCorners(nil)
	defer darkColors.use(newDriver(t).a.th)
	d := newDriver(t, makeLibrary(t))
	p := readScheme(t, gruvbox)
	d.a.Configure(settings.Settings{Theme: "base16-x"}, Schemes{Config: &p, Tinty: &p}, nil)
	d.settle()
	if colBg != rgb(0x1d2021) {
		t.Errorf("the config file's colors are not used: %v", colBg)
	}
	d.press(",")
	if r := d.a.lookRows()[0]; len(r.chips) != 4 {
		t.Errorf("themes: %+v", r.chips)
	}
	d.choose("Theme", 1)
	if !isLight() {
		t.Error("not light")
	}
	d.shot("settings-light")
	d.press(key.NameEscape)
	d.shot("library-light")
	d.press(",")
	d.choose("Size of the text", 2)
	d.choose("Size of the text", 0)
	d.choose("Size of the text", 0)
	if got := *d.a.prefs.TextSize; got != 90 {
		t.Errorf("text size %d", got)
	}
	d.choose("Size of the text", 1)
	if got := *d.a.prefs.TextSize; got != 100 {
		t.Errorf("text size %d, want the usual", got)
	}
	d.choose("Size of the covers", 2)
	larger := *d.a.prefs.CoverSize
	d.choose("Size of the covers", 1)
	usual := *d.a.prefs.CoverSize
	d.choose("Size of the covers", 0)
	if smaller := *d.a.prefs.CoverSize; larger <= 0 || usual != 0 || smaller >= 0 {
		t.Errorf("covers %d, %d, %d", larger, usual, smaller)
	}
	d.choose("Rounded corners", 0)
	d.shot("settings-square")
	if rounded {
		t.Error("still rounded")
	}
}

func TestReadingSettings(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.a.find = func(context.Context, *image.RGBA, bool) ([]bubbles.Box, error) { return nil, nil }
	d.settle()
	d.press(key.NameReturn, key.NameReturn, ",")
	d.choose("Pages", 2)
	d.choose("Size of the pages", 1)
	if d.a.readingMode() != webtoon || d.a.pageFit() != fit(1) {
		t.Errorf("mode %v, fit %v", d.a.readingMode(), d.a.pageFit())
	}
	d.choose("Show a page clearly when pointing at it", 0)
	if !d.a.SharpOnHover {
		t.Error("the switch does nothing")
	}
	d.choose("Blur the thumbnails of unread pages", 0)
	if d.a.Blur || slices.ContainsFunc(d.a.readingRows(), func(r settingsRow) bool { return strings.HasPrefix(r.title, "Show a page") }) {
		t.Error("still blurred")
	}
	d.choose("Speech bubbles", 2)
	if !d.a.rightToLeft(d.a.book) {
		t.Error("bubbles are not from the right")
	}
	d.choose("Speech bubbles", 1)
	if d.a.rightToLeft(d.a.book) {
		t.Error("bubbles are not from the left")
	}
}

// In a narrow window, what is next to the title elsewhere has a line of its own.
func TestNarrowSettings(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.size = image.Pt(420, 700)
	d.settle()
	d.press(",")
	for i := range settingsTabs {
		d.a.showSettings(i, 0)
		d.settle()
		d.shot("settings-narrow-" + d.a.panel.tabs[i].label)
	}
	d.tap(&d.a.panel.reset)
	d.choose("Next way to show pages", 0)
	d.shot("settings-narrow-asking")
	if d.a.panel.message == "" {
		t.Error("no message")
	}
	d.press(key.NameEscape)
	d.size = image.Pt(40, 40) // There is no room at all.
	d.settle()
}

func TestMoreLibrarySettings(t *testing.T) {
	root, more := makeLibrary(t), t.TempDir()
	makeComic(t, filepath.Join(more, "another.cbz"), "<Title>Another</Title>", 2, image.Pt(60, 90))
	q := &asked{}
	k := newKavita(t)
	d := newDriverWith(t, q.host, root, more)
	other := k.source()
	other.Name = "Other"
	d.a.SetSources([]Source{k.source(), other}, true, true)
	d.a.SetLibrary(Library{Folders: []string{root, more}, Fixed: 1, Tab: "Other"})
	d.settle()
	if d.a.source != 1 {
		t.Fatalf("source %d, want the tab that was asked for", d.a.source)
	}
	d.press(",")
	d.choose("Add to the library", 0)
	q.want(t, "add folder")
	d.choose("Add to the library", 1)
	q.want(t, "add server 0")
	d.choose("Order of the series", 1)
	if d.a.sortBy() != settings.Sorts[1] {
		t.Errorf("sorted by %q", d.a.sortBy())
	}

	// A pinned folder can have another name.
	title := filepath.Base(more)
	d.choose(title, 0)
	d.choose(title, 2)
	d.a.panel.field.SetText("Newer")
	d.settle()
	d.press(key.NameReturn)
	if len(d.a.folderPins) != 1 || d.a.folderPins[0].tab.label != "Newer" {
		t.Errorf("pins %+v", d.a.folderPins)
	}
	d.choose("Tabs at the top", 1)
	if !d.a.isHidden(pinTab(0)) {
		t.Error("the tab is not hidden")
	}
	d.a.pinFolder(d.a.folderPins[0].Pin)
	if d.a.isHidden(pinTab(0)) {
		t.Error("pinning it does not show it")
	}
	d.choose("Start with", 0)
	if d.a.prefs.StartTab != "" {
		t.Errorf("starts with %q", d.a.prefs.StartTab)
	}
	d.choose(title, 0)
	if len(d.a.folderPins) != 0 {
		t.Error("still pinned")
	}

	// The open server and one before it can go.
	d.press(key.NameEscape)
	d.a.forgetServer(d.a.servers[0].connection)
	d.settle()
	if q.want(t, "forget server 0"); d.a.source != 0 || d.a.servers[0].Name != "Other" {
		t.Errorf("source %d", d.a.source)
	}
	d.a.notice.do()
	d.settle()
	if q.want(t, "keep server 0"); d.a.source != 1 {
		t.Errorf("source %d after undoing", d.a.source)
	}
	d.a.forgetServer(d.a.servers[1].connection)
	d.settle()
	if q.want(t, "forget server 1"); d.a.source != -1 || d.a.view != viewLibrary {
		t.Errorf("source %d, view %d", d.a.source, d.a.view)
	}
	q.err = errors.New("no")
	d.a.change(d.a.host.KeepServer, 0, nil)
	d.a.change(d.a.host.KeepServer, 1, func() { t.Error("two at once") })
	d.settle()
	q.want(t, "keep server 0")
}

// Pins in the config file can only be changed there.
func TestPinsInConfig(t *testing.T) {
	root := makeLibrary(t)
	q := &asked{}
	k := newKavita(t)
	d := newDriverWith(t, q.host, root)
	pins := []settings.Pin{{Folder: root, Title: "Mine"}, {Server: "Kavita", Title: "Comics", Page: "/api/opds/{key0}/libraries"}}
	d.a.Configure(settings.Settings{Pins: pins}, Schemes{}, nil)
	d.a.SetSources([]Source{k.source()}, true, true)
	d.a.SetLibrary(Library{Folders: []string{root}})
	d.settle()
	if len(d.a.folderPins) != 1 || len(d.a.servers) != 2 {
		t.Fatalf("%d and %d pins", len(d.a.folderPins), len(d.a.servers)-1)
	}
	for _, r := range d.a.libraryRows() {
		if r.title == "Comics" && (len(r.chips) != 0 || !strings.Contains(r.note, "config.json")) {
			t.Errorf("%+v", r)
		}
	}
	d.a.togglePinFolder(root)
	if len(d.a.folderPins) != 0 || !strings.Contains(d.a.notice.text, "until you quit") {
		t.Errorf("%d pins, %q", len(d.a.folderPins), d.a.notice.text)
	}
}

func TestSchemeFile(t *testing.T) {
	defer darkColors.use(newDriver(t).a.th)
	p := readScheme(t, latte)
	err := error(nil)
	asked := 0
	d := newDriverWith(t, func(h Host) Host {
		h.SchemeFile = func() (*theme.Palette, error) { asked++; return &p, err }
		h.Schemes = func() ([]string, error) { return nil, errors.New("tinty has none") }
		return h
	}, makeLibrary(t))
	d.a.SetLibrary(Library{Schemes: true})
	d.settle()
	d.press(",")
	d.choose("Color scheme", 1)
	if asked != 1 || d.a.prefs.Theme != "file" || colBg != rgb(0xeff1f5) {
		t.Errorf("asked %d times, theme %q", asked, d.a.prefs.Theme)
	}
	if r := d.a.lookRows()[0]; r.chips[len(r.chips)-1].label != p.Name {
		t.Errorf("the themes do not have it: %+v", r.chips)
	}
	err = errors.New("that is no scheme")
	d.a.pickScheme()
	d.a.pickScheme() // There is a window already.
	d.settle()
	if asked != 2 || d.a.notice.text != "That is no scheme" {
		t.Errorf("asked %d times, %q", asked, d.a.notice.text)
	}
	d.choose("Color scheme", 0)
	if d.a.panel.schemes != nil || d.a.notice.text != "Tinty has none" {
		t.Errorf("%q", d.a.notice.text)
	}
	// Those of tinty can be filtered.
	d.a.panel.schemes = []string{"base16-nord", "base16-gruvbox", "odd"}
	d.a.panel.field.SetText("gruv")
	if rows := d.a.schemeRows(); len(rows) != 2 || len(rows[1].chips) != 1 {
		t.Errorf("%+v", rows)
	}
	d.a.schemeRows()[0].chips[0].run()
	if d.a.panel.schemes != nil {
		t.Error("Done does nothing")
	}
}

func TestRestartFails(t *testing.T) {
	d := newDriverWith(t, func(h Host) Host {
		h.Restart = func(int) (bool, error) { return false, errors.New("it cannot") }
		return h
	})
	d.a.SetLibrary(Library{Wrong: "x"})
	d.settle()
	d.chord(key.ModCtrl, "Q")
	if d.quit != 1 {
		t.Error("cannot quit")
	}
	d.press(key.NameReturn)
	if d.quit != 1 || d.a.notice.text != "It cannot" {
		t.Errorf("quit %d, %q", d.quit, d.a.notice.text)
	}
	d.a.host.Restart = nil
	d.a.restart()
	if d.a.pending.Load() != 0 {
		t.Error("it does something without a host")
	}
}

// What the user opened by name has no folders to change.
func TestNamedFolder(t *testing.T) {
	q := &asked{}
	d := newDriverWith(t, q.host, t.TempDir())
	d.a.SetLibrary(Library{Named: true})
	d.settle()
	d.shot("empty-named")
	d.a.useFolders()
	if len(d.a.roots) != 1 {
		t.Errorf("shows %q", d.a.roots)
	}
	d.press(key.NameReturn)
	q.want(t)
}

// The folders have no comics.
func TestEmptyFolders(t *testing.T) {
	q := &asked{}
	dir := t.TempDir()
	d := newDriverWith(t, q.host, dir)
	d.a.SetLibrary(Library{Folders: []string{dir}})
	d.settle()
	d.shot("setup-empty-folder")
	d.tap(&d.a.lib.addFolder)
	q.want(t, "add folder")
	// A pinned one.
	d.a.pinFolder(settings.Pin{Folder: dir, Title: "Mine"})
	makeComic(t, filepath.Join(dir, "a.cbz"), "", 2, image.Pt(60, 90))
	d.a.rescan()
	d.settle()
	if len(d.a.library) != 1 {
		t.Errorf("%d series", len(d.a.library))
	}
}

func TestStoredViewFails(t *testing.T) {
	d := newDriver(t)
	d.a.changeView(func(v *progress.View) { v.Pins = []settings.Pin{{Folder: "/gone", Title: "x"}} })
	d.a.Configure(settings.Settings{}, Schemes{}, []string{"something is wrong"})
	if len(d.a.problems) != 1 || d.a.problems[0].text != "something is wrong" {
		t.Errorf("problems %v", d.a.problems)
	}
}
