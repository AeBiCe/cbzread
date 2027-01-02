package ui

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"

	"cbzread/internal/comic"
	"cbzread/internal/opds"
)

// issueFile is what the fake server sends for a chapter.
func issueFile(chapter int) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for i := range pagesPerIssue {
		w, _ := z.Create(fmt.Sprintf("%02d.png", i))
		img := image.NewGray(image.Rect(0, 0, 200, 300))
		img.SetGray(i, chapter, color.Gray{255})
		png.Encode(w, img)
	}
	z.Close()
	return buf.Bytes()
}

// saver stands in for the process that makes the files.
type saver struct {
	dir           string
	picks, asked  int
	once          Added // what the user picks for a single time
	where         []int
	kept, dropped []string
	err           error
}

func (v *saver) host(h Host) Host {
	h.PickDownloads = func() (Added, error) {
		v.picks++
		return Added{Folder: v.dir, Index: 0}, nil
	}
	h.PickOnce = func() (Added, error) {
		v.asked++
		return v.once, nil
	}
	h.NewDownload = func(where int, series, name string) (*NewFile, error) {
		v.where = append(v.where, where)
		if v.err != nil {
			return nil, v.err
		}
		f, err := os.CreateTemp(v.dir, "*.part")
		if err != nil {
			return nil, err
		}
		return &NewFile{
			File: f,
			Keep: func() (string, error) {
				path := filepath.Join(v.dir, series, name+".cbz")
				v.kept = append(v.kept, filepath.Join(series, name))
				return path, errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.Rename(f.Name(), path))
			},
			Drop: func() { v.dropped = append(v.dropped, name); os.Remove(f.Name()) },
		}, nil
	}
	return h
}

func openWithDownloads(t *testing.T, k *fakeKavita, folder bool) (*driver, *saver) {
	v := &saver{dir: t.TempDir()}
	d := newDriverWith(t, v.host)
	d.a.SetSources([]Source{k.source()}, true, false)
	if folder {
		d.a.SetLibrary(Library{Folders: []string{v.dir}, Downloads: v.dir})
		d.a.roots = []string{v.dir}
	}
	d.settle()
	d.steps(key.NameEnd, key.NameReturn, key.NameReturn) // All Libraries, Series 1
	if got := d.top().title; got != "Series 1" {
		t.Fatalf("opened %q", got)
	}
	return d, v
}

// steps waits after each key, unlike press.
func (d *driver) steps(names ...key.Name) {
	d.t.Helper()
	for _, n := range names {
		d.press(n)
	}
}

// all presses the key that downloads the whole series.
func (d *driver) all() {
	d.t.Helper()
	d.queue(key.Event{Name: "D", Modifiers: key.ModShift, State: key.Press})
	d.frame()
	d.settle()
}

func (v *saver) empty(t *testing.T) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(v.dir, "*.part")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestDownload(t *testing.T) {
	k := newKavita(t)
	k.progress[10] = 5
	d, v := openWithDownloads(t, k, false)
	d.shot("download-series")
	d.press(key.NameHome, key.NameReturn)
	d.want("comic", viewComic, 0)
	d.shot("download-comic")
	d.tap(&d.a.get)
	if v.picks != 1 || len(v.kept) != 1 || v.kept[0] != "Series 1/Series 1 - Issue #1" {
		t.Fatalf("asked %d times, saved %q", v.picks, v.kept)
	}
	d.want("still the one on the server", viewComic, 0)
	if d.a.get.label != "Show download" || d.a.notice.text != "Downloaded Series 1 - Issue #1" {
		t.Errorf("%q, %q", d.a.get.label, d.a.notice.text)
	}
	d.shot("download-done")
	// It is in the library, at the page that the server had.
	d.tap(&d.a.get)
	if d.a.view != viewComic || d.a.source != -1 || d.a.book.get != nil || d.a.saved != 5 {
		t.Errorf("view %v, source %d, page %d", d.a.view, d.a.source, d.a.saved)
	}
	d.steps("Q", key.NameTab)
	d.shot("download-badge")

	// The rest of the series, without what is there already.
	d.all()
	if len(v.kept) != 3 || v.picks != 1 || d.a.notice.text != "Downloaded 2 comics to "+v.dir {
		t.Errorf("saved %q, %q", v.kept, d.a.notice.text)
	}
	if got := d.a.downloadAllLabel(d.top()); got != "" {
		t.Errorf("there is still %q", got)
	}
	// Nothing was read by that.
	k.mu.Lock()
	if k.saves != 0 {
		t.Error("downloading changed the progress on the server")
	}
	k.mu.Unlock()
	// A copy that is gone can be downloaded again.
	os.Remove(filepath.Join(v.dir, "Series 1/Series 1 - Issue #2.cbz"))
	d.a.rescan()
	d.settle()
	if got := d.a.downloadLabel(d.top().entries[1]); got != "Download" {
		t.Errorf("after deleting it: %q", got)
	}
	v.empty(t)
}

