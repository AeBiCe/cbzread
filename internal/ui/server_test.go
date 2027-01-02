package ui

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/io/key"

	"cbzread/internal/opds"
	"cbzread/internal/pix"
	"cbzread/internal/settings"
)

// fakeKavita behaves like Kavita's OPDS server where it matters here.
type fakeKavita struct {
	alone   int           // the series with a single issue
	refuse  bool          // downloads
	slow    chan struct{} // if set, downloads stop half way until it is closed
	broken  int           // the chapter whose file is no comic
	bought  bool          // comics can only be downloaded, not streamed
	parts   bool          // the issues of a series come one at a time
	hold    chan struct{} // if set, parts after the first wait until it is closed
	partial bool          // lists leave things out
	plain   bool          // it does not keep the progress
	mixed   bool          // the list to continue with has comics, not series
	*httptest.Server
	mu       sync.Mutex
	progress map[int]int // pages read by chapter, as Kavita counts
	saves    int
	down     bool
	bare     bool   // no covers
	extra    string // in every feed
	fetched  map[string]int
	unpack   chan struct{} // if set, pages wait until it is closed
	query    chan struct{} // the same for series
}

const pagesPerIssue = 12

func newKavita(t *testing.T) *fakeKavita {
	k := &fakeKavita{progress: map[int]int{}, fetched: map[string]int{}}
	k.Server = httptest.NewServer(k)
	t.Cleanup(k.Close)
	return k
}

