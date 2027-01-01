package pix

import (
	"context"
	"errors"
	"image"
	"io/fs"
	"runtime"
	"sync"
	"time"

	"gioui.org/op/paint"
)

// TileHeight is the height of every tile of an Image, except possibly the
// last. Small tiles keep each texture upload short, so tall pages do not stall
// a frame, and keep webtoon strips under the GPU's texture size limit.
const TileHeight = 512

// Image is a decoded page, cut into horizontal tiles.
type Image struct {
	Size  image.Point
	Tiles []paint.ImageOp
}

// Use is what an image is for. Each use is cached separately, so that showing
// a thumbnail does not replace the full page.
type Use uint8

const (
	Reading Use = iota
	Thumb
	Cover
	Small   // smaller than a thumbnail
	Blurred // a thumbnail that does not give the story away
	Large   // for enlarging a part of it
)

// Key identifies one use of a page.
type Key struct {
	Book string
	Page int
	Use  Use
}

// Fetch returns the encoded bytes of an image.
type Fetch func(ctx context.Context) ([]byte, error)

// retryAfter is how long a temporary error, such as a network failure, lasts
// at least.
const retryAfter = 5 * time.Second

type entry struct {
	img      *Image
	err      error
	box      image.Point // the box img or err was made for
	bytes    int
	lastUsed uint64
	retry    time.Time // when to try again after a temporary error
}

type request struct {
	key   Key
	box   image.Point
	fetch Fetch
	frame uint64
}

// Cache loads images in the background, and keeps recent ones up to a memory
// limit.
type Cache struct {
	ctx    context.Context
	cancel context.CancelFunc
	notify func()
	limit  int

	mu      sync.Mutex
	changed *sync.Cond // broadcast when queue, memory or ctx changes
	frame   uint64
	entries map[Key]*entry
	bytes   int
	queue   []*request // most urgent first
	queued  map[Key]*request
	busy    map[Key]bool
	memory  int // for decoding right now
}

// NewCache returns a cache holding about limit bytes. It calls notify, from
// any goroutine, when an image becomes available.
func NewCache(limit int, notify func()) *Cache {
	c := &Cache{
		notify:  notify,
		limit:   limit,
		entries: map[Key]*entry{},
		queued:  map[Key]*request{},
		busy:    map[Key]bool{},
	}
	c.changed = sync.NewCond(&c.mu)
	c.ctx, c.cancel = context.WithCancel(context.Background())
	// Leave some processors for drawing.
	for range min(max(runtime.NumCPU()/2, 2), 8) {
		go c.work()
	}
	return c
}

// Close stops all loading.
func (c *Cache) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancel()
	c.changed.Broadcast()
}

// Get returns the image for k, scaled down if needed to fit box. If it is not ready, Get
// queues it and returns the previous size, if there is one, or nil. Within a
// frame, images asked for first load first.
func (c *Cache) Get(k Key, box image.Point, fetch Fetch) (*Image, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[k]
	if e != nil {
		e.lastUsed = c.frame
		if e.box == box && (e.retry.IsZero() || time.Now().Before(e.retry)) {
			return e.img, e.err
		}
	}
	if r := c.queued[k]; r != nil {
		r.box, r.fetch, r.frame = box, fetch, c.frame
	} else if !c.busy[k] {
		r := &request{key: k, box: box, fetch: fetch, frame: c.frame}
		c.queued[k] = r
		c.queue = append(c.queue, r)
		c.changed.Broadcast()
	}
	if e != nil {
		if e.box == box {
			return e.img, e.err // Until it has been tried again.
		}
		return e.img, nil
	}
	return nil, nil
}

// Retry forgets what went wrong, so that it is tried again at once.
func (c *Cache) Retry() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.entries {
		if e.err != nil {
			c.bytes -= e.bytes
			delete(c.entries, k)
		}
	}
}

// Peek returns the image for k if there is one, of any size, without loading
// anything.
func (c *Cache) Peek(k Key) *Image {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[k]
	if e == nil {
		return nil
	}
	e.lastUsed = c.frame
	return e.img
}

