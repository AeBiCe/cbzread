package pix

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"golang.org/x/image/draw"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"sync/atomic"
	"testing"
	"time"
)

func pngBytes(t testing.TB, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	img.Set(0, 0, color.NRGBA{})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFit(t *testing.T) {
	for _, c := range []struct{ size, box, want image.Point }{
		{image.Pt(100, 200), image.Pt(50, 50), image.Pt(25, 50)},
		{image.Pt(200, 100), image.Pt(50, 50), image.Pt(50, 25)},
		{image.Pt(100, 200), image.Pt(50, 0), image.Pt(50, 100)},
		{image.Pt(100, 200), image.Pt(200, 0), image.Pt(200, 400)},
		{image.Pt(100000, 1), image.Pt(10, 10), image.Pt(10, 1)},
		{image.Pt(0, 5), image.Pt(10, 10), image.Pt(0, 0)},
	} {
		if got := Fit(c.size, c.box); got != c.want {
			t.Errorf("Fit(%v, %v) = %v, want %v", c.size, c.box, got, c.want)
		}
	}
}

func TestSizeRejectsHugeImages(t *testing.T) {
	data := pngBytes(t, 1, 1)
	// Claim 60000x60000 pixels, with a valid checksum.
	binary.BigEndian.PutUint32(data[16:], 60000)
	binary.BigEndian.PutUint32(data[20:], 60000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	if _, err := Size(data); !errors.Is(err, errTooBig) {
		t.Errorf("err = %v", err)
	}
	if _, err := Size([]byte("<svg/>")); err == nil {
		t.Error("SVG accepted")
	}
}

func TestDecodePutsTransparencyOnWhite(t *testing.T) {
	img, err := decode(pngBytes(t, 4, 4), image.Pt(4, 4))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.RGBAAt(0, 0); got != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("transparent pixel = %v", got)
	}
}

// wait polls until the cache has an answer, as the UI does on each frame.
func wait(t *testing.T, c *Cache, k Key, box image.Point, f Fetch) (*Image, error) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		img, err := c.Get(k, box, f)
		c.EndFrame()
		if err != nil || (img != nil && Fit(img.Size, box) == img.Size) {
			return img, err
		}
	}
	t.Fatal("timed out")
	return nil, nil
}

func TestCache(t *testing.T) {
	var notified atomic.Int32
	c := NewCache(2*100*1200*4, func() { notified.Add(1) })
	defer c.Close()
	data := pngBytes(t, 100, 1200)
	fetch := func(context.Context) ([]byte, error) { return data, nil }
	img, err := wait(t, c, Key{Page: 1}, image.Pt(100, 0), fetch)
	if err != nil || len(img.Tiles) != 3 || img.Tiles[2].Size() != image.Pt(100, 1200-2*TileHeight) {
		t.Fatalf("img = %+v, err = %v", img, err)
	}
	if img, _ = wait(t, c, Key{Page: 1}, image.Pt(50, 0), fetch); img.Size != image.Pt(50, 600) {
		t.Errorf("resized to %v", img.Size)
	}
	for i := range 20 {
		wait(t, c, Key{Page: i}, image.Pt(100, 0), fetch)
	}
	c.mu.Lock()
	bytes, entries, queued := c.bytes, len(c.entries), len(c.queue)
	c.mu.Unlock()
	if bytes > c.limit || entries > 2 || queued != 0 {
		t.Errorf("cache kept %d bytes in %d entries, %d queued", bytes, entries, queued)
	}
	if notified.Load() == 0 {
		t.Error("never notified")
	}
	boom := errors.New("boom")
	if _, err := wait(t, c, Key{Page: 99}, image.Pt(1, 0), func(context.Context) ([]byte, error) { return nil, boom }); err != boom {
		t.Errorf("err = %v", err)
	}
}

func TestCacheDropsStaleRequests(t *testing.T) {
	c := NewCache(1<<20, func() {})
	defer c.Close()
	block := make(chan struct{})
	var calls atomic.Int32
	slow := func(context.Context) ([]byte, error) {
		calls.Add(1)
		<-block
		return nil, errors.New("slow")
	}
	for i := range 100 {
		c.Get(Key{Page: i}, image.Pt(1, 1), slow)
	}
	c.EndFrame()
	time.Sleep(20 * time.Millisecond)
	c.EndFrame() // Nothing was asked for in this frame.
	close(block)
	time.Sleep(20 * time.Millisecond)
	if n := calls.Load(); n > 8 {
		t.Errorf("%d images loaded after they were no longer wanted", n)
	}
}