func (k *fakeKavita) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	k.mu.Lock()
	var wait chan struct{}
	if strings.HasSuffix(r.URL.Path, "/image") {
		wait = k.unpack
	} else if strings.Contains(r.URL.Path, "/series/") {
		wait = k.query
	}
	k.mu.Unlock()
	if wait != nil {
		select {
		case <-wait:
		case <-r.Context().Done():
			return
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	q := r.URL.Query()
	num := func(name string) int { n, _ := strconv.Atoi(q.Get(name)); return n }
	path := strings.TrimPrefix(r.URL.Path, "/api/opds/SECRETKEY")
	if hold := k.hold; hold != nil && q.Get("part") != "" {
		k.mu.Unlock()
		select {
		case <-hold:
		case <-r.Context().Done():
		}
		k.mu.Lock()
	}
	k.fetched[path]++
	folder := func(title, summary, href, cover string) string {
		if cover != "" {
			cover = fmt.Sprintf(`<link rel="http://opds-spec.org/image/thumbnail" type="image/jpeg" href="/api/image/%s&amp;apiKey=KEY"/>`, cover)
		}
		return fmt.Sprintf(`<entry><title>%s</title><summary>%s</summary><author><name>A. Writer</name></author>
			<link rel="subsection" type="application/atom+xml;profile=opds-catalog;kind=navigation" href="/api/opds/SECRETKEY/%s"/>%s</entry>`, title, summary, href, cover)
	}
	feed := func(title string, entries ...string) {
		fmt.Fprintf(w, `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom" xmlns:p="http://vaemendis.net/opds-pse/ns"><title>%s</title>
			<link rel="search" type="application/opensearchdescription+xml" href="/api/opds/SECRETKEY/search"/>%s%s</feed>`, title, k.extra, strings.Join(entries, ""))
	}
	picture := func(n int, size image.Point) {
		img := image.NewRGBA(image.Rectangle{Max: size})
		c := color.RGBA{uint8(n * 67), uint8(255 - n*41), uint8(60 + n*23), 255}
		draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(40, 40, 200, 300), image.NewUniform(color.White), image.Point{}, draw.Src)
		var buf bytes.Buffer
		jpeg.Encode(&buf, img, nil)
		w.Write(buf.Bytes())
	}
	const series = 50
	switch {
	case path == "":
		feed("Kavita", folder("On Deck", "Browse by On Deck", "on-deck", ""), folder("Recently Added", "Browse by Recently Added", "recent", ""),
			folder("All Libraries", "Browse by Libraries", "libraries", ""))
	case path == "/on-deck":
		var all []string
		for id := 1; id <= series; id++ {
			for i := range 3 {
				if n := k.progress[id*10+i]; n > 0 && k.progress[id*10+2] < pagesPerIssue {
					all = append(all, folder(fmt.Sprintf("Series %d", id), "Format: Archive", fmt.Sprintf("series/%d", id), fmt.Sprintf("series-cover?seriesId=%d", id)))
					break
				}
			}
		}
		if k.mixed {
			all = nil
			for chapter, n := range k.progress {
				all = append(all, fmt.Sprintf(`<entry><title>Issue %d</title><link rel="http://vaemendis.net/opds-pse/stream" type="image/jpeg" p:count="%d" p:lastRead="%d" href="/api/opds/SECRETKEY/image?libraryId=1&amp;seriesId=1&amp;volumeId=1&amp;chapterId=%d&amp;pageNumber={pageNumber}"/></entry>`, chapter, pagesPerIssue, n, chapter))
			}
		}
		feed("On Deck", all...)
	case path == "/libraries":
		var all []string
		page := max(num("pageNumber"), 1)
		for i := (page - 1) * 40; i < min(page*40, series); i++ {
			all = append(all, folder(fmt.Sprintf("Series %d", i+1), "Format: Archive     Summary: What it is about.", fmt.Sprintf("series/%d", i+1), fmt.Sprintf("series-cover?seriesId=%d", i+1)))
		}
		if page*40 < series {
			all = append(all, fmt.Sprintf(`<link rel="next" type="application/atom+xml" href="/api/opds/SECRETKEY/libraries?pageNumber=%d"/>`, page+1))
		}
		feed("Comics", all...)
	case path == "/search":
		fmt.Fprint(w, `<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/"><Url type="application/atom+xml" template="/api/opds/SECRETKEY/series?query={searchTerms}"/></OpenSearchDescription>`)
	case path == "/series":
		feed(q.Get("query"), folder("Found "+q.Get("query"), "Format: Archive", "series/5", "series-cover?seriesId=5"))
	case strings.Contains(path, "/download/"):
		var chapter, number int
		fmt.Sscanf(path[strings.Index(path, "/chapter/"):], "/chapter/%d/download/Issue %d", &chapter, &number)
		if k.refuse {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		data := issueFile(chapter)
		if chapter == k.broken {
			data = []byte("<html>Please log in</html>")
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		half := len(data) / 2
		w.Write(data[:half])
		if slow := k.slow; slow != nil {
			w.(http.Flusher).Flush()
			k.mu.Unlock()
			select {
			case <-slow:
			case <-r.Context().Done():
			}
			k.mu.Lock()
		}
		w.Write(data[half:])
	case strings.HasPrefix(path, "/series/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(path, "/series/"))
		var all []string
		for i := range map[bool]int{true: 1, false: 3}[id == k.alone] {
			chapter := id*10 + i
			read := ""
			if n, ok := k.progress[chapter]; ok {
				read = fmt.Sprintf(`p:lastRead="%d"`, n)
			}
			all = append(all, fmt.Sprintf(`<entry><title>◔ Issue #%d</title><summary>File Type: zip - 30 MB     Summary: What happens in issue %d.</summary>
				<link rel="http://opds-spec.org/image" type="image/jpeg" href="/api/image/chapter-cover?chapterId=%d&amp;apiKey=KEY"/>
				<link rel="http://opds-spec.org/acquisition/open-access" type="application/x-cbz" title="Issue%%20%d.cbz" href="/api/opds/SECRETKEY/series/%d/volume/1/chapter/%d/download/Issue%%20%d.cbz"/>
				<link rel="%s" type="image/jpeg" p:count="%d" %s href="/api/opds/SECRETKEY/image?libraryId=1&amp;seriesId=%d&amp;volumeId=1&amp;chapterId=%d&amp;pageNumber={pageNumber}"/></entry>`,
				i+1, i+1, chapter, i+1, id, chapter, i+1, map[bool]string{true: "none", false: "http://vaemendis.net/opds-pse/stream"}[k.bought], pagesPerIssue, read, id, chapter))
		}
		if part := num("part"); k.parts && part < len(all) {
			next := fmt.Sprintf(`<link rel="next" type="application/atom+xml" href="/api/opds/SECRETKEY/series/%d?part=%d"/>`, id, part+1)
			if all = all[part : part+1]; part < 2 {
				all = append(all, next)
			}
		}
		if k.partial {
			for i := range all {
				_, rest, _ := strings.Cut(all[i], "</summary>")
				all[i] = fmt.Sprintf(`<entry><title>Issue #%d</title><link rel="alternate" type="application/atom+xml;type=entry" href="/api/opds/SECRETKEY/entry/%d"/>%s`, i+1, id*10+i, rest)
			}
		}
		for i := range all {
			if k.plain {
				all[i] = strings.Replace(all[i], "/image?libraryId=1&amp;seriesId", "/plain?id", 1)
			}
		}
		feed("Series - Storyline", all...)
	case strings.HasPrefix(path, "/entry/"):
		chapter, _ := strconv.Atoi(strings.TrimPrefix(path, "/entry/"))
		fmt.Fprintf(w, `<entry xmlns="http://www.w3.org/2005/Atom" xmlns:p="http://vaemendis.net/opds-pse/ns"><title>Issue</title><summary>All about it.</summary>
			<link rel="http://vaemendis.net/opds-pse/stream" type="image/jpeg" p:count="%d" href="/api/opds/SECRETKEY/image?libraryId=1&amp;seriesId=1&amp;volumeId=1&amp;chapterId=%d&amp;pageNumber={pageNumber}"/></entry>`, pagesPerIssue, chapter)
	case path == "/plain":
		picture(num("pageNumber"), image.Pt(400, 615))
	case path == "/image":
		n := num("pageNumber")
		if q.Get("saveProgress") != "false" {
			k.progress[num("chapterId")] = min(n, pagesPerIssue)
			k.saves++
		}
		picture(min(n, pagesPerIssue-1), image.Pt(400, 615))
	case strings.HasPrefix(path, "/api/image/") && !k.bare:
		picture(num("seriesId")+num("chapterId"), image.Pt(320, 455)) // Kavita cuts them to this.
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// want checks the progress on the server after everything has been saved.
func (k *fakeKavita) want(t *testing.T, what string, d *driver, chapter, pages int) {
	t.Helper()
	d.a.closeServers()
	k.mu.Lock()
	defer k.mu.Unlock()
	if got, ok := k.progress[chapter]; !ok || got != pages {
		t.Errorf("%s: the server has %d (%v), want %d", what, got, ok, pages)
	}
}

func (k *fakeKavita) source() Source {
	return Source{Name: "Kavita", Open: func() (*opds.Client, error) {
		return opds.New(k.URL+"/api/opds/SECRETKEY", true)
	}}
}

func openKavita(t *testing.T, k *fakeKavita, roots ...string) *driver {
	d := newDriver(t, roots...)
	d.a.SetSources([]Source{k.source()}, true, len(roots) > 0)
	d.settle()
	return d
}

func (d *driver) top() *folder {
	f := d.a.servers[d.a.source].folders
	return f[len(f)-1]
}

func TestServer(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k)
	d.want("start", viewServer, 0)
	if n := len(d.top().entries); n != 3 {
		t.Fatalf("%d entries", n)
	}
	d.shot("server-root")
	d.press(key.NameEnd, key.NameReturn)
	if n := len(d.top().entries); d.top().title != "All Libraries" || n != 40 {
		t.Fatalf("%s has %d entries", d.top().title, n)
	}
	d.shot("server-library")
	d.press(key.NameEnd)
	if n := len(d.top().entries); n != 50 {
		t.Errorf("%d entries at the end, want both pages", n)
	}

	d.press(key.NameHome, key.NameRightArrow, key.NameReturn)
	f := d.top()
	if f.title != "Series 2" || len(f.entries) != 3 || !f.comics {
		t.Fatalf("opened %+v", f)
	}
	d.shot("server-series")
	d.press(key.NameReturn)
	d.want("issue", viewComic, 0)
	d.shot("server-comic")
	k.mu.Lock()
	if k.saves != 0 {
		t.Error("thumbnails changed the progress")
	}
	k.mu.Unlock()

	d.press(key.NameReturn, key.NameRightArrow, key.NameRightArrow, key.NameRightArrow)
	d.want("read", viewReader, 3)
	d.shot("server-reader")
	d.press("Q")
	d.want("back to the issue", viewComic, 0)
	k.want(t, "after page 4", d, 20, 3)
	d.press("Q")
	d.want("back to the series", viewServer, 0)
	if e := f.entries[0]; e.Page != 3 || e.Finished {
		t.Errorf("the series shows page %d", e.Page)
	}

	// The button continues, and the last page finishes the issue.
	d.clickButton(&f.detail.read)
	d.want("continue", viewReader, 3)
	d.press(key.NameEnd, key.NameRightArrow, "Q", "Q")
	k.want(t, "finished", d, 20, pagesPerIssue)
	d.shot("server-series-read")
	d.clickButton(&f.detail.read)
	d.want("continue with the next issue", viewReader, 0)
	if d.a.book.Info().Title != "Issue #2" {
		t.Errorf("reading %s", d.a.book.Info().Title)
	}
	d.press("Q", "Q")

	// Reading elsewhere shows up after loading again.
	k.mu.Lock()
	k.progress[22] = 5
	k.mu.Unlock()
	d.press("R")
	if e := f.entries; e[2].Page != 5 || !e[0].Finished {
		t.Errorf("after loading again: %+v", e)
	}
	d.press("Q", "Q")
	if !d.a.atTop() || d.quit != 0 {
		t.Error("not back at the start")
	}
	d.press("Q")
	if d.quit != 1 {
		t.Error("q did not quit")
	}
	// Nothing that is kept or shown may have the key.
	if _, ok := d.a.progress.Page(f.entries[0].ID()); ok {
		t.Error("progress that the server keeps was also saved here")
	}
}

func TestServerSearchAndSwitch(t *testing.T) {
	d := openKavita(t, newKavita(t), makeLibrary(t))
	d.want("local first", viewLibrary, 0)
	d.shot("library-tabs")
	d.press(key.NameTab)
	d.want("Tab", viewServer, 0)
	d.typeText("/")
	d.typeText("dark horse")
	d.press(key.NameReturn)
	f := d.top()
	if f.title != "“dark horse”" || len(f.entries) != 1 || f.entries[0].Info.Title != "Found dark horse" {
		t.Fatalf("found %+v", f)
	}
	d.shot("server-search")
	d.press(key.NameReturn) // Wait for each to load.
	d.press(key.NameReturn)
	d.press(key.NameReturn)
	d.want("open a result", viewReader, 0)
	d.press("Q", "Q", "Q", "Q", key.NameTab)
	d.want("Tab again", viewLibrary, 0)
	d.click(110, 28)
	d.want("click the tab", viewServer, 0)
}

func TestServerDown(t *testing.T) {
	k := newKavita(t)
	k.down = true
	d := openKavita(t, k)
	if f := d.top(); f.err == nil || strings.Contains(f.err.Error(), "SECRETKEY") {
		t.Errorf("err = %v", f.err)
	}
	d.shot("server-down")
	k.mu.Lock()
	k.down = false
	k.mu.Unlock()
	d.press("R")
	if f := d.top(); f.err != nil || len(f.entries) != 3 {
		t.Errorf("after trying again: %v", f.err)
	}
	// Leaving while something loads must not break anything.
	d.queue(key.Event{Name: key.NameEnd, State: key.Press})
	d.queue(key.Event{Name: key.NameReturn, State: key.Press})
	d.frame()
	d.queue(key.Event{Name: "Q", State: key.Press})
	time.Sleep(50 * time.Millisecond)
	d.settle()
	if !d.a.atTop() {
		t.Error("not back at the start")
	}
}

func TestPins(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k, makeLibrary(t))
	d.press(key.NameTab)
	d.press("P")
	if len(d.a.servers) != 1 {
		t.Error("the start of the catalog was pinned")
	}
	d.press(key.NameEnd, key.NameReturn)
	d.shot("pin-folder")
	d.press("P")
	if len(d.a.servers) != 2 || d.a.source != 0 {
		t.Fatalf("%d tabs, using %d", len(d.a.servers), d.a.source)
	}
	d.press("Q", key.NameTab)
	if d.a.source != 1 || d.top().title != "All Libraries" || len(d.top().entries) != 40 || !d.a.atTop() {
		t.Fatalf("tab %d shows %+v", d.a.source, d.top())
	}
	d.shot("pin-tab")

	// It works like the rest of the server.
	d.press(key.NameReturn)
	d.press(key.NameReturn)
	d.want("open an issue from the pin", viewComic, 0)
	d.press("Q", "Q")
	if !d.a.atTop() {
		t.Error("not back at the pin")
	}

	// A new start shows the same tab, and the key was not stored.
	store := d.a.progress
	if v := fmt.Sprint(store.View()); strings.Contains(v, "SECRETKEY") || !strings.Contains(v, "{key0}/libraries") {
		t.Errorf("stored %s", v)
	}
	again := &driver{t: t, size: d.size, now: d.now}
	again.a = New(nil, store, d.a.host)
	defer again.a.Close()
	source := []Source{d.a.servers[0].Source}
	again.a.SetSources(source, true, true)
	again.settle()
	if again.a.source != 1 || len(again.top().entries) != 40 {
		t.Errorf("started with tab %d", again.a.source)
	}
	again.press("P")
	if again.a.source != 0 || len(again.a.servers) != 1 || len(store.View().Pins) != 0 {
		t.Errorf("after unpinning: tab %d of %d", again.a.source, len(again.a.servers))
	}
	// Files given on the command line come first.
	files := New(nil, store, d.a.host)
	defer files.Close()
	files.SetSources(source, false, true)
	if files.source != -1 {
		t.Error("did not start with the files")
	}
}

func TestMissingCovers(t *testing.T) {
	k := newKavita(t)
	k.bare = true
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.shot("no-covers")
}

func TestServerNextIssue(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.press(key.NameReturn)
	d.press(key.NameReturn)
	d.press(key.NameReturn, key.NameEnd, key.NameReturn)
	d.want("next issue", viewReader, 0)
	if n := d.a.book.Info().Title; n != "Issue #2" {
		t.Errorf("reading %s", n)
	}
	k.want(t, "the first is finished", d, 10, pagesPerIssue)
	d.press("Q", "Q")
	d.want("back", viewServer, 0)
	if d.top().detail.grid.selected != 1 {
		t.Error("the series does not show the issue last read")
	}
}

// A slow server must not keep the user waiting for what is known already.
func TestSlowServer(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	k.mu.Lock()
	k.unpack, k.query = make(chan struct{}), make(chan struct{})
	k.mu.Unlock()
	frames := func(what string, until func() bool) {
		t.Helper()
		for range 500 {
			d.frame()
			if until() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("%s: never happened", what)
	}
	d.queue(key.Event{Name: key.NameRightArrow, State: key.Press})
	d.queue(key.Event{Name: key.NameReturn, State: key.Press})
	f := d.top()
	if f.title != "Series 2" || f.loaded {
		t.Fatalf("opened %+v", f)
	}
	if d.a.cache.Peek(pix.Key{Book: f.about.Thumb, Use: pix.Thumb}) == nil {
		t.Error("the thumbnail is not there to start with")
	}
	d.frame()
	d.shot("slow-1-thumbnail")
	frames("the server's cover", func() bool {
		return d.a.cache.Peek(pix.Key{Book: f.about.Cover, Use: pix.Cover}) != nil
	})
	for _, n := range []key.Name{key.NameReturn, key.NameEnd, key.NameReturn} {
		d.queue(key.Event{Name: n, State: key.Press}) // Nothing to open yet.
		d.frame()
	}
	close(k.query)
	frames("the issues", func() bool { return f.loaded })
	d.frame()
	first := pix.Key{Book: f.entries[0].ID(), Use: pix.Cover}
	if d.a.cache.Peek(first) != nil {
		t.Error("the page was not held up")
	}
	d.shot("slow-2-issues")
	area := image.Rect(16, 0, 534, 334)
	early := coverFrame(d.a.cache.Peek(pix.Key{Book: f.about.Cover, Use: pix.Cover}).Size, area)
	close(k.unpack)
	frames("the first page", func() bool { return d.a.cache.Peek(first) != nil })
	d.settle()
	d.shot("slow-3-sharp")
	if sharp := coverFrame(d.a.cache.Peek(first).Size, area); sharp != early {
		t.Errorf("the cover went from %v to %v", early, sharp)
	}

	// Resting on a series fetches its feed, and opening it does not again.
	d.press("Q")
	d.press(key.NameRightArrow)
	for range 20 {
		d.frame()
	}
	k.mu.Lock()
	ahead := k.fetched["/series/3"]
	k.mu.Unlock()
	d.press(key.NameReturn)
	k.mu.Lock()
	defer k.mu.Unlock()
	if after := k.fetched["/series/3"]; after != 1 {
		t.Errorf("the feed was fetched %d times, %d of them ahead", after, ahead)
	}
	if !d.top().loaded || len(d.top().entries) != 3 {
		t.Errorf("opened %+v", d.top())
	}
}

func TestServerMark(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.press(key.NameReturn)
	f := d.top()
	d.press(key.NameRightArrow, "U")
	if !f.entries[1].Finished {
		t.Error("not marked as read")
	}
	k.want(t, "marked as read", d, 11, pagesPerIssue)
	d.press("U")
	if f.entries[1].Finished || f.entries[1].Page != -1 {
		t.Errorf("still at page %d", f.entries[1].Page)
	}
	k.want(t, "marked as unread", d, 11, 0)
	d.press("R")
	if e := d.top().entries[1]; e.Page != -1 || e.Finished {
		t.Errorf("after loading again: page %d", e.Page)
	}
	d.press(key.NameHome, key.NameRightArrow, key.NameReturn)
	d.press("U")
	k.want(t, "marked on its own page", d, 11, pagesPerIssue)
	if !d.top().entries[1].Finished || d.a.pages.read.label != "Read again" {
		t.Errorf("the button says %q", d.a.pages.read.label)
	}
}

// elsewhere changes the progress as if the user read on another device.
func (k *fakeKavita) elsewhere(chapter, pages int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.progress[chapter] = pages
}

func TestServerMarkAll(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.press(key.NameReturn)
	k.elsewhere(12, 4)
	d.chord(key.ModShift, "U")
	d.shot("server-mark-all")
	for i := range 3 {
		k.want(t, "all read", d, 10+i, pagesPerIssue)
	}
	if d.a.markAll.label != "Mark all as unread" {
		t.Errorf("the button says %q", d.a.markAll.label)
	}
	d.tap(&d.a.markAll)
	for i := range 3 {
		k.want(t, "all unread", d, 10+i, 0)
	}
	if e := d.top().entries[2]; e.Page != -1 || e.Finished {
		t.Errorf("page %d", e.Page)
	}
}

func TestServerContinue(t *testing.T) {
	k := newKavita(t)
	k.elsewhere(30, pagesPerIssue)
	k.elsewhere(31, 5)
	d := openKavita(t, k)
	d.shot("server-continue")
	if s := d.a.servers[0]; len(s.resume.entries) != 1 || s.resume.entries[0].Info.Title != "Series 3" {
		t.Fatalf("to continue: %+v", s.resume.entries)
	}
	d.press("C")
	d.want("the second issue", viewReader, 5)
	if d.a.book.Info().Title != "Issue #2" {
		t.Errorf("opened %s", d.a.book.Info().Title)
	}
	d.press(key.NameEnd, key.NameRightArrow, "Q", "Q")
	if d.want("its series", viewServer, 0); d.top().title != "Series 3" {
		t.Errorf("in %s", d.top().title)
	}
	k.want(t, "finished", d, 31, pagesPerIssue)
	d.press("Q")
	// The row can be reached with the keyboard, here as well.
	d.press("K")
	if !d.a.upper {
		t.Fatal("up did not go to the row")
	}
	d.press(key.NameReturn)
	if d.want("the third issue", viewReader, 0); d.a.book.Info().Title != "Issue #3" {
		t.Errorf("opened %s", d.a.book.Info().Title)
	}
	d.press(key.NameEnd, key.NameRightArrow, "Q", "Q", "Q")
	if n := len(d.a.servers[0].resume.entries); n != 0 {
		t.Errorf("%d to continue after the last issue", n)
	}
	// Without a row, the grid has the keyboard.
	d.press(key.NameEnd, key.NameReturn)
	if d.top().title != "All Libraries" {
		t.Errorf("in %s", d.top().title)
	}
}

func TestServerReadElsewhere(t *testing.T) {
	defer func(old time.Duration) { fresh = old }(fresh)
	fresh = 0
	k := newKavita(t)
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.press(key.NameReturn)
	saved := func() int {
		k.mu.Lock()
		defer k.mu.Unlock()
		return k.saves
	}

	// The window gets the focus again while the series is open.
	k.elsewhere(10, pagesPerIssue)
	d.a.Focused()
	d.settle()
	if e := d.top().entries[0]; !e.Finished {
		t.Errorf("the series still has page %d", e.Page)
	}
	// Or while a comic is.
	d.press(key.NameHome, key.NameRightArrow, key.NameReturn)
	k.elsewhere(11, 7)
	d.a.Focused()
	d.settle()
	if d.want("comic", viewComic, 0); d.a.saved != 7 || d.a.pages.read.label != "Continue from page 8" {
		t.Errorf("page %d, %q", d.a.saved, d.a.pages.read.label)
	}
	if saved() != 0 {
		t.Error("looking changed the progress")
	}
	d.press("Q")

	// Reading starts before the server has said how far the user is.
	k.elsewhere(12, 4)
	gate := make(chan struct{})
	k.mu.Lock()
	k.query = gate
	k.mu.Unlock()
	f := d.top()
	d.a.openRemote(d.a.servers[0], f, 2)
	d.a.startReading(0)
	for range 20 {
		d.frame()
		time.Sleep(time.Millisecond)
	}
	d.want("not known yet", viewReader, 0)
	if saved() != 0 {
		t.Error("the first page was saved over what the server has")
	}
	close(gate)
	d.settle()
	d.want("known", viewReader, 4)
	d.press(key.NameRightArrow, "Q")
	k.want(t, "afterwards", d, 12, 5)

	// What is read here in the meantime is not lost.
	gate = make(chan struct{})
	k.mu.Lock()
	k.query = gate
	k.mu.Unlock()
	d.a.Focused()
	d.press0(key.NameReturn, key.NameRightArrow, key.NameRightArrow)
	close(gate)
	d.settle()
	d.want("goes on", viewReader, 7)
	d.press("Q")
	k.want(t, "in the end", d, 12, 7)
}

// TestSeriesOfOne goes straight to the comic, and back past the series.
func TestSeriesOfOne(t *testing.T) {
	k := newKavita(t)
	k.alone = 2
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.press(key.NameRightArrow, key.NameReturn)
	d.want("the comic", viewComic, 0)
	d.shot("server-one-shot")
	if d.a.book.parent != "Series 2" {
		t.Errorf("part of %q", d.a.book.parent)
	}
	d.press(key.NameEscape)
	d.want("the list", viewServer, 0)
	if d.top().title != "All Libraries" {
		t.Errorf("back in %s", d.top().title)
	}
	d.press(key.NameLeftArrow, key.NameReturn)
	d.want("a series of more", viewServer, 0)
}

func TestServerCannotBeOpened(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	k := newKavita(t)
	down := true
	src := k.source()
	d.a.SetSources([]Source{{Name: "K", Open: func() (*opds.Client, error) {
		if down {
			return nil, errors.New("the command failed")
		}
		return src.Open()
	}}}, true, true)
	d.settle()
	d.press(key.NameTab)
	if d.a.servers[0].err == nil {
		t.Fatal("no error")
	}
	d.shot("server-not-opened")
	d.press(key.NameF10)
	d.press(key.NameEscape)
	down = false
	d.tap(&d.a.retry)
	if d.a.servers[0].err != nil || len(d.top().entries) != 3 {
		t.Errorf("after trying again: %v", d.a.servers[0].err)
	}
}

// The tab to start with comes from the settings, and both those and the hidden tabs can
// name one that is not there.
func TestStartTab(t *testing.T) {
	k := newKavita(t)
	start := func(c settings.Settings) *driver {
		d := newDriver(t, t.TempDir())
		d.a.Configure(c, Schemes{}, nil)
		d.a.SetSources([]Source{k.source()}, true, true)
		d.settle()
		return d
	}
	if d := start(settings.Settings{StartTab: "Kavita"}); d.a.source != 0 || len(d.a.problems) != 0 {
		t.Errorf("source %d, %v", d.a.source, d.a.problems)
	}
	if d := start(settings.Settings{StartTab: "Komga", HiddenTabs: []string{"Codex"}}); d.a.source != -1 || len(d.a.problems) != 2 {
		t.Errorf("source %d, %v", d.a.source, d.a.problems)
	}
	// One that is hidden is not shown at first.
	if d := start(settings.Settings{HiddenTabs: []string{"local"}}); d.a.source != 0 {
		t.Errorf("source %d, want the only one that is not hidden", d.a.source)
	}
}

func TestPinAgain(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k)
	s := d.a.servers[0]
	d.a.togglePin(s, nil) // Nothing is open.
	d.press(key.NameEnd, key.NameReturn)
	f := d.top()
	d.tap(&d.a.pin)
	if len(d.a.servers) != 2 {
		t.Fatalf("%d tabs", len(d.a.servers))
	}
	// Hidden, unpinned and pinned again, it is there.
	d.a.hideTab(1, true)
	d.press("P")
	if len(d.a.servers) != 1 {
		t.Fatal("still pinned")
	}
	d.a.notice.do()
	d.settle()
	if len(d.a.servers) != 2 || len(d.a.progress.View().Pins) != 1 {
		t.Error("not pinned again")
	}
	d.press("P", "P")
	if at, ok := d.a.findTab("All Libraries"); !ok || d.a.isHidden(at) {
		t.Error("the tab is hidden")
	}
	// The same one twice, or one of another server, is no tab.
	d.a.addPin(d.a.servers[1].pin)
	d.a.addPin(settings.Pin{Server: "Other", Title: "x", Page: "/x"})
	if len(d.a.servers) != 2 {
		t.Errorf("%d tabs", len(d.a.servers))
	}
	// Those of the config file come back.
	d.a.prefs.config.Pins = []settings.Pin{d.a.servers[1].pin}
	d.a.togglePin(s, f)
	if len(d.a.servers) != 1 || !strings.Contains(d.a.notice.text, "config.json") {
		t.Errorf("%d tabs, %q", len(d.a.servers), d.a.notice.text)
	}
}

// What the server sends in parts can fail, and be marked as a whole.
func TestServerParts(t *testing.T) {
	k := newKavita(t)
	k.parts = true
	d := openKavita(t, k)
	d.steps(key.NameEnd, key.NameReturn)
	hold := make(chan struct{})
	k.mu.Lock()
	k.hold = hold
	k.mu.Unlock()
	d.press0(key.NameReturn)
	d.firstPart()
	f := d.top()
	if got := d.a.folderStatus(f); got != "Loading more…" {
		t.Errorf("status %q", got)
	}
	d.queue(key.Event{Name: "U", Modifiers: key.ModShift, State: key.Press})
	d.frame()
	if got := d.a.folderStatus(f); got != "Loading the whole list…" {
		t.Errorf("status %q", got)
	}
	close(hold)
	d.settle()
	for i := range 3 {
		k.want(t, "all of them", d, 10+i, pagesPerIssue)
	}
	d.shot("server-parts")

	f.loaded, f.next, f.err = true, "", errors.New("no")
	if got := d.a.folderStatus(f); got != "Cannot load the rest" {
		t.Errorf("status %q", got)
	}
	f.err, f.next = nil, "/more"
	if got := d.a.folderStatus(f); got != "3 issues so far" {
		t.Errorf("status %q", got)
	}
}

// Marking has nothing to do for comics that are as they should be.
func TestMarkTwice(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k)
	d.steps(key.NameEnd, key.NameReturn, key.NameReturn)
	s, f := d.a.servers[0], d.top()
	d.a.markRemote(s, f, false, 0, 1, 2)
	if d.a.notice.text != "" || s.saves != 0 {
		t.Errorf("notice %q, saved %d", d.a.notice.text, s.saves)
	}
	// Keys that are about the selection first show it.
	byKeys = false
	d.press("U")
	if !byKeys || f.entries[0].Finished {
		t.Error("marked something that was not shown to be selected")
	}
	d.press("C")
	d.want("continue", viewReader, 0)
}

// Other servers do not keep the progress, so that stays on this computer.
func TestProgressOfOtherServers(t *testing.T) {
	k := newKavita(t)
	k.plain = true
	d := openKavita(t, k)
	d.steps(key.NameEnd, key.NameReturn, key.NameReturn, key.NameHome, key.NameReturn, key.NameReturn, key.NameRightArrow, key.NameRightArrow, "Q", "Q")
	f := d.top()
	if f.entries[0].Tracks() {
		t.Fatal("the server keeps the progress")
	}
	if page, ok := d.a.progress.Page(f.entries[0].ID()); !ok || page != 2 {
		t.Errorf("page %d, %v", page, ok)
	}
	d.press("R")
	if e := d.top().entries[0]; e.Page != 2 || e.Finished {
		t.Errorf("after loading again: page %d", e.Page)
	}
	d.press(key.NameHome, "U")
	d.press("R")
	if !d.top().entries[0].Finished {
		t.Error("not marked")
	}
	d.press(key.NameHome, "U")
	if _, ok := d.a.progress.Page(f.entries[0].ID()); ok {
		t.Error("still marked")
	}
}

func TestServerMenu(t *testing.T) {
	k := newKavita(t)
	k.extra = `<link rel="http://opds-spec.org/sort/new" type="application/atom+xml" href="/api/opds/SECRETKEY/series?query=new"/>
		<link xmlns:o="http://opds-spec.org/2010/catalog" xmlns:t="http://purl.org/syndication/thread/1.0" rel="http://opds-spec.org/facet" href="/api/opds/SECRETKEY/series?query=date" title="By date" t:count="7"/>`
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.size = image.Pt(130, 700) // There is no room for the buttons.
	d.settle()
	item := func(label string) {
		t.Helper()
		d.press(key.NameF10)
		d.chooseItem(label)
	}
	fetched := k.fetched["/libraries"]
	item("Load again")
	if k.fetched["/libraries"] == fetched {
		t.Error("not loaded again")
	}
	item("Pin as a tab")
	if len(d.a.servers) != 2 {
		t.Error("not pinned")
	}
	item("Unpin")
	if len(d.a.servers) != 1 {
		t.Error("not unpinned")
	}
	item("Filter, order and other lists")
	var labels []string
	for _, it := range d.a.popup.items() {
		labels = append(labels, it.label)
	}
	if want := []string{"Show", "By date (7)", "Also on this server", "New"}; !slices.Equal(labels, want) {
		t.Errorf("the menu has %q", labels)
	}
	d.chooseItem("New")
	if d.top().title != "New" {
		t.Errorf("opened %q", d.top().title)
	}
	d.a.show(-1)
	if d.a.facetMenu() != nil {
		t.Error("the library has lists of a server")
	}
}

// Servers can have lists of comics without series.
func TestServerTiles(t *testing.T) {
	k := newKavita(t)
	k.mixed = true
	k.elsewhere(31, 5)
	d := openKavita(t, k)
	s := d.a.servers[0]
	if len(s.resume.entries) != 1 || s.resume.entries[0].Stream == "" {
		t.Fatalf("to continue: %+v", s.resume.entries)
	}
	d.shot("server-continue-comic")
	if tiles := d.a.serverTiles(s); tiles[0].sub != "Page 6 of 12" || tiles[0].part != 0.5 {
		t.Errorf("%+v", tiles[0])
	}
	d.press("C")
	d.want("goes on", viewReader, 5)
}

// firstPart waits for the first part of a folder, while the next one is being loaded.
func (d *driver) firstPart() {
	d.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !d.top().loaded || !d.top().loading; d.frame() {
		if time.Now().After(deadline) {
			d.t.Fatal("the first part never came")
		}
		time.Sleep(time.Millisecond)
	}
}
