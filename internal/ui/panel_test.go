package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"cbzread/internal/keys"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

func readScheme(t *testing.T, colors string) theme.Palette {
	t.Helper()
	text := "name: Test\n"
	for i, c := range strings.Fields(colors) {
		text += "base0" + string("0123456789ABCDEF"[i]) + ": \"#" + c + "\"\n"
	}
	p, err := theme.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	gruvbox = "1d2021 3c3836 504945 665c54 bdae93 d5c4a1 ebdbb2 fbf1c7 fb4934 fe8019 fabd2f b8bb26 8ec07c 83a598 d3869b d65d0e"
	latte   = "eff1f5 e6e9ef ccd0da bcc0cc acb0be 4c4f69 dc8a78 7287fd d20f39 fe640b df8e1d 40a02b 179299 1e66f5 8839ef dd7878"
)

func TestHelp(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.chord(key.ModShift, "H")
	if d.a.panel.kind != helpPanel {
		t.Fatal("H does not show the keys")
	}
	d.shot("help")
	// Nothing below it gets the keys or clicks.
	d.press(key.NameRightArrow, key.NameReturn, "C")
	d.click(300, 300)
	if d.a.covers.selected != 0 || d.a.panel.kind != helpPanel {
		t.Error("the library got the input")
	}
	d.want("help", viewLibrary, 0)
	d.press("Q")
	if d.a.panel.kind != noPanel || d.quit != 0 {
		t.Error("q did not only close it")
	}
	d.press(key.NameReturn, key.NameReturn, key.NameReturn)
	d.chord(key.ModShift, "H")
	d.press(key.NameEscape)
	d.want("the same page", viewReader, 0)
	d.press(key.NameEscape)
	d.want("back", viewComic, 0)
	d.chord(key.ModShift, "H")
	d.click(5, 400)
	if d.a.panel.kind != noPanel {
		t.Error("clicking beside it did not close it")
	}
}

// choose goes to a chip of the settings and presses it.
func (d *driver) choose(title string, col int) {
	d.t.Helper()
	rows := d.a.settingsRows()
	has := func() bool {
		rows = d.a.settingsRows()
		return slices.ContainsFunc(rows, func(r settingsRow) bool { return r.title == title })
	}
	for tab := range settingsTabs {
		for group := range keys.Groups {
			if !has() {
				d.a.showSettings(tab, group)
			}
		}
	}
	rows = d.a.settingsRows()
	d.press(key.NameHome)
	for i := 0; i < len(rows) && rows[d.a.panel.row].title != title; i++ {
		d.press(key.NameDownArrow)
	}
	if rows[d.a.panel.row].title != title {
		d.t.Fatalf("there is no %q", title)
	}
	for range 9 {
		d.press(key.NameLeftArrow)
	}
	for range col {
		d.press(key.NameRightArrow)
	}
	d.press(key.NameReturn)
}

