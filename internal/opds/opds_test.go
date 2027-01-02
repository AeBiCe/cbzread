package opds

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const kavita = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xmlns:p5="http://vaemendis.net/opds-pse/ns">
  <title>Batman - Storyline</title>
  <link rel="search" type="application/opensearchdescription+xml" href="/api/opds/KEY/search"/>
  <link rel="next" type="application/atom+xml" href="/api/opds/KEY/series?query=a&amp;amp;pageNumber=2"/>
  <entry><title>Continue Reading from: Issue #2</title>
    <link rel="http://vaemendis.net/opds-pse/stream" type="image/jpeg" p5:count="20" p5:lastRead="4" href="/api/opds/KEY/image?libraryId=1&amp;chapterId=2&amp;pageNumber={pageNumber}"/></entry>
  <entry><title>⬤ Issue #1</title><summary>File Type: zip - 30 MB     Summary: Gotham.&#10;At night.</summary>
    <author><name>A. Writer</name></author><author><name>B. Writer</name></author>
    <link rel="http://opds-spec.org/image" href="/api/image/chapter-cover?chapterId=1&amp;apiKey=KEY"/>
    <link rel="http://opds-spec.org/acquisition/open-access" type="application/zip" p5:count="22" href="/api/opds/KEY/download"/>
    <link rel="http://vaemendis.net/opds-pse/stream" type="image/jpeg" p5:count="22" p5:lastRead="22" href="/api/opds/KEY/image?libraryId=1&amp;chapterId=1&amp;pageNumber={pageNumber}"/></entry>
  <entry><title>Issue #2</title><summary>File Type: zip - 30 MB</summary>
    <link rel="http://vaemendis.net/opds-pse/stream" type="image/jpeg" p5:count="20" p5:lastRead="4" href="/api/opds/KEY/image?libraryId=1&amp;chapterId=2&amp;pageNumber={pageNumber}"/></entry>
  <entry><title>Elsewhere</title><link rel="subsection" type="application/atom+xml" href="https://evil.example/feed"/></entry>
