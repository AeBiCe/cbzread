package ui

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"

	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// pickIn opens a picker, and returns it with what was chosen in it.
func pickIn(t *testing.T, d *driver, kind PickKind, dir string, folders ...string) (*Picker, *[]string) {
	t.Helper()
	chosen := new([]string)
	p := NewPicker(kind, dir, folders, func() {}, func(path string) { *chosen = append(*chosen, path) })
	store, _ := progress.Open("")
	p.Configure(settings.Settings{}, store.View(), Schemes{})
	d.layout = p.Layout
	d.settlePicker(p)
	d.now = d.now.Add(settleTime)
	d.settlePicker(p)
	return p, chosen
}

func TestPickerKinds(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	empty := filepath.Join(home, "Empty")
	os.MkdirAll(empty, 0o700)
	for _, f := range []string{"b.YAML", "a.yml", "c.cbz"} {
		os.WriteFile(filepath.Join(home, f), nil, 0o600)
	}
	d := newDriver(t)
	press := func(p *Picker, names ...key.Name) {
		for _, n := range names {
			d.queue(key.Event{Name: n, State: key.Press})
			d.settlePicker(p)
		}
	}
	titles := map[string]bool{}
	for kind := PickAny; kind <= PickDownloads; kind++ {
		p, _ := pickIn(t, d, kind, empty, home)
		d.shot("picker-empty-" + kind.Title())
		titles[kind.Title()] = true
		if len(p.all) != 0 {
			t.Errorf("%v shows %+v", kind, p.all)
		}
	}
	if len(titles) != 4 || PickFolder.Takes("a.cbz") || PickDownloads.Takes("a.cbz") || !PickScheme.Takes("x.YML") {
		t.Errorf("titles %v", titles)
	}

	// A scheme: only those files, and no folder can be picked.
	p, chosen := pickIn(t, d, PickScheme, home, empty)
	if len(p.places) != 2 || len(p.all) != 3 || p.all[1].name != "a.yml" {
		t.Errorf("%d places, %+v", len(p.places), p.all)
	}
	press(p, "O")
	if len(*chosen) != 0 {
		t.Errorf("chose %q", *chosen)
	}
	press(p, "J", key.NameReturn)
	if !slices.Equal(*chosen, []string{filepath.Join(home, "a.yml")}) {
		t.Errorf("chose %q", *chosen)
	}

	// For a folder, the comics only show that it is the right one.
	p, chosen = pickIn(t, d, PickFolder, home)
	press(p, key.NameEnd, key.NameReturn)
	if len(*chosen) != 0 || p.comics != 1 {
		t.Errorf("chose %q, %d comics", *chosen, p.comics)
	}
	d.tap(&p.open)
	if !slices.Equal(*chosen, []string{home}) {
		t.Errorf("chose %q", *chosen)
	}
}

func TestPickerFilter(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"Saga", "Bone", "Bitter Root"} {
		os.MkdirAll(filepath.Join(home, name), 0o700)
	}
	comicPath := filepath.Join(home, "one.cbz")
	os.WriteFile(comicPath, nil, 0o600)
	d := newDriver(t)
	p, chosen := pickIn(t, d, PickAny, home)
	press := func(names ...key.Name) {
		for _, n := range names {
			d.queue(key.Event{Name: n, State: key.Press})
			d.settlePicker(p)
		}
	}
	filter := func(s string) {
		press("/")
		p.filter.SetText(s)
		p.search()
		d.settlePicker(p)
	}
	filter("b")
	if len(p.shown) != 3 { // And one.cbz
		t.Errorf("%d shown", len(p.shown))
	}
	byKeys = false
	press(key.NameDownArrow)
	if !byKeys || d.router.Source().Focused(&p.filter) {
		t.Error("the list does not have the keyboard")
	}
	filter("nothing like this")
	d.shot("picker-no-match")
	if p.enter(0); len(p.shown) != 0 || len(*chosen) != 0 {
		t.Error("opened something")
	}
	press("/", key.NameEscape)
	if p.filter.Text() != "" || len(p.shown) != 4 || p.finished {
		t.Errorf("Escape: %q, %d shown", p.filter.Text(), len(p.shown))
	}
	filter("saga")
	press("/", key.NameReturn)
	if p.dir != filepath.Join(home, "Saga") {
		t.Errorf("in %s", p.dir)
	}
	d.tap(&p.up)
	d.settlePicker(p)
	if p.dir != home {
		t.Errorf("in %s", p.dir)
	}
	d.tap(&p.places[1].button)
	d.settlePicker(p)
	if p.dir != "/" {
		t.Errorf("in %s", p.dir)
	}
	p.goUp() // There is nothing above it.
	// A path that is typed can be that of a comic.
	filter(comicPath)
	press("/", key.NameReturn)
	if !slices.Equal(*chosen, []string{comicPath}) {
		t.Errorf("chose %q", *chosen)
	}

	p, chosen = pickIn(t, d, PickAny, "")
	if p.dir != "/" {
		t.Errorf("started in %s", p.dir)
	}
	d.tap(&p.cancel)
	if !slices.Equal(*chosen, []string{""}) {
		t.Errorf("chose %q", *chosen)
	}
	if got := ending(strings.Repeat("x", 90), 80); len([]rune(got)) != 81 || !strings.HasPrefix(got, "…") {
		t.Errorf("%q", got)
	}
}