func TestSettingsTabs(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	open := func(what string, want view) {
		t.Helper()
		d.want(what, want, 0)
		d.click(1068, 26) // It is in the same place everywhere.
		d.chooseItem("Settings")
		if d.a.panel.kind != settingsPanel {
			t.Errorf("%s: the button does not show the settings", what)
		}
		d.press(key.NameEscape)
		d.want(what, want, 0)
	}
	open("library", viewLibrary)
	d.press("E")
	open("problems", viewProblems)
	d.press("Q", key.NameReturn)
	open("series", viewSeries)
	d.press(key.NameReturn)
	open("comic", viewComic)
	d.press(key.NameReturn)
	open("reader", viewReader)
	d.shot("reader-menu")
	d.press("Q", "Q", "Q", ",")

	tab := func(what string, want int) {
		t.Helper()
		if d.a.panel.tab != want {
			t.Errorf("%s: tab %d", what, d.a.panel.tab)
		}
	}
	tab("start", lookTab)
	d.press(key.NameTab)
	tab("Tab", readingTab)
	d.shot("settings-reading")
	d.press(key.NameTab)
	tab("Tab", libraryTab)
	d.shot("settings-library")
	d.press(key.NameTab)
	tab("Tab", downloadsTab)
	d.press(key.NameTab)
	tab("Tab", keysTab)
	d.shot("settings-keys-tab")
	d.press(key.NameRightArrow, key.NameRightArrow, key.NameRightArrow, key.NameReturn)
	if d.a.panel.group != 3 || d.a.settingsRows()[1].title != "One page" {
		t.Errorf("group %d", d.a.panel.group)
	}
	d.shot("settings-keys-reading")
	// With the mouse, a row shows its Add button once the pointer is on it.
	d.click(600, 297)
	if d.a.panel.asking != "" {
		t.Error("clicking on the row itself asks for a key")
	}
	d.queue(mouse(pointer.Move, 0, 500, 297))
	d.frame()
	d.frame()
	d.shot("settings-hover")
	d.click(770, 297)
	if d.a.panel.asking != keys.OnePage {
		t.Errorf("asking for %q", d.a.panel.asking)
	}
	d.press(key.NameEscape)
	d.press(key.NameTab)
	tab("around", lookTab)
	d.chord(key.ModShift, key.NameTab)
	tab("and back", keysTab)
	d.tap(&d.a.panel.tabs[lookTab])
	tab("click", lookTab)
	if d.want("the library is as it was", viewLibrary, 0); d.a.source != -1 {
		t.Error("Tab reached the library")
	}
}

func TestSettings(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	defer darkColors.use(d.a.th)
	p := readScheme(t, gruvbox)
	webtoons := settings.Settings{ReadingMode: "webtoon"}
	d.a.Configure(webtoons, Schemes{Tinty: &p}, nil)
	d.settle()
	d.press(",")
	d.shot("settings")
	d.choose("Pages", 1)
	d.choose("Size of the pages", 1)
	d.choose("Blur the thumbnails of unread pages", 1)
	d.choose("Size of the covers", 2)
	if d.choose("Theme", 1); colBg != lightColors.bg {
		t.Error("not light")
	}
	d.shot("settings-light")
	if d.choose("Theme", 2); colBg != rgb(0x1d2021) {
		t.Error("not tinty's theme")
	}
	d.shot("settings-tinty")
	d.a.SetTinty(readScheme(t, latte))
	d.settle()
	if colBg != rgb(0xeff1f5) {
		t.Error("tinty is not followed")
	}
	d.press(key.NameEscape)
	d.shot("library-latte")
	if d.a.Blur || d.a.covers.level != 1 {
		t.Errorf("blur %v, level %d", d.a.Blur, d.a.covers.level)
	}
	d.press(key.NameReturn, key.NameReturn, key.NameReturn)
	if d.a.reader.mode != twoPages || d.a.reader.fit != fitWidth {
		t.Errorf("mode %v, fit %v", d.a.reader.mode, d.a.reader.fit)
	}
	// They also work while reading.
	d.press(",")
	d.choose("Pages", 0)
	d.press(key.NameEscape)
	if d.want("reader", viewReader, 0); d.a.reader.mode != paged {
		t.Errorf("mode %v", d.a.reader.mode)
	}

	// The next time, the config file comes first.
	d.a.Configure(webtoons, Schemes{}, nil)
	if d.a.readingMode() != webtoon || d.a.pageFit() != fitWidth || d.a.Blur || *d.a.prefs.CoverSize != 1 || d.a.prefs.Theme != "tinty" {
		t.Errorf("after a restart: %+v", d.a.prefs.Settings)
	}
	if colBg != darkColors.bg {
		t.Error("without tinty, the theme is not the default")
	}
}