func TestStopDownload(t *testing.T) {
	k := newKavita(t)
	k.slow = make(chan struct{})
	d, v := openWithDownloads(t, k, true)
	d.router.Queue(key.Event{Name: "D", Modifiers: key.ModShift, State: key.Press})
	d.frame()
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("never: ", what)
			}
			d.frame()
		}
	}
	first := func() string { return d.a.downloadStatus(d.top().entries[0]) }
	until("half way", func() bool { return strings.HasSuffix(first(), "%") })
	if got := d.a.downloadStatus(d.top().entries[2]); got != "Waiting to download" || d.a.getAll.label != "Stop downloading (3 left)" {
		t.Errorf("%q, %q", got, d.a.getAll.label)
	}
	d.frame()
	d.shot("downloading")
	if one, all := d.a.downloadPart(d.top().entries[0]), d.a.getAll.part; one < 0.4 || one > 0.6 || all < 0.1 || all > 0.25 {
		t.Errorf("the bars show %v and %v", one, all)
	}
	d.press0(key.NameHome, key.NameReturn)
	for range 50 {
		d.frame()
		time.Sleep(2 * time.Millisecond)
	}
	d.shot("downloading-comic")
	if d.a.get.part < 0.4 || d.a.get.label != "Stop downloading" {
		t.Errorf("the button shows %v, %q", d.a.get.part, d.a.get.label)
	}
	d.press0("Q")
	d.all()
	if len(d.a.downloads.queue) != 0 || len(v.kept) != 0 || len(v.dropped) != 1 || d.a.notice.text != "Stopped downloading" {
		t.Errorf("queue %d, saved %q, dropped %q, %q", len(d.a.downloads.queue), v.kept, v.dropped, d.a.notice.text)
	}
	v.empty(t)
	close(k.slow)
	d.all()
	if len(v.kept) != 3 {
		t.Errorf("saved %q after starting again", v.kept)
	}
}

func TestDownloadFails(t *testing.T) {
	k := newKavita(t)
	k.broken = 10
	d, v := openWithDownloads(t, k, true)
	d.all()
	if len(v.kept) != 2 || d.a.notice.text != "Downloaded 2 comics, but not 1 more" || len(d.a.problems) != 1 {
		t.Errorf("one is broken: saved %q, %q, %v", v.kept, d.a.notice.text, d.a.problems)
	}
	k.broken = 0
	k.refuse = true
	d.steps("Q", key.NameRightArrow, key.NameReturn)
	d.all()
	if len(v.kept) != 2 || d.a.notice.text != "Could not download 3 comics" || len(d.a.problems) != 2 {
		t.Errorf("not allowed: saved %q, %q, %v", v.kept, d.a.notice.text, d.a.problems)
	}
	k.refuse = false
	v.err = errors.New("no space left on device")
	d.all()
	if len(d.a.downloads.queue) != 0 || d.a.notice.text != "Could not download 3 comics" {
		t.Errorf("%q", d.a.notice.text)
	}
	v.empty(t)
}

// Some servers cannot stream.
func TestOnlyDownloads(t *testing.T) {
	k := newKavita(t)
	k.bought = true
	d, v := openWithDownloads(t, k, true)
	d.shot("download-only")
	d.press(key.NameHome, key.NameReturn)
	if d.a.notice.button.label != "Download" {
		t.Fatalf("offers %q", d.a.notice.text)
	}
	d.a.notice.do()
	d.settle()
	if len(v.kept) != 1 {
		t.Fatalf("saved %q", v.kept)
	}
	d.press(key.NameReturn)
	if d.a.source != -1 || d.a.view != viewComic {
		t.Error("the copy does not open")
	}
}