func TestDecodeNeverEnlarges(t *testing.T) {
	for box, want := range map[image.Point]image.Point{
		image.Pt(400, 400): image.Pt(20, 10), image.Pt(10, 400): image.Pt(10, 5), {}: image.Pt(20, 10),
	} {
		img, err := decode(pngBytes(t, 20, 10), box)
		if err != nil || img.Rect.Size() != want {
			t.Errorf("box %v: %v, %v", box, img.Rect.Size(), err)
		}
	}
	if img, err := decode(pngBytes(t, maxWidth*2, 4), image.Point{}); err != nil || img.Rect.Dx() != maxWidth {
		t.Errorf("wide image: %v", err)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(pngBytes(f, 3, 3))
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 9, 9)), nil)
	f.Add(buf.Bytes())
	f.Fuzz(func(t *testing.T, data []byte) {
		size, err := Size(data)
		if err != nil || size.X*size.Y > 1<<20 {
			return
		}
		decode(data, image.Pt(16, 16))
	})
}

func BenchmarkPage(b *testing.B) {
	src := image.NewYCbCr(image.Rect(0, 0, 1988, 3056), image.YCbCrSubsampleRatio420)
	for i := range src.Y {
		src.Y[i] = byte(i * 7 / 3)
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, src, &jpeg.Options{Quality: 90})
	for b.Loop() {
		if _, err := decode(buf.Bytes(), image.Pt(0, 1440)); err != nil {
			b.Fatal(err)
		}
	}
}

func TestBlur(t *testing.T) {
	// Sizes include some smaller than the blur's radius.
	for _, size := range []image.Point{{1, 1}, {2, 240}, {160, 1}, {160, 240}} {
		img := image.NewRGBA(image.Rectangle{Max: size})
		for i := range img.Pix {
			img.Pix[i] = 0xff
		}
		blur(img)
		for _, v := range img.Pix {
			if v != 0xff {
				t.Fatalf("%v: a plain image changed", size)
			}
		}
	}
	// Fine detail, such as text, must be gone.
	img := image.NewRGBA(image.Rect(0, 0, 160, 240))
	for y := range 240 {
		for x := range 160 {
			img.Set(x, y, color.Gray{uint8((x / 3 % 2) * 255)})
		}
	}
	blur(img)
	for x := 40; x < 120; x++ {
		if v := img.RGBAAt(x, 120).R; v < 115 || v > 140 {
			t.Fatalf("stripes are still visible: %d at %d", v, x)
		}
	}
}

// Shrinking first must not change what an image looks like.
func TestShrink(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1207, 1801))
	for y := range 1801 {
		for x := range 1207 {
			src.Set(x, y, color.RGBA{uint8(x / 5), uint8(y / 8), uint8((x/200 + y/200) % 2 * 255), 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	box := image.Pt(160, 240)
	got, err := decode(buf.Bytes(), box)
	if err != nil {
		t.Fatal(err)
	}
	full, _ := jpeg.Decode(bytes.NewReader(buf.Bytes()))
	want := image.NewRGBA(got.Rect)
	draw.CatmullRom.Scale(want, want.Rect, full, full.Bounds(), draw.Src, nil)
	total := 0
	for i, v := range got.Pix {
		d := int(v) - int(want.Pix[i])
		total += max(d, -d)
	}
	if mean := float64(total) / float64(len(got.Pix)); mean > 2 {
		t.Errorf("differs by %.1f on average", mean)
	}
	if small := shrink(full.(*image.YCbCr), image.Pt(600, 900)); small != full {
		t.Error("shrank an image that is not much too large")
	}
}

func BenchmarkDecode(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 2000, 3040))
	for i := range img.Pix {
		img.Pix[i] = uint8(i / 7)
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, nil)
	for _, box := range []image.Point{{160, 240}, {500, 500}} {
		b.Run(box.String(), func(b *testing.B) {
			for b.Loop() {
				decode(buf.Bytes(), box)
			}
		})
	}
}
