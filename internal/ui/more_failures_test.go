package ui

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/io/key"

	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// brokenComic writes one of which every second page is no picture.
func brokenComic(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for i := range 6 {
		w, _ := z.Create(fmt.Sprintf("%d.jpg", i))
		if i%2 == 1 {
			io.WriteString(w, "this is no picture")
			continue
		}
		jpeg.Encode(w, image.NewGray(image.Rect(0, 0, 200, 300)), nil)
	}
	z.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBrokenPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.cbz")
	brokenComic(t, path)
	d := newDriver(t, path)
	d.settle()
	d.want("opened", viewReader, 0)
	d.press(key.NameRightArrow)
	d.shot("broken-page")
	d.press("2")
	d.shot("broken-half")
	d.press(key.NameRightArrow)
	if d.a.reader.page < 2 {
		t.Errorf("cannot go past it: page %d", d.a.reader.page)
	}
	d.press("3", key.NameHome)
	d.press(key.NamePageDown, key.NamePageDown)
	d.shot("broken-strip")
	d.press(key.NameEnd)
	if d.a.reader.page != 5 {
		t.Errorf("the end is page %d", d.a.reader.page)
	}
}

// refreshing opens a series whose progress is asked for again at once.
func refreshing(t *testing.T, k *fakeKavita) *driver {
	t.Helper()
	old := fresh
	fresh = 0
	t.Cleanup(func() { fresh = old })
	d := openKavita(t, k)
	d.steps(key.NameEnd, key.NameReturn, key.NameReturn)
	return d
}

func TestRefreshFails(t *testing.T) {
	k := newKavita(t)
	d := refreshing(t, k)
	f := d.top()
	k.mu.Lock()
	k.down = true
	k.mu.Unlock()
	d.a.Focused()
	d.settle()
	if len(f.entries) != 3 || f.err != nil || f.refreshing {
		t.Errorf("%d entries, %v", len(f.entries), f.err)
	}
	// The list to continue with stays as it was too.
	d.press("Q", "Q")
	d.a.servers[0].outdated = true
	d.settle()
	if d.a.servers[0].resuming {
		t.Error("still asking")
	}
}

func TestRefreshInParts(t *testing.T) {
	k := newKavita(t)
	k.parts = true
	d := refreshing(t, k)
	f := d.top()
	if len(f.entries) != 3 {
		t.Fatalf("%d entries", len(f.entries))
	}
	k.elsewhere(12, 5)
	d.a.Focused()
	d.settle()
	if len(f.entries) != 3 || f.entries[2].Page != 5 {
		t.Errorf("%d entries, the last at page %d", len(f.entries), f.entries[2].Page)
	}
	// What changes here meanwhile is newer.
	gate := make(chan struct{})
	k.mu.Lock()
	k.query = gate
	k.mu.Unlock()
	d.a.Focused()
	d.press0("J") // Any frame.
	d.a.servers[0].saves++
	f.entries[2].Page = 7
	close(gate)
	d.settle()
	if f.entries[2].Page != 7 {
		t.Errorf("went back to page %d", f.entries[2].Page)
	}
}

// A comic can be gone from the list while it is open.
func TestReplaceWhileOpen(t *testing.T) {
	d := refreshing(t, newKavita(t))
	f := d.top()
	d.press(key.NameHome, key.NameReturn)
	d.a.replace(f, f.entries[1:], "")
	if len(f.entries) != 3 {
		t.Errorf("%d entries", len(f.entries))
	}
}

// A pin can be the first thing that is opened, before the server's first page.
func TestPinWhenServerIsDown(t *testing.T) {
	k := newKavita(t)
	d := newDriver(t)
	d.a.changeView(func(v *progress.View) {
		v.Pins = []settings.Pin{{Server: "Kavita", Title: "Comics", Page: "/api/opds/{key0}/libraries"}}
		v.Tab = "Kavita: /api/opds/{key0}/libraries"
	})
	d.a.SetSources([]Source{k.source()}, true, false)
	d.settle()
	s := d.a.servers[d.a.source]
	if !s.pinned() {
		t.Fatalf("at tab %d", d.a.source)
	}
	k.mu.Lock()
	k.down = true
	k.mu.Unlock()
	s.lists, s.outdated = nil, true
	d.settle()
	if s.resuming || len(s.resume.entries) != 0 {
		t.Errorf("%+v", s.resume)
	}
	// With a first page that has no such list, there is nothing to ask for.
	s.lists, s.outdated = []string{}, true
	d.a.fetchUnfinished(s)
	if s.resuming {
		t.Error("asked for nothing")
	}
}

