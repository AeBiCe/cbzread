package pix

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"io/fs"
	"strings"
	"testing"
	"time"
)

// pngWith puts a chunk after the header of a PNG.
func pngWith(t *testing.T, img image.Image, name string, data []byte, interlaced bool) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	all := b.Bytes()
	const end = 8 + 8 + 13 + 4 // the signature and the header
	head := bytes.Clone(all[:end])
	if interlaced {
		head[28] = 1
		binary.BigEndian.PutUint32(head[29:], crc32.ChecksumIEEE(head[12:29]))
	}
	if name == "" {
		return append(head, all[end:]...)
	}
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	chunk = append(append(chunk, name...), data...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return append(append(head, chunk...), all[end:]...)
}

func TestCostOfFormats(t *testing.T) {
	size := image.Rect(0, 0, 8, 8)
	webp := func(s string) []byte {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var moving bytes.Buffer
	gif.Encode(&moving, image.NewPaletted(size, color.Palette{color.Black, color.White}), nil)
	// The header of a JPEG with four colors, which is all that is looked at.
	cmyk := []byte{0xff, 0xd8, 0xff, 0xc0, 0, 20, 8, 0, 8, 0, 8, 4, 1, 0x11, 0, 2, 0x11, 0, 3, 0x11, 0, 4, 0x11, 0,
		0xff, 0xda, 0, 2}
	for name, c := range map[string]struct {
		data []byte
		want int
	}{
		"gif":              {moving.Bytes(), 1},
		"webp":             {webp("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA"), 2},
		"lossless webp":    {webp("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="), 8},
		"gray, 16 bits":    {pngWith(t, image.NewGray16(size), "", nil, false), 2},
		"gray, one clear":  {pngWith(t, image.NewGray(size), "tRNS", []byte{0, 1}, false), 4},
		"the same, 16 bit": {pngWith(t, image.NewGray16(size), "tRNS", []byte{0, 1}, false), 8},
		"interlaced":       {pngWith(t, image.NewNRGBA(size), "", nil, true), 8},
		"four colors":      {cmyk, 4 + 4},
	} {
		if got, err := cost(c.data, image.Pt(1000, 1000)); err != nil || got != c.want*1_000_000 {
			t.Errorf("%s: %d, %v", name, got, err)
		}
	}
	if _, err := cost([]byte("nothing"), image.Pt(1, 1)); err == nil {
		t.Error("the cost of nothing")
	}
	if _, err := cost(pngWith(t, image.NewNRGBA64(size), "", nil, false), image.Pt(20000, 20000)); !errors.Is(err, errTooBig) {
		t.Errorf("too large: %v", err)
	}
}

func init() {
	config := func(io.Reader) (image.Config, error) {
		return image.Config{ColorModel: color.RGBAModel, Width: 8, Height: 8}, nil
	}
	image.RegisterFormat("fails", "FAILS", func(io.Reader) (image.Image, error) { panic("index out of range") }, config)
	image.RegisterFormat("empty", "EMPTY", func(io.Reader) (image.Image, error) { return image.NewRGBA(image.Rectangle{}), nil }, config)
}

// Mistakes in a decoder must not end the program.
func TestDecoderFails(t *testing.T) {
	for _, data := range []string{"FAILS", "EMPTY", "\x89PNG\r\n\x1a\n"} {
		if img, err := decode([]byte(data), image.Pt(10, 10)); err == nil || img != nil {
			t.Errorf("%q: %v, %v", data, img, err)
		}
	}
}

type busy struct{}

func (busy) Error() string   { return "busy" }
func (busy) Temporary() bool { return true }

func TestDecodeErrors(t *testing.T) {
	c := NewCache(1<<20, func() {})
	no := errors.New("no")
	for what, f := range map[string]Fetch{
		"nothing":  func(context.Context) ([]byte, error) { return nil, no },
		"no image": func(context.Context) ([]byte, error) { return []byte("x"), nil },
		"too much": func(context.Context) ([]byte, error) { return scans(8000, 10000, 20), nil },
	} {
		if _, err := c.Decode(context.Background(), f, image.Pt(10, 10)); err == nil {
			t.Error(what)
		}
	}
	// Something that may work later is tried again, and what failed stays until then.
	k := Key{Book: "b"}
	tries := make(chan bool, 9)
	fail := func(context.Context) ([]byte, error) { tries <- true; return nil, busy{} }
	if _, err := wait(t, c, k, image.Pt(10, 10), fail); err != (busy{}) {
		t.Errorf("%v", err)
	}
	c.mu.Lock()
	c.entries[k].retry = time.Now().Add(-time.Second)
	c.mu.Unlock()
	if _, err := c.Get(k, image.Pt(10, 10), fail); err != (busy{}) {
		t.Errorf("while it is tried again: %v", err)
	}
	<-tries
	select {
	case <-tries:
	case <-time.After(5 * time.Second):
		t.Error("not tried again")
	}
	// A book that was closed is no error.
	gone := Key{Book: "gone"}
	done := make(chan bool)
	c.Get(gone, image.Pt(10, 10), func(context.Context) ([]byte, error) { defer close(done); return nil, fs.ErrClosed })
	<-done
	for !c.Idle() {
		time.Sleep(time.Millisecond)
	}
	if c.Peek(gone) != nil {
		t.Error("there is an image")
	}
	// Whoever waits for memory stops when the window closes.
	c.mu.Lock()
	c.memory = maxBytes
	c.mu.Unlock()
	ended := make(chan error)
	go func() {
		_, err := c.Decode(context.Background(), func(context.Context) ([]byte, error) { return pngBytes(t, 8, 8), nil }, image.Pt(8, 8))
		ended <- err
	}()
	time.Sleep(20 * time.Millisecond)
	c.Close()
	if err := <-ended; err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Errorf("%v", err)
	}
}

// Making a picture much smaller in one direction skips rows that do not count.
func TestScaleToLine(t *testing.T) {
	src, dst := image.NewRGBA(image.Rect(0, 0, 40, 4000)), image.NewRGBA(image.Rect(0, 0, 40, 2))
	for i := range src.Pix {
		src.Pix[i] = 200
	}
	scale(dst, src)
	if got := dst.RGBAAt(20, 1); got.R < 190 {
		t.Errorf("%v", got)
	}
}