func TestFacets(t *testing.T) {
	k := newKavita(t)
	k.extra = `<link xmlns:o="http://opds-spec.org/2010/catalog" rel="http://opds-spec.org/facet" href="/api/opds/SECRETKEY/libraries" title="By name" o:facetGroup="Order" o:activeFacet="true"/>
		<link xmlns:o="http://opds-spec.org/2010/catalog" rel="http://opds-spec.org/facet" href="/api/opds/SECRETKEY/series?query=date" title="By date" o:facetGroup="Order"/>
		<link rel="http://opds-spec.org/sort/new" type="application/atom+xml" href="/api/opds/SECRETKEY/series?query=new"/>`
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	depth := len(d.a.servers[0].folders)
	d.tap(&d.a.facets)
	d.shot("facets")
	d.chooseItem("By date")
	if f := d.top(); len(d.a.servers[0].folders) != depth || len(f.entries) != 1 || f.entries[0].Info.Title != "Found date" || !strings.Contains(f.page, "query=date") {
		t.Errorf("%d folders, %+v, %s", len(d.a.servers[0].folders), f.entries, f.page)
	}
	d.tap(&d.a.facets)
	d.chooseItem("New")
	if f := d.top(); len(d.a.servers[0].folders) != depth+1 || f.title != "New" {
		t.Errorf("%q", f.title)
	}
	d.press("Q", "Q")
	if len(d.a.servers[0].folders) != 1 {
		t.Error("going back does not lead to the start")
	}
	// On the page of a series too.
	d.steps(key.NameEnd, key.NameReturn, key.NameReturn)
	d.shot("facets-series")
	d.tap(&d.a.facets)
	if d.a.popup.items == nil {
		t.Error("no menu")
	}
}