// EndFrame marks the end of a frame. Requests that were not repeated in the
// latest frame are no longer on screen, and are dropped before they start.
func (c *Cache) EndFrame() {
	c.mu.Lock()
	defer c.mu.Unlock()
	keep := c.queue[:0]
	for _, r := range c.queue {
		if r.frame == c.frame {
			keep = append(keep, r)
		} else {
			delete(c.queued, r.key)
		}
	}
	clear(c.queue[len(keep):])
	c.queue = keep
	c.evict()
	c.frame++
}

// evict drops the least recently used images until the cache is within its
// limit. It never drops images used in the current frame.
func (c *Cache) evict() {
	for c.bytes > c.limit {
		var oldest *entry
		var key Key
		for k, e := range c.entries {
			if e.lastUsed < c.frame && e.bytes > 0 && (oldest == nil || e.lastUsed < oldest.lastUsed) {
				oldest, key = e, k
			}
		}
		if oldest == nil {
			return
		}
		c.bytes -= oldest.bytes
		delete(c.entries, key)
	}
}

func (c *Cache) work() {
	for {
		c.mu.Lock()
		for len(c.queue) == 0 && c.ctx.Err() == nil {
			c.changed.Wait()
		}
		if c.ctx.Err() != nil {
			c.mu.Unlock()
			return
		}
		r := c.queue[0]
		c.queue = append(c.queue[:0], c.queue[1:]...)
		delete(c.queued, r.key)
		c.busy[r.key] = true
		c.mu.Unlock()

		img, err := c.load(r)

		c.mu.Lock()
		delete(c.busy, r.key)
		// A closed file only means that the user left the book meanwhile.
		if c.ctx.Err() == nil && !errors.Is(err, fs.ErrClosed) {
			if old := c.entries[r.key]; old != nil {
				c.bytes -= old.bytes
			}
			e := &entry{img: img, err: err, box: r.box, lastUsed: c.frame}
			var t interface{ Temporary() bool }
			if errors.As(err, &t) && t.Temporary() {
				e.retry = time.Now().Add(retryAfter)
			}
			if img != nil {
				e.bytes = 4 * img.Size.X * img.Size.Y
			}
			c.entries[r.key] = e
			c.bytes += e.bytes
		}
		c.mu.Unlock()
		c.notify()
	}
}

// Decode loads an image without keeping it, scaled down if needed to fit box.
func (c *Cache) Decode(ctx context.Context, fetch Fetch, box image.Point) (*image.RGBA, error) {
	data, err := fetch(ctx)
	if err != nil {
		return nil, err
	}
	size, err := Size(data)
	if err != nil {
		return nil, err
	}
	n, err := cost(data, size)
	if err != nil {
		return nil, err
	}
	to := result(size, box)
	n += 4 * to.X * to.Y
	if err := c.acquire(n); err != nil {
		return nil, err
	}
	defer c.release(n)
	return decode(data, box)
}

func (c *Cache) load(r *request) (*Image, error) {
	rgba, err := c.Decode(c.ctx, r.fetch, r.box)
	if err != nil {
		return nil, err
	}
	if r.key.Use == Blurred {
		blur(rgba)
	}
	img := &Image{Size: rgba.Rect.Size()}
	for y := 0; y < img.Size.Y; y += TileHeight {
		tile := rgba.SubImage(image.Rect(0, y, img.Size.X, min(y+TileHeight, img.Size.Y)))
		img.Tiles = append(img.Tiles, paint.NewImageOp(tile))
	}
	return img, nil
}

// acquire limits how much memory decoding takes at once, so that a comic full of
// huge images cannot exhaust it.
func (c *Cache) acquire(n int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.memory > 0 && c.memory+n > maxBytes && c.ctx.Err() == nil {
		c.changed.Wait()
	}
	if err := c.ctx.Err(); err != nil {
		return err
	}
	c.memory += n
	return nil
}

func (c *Cache) release(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.memory -= n
	c.changed.Broadcast()
}

// Idle reports whether nothing is loading or waiting to load.
func (c *Cache) Idle() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.queue) == 0 && len(c.busy) == 0
}
