package opds

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"cbzread/internal/comic"
)

// keepBytes limits the encoded pages kept in memory, so that changing the zoom
// or opening a page from its thumbnail does not transfer it again.
const keepBytes = 64 << 20

// Book is a comic on a server. It implements comic.Book.
type Book struct {
	c      *Client
	entry  Entry
	id     string
	ctx    context.Context
	cancel context.CancelFunc

	mu    sync.Mutex
	pages map[pageKey]*page
	bytes int
	clock uint64
}

// anyWidth is asked for when there is no limit. No display needs more.
const anyWidth = 8192

type pageKey struct{ page, width int }

type page struct {
	done chan struct{} // closed when data and err are set
	data []byte
	err  error
	used uint64
}

// Open returns the comic of an entry, which must have a Stream.
func (c *Client) Open(e Entry) *Book {
	b := &Book{c: c, entry: e, id: e.ID(), pages: map[pageKey]*page{}}
	b.ctx, b.cancel = context.WithCancel(context.Background())
	return b
}

// ID identifies a comic, also in later runs. The address may contain a key, so
// the ID is a hash of it.
func (e Entry) ID() string {
	sum := sha256.Sum256([]byte(cmp.Or(e.Stream, e.File.Address)))
	return "opds:" + hex.EncodeToString(sum[:16])
}

func (b *Book) ID() string { return b.id }

func (b *Book) Info() comic.Info {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.entry.Info
}

// Describe replaces what Info returns, when more is known.
func (b *Book) Describe(i comic.Info) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entry.Info = i
}

func (b *Book) PageCount() int { return b.entry.Pages }

func (b *Book) Close() error {
	b.cancel()
	return nil
}

// Page fetches page n. If the server can, it makes the page no wider than
// width. This does not count as reading the page; see Save.
func (b *Book) Page(ctx context.Context, n, width int) ([]byte, error) {
	if n < 0 || n >= b.entry.Pages {
		return nil, fmt.Errorf("page %d out of range", n)
	}
	k := pageKey{n, width}
	if !strings.Contains(b.entry.Stream, widthMark) {
		k.width = 0
	}
	b.mu.Lock()
	b.clock++
	p := b.pages[k]
	if p == nil {
		p = &page{done: make(chan struct{})}
		b.pages[k] = p
		go b.load(k, p)
	}
	p.used = b.clock
	b.mu.Unlock()
	select {
	case <-p.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if b.ctx.Err() != nil {
		return nil, fs.ErrClosed
	}
	return p.data, p.err
}

func (b *Book) load(k pageKey, p *page) {
	data, err := b.c.image(b.ctx, pageAddress(b.entry.Stream, k.page, k.width, false), b.c.pages)
	b.mu.Lock()
	defer b.mu.Unlock()
	p.data, p.err = data, err
	close(p.done)
	if p.err != nil {
		delete(b.pages, k) // Try again when asked again.
		return
	}
	b.bytes += len(p.data)
	for b.bytes > keepBytes {
		oldest := k
		for k, p := range b.pages {
			if p.data != nil && p.used < b.pages[oldest].used {
				oldest = k
			}
		}
		b.bytes -= len(b.pages[oldest].data)
		delete(b.pages, oldest)
	}
}

// Tracks reports whether the server itself remembers the page last read.
func (e Entry) Tracks() bool {
	u, err := url.Parse(e.Stream)
	return err == nil && (isKavita(e.Stream) || progressSwitch(u.Query()) != "")
}

// Save tells the server, in the background, that page n was read.
func (b *Book) Save(n int) {
	if n == b.entry.Pages-1 && isKavita(b.entry.Stream) {
		// Only this makes the comic count as read. It returns the last page.
		n++
	}
	b.c.enqueue(save{b.id, pageAddress(b.entry.Stream, n, 320, true)})
}

// isKavita recognizes Kavita's page links. Kavita saves progress whenever a
// page is fetched, unless told not to.
func isKavita(stream string) bool {
	u, err := url.Parse(stream)
	return err == nil && strings.Contains(u.Path, "/api/opds/") && strings.HasSuffix(u.Path, "/image") &&
		u.Query().Has("chapterId") && u.Query().Has("pageNumber")
}

// progressSwitch returns the parameter that makes Codex save progress.
func progressSwitch(q url.Values) string {
	for _, name := range []string{"read_state", "bookmark"} {
		if q.Has(name) {
			return name
		}
	}
	return ""
}

// pageAddress fills in a page's address. Fetching it must not change the
// progress on the server unless read is set, as far as the server allows that.
func pageAddress(stream string, n, width int, read bool) string {
	s := strings.ReplaceAll(stream, pageMark, strconv.Itoa(n))
	if width <= 0 {
		width = anyWidth
	}
	s = strings.ReplaceAll(s, widthMark, strconv.Itoa(width))
	u, err := url.Parse(s)
	if err != nil || read {
		return s
	}
	q := u.Query()
	if isKavita(stream) {
		q.Set("saveProgress", "false")
	} else if name := progressSwitch(q); name != "" {
		q.Set(name, "false")
	} else {
		return s
	}
	u.RawQuery = q.Encode()
	return u.String()
}