func TestKeySettings(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	config := settings.Settings{Keys: keys.Bindings{"next_issue": {"x"}, "page_down": {"z z"}}}
	d.a.Configure(config, Schemes{}, nil)
	d.settle()
	d.press(",")
	d.choose("Fit the page or its width", 0) // Add
	d.shot("settings-ask")
	d.press("M")
	if got := d.a.notice.text; got != "m was for: Next way to show pages" {
		t.Errorf("message %q", got)
	}
	d.shot("settings-keys")
	d.choose("Next way to show pages", 0)
	d.chord(key.ModCtrl, key.NameTab)
	d.choose("Go back; in the library, quit", 2) // q, after both ways to add one
	d.press(key.NameEscape, "Q")
	if d.quit != 0 {
		t.Error("q still quits")
	}
	d.press(key.NameReturn, key.NameReturn, key.NameReturn, "M")
	if d.a.reader.fit != fitWidth || d.a.reader.mode != paged {
		t.Errorf("m: fit %v, mode %v", d.a.reader.fit, d.a.reader.mode)
	}
	d.chord(key.ModCtrl, key.NameTab)
	if d.a.reader.mode != twoPages {
		t.Error("Ctrl+Tab does nothing")
	}
	d.press("1", "W", key.NameSpace)
	d.want("space is no longer in use", viewReader, 0)
	d.press("Z", "J")
	d.want("half of it", viewReader, 1)
	d.press("Z", "Z")
	d.want("both", viewReader, 2)
	number := d.a.book.Info().Number
	d.press("N")
	if d.a.book.Info().Number != number {
		t.Error("n still goes to the next issue")
	}
	d.press("X")
	if d.a.book.Info().Number == number {
		t.Error("x does not")
	}

	// It is remembered, and can be undone.
	d.a.Configure(config, Schemes{}, nil)
	if k := d.a.in.keys.Keys(keys.Fit); len(k) != 2 {
		t.Errorf("fit has %v", k)
	}
	d.press(",")
	d.tap(&d.a.panel.reset)
	if d.a.in.keys.Changed(keys.Fit) || d.a.in.keys.Changed(keys.NextIssue) || d.a.progress.View().Keys != nil {
		t.Error("not reset")
	}
}

func TestSchemesAreReadable(t *testing.T) {
	for _, s := range []string{gruvbox, latte, strings.Repeat("808080 ", 16)} {
		c := fromScheme(readScheme(t, s))
		if on := []float64{contrast(c.dim, c.raised), contrast(c.dim, c.well), contrast(c.text, c.chosen)}; slices.Min(on) < 4 {
			t.Errorf("%s: in the settings %.1f", s[:6], on)
		}
		if contrast(c.text, c.bg) < 4.5 || contrast(c.dim, c.bg) < 4.4 || contrast(c.accent, c.bg) < 2.9 || contrast(c.onAccent, c.accent) < 4.4 {
			t.Errorf("%s: text %.1f, dim %.1f, accent %.1f, on that %.1f", s[:6], contrast(c.text, c.bg), contrast(c.dim, c.bg), contrast(c.accent, c.bg), contrast(c.onAccent, c.accent))
		}
	}
	for _, c := range []colors{darkColors, lightColors} {
		if contrast(c.dim, c.bg) < 4.5 || contrast(c.dim, c.raised) < 4.5 || contrast(c.dim, c.well) < 4.5 || contrast(c.title, c.chosen) < 7 || contrast(c.onAccent, c.accent) < 4.5 {
			t.Error("a built-in theme has too little contrast")
		}
	}
}