// The user does not wait for the series that they wanted to go on with.
func TestContinueAndLeave(t *testing.T) {
	k := newKavita(t)
	k.elsewhere(30, 5)
	d := openKavita(t, k)
	gate := make(chan struct{})
	k.mu.Lock()
	k.query = gate
	k.mu.Unlock()
	s := d.a.servers[0]
	d.press0("C")
	if len(s.folders) != 2 {
		t.Fatalf("%d folders", len(s.folders))
	}
	d.a.show(-1)
	close(gate)
	d.settle()
	if d.a.view != viewLibrary || s.folders[1].then != nil {
		t.Errorf("view %d", d.a.view)
	}
}

// The next one to read can be in a later part of the list.
func TestContinueInLaterPart(t *testing.T) {
	k := newKavita(t)
	k.parts = true
	k.elsewhere(30, pagesPerIssue)
	k.elsewhere(31, 4)
	d := openKavita(t, k)
	d.press("C")
	if d.want("the second issue", viewReader, 4); d.a.book.Info().Title != "Issue #2" {
		t.Errorf("opened %s", d.a.book.Info().Title)
	}
}

func TestNothingThere(t *testing.T) {
	k := newKavita(t)
	k.bare = true
	d := openKavita(t, k)
	d.press(key.NameHome, key.NameReturn) // On Deck
	d.shot("server-nothing")
	if len(d.top().entries) != 0 || !d.top().loaded {
		t.Fatalf("%+v", d.top())
	}
	d.tap(&d.a.back)
	if len(d.a.servers[0].folders) != 1 {
		t.Error("the button does not go back")
	}
	d.steps(key.NameEnd, key.NameReturn, key.NameReturn)
	d.tap(&d.a.back)
	if d.top().title != "All Libraries" {
		t.Errorf("in %q", d.top().title)
	}
}

func TestShowDownloaded(t *testing.T) {
	k := newKavita(t)
	d, v := openWithDownloads(t, k, true)
	d.press(key.NameHome, "D")
	if len(v.kept) != 1 || d.a.notice.button.label != "Show" {
		t.Fatalf("saved %q, %q", v.kept, d.a.notice.text)
	}
	s, f := d.a.servers[0], d.top()
	d.a.download(s, "", f.entries[0])
	if len(d.a.downloads.queue) != 0 {
		t.Error("downloads it again")
	}
	d.a.openOther(s, f, 0)
	if d.a.source != -1 {
		t.Error("the copy is not shown")
	}
	d.a.show(0)
	d.settle()
	d.press("D")
	d.a.show(0)
	d.a.downloadsDone()
	// In the reader, the menu has it.
	d.size = image.Pt(250, 600)
	d.settle()
	d.a.openRemote(s, f, 1)
	d.a.readOn()
	d.settle()
	d.press(key.NameF10)
	d.chooseItem("Download")
	if len(v.kept) != 2 {
		t.Errorf("saved %q", v.kept)
	}
}

// The end of a comic that was opened by name shows the next one in its folder.
func TestEndBeside(t *testing.T) {
	defer darkColors.use(newDriver(t).a.th)
	dir := t.TempDir()
	var all []string
	for _, name := range []string{"c2", "c1", "c3"} {
		all = append(all, filepath.Join(dir, name+".cbz"))
		makeComic(t, all[len(all)-1], "", 2, image.Pt(60, 90))
	}
	d := newDriver(t, all[1])
	d.a.SetLibrary(Library{Beside: all, Named: true})
	d.settle()
	d.a.setTheme("light")
	d.press(key.NameEnd, key.NameRightArrow)
	d.settle()
	d.shot("end-beside")
	if got := d.a.book.shelf.name(1); got != "c2" || !d.a.reader.card {
		t.Errorf("next %q, card %v", got, d.a.reader.card)
	}
	os.Remove(all[0])
	d.press("N") // It is gone.
	if d.a.view != viewReader {
		t.Error("left the comic")
	}
	d.press(key.NameLeftArrow)
	d.press("N", "N")
}