// formIn shows a form, and returns what it saves. It is closed when the count goes up.
func formIn(d *driver, draft ServerDraft, result *ServerResult) (f *ServerForm, saved *[]ServerDraft, closed *int) {
	saved, closed = new([]ServerDraft), new(int)
	f = NewServerForm(draft, func() {}, func(s ServerDraft) ServerResult {
		*saved = append(*saved, s)
		return *result
	}, func() { *closed++ })
	store, _ := progress.Open("")
	f.Configure(settings.Settings{}, store.View(), Schemes{})
	d.size = image.Pt(600, 560)
	d.layout = f.Layout
	return f, saved, closed
}

func TestServerFormCommand(t *testing.T) {
	d := newDriver(t)
	wait := func() {
		for range 20 {
			d.frame()
			time.Sleep(time.Millisecond)
		}
	}
	result := ServerResult{}
	f, saved, closed := formIn(d, ServerDraft{Name: "Home", Known: true}, &result)
	wait()
	d.shot("form-known")
	d.tap(&f.byCommand)
	d.shot("form-command")
	f.command.SetText("pass show kavita")
	wait()
	d.tap(&f.ok)
	wait()
	want := ServerDraft{Name: "Home", Command: "pass show kavita"}
	if len(*saved) != 1 || (*saved)[0] != want || *closed != 1 {
		t.Errorf("saved %+v, closed %d", *saved, *closed)
	}
	d.tap(&f.byAddress)
	if f.useCommand {
		t.Error("still a command")
	}
	d.tap(&f.cancel)
	if *closed != 2 {
		t.Error("the button does not close it")
	}
	d.press0(key.NameEscape)
	if *closed != 3 {
		t.Error("Escape does not close it")
	}

	// The button to save anyway, and then the one that it is done.
	result = ServerResult{Err: "no answer", Unreachable: true}
	f, saved, closed = formIn(d, ServerDraft{Name: "Home"}, &result)
	wait()
	f.address.SetText("https://kavita.lan/")
	wait()
	d.tap(&f.ok)
	wait()
	result = ServerResult{Found: "Found a catalog"}
	d.tap(&f.anyway)
	wait()
	if n := len(*saved); n != 2 || !(*saved)[1].Anyway {
		t.Errorf("saved %+v", *saved)
	}
	f.submit(false) // It is done already.
	d.tap(&f.ok)
	if len(*saved) != 2 || *closed != 1 {
		t.Errorf("saved %d times, closed %d", len(*saved), *closed)
	}
}

// Enter in a field that has the keyboard.
func TestServerFormEnter(t *testing.T) {
	d := newDriver(t)
	result := ServerResult{Found: "Found a catalog"}
	f, saved, closed := formIn(d, ServerDraft{Name: "Home", Command: "x"}, &result)
	enter := func() {
		for range 10 {
			d.frame()
		}
		d.router.Queue(key.Event{Name: key.NameReturn, State: key.Press}, key.EditEvent{Text: "\n"})
		for range 20 {
			d.frame()
			time.Sleep(time.Millisecond)
		}
	}
	d.frame()
	d.click0(f)
	enter()
	if len(*saved) != 1 {
		t.Errorf("saved %d times", len(*saved))
	}
	enter()
	if *closed == 0 {
		t.Error("not closed")
	}
}

// click0 gives the form's first field the keyboard, as it has at the start.
func (d *driver) click0(f *ServerForm) {
	d.t.Helper()
	d.frame()
	if !d.router.Source().Focused(&f.name) {
		d.t.Error("the name does not have the keyboard")
	}
}