func TestPicker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, d := range []string{"Comics/Saga", "Comics/Bone", "Comics/.hidden", "elsewhere"} {
		os.MkdirAll(filepath.Join(home, d), 0o700)
	}
	os.Symlink(filepath.Join(home, "elsewhere"), filepath.Join(home, "Comics", "linked"))
	for _, f := range []string{"Comics/one.cbz", "Comics/two.CBZ", "Comics/notes.txt", "Comics/Saga/1.cbz"} {
		os.WriteFile(filepath.Join(home, f), nil, 0o600)
	}
	comics := filepath.Join(home, "Comics")
	d := newDriver(t)
	var p *Picker
	var chosen []string
	start := func() {
		p = NewPicker(PickAny, comics, []string{comics}, func() {}, func(path string) { chosen = append(chosen, path) })
		store, _ := progress.Open("")
		p.Configure(settings.Settings{}, store.View(), Schemes{})
		d.layout = p.Layout
		d.settlePicker(p)
		d.now = d.now.Add(settleTime)
		d.settlePicker(p)
	}
	press := func(names ...key.Name) {
		for _, n := range names {
			d.queue(key.Event{Name: n, State: key.Press})
			d.settlePicker(p)
		}
	}
	names := func() string {
		var s []string
		for _, i := range p.shown {
			s = append(s, p.all[i].name)
		}
		return strings.Join(s, " ")
	}
	want := func(what string, path ...string) {
		t.Helper()
		if len(chosen) != len(path) || (len(path) > 0 && chosen[0] != path[0]) {
			t.Errorf("%s: chose %q", what, chosen)
		}
		chosen = nil
	}
	start()
	if got := names(); got != "Bone linked Saga one.cbz two.CBZ" {
		t.Errorf("shown: %s", got)
	}
	d.shot("picker")
	d.queue(mouse(pointer.Move, 0, 300, 174))
	d.settlePicker(p)
	d.shot("picker-hover")
	press("J", "J", key.NameReturn)
	if want("a folder"); p.dir != filepath.Join(comics, "Saga") {
		t.Errorf("in %s", p.dir)
	}
	press("O")
	want("this folder", filepath.Join(comics, "Saga"))

	start()
	press("J", "J", "L", "H")
	if p.grid.selected != 2 {
		t.Errorf("came back to %d", p.grid.selected)
	}
	press("J", "J", key.NameReturn)
	want("a comic", filepath.Join(comics, "two.CBZ"))

	start()
	press(key.NameDeleteBackward)
	if p.dir != home {
		t.Errorf("up led to %s", p.dir)
	}
	d.click(700, 570)
	d.settlePicker(p)
	want("the button", home)

	start()
	p.kind = PickDownloads
	p.SetUsual(filepath.Join(comics, "Saga"))
	d.settlePicker(p)
	d.shot("picker-downloads")
	if p.open.label != "Download to this folder" {
		t.Errorf("the button says %q", p.open.label)
	}
	d.click(450, 575)
	d.settlePicker(p)
	want("the default location", filepath.Join(comics, "Saga"))
	start()
	press("/")
	p.filter.SetText("~/elsewhere")
	press(key.NameReturn)
	if want("a typed path"); p.dir != filepath.Join(home, "elsewhere") {
		t.Errorf("in %s", p.dir)
	}
	press(key.NameEscape)
	want("cancel", "")
	p.show(filepath.Join(home, "missing"))
	d.settlePicker(p)
	if p.err == nil {
		t.Error("no error")
	}
}

// A reader that was taken over can open the window at any time, and change what it
// stored. That must not make the user add a folder.
func TestPickerIsNotTricked(t *testing.T) {
	dir, state := t.TempDir(), filepath.Join(t.TempDir(), "progress.json")
	store, err := progress.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	store.ChangeView(func(v *progress.View) { v.Keys = keys.Bindings{"open": {"Space", "j"}} })
	d := newDriver(t)
	chosen := ""
	var p *Picker
	start := func(config settings.Settings) {
		chosen = ""
		p = NewPicker(PickAny, dir, nil, func() {}, func(path string) { chosen = path })
		p.Configure(config, store.View(), Schemes{})
		d.layout = p.Layout
		d.settlePicker(p)
	}
	press := func(n key.Name) {
		d.queue(key.Event{Name: n, State: key.Press})
		d.settlePicker(p)
	}
	start(settings.Settings{})
	d.now = d.now.Add(settleTime)
	d.settlePicker(p)
	press(key.NameSpace)
	if press("J"); chosen != "" {
		t.Error("a stored key adds the folder")
	}
	if press("O"); chosen != dir {
		t.Error("the usual key does nothing")
	}
	start(settings.Settings{Keys: keys.Bindings{"open": {"x"}}})
	d.now = d.now.Add(settleTime)
	d.settlePicker(p)
	if press("X"); chosen != dir {
		t.Error("the key in the config file does nothing")
	}

	// What the user was doing when the window appeared does not count.
	start(settings.Settings{})
	d.click(640, 575)
	for range 5 { // The key is held down.
		press("O")
		d.now = d.now.Add(settleTime * 3 / 4)
	}
	if press("O"); chosen != "" {
		t.Error("the window listens at once")
	}
	d.now = d.now.Add(settleTime)
	d.settlePicker(p)
	if d.click(640, 575); chosen != dir {
		t.Error("the button does nothing after that")
	}
}