// Folders that are added while the others are still being searched.
func TestLookWhileScanning(t *testing.T) {
	roots := []string{makeLibrary(t), t.TempDir()}
	inner := filepath.Join(roots[1], "Inner")
	os.Mkdir(inner, 0o700)
	makeComic(t, filepath.Join(inner, "z.cbz"), "", 2, image.Pt(60, 90))
	os.WriteFile(filepath.Join(inner, "broken.cbz"), []byte("x"), 0o600)
	q := &asked{}
	d := newDriverWith(t, q.host, roots[0])
	d.a.SetLibrary(Library{Folders: roots[:1]})
	d.settle()
	d.a.mu.Lock()
	d.a.scanning = true
	d.a.mu.Unlock()
	d.a.addRoot(Added{Folder: roots[1], Index: 1})
	d.a.look(roots[1])
	if !d.a.lookAgain {
		t.Error("forgotten")
	}
	d.a.scanned()
	d.settle()
	n := d.a.comics
	if n == 15 {
		t.Error("the new folder was not searched")
	}
	// One inside another has the same comics.
	d.a.look(inner)
	d.settle()
	if d.a.comics != n {
		t.Errorf("%d comics, and %d after looking again", n, d.a.comics)
	}
	d.a.addFolder(nil)
	d.a.choosing = true
	d.a.addFolder(d.a.host.AddFolder)
	q.want(t)
	d.a.choosing = false
}

// A tab stays open when the folders before it change.
func TestPinnedTabStays(t *testing.T) {
	roots := []string{makeLibrary(t), t.TempDir()}
	d := newDriverWith(t, (&asked{}).host, roots...)
	d.a.SetLibrary(Library{Folders: roots})
	d.settle()
	d.a.pinFolder(settings.Pin{Folder: roots[0], Title: "One"})
	d.a.pinFolder(settings.Pin{Folder: roots[1], Title: "Two"})
	at, _ := d.a.findTab("Two")
	d.a.show(at)
	d.settle()
	d.shot("pinned-empty")
	d.a.togglePinFolder(roots[0])
	if d.a.pinnedRoot() != roots[1] {
		t.Errorf("in %q", d.a.pinnedRoot())
	}
	d.size = image.Pt(130, 600)
	d.settle()
	d.press(key.NameF10)
	d.chooseItem("Unpin")
	if len(d.a.folderPins) != 0 {
		t.Error("still pinned")
	}
}

// The disk can be full, or the folder gone.
func TestViewNotSaved(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	os.Mkdir(dir, 0o700)
	store, err := progress.Open(filepath.Join(dir, "progress.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := New(nil, store, Host{Invalidate: func() {}, SetTitle: func(string) {}, Quit: func() {}, ToggleFullscreen: func() {}})
	defer a.Close()
	os.RemoveAll(dir)
	os.WriteFile(dir, nil, 0o600)
	a.setBlur(false)
	if a.Blur {
		t.Error("the choice does not even last until quitting")
	}
}

func TestConnectAgain(t *testing.T) {
	d := newDriver(t)
	k := newKavita(t)
	src := k.source()
	d.a.SetSources([]Source{src}, true, false)
	d.settle()
	s := d.a.servers[0]
	s.folders, s.client, s.err = nil, nil, fmt.Errorf("the command failed")
	d.size = image.Pt(130, 600)
	d.settle()
	d.shot("server-failed-narrow")
	d.press(key.NameF10)
	d.chooseItem("Connect again")
	if s.err != nil || len(s.folders) != 1 {
		t.Errorf("%v, %d folders", s.err, len(s.folders))
	}
}

func TestCounts(t *testing.T) {
	if got := readCount(2, 5); got != "2 of 5 issues read" {
		t.Errorf("%q", got)
	}
	if got := readCount(0, 1); got != "1 issue" {
		t.Errorf("%q", got)
	}
	if got := sentence(""); got != "" {
		t.Errorf("%q", got)
	}
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.a.markLocal(false, d.a.library[0].Issues...)
	if d.a.notice.text != "" {
		t.Errorf("marked what is not read: %q", d.a.notice.text)
	}
	d.press(key.NameReturn, key.NameReturn)
	d.tap(&d.a.back)
	d.want("the button", viewSeries, 0)
}