</feed>`

func parse(t *testing.T, data string) *Feed {
	t.Helper()
	base, _ := url.Parse("https://comics.example/api/opds/KEY/series/7")
	f, err := parseFeed([]byte(data), base)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestKavitaFeed(t *testing.T) {
	f := parse(t, kavita)
	if f.Next != "https://comics.example/api/opds/KEY/series?query=a&pageNumber=2" {
		t.Errorf("next = %s", f.Next)
	}
	if len(f.Entries) != 3 {
		t.Fatalf("%d entries", len(f.Entries))
	}
	a, b, c := f.Entries[0], f.Entries[1], f.Entries[2]
	if a.Info.Title != "Issue #1" || a.Info.Summary != "Gotham.\nAt night." || a.Info.Writer != "A. Writer, B. Writer" ||
		!a.Finished || a.Page != 21 || a.Pages != 22 || a.Thumb != a.Cover || a.Cover == "" || !a.Tracks() {
		t.Errorf("first entry: %+v", a)
	}
	// Kavita counts from zero.
	if b.Info.Title != "Issue #2" || b.Info.Summary != "" || b.Page != 4 || b.Finished {
		t.Errorf("second entry: %+v", b)
	}
	if c.Feed != "" {
		t.Error("a link to another server was kept")
	}
	if got := pageAddress(b.Stream, 7, 100, false); got != "https://comics.example/api/opds/KEY/image?chapterId=2&libraryId=1&pageNumber=7&saveProgress=false" {
		t.Error(got)
	}
	if got := pageAddress(b.Stream, 7, 100, true); strings.Contains(got, "saveProgress") || !strings.Contains(got, "pageNumber=7") {
		t.Error(got)
	}
}

func TestOtherFeeds(t *testing.T) {
	f := parse(t, `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:pse="http://vaemendis.net/opds-pse/ns">
	  <entry><title>Codex</title><content type="html">&lt;p&gt;One &amp;amp; two&lt;/p&gt;three</content>
	    <link rel="http://vaemendis.net/opds-pse/stream" pse:count="9" pse:lastRead="3" href="../bin/5/{pageNumber}/page.jpg?read_state=1"/></entry>
	  <entry><title>Generic</title>
	    <link rel="http://vaemendis.net/opds-pse/stream" pse:count="9" href="/p?page={pageNumber}&amp;width={maxWidth}"/></entry>
	  <entry><title>Folder</title><content type="html">&lt;b&gt;One&lt;/b&gt; &amp;amp; two&lt;br/&gt;three</content>
	    <link rel="alternate" type="application/atom+xml;type=entry;profile=opds-catalog" href="/x"/>
	    <link rel="subsection" type="application/atom+xml;profile=opds-catalog;kind=navigation" href="/sub"/></entry>
	  <entry><title>Too many</title><link rel="http://vaemendis.net/opds-pse/stream" pse:count="999999" href="/p?page={pageNumber}"/></entry>
	  <entry><title>Bad address</title><link rel="http://vaemendis.net/opds-pse/stream" pse:count="5" href="//evil.example/{pageNumber}"/></entry>
	</feed>`)
	codex, generic, folder := f.Entries[0], f.Entries[1], f.Entries[2]
	if codex.Page != 2 || codex.Finished || !codex.Tracks() {
		t.Errorf("codex: %+v", codex)
	}
	if got := pageAddress(codex.Stream, 4, 0, false); got != "https://comics.example/api/opds/KEY/bin/5/4/page.jpg?read_state=false" {
		t.Error(got)
	}
	if got := pageAddress(generic.Stream, 0, 160, false); got != "https://comics.example/p?page=0&width=160" || generic.Tracks() || generic.Page != -1 {
		t.Error(got)
	}
	if folder.Feed != "https://comics.example/sub" || folder.Info.Summary != "One & two\nthree" {
		t.Errorf("folder: %+v", folder)
	}
	for _, e := range f.Entries[3:] {
		if e.Stream != "" {
			t.Errorf("accepted %+v", e)
		}
	}
}

func TestAddress(t *testing.T) {
	for address, ok := range map[string]bool{
		"https://a.example/opds": true, " https://u:p@a.example ": true, "http://a.example/SECRET": false,
		"ftp://a.example/SECRET": false, "a.example/SECRET": false, "https://a.example:x/SECRET": false, "": false,
	} {
		_, err := New(address, false)
		if (err == nil) != ok {
			t.Errorf("%q: %v", address, err)
		}
		if err != nil && strings.Contains(err.Error(), "SECRET") {
			t.Errorf("the error shows the key: %v", err)
		}
	}
	if _, err := New("http://a.example", true); err != nil {
		t.Error(err)
	}
}

func client(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	c, err := New(strings.Replace(s.URL, "http://", "http://me:pw@", 1)+"/SECRET", true)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStaysOnServer(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("another server was contacted")
	}))
	defer other.Close()
	ctx := context.Background()
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if user, pw, _ := r.BasicAuth(); user != "me" || pw != "pw" {
			t.Error("no password")
		}
		switch r.URL.Path {
		case "/SECRET":
			http.Redirect(w, r, "/moved", http.StatusFound)
		case "/moved":
			w.Write([]byte(kavita))
		default:
			http.Redirect(w, r, other.URL+"/x", http.StatusFound)
		}
	})
	if _, err := c.Feed(ctx, c.Root()); err != nil {
		t.Error(err)
	}
	if strings.Contains(c.Root(), "pw") {
		t.Error("the root has the password")
	}
	for _, address := range []string{c.Root() + "/away", other.URL + "/direct"} {
		_, err := c.Cover(ctx, address)
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("err = %v", err)
		}
	}
}

func TestErrorsHideTheAddress(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/401"):
			w.WriteHeader(401)
		case strings.HasSuffix(r.URL.Path, "/503"):
			w.WriteHeader(503)
		case strings.HasSuffix(r.URL.Path, "/login"):
			w.Write([]byte("<html><body>Log in<br></body></html>"))
		default:
			panic(http.ErrAbortHandler)
		}
	})
	for path, temporary := range map[string]bool{"/401": false, "/503": true, "/login": false, "/cut": true} {
		_, err := c.Feed(context.Background(), c.Root()+path)
		var e *Error
		if !errors.As(err, &e) || e.Temporary() != temporary || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "pw") {
			t.Errorf("%s: %v", path, err)
		}
	}
	// A certificate that is not trusted.
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	c, _ = New(s.URL+"/SECRET", false)
	if _, err := c.Feed(context.Background(), c.Root()); err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("untrusted certificate: %v", err)
	}
}

func TestLimit(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		block := make([]byte, 1<<20)
		for {
			if _, err := w.Write(block); err != nil {
				return
			}
		}
	})
	if _, err := c.Feed(context.Background(), c.Root()); err == nil || !strings.Contains(err.Error(), "too much") {
		t.Errorf("err = %v", err)
	}
}

func TestSearch(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			w.Write([]byte(`<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
				<Url type="text/html" template="/web?q={searchTerms}"/>
				<Url type="application/atom+xml" template="/series?query={searchTerms}&amp;page={startPage?}"/></OpenSearchDescription>`))
		case "/series":
			if q := r.URL.Query().Get("query"); q != "a&b c+d" {
				t.Errorf("searched for %q", q)
			}
			w.Write([]byte(kavita))
		default:
			t.Errorf("asked for %s", r.URL)
		}
	})
	root, _ := url.Parse(c.Root())
	for _, search := range []string{"/search", "/series?query={searchTerms}"} {
		if _, err := c.Search(context.Background(), resolve(root, search), "a&b c+d"); err != nil {
			t.Error(err)
		}
	}
}

func TestBook(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	down := 0
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		q := r.URL.Query()
		asked = append(asked, q.Get("pageNumber")+q.Get("saveProgress"))
		if down > 0 {
			down--
			w.WriteHeader(503)
			return
		}
		w.Write([]byte("page"))
	})
	root, _ := url.Parse(c.Root())
	e := Entry{Pages: 5, Stream: resolve(root, "/api/opds/K/image?chapterId=1&pageNumber={pageNumber}")}
	b := c.Open(e)
	if strings.Contains(b.ID(), "chapterId") {
		t.Error("the ID shows the address")
	}
	want := func(what string, pages ...string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if strings.Join(asked, " ") != strings.Join(pages, " ") {
			t.Errorf("%s: asked for %q, want %q", what, asked, pages)
		}
		asked = nil
	}
	// The same page for two uses is one transfer.
	var wg sync.WaitGroup
	for _, width := range []int{160, 1000} {
		wg.Go(func() {
			if data, err := b.Page(context.Background(), 2, width); err != nil || string(data) != "page" {
				t.Errorf("%q, %v", data, err)
			}
		})
	}
	wg.Wait()
	want("page", "2false")

	down = 1
	b.Save(3)
	c.Close(5 * time.Second)
	want("save, tried twice", "3", "3")
	b.Save(4)
	c.Close(5 * time.Second)
	want("the last page finishes the comic", "5")

	b.Close()
	if _, err := b.Page(context.Background(), 1, 0); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("closed: %v", err)
	}
}

func FuzzFeed(f *testing.F) {
	f.Add([]byte(kavita))
	base, _ := url.Parse("https://comics.example/api/opds/KEY")
	f.Fuzz(func(t *testing.T, data []byte) {
		feed, err := parseFeed(data, base)
		if err != nil {
			return
		}
		addresses := []string{feed.Next, feed.Search}
		for _, e := range feed.Entries {
			addresses = append(addresses, e.Cover, e.Thumb, e.Feed, e.Stream)
			if e.Page >= max(e.Pages, 0) && e.Page != -1 {
				t.Errorf("page %d of %d", e.Page, e.Pages)
			}
			if e.Stream != "" {
				addresses = append(addresses, pageAddress(e.Stream, 3, 100, false), pageAddress(e.Stream, 3, 100, true))
			}
		}
		for _, a := range addresses {
			if a == "" {
				continue
			}
			if u, err := url.Parse(a); err != nil || !sameOrigin(u, base) {
				t.Errorf("address %q leads elsewhere", a)
			}
		}
	})
}

func TestReference(t *testing.T) {
	for root, address := range map[string]string{
		"https://a.example/api/opds/SECRETKEY":               "https://a.example/api/opds/SECRETKEY/libraries/2?pageNumber=1",
		"https://a.example/sub/api/opds/SECRETKEY/":          "https://a.example/sub/api/opds/SECRETKEY/collections/7",
		"https://a.example/api/opds?key=SECRETKEY":           "https://a.example/api/opds/x?key=SECRETKEY&n=1",
		"https://user:SECRETKEY@a.example/opds/v1.2/catalog": "https://a.example/opds/v1.2/libraries/x%20y",
	} {
		c, err := New(root, false)
		if err != nil {
			t.Fatal(err)
		}
		ref := c.Reference(address)
		if strings.Contains(ref, "SECRETKEY") || strings.Contains(ref, "a.example") {
			t.Errorf("%s has a secret", ref)
		}
		if got := c.Address(ref); got != address {
			t.Errorf("%s became %s", address, got)
		}
	}
	c, _ := New("https://a.example/opds", false)
	if got := c.Address("//evil.example/x"); got != "" {
		t.Errorf("accepted %s", got)
	}
}

func TestAcquisition(t *testing.T) {
	link := func(rel, kind, href, more string) string {
		return `<entry><title>A</title><link rel="http://opds-spec.org/acquisition` + rel + `" type="` + kind + `" href="` + href + `"` + more + `</entry>`
	}
	f := parse(t, `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:opds="http://opds-spec.org/2010/catalog">`+
		link("/open-access", "application/x-cbz", "/d/1", ` title="One%20%231.cbz"/>`)+ // Kavita
		link("", "application/vnd.comicbook+zip", "/d/Two.cbz", ` length="70"/>`)+ // Codex
		link("", "application/zip", "/d/3", "/>")+ // Komga
		link("", "application/octet-stream", "/d/Four.cbz", "/>")+
		link("", "application/x-cbr", "/d/5.cbr", "/>")+
		link("", "application/epub+zip", "/d/6", "/>")+
		link("/buy", "application/x-cbz", "https://shop.example/7", "/>")+
		link("", "application/x-cbz", "https://evil.example/8.cbz", "/>")+
		link("", "application/zip", "/d/9", `><opds:indirectAcquisition type="application/x-cbz"/></link>`)+
		link("/sample", "application/x-cbz", "/d/10.cbz", "/>")+
		`<entry><title>A</title><link rel="collection" type="application/atom+xml" href="/series/1"/>
		 <link rel="http://opds-spec.org/acquisition" type="application/x-cbz" href="/d/11"/>
		 <link rel="http://opds-spec.org/image/thumbnail" type="image/png" href="data:image/png;base64,QUJD"/></entry>`+
		`</feed>`)
	for i, want := range []struct {
		address, name string
		size          int64
		why           string
	}{
		{"/d/1", "One #1", 0, ""}, {"/d/Two.cbz", "Two", 70, ""}, {"/d/3", "", 0, ""}, {"/d/Four.cbz", "Four", 0, ""},
		{"", "", 0, "CBR"}, {"", "", 0, "EPUB"}, {"", "", 0, "website"}, {"", "", 0, "website"}, {"", "", 0, "website"}, {"", "", 0, "does not let"},
		{"/d/11", "", 0, ""},
	} {
		e := f.Entries[i]
		if want.address != "" {
			want.address = "https://comics.example" + want.address
		}
		if e.File != (File{want.address, want.name, want.size}) || !strings.Contains(e.Why(), want.why) || (want.why == "") != e.Downloads() {
			t.Errorf("%d: %+v, %q", i+1, e.File, e.Why())
		}
	}
	last := f.Entries[10]
	if last.Feed != "" {
		t.Error("a comic became a folder, because it says what series it is in")
	}
	c, _ := New("https://comics.example", false)
	if data, err := c.Cover(context.Background(), last.Thumb); string(data) != "ABC" {
		t.Error(data, err)
	}
	// Names must not get the file out of its folder.
	for name, want := range map[string]string{"../../etc/x.cbz": "x", `..\\..\\y.CBZ`: "y", "a%2Fb.cbz": "b", ".cbz": "", "notes.txt": "", "..": ""} {
		if got := fileName(name); got != want {
			t.Errorf("%q: %q", name, got)
		}
	}
}

func TestFacets(t *testing.T) {
	f := parse(t, `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:opds="http://opds-spec.org/2010/catalog" xmlns:thr="http://purl.org/syndication/thread/1.0">
	  <link rel="http://opds-spec.org/facet" href="/a" title="Name" opds:facetGroup="Order" opds:activeFacet="true"/>
	  <link rel="http://opds-spec.org/facet" href="/b" title="Date" opds:facetGroup="Order" thr:count="12"/>
	  <link rel="http://opds-spec.org/facet" href="https://evil.example/" title="Evil"/>
	  <link rel="http://opds-spec.org/sort/new" type="application/atom+xml" href="/new"/>
	  <link rel="http://opds-spec.org/featured" type="application/atom+xml" href="/best" title="Our best"/>
	  <link rel="start" type="application/atom+xml" href="/"/>
	</feed>`)
	const at = "https://comics.example"
	if want := []Link{{"Name", "Order", at + "/a", true, 0}, {"Date", "Order", at + "/b", false, 12}}; !slices.Equal(f.Facets, want) {
		t.Errorf("%+v", f.Facets)
	}
	if want := []Link{{Title: "New", Address: at + "/new"}, {Title: "Our best", Address: at + "/best"}}; !slices.Equal(f.Lists, want) {
		t.Errorf("%+v", f.Lists)
	}
}

func TestDownload(t *testing.T) {
	old := stalled
	stalled = 200 * time.Millisecond
	defer func() { stalled = old }()
	hang := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/named":
			w.Header().Set("Content-Disposition", `attachment; filename="x.cbz"; filename*=UTF-8''Caf%C3%A9%201.cbz`)
			w.Write(bytes.Repeat([]byte("ab"), 1e6))
		case "/plain":
			w.Write([]byte("abc"))
		case "/refused":
			w.WriteHeader(http.StatusForbidden)
		case "/short":
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("abc"))
		case "/hangs":
			w.Write([]byte("abc"))
			w.(http.Flusher).Flush()
			<-hang
		case "/entry":
			io.WriteString(w, `<entry xmlns="http://www.w3.org/2005/Atom"><title>B</title><summary>All of it</summary><author><name>W</name></author>
				<link rel="http://opds-spec.org/acquisition" type="application/x-cbz" href="/plain"/></entry>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer s.Close()
	defer close(hang)
	c, err := New(s.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) (name string, size int64, n int, err error) {
		var buf bytes.Buffer
		e := Entry{File: File{Address: s.URL + path}}
		e.Info.Title = "Title"
		last := int64(0)
		err = c.Download(context.Background(), e, func(a string, b int64) (io.Writer, error) {
			name, size = a, b
			return &buf, nil
		}, func(done int64) { last = done })
		if last != int64(buf.Len()) {
			t.Errorf("%s: says %d of %d", path, last, buf.Len())
		}
		return name, size, buf.Len(), err
	}
	if name, _, n, err := get("/named"); name != "Café 1" || n != 2e6 || err != nil {
		t.Error(name, n, err)
	}
	if name, size, n, err := get("/plain"); name != "Title" || size != 3 || n != 3 || err != nil {
		t.Error(name, size, n, err)
	}
	for path, want := range map[string]string{"/refused": "may not be allowed to download", "/short": "unexpected EOF", "/hangs": "too long", "/gone": ErrMissing.Error()} {
		if _, _, _, err := get(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", path, err)
		}
	}
	e := Entry{Full: s.URL + "/entry"}
	e.Info.Title = "B, from the feed"
	if e, err = c.Complete(context.Background(), e); err != nil || !e.Downloads() || e.Info.Summary != "All of it" || e.Info.Writer != "W" || e.Info.Title != "B, from the feed" {
		t.Errorf("%+v, %v", e, err)
	}
}
