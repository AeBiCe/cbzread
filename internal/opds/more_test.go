package opds

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"cbzread/internal/comic"
)

const xmlHead = `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:p="http://vaemendis.net/opds-pse/ns">`

func TestEntryDetails(t *testing.T) {
	f := parse(t, xmlHead+`
		<entry><title></title><issued>2019-04</issued><category term="scifi"/><category term="x" label="Drama"/>
			<summary type="xhtml"><div>One<br/>two</div></summary>
			<link rel="http://opds-spec.org/image" type="image/svg+xml" href="/a.svg"/>
			<link rel="http://opds-spec.org/image" type="image/png" href="/a.png"/>
			<link type="application/atom+xml" href=""/></entry></feed>`)
	e := f.Entries[0]
	if e.Info.Title != "Untitled" || e.Info.Year != "2019" || e.Info.Genre != "scifi, Drama" || e.Info.Summary != "One\ntwo" {
		t.Errorf("%+v", e.Info)
	}
	if !strings.HasSuffix(e.Cover, "/a.png") || e.Feed != "" {
		t.Errorf("cover %q, feed %q", e.Cover, e.Feed)
	}
	base, _ := url.Parse("https://a.example/")
	if _, err := parseFeed([]byte(xmlHead+strings.Repeat("<entry/>", maxEntries+1)+"</feed>"), base); err == nil {
		t.Error("too many entries")
	}
	if (Entry{Feed: "%zz"}).IsUnfinished() || (Entry{Feed: "%zz"}).IsSeries() || pathOf("%zz") != "" {
		t.Error("an address that is none")
	}
}

func TestEmbeddedPicture(t *testing.T) {
	if b, err := embeddedImage("data:image/png;base64,aGk="); err != nil || string(b) != "hi" {
		t.Errorf("%q, %v", b, err)
	}
	for _, a := range []string{"data:image/png;base64", "data:image/png,aGk=", "data:image/png;base64,?"} {
		if _, err := embeddedImage(a); err == nil {
			t.Error(a)
		}
	}
}

func TestComplete(t *testing.T) {
	answer := ""
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if answer == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, answer)
	})
	e := Entry{Full: c.Root() + "/1", Page: -1}
	if _, err := c.Complete(context.Background(), e); err == nil {
		t.Error("nothing there")
	}
	answer = "<html>log in</html>"
	if _, err := c.Complete(context.Background(), e); err == nil {
		t.Error("something else")
	}
	entry := `<title>x</title><summary>All of it</summary><link rel="http://opds-spec.org/image" type="image/png" href="/a.png"/>
		<link rel="http://vaemendis.net/opds-pse/stream" p:count="3" href="/s?n={pageNumber}"/><link rel="http://opds-spec.org/acquisition" type="application/x-cbz" href="/a.cbz"/></entry>`
	for _, answer = range []string{xmlHead + "<entry>" + entry + "</feed>", `<entry xmlns="http://www.w3.org/2005/Atom" xmlns:p="http://vaemendis.net/opds-pse/ns">` + entry} {
		got, err := c.Complete(context.Background(), e)
		if err != nil || got.Info.Summary != "All of it" || got.Pages != 3 || !got.Downloads() || got.Cover == "" || got.Full != "" {
			t.Errorf("%+v, %v", got, err)
		}
	}
}

func TestSearchFails(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/none" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, `<OpenSearchDescription><Url type="text/html" template="/x?q={searchTerms}"/></OpenSearchDescription>`)
	})
	for _, path := range []string{"/none", "/page"} {
		if _, err := c.Search(context.Background(), strings.TrimSuffix(c.Root(), "/SECRET")+path, "x"); err == nil {
			t.Errorf("%s can be searched", path)
		}
	}
}

func TestClientLimits(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SECRET/around":
			http.Redirect(w, r, "/SECRET/around", http.StatusFound)
		case "/SECRET/half":
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("half"))
		}
	})
	for _, what := range []string{"around", "half"} {
		if _, err := c.Feed(context.Background(), c.Root()+"/"+what); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := c.Feed(context.Background(), "http://%zz/"); err == nil {
		t.Error("an address that is none")
	}
	if c.Reference("%zz") != "" {
		t.Error("something to store for an address that is none")
	}
}

// A server that never answers does not keep the program from ending.
func TestCloseGivesUp(t *testing.T) {
	gate := make(chan bool)
	c := client(t, func(w http.ResponseWriter, r *http.Request) { <-gate })
	t.Cleanup(func() { close(gate) })
	failed := make(chan error, 1)
	c.SaveFailed = func(err error) { failed <- err }
	c.Open(Entry{Pages: 3, Stream: c.Root() + "/api/opds/K/image?chapterId=1&pageNumber=" + pageMark}).Save(1)
	c.Close(10 * time.Millisecond)
	select {
	case err := <-failed:
		if !strings.Contains(err.Error(), "in time") {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("nobody was told")
	}
}

func TestAheadIsDropped(t *testing.T) {
	gate := make(chan bool)
	c := client(t, func(w http.ResponseWriter, r *http.Request) { <-gate })
	t.Cleanup(func() { close(gate) })
	ahead := c.FetchAhead(context.Background(), c.Root())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.FeedFrom(ctx, ahead, c.Root()); err == nil {
		t.Error("no error")
	}
}

// Only the pages used last are kept.
func TestPagesAreDropped(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 20<<20)
	c := client(t, func(w http.ResponseWriter, r *http.Request) { w.Write(big) })
	b := c.Open(Entry{Pages: 5, Stream: c.Root() + "/x?n=" + pageMark})
	defer b.Close()
	for n := range 5 {
		if _, err := b.Page(context.Background(), n, 0); err != nil {
			t.Fatal(err)
		}
	}
	b.mu.Lock()
	if b.bytes > keepBytes || len(b.pages) != 3 || b.pages[pageKey{4, 0}] == nil {
		t.Errorf("%d pages with %d bytes", len(b.pages), b.bytes)
	}
	b.mu.Unlock()
	for _, n := range []int{-1, 5} {
		if _, err := b.Page(context.Background(), n, 0); err == nil {
			t.Errorf("there is a page %d", n)
		}
	}
	b.Describe(comic.Info{Title: "New"})
	if b.Info().Title != "New" {
		t.Errorf("%+v", b.Info())
	}
}

func TestDownloadLimits(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("comic")); w.(http.Flusher).Flush() })
	e := Entry{File: File{Address: c.Root() + "/a.cbz", Size: maxFileBytes + 1}}
	none := func(int64) {}
	if err := c.Download(context.Background(), e, nil, none); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("a size that is too large: %v", err)
	}
	e.File.Size = 0
	full := errors.New("the disk is full")
	r, w := io.Pipe()
	r.CloseWithError(full)
	if err := c.Download(context.Background(), e, func(string, int64) (io.Writer, error) { return w, nil }, none); !errors.Is(err, full) {
		t.Errorf("%v", err)
	}
	if err := c.Download(context.Background(), e, func(string, int64) (io.Writer, error) { return nil, full }, none); !errors.Is(err, full) {
		t.Errorf("%v", err)
	}
}