func TestDownloadName(t *testing.T) {
	for _, c := range []struct{ series, title, sent, want string }{
		{"Saga", "Issue #1", "kavita_merged_c12", "Saga - Issue #1"},
		{"Saga", "Saga #1: Start", "x", "Saga #1: Start"},
		{"", "Issue #1", "Saga 001", "Saga 001"},
		{"", "Issue #1", "", "Issue #1"},
		{"", "3 - Saga: Issue #1", "x", "3 - Saga: Issue #1"},
	} {
		if got := downloadName(c.series, c.title, c.sent); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

// The user can choose to be asked every time.
func TestAskDownloadFolder(t *testing.T) {
	d, v := openWithDownloads(t, newKavita(t), true)
	d.press(",")
	d.choose("Ask where to save each download", 0)
	d.shot("settings-downloads")
	if !d.a.askDownloads() {
		t.Fatal("the switch does nothing")
	}
	d.press(key.NameEscape)
	d.press(key.NameHome, key.NameReturn)
	d.tap(&d.a.get) // The user changes their mind.
	if v.asked != 1 || len(v.where) != 0 || len(d.a.downloads.queue) != 0 {
		t.Errorf("asked %d times, saved to %v", v.asked, v.where)
	}
	v.once = Added{Folder: "/usb", Index: 2}
	d.tap(&d.a.get)
	if v.asked != 2 || !slices.Equal(v.where, []int{2}) || d.a.lib.Downloads != v.dir {
		t.Errorf("asked %d times, saved to %v, usually %s", v.asked, v.where, d.a.lib.Downloads)
	}
	// A whole series asks once.
	d.press("Q")
	v.once = Added{Folder: v.dir}
	d.all()
	if v.asked != 3 || !slices.Equal(v.where, []int{2, 0, 0}) || v.picks != 0 {
		t.Errorf("asked %d times, saved to %v", v.asked, v.where)
	}
	d.press(",")
	d.choose("Ask where to save each download", 0)
	if d.a.askDownloads() {
		t.Error("it cannot be turned off")
	}
}

func TestPickDownloadsInSettings(t *testing.T) {
	d, v := openWithDownloads(t, newKavita(t), false)
	d.press(",")
	d.choose("Default location", 0)
	if v.picks != 1 || d.a.lib.Downloads != v.dir || !slices.Contains(d.a.roots, v.dir) {
		t.Errorf("picked %d times, %q", v.picks, d.a.lib.Downloads)
	}
	d.choose("Default location", 0)
	if v.picks != 2 {
		t.Error("it cannot be changed")
	}
	d.a.lib.FixedDownloads = true
	if r := d.a.downloadRows()[0]; len(r.chips) != 0 || !strings.Contains(r.note, "config.json") {
		t.Errorf("can be changed although it is in the config file: %+v", r)
	}
	// The folder cannot be used.
	d.a.host.PickDownloads = func() (Added, error) { return Added{}, errors.New("it is read-only") }
	d.a.pickDownloads(func() { t.Error("went on") })
	d.a.pickDownloads(func() { t.Error("two windows at once") })
	d.settle()
	if d.a.notice.text != "It is read-only" {
		t.Errorf("notice %q", d.a.notice.text)
	}
	// Without the other process there is nothing to ask.
	d.a.host.NewDownload = nil
	e := d.top().entries[0]
	d.a.download(d.a.servers[0], "", e)
	d.a.toggleDownload(d.a.servers[0], "", e)
	if len(d.a.downloads.queue) != 0 || d.a.downloadLabel(e) != "" || d.a.downloadAllLabel(d.top()) != "" {
		t.Error("offers to download")
	}
}

// What was downloaded is known after the program starts again.
func TestDownloadedIsRemembered(t *testing.T) {
	k := newKavita(t)
	d, v := openWithDownloads(t, k, true)
	d.press(key.NameHome)
	d.press("D")
	if len(v.kept) != 1 {
		t.Fatalf("saved %q", v.kept)
	}
	e := d.top().entries[0]
	d.a.downloads.files = nil // As after a start.
	if d.a.localCopy(e) == "" {
		t.Error("forgotten")
	}
	// The key shows it, and in the reader only says so.
	d.a.openRemote(d.a.servers[0], d.top(), 0)
	d.a.readOn()
	d.settle()
	d.press("D")
	if d.want("still reading", viewReader, 0); d.a.notice.text != "You have downloaded this one" {
		t.Errorf("notice %q", d.a.notice.text)
	}
	d.press("N", "D")
	if len(v.kept) != 2 {
		t.Errorf("saved %q", v.kept)
	}
	d.steps("Q", "Q", key.NameHome, "D")
	if d.a.source != -1 || d.a.view != viewComic {
		t.Errorf("source %d, view %d", d.a.source, d.a.view)
	}
	// This window may show something else.
	d.a.showLocal(func(comic.Entry) bool { return false })
	if !strings.Contains(d.a.notice.text, "does not show") {
		t.Errorf("notice %q", d.a.notice.text)
	}
}

// A single key press stops a download again, and one that is done stays.
func TestStopOneDownload(t *testing.T) {
	k := newKavita(t)
	k.slow = make(chan struct{})
	d, v := openWithDownloads(t, k, true)
	f := d.top()
	d.press0(key.NameHome, "D", key.NameRightArrow, "D")
	if len(d.a.downloads.queue) != 2 {
		t.Fatalf("%d in the queue", len(d.a.downloads.queue))
	}
	d.press0("D")
	if len(d.a.downloads.queue) != 1 || d.a.jobOf(f.entries[1]) != nil {
		t.Error("the second one is still waiting")
	}
	close(k.slow)
	d.settle()
	if len(v.kept) != 1 || !strings.Contains(d.a.notice.text, "1 of 2 are in "+v.dir) {
		t.Errorf("saved %q, %q", v.kept, d.a.notice.text)
	}
	// Keys without a selection on screen first show it.
	byKeys = false
	d.press(key.NameHome)
	byKeys = false
	d.press("D")
	if !byKeys || d.a.source != 0 {
		t.Error("the key did more than show the selection")
	}
	d.a.downloadSelected(d.a.servers[0], nil)
}

func TestCannotStream(t *testing.T) {
	k := newKavita(t)
	k.bought = true
	k.slow = make(chan struct{})
	d, _ := openWithDownloads(t, k, true)
	d.press0(key.NameHome, "D", key.NameReturn)
	if got := d.a.notice.text; !strings.HasPrefix(got, "Downloading") {
		t.Errorf("while it downloads: %q", got)
	}
	close(k.slow)
	d.settle()
	s, f := d.a.servers[0], d.top()
	d.a.host.NewDownload = nil
	d.a.openEntry(s, f, 1)
	if got := d.a.notice.text; got != "The server cannot stream this one" {
		t.Errorf("without downloads: %q", got)
	}
	f.entries[1].File = opds.File{}
	d.a.openEntry(s, f, 1)
	if got := d.a.notice.text; !strings.HasPrefix(got, "The server cannot stream this one. ") {
		t.Errorf("without a file: %q", got)
	}
	d.a.host.NewDownload = (&saver{dir: t.TempDir()}).host(Host{}).NewDownload
	d.a.toggleDownload(s, "", f.entries[1])
	if d.a.notice.text != f.entries[1].Why() {
		t.Errorf("the key says %q", d.a.notice.text)
	}
}

// Lists come in parts, and all of them have to be there to download everything.
func TestDownloadLongList(t *testing.T) {
	k := newKavita(t)
	k.parts = true
	v := &saver{dir: t.TempDir()}
	d := newDriverWith(t, v.host)
	d.a.SetSources([]Source{k.source()}, true, false)
	d.a.SetLibrary(Library{Folders: []string{v.dir}, Downloads: v.dir})
	d.a.roots = []string{v.dir}
	d.settle()
	d.steps(key.NameEnd, key.NameReturn)
	hold := make(chan struct{})
	k.mu.Lock()
	k.hold = hold
	k.mu.Unlock()
	d.press0(key.NameReturn)
	d.firstPart()
	f := d.top()
	d.queue(key.Event{Name: "D", Modifiers: key.ModShift, State: key.Press})
	d.frame()
	if got := d.a.downloadAllLabel(f); !f.getting || got != "Loading the list…" {
		t.Errorf("getting %v, %q", f.getting, got)
	}
	close(hold)
	d.settle()
	if len(f.entries) != 3 || len(v.kept) != 3 {
		t.Errorf("%d entries, saved %q", len(f.entries), v.kept)
	}
}

func TestPercent(t *testing.T) {
	for _, c := range []struct {
		done, size int64
		want       string
		part       float32
	}{{0, 10, "", 0}, {5, 10, "50%", 0.5}, {3 << 20, 0, "3 MB", 0}, {3 << 20, 1 << 20, "3 MB", 1}} {
		j := &job{}
		j.done.Store(c.done)
		j.size.Store(c.size)
		if got, part := j.percent(), j.part(); got != c.want || part != c.part {
			t.Errorf("%d of %d: %q, %v", c.done, c.size, got, part)
		}
	}
}

// Some servers leave things out of their lists.
func TestEntriesThatAreNotComplete(t *testing.T) {
	k := newKavita(t)
	k.partial = true
	d, v := openWithDownloads(t, k, true)
	f := d.top()
	if f.entries[0].Full == "" || f.entries[0].Info.Summary != "" {
		t.Fatalf("%+v", f.entries[0])
	}
	d.press(key.NameHome, key.NameReturn)
	if got := d.a.book.Info().Summary; got != "All about it." {
		t.Errorf("summary %q", got)
	}
	d.press("Q")
	// A list can also leave out how to get a comic at all.
	f.entries[1].Stream, f.entries[1].File = "", opds.File{}
	d.press(key.NameRightArrow, key.NameReturn)
	d.want("opened after asking", viewComic, 0)
	d.press("Q")
	// An answer that does not come does not matter, and it is not asked again.
	f.entries[2].Full = k.URL + "/none"
	f.entries[2].Stream, f.entries[2].File = "", opds.File{}
	d.press(key.NameRightArrow, key.NameReturn)
	if f.entries[2].Full != "" || !strings.Contains(d.a.notice.text, "cannot stream") {
		t.Errorf("%q, %q", f.entries[2].Full, d.a.notice.text)
	}
	// The folder is gone when the answer comes.
	d.a.completeEntry(d.a.servers[0], f, 0, func(opds.Entry) { t.Error("changed a closed folder") })
	f.cancel()
	d.settle()
	_ = v
}
