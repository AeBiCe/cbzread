package pix

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"

	"golang.org/x/image/draw"
)

// scans makes a gray progressive JPEG with many scans that have next to no data.
func scans(w, h, n int) []byte {
	var b bytes.Buffer
	segment := func(marker byte, data ...byte) {
		b.Write([]byte{0xff, marker})
		binary.Write(&b, binary.BigEndian, uint16(len(data)+2))
		b.Write(data)
	}
	b.Write([]byte{0xff, 0xd8})
	segment(0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...)...)
	segment(0xc2, 8, byte(h>>8), byte(h), byte(w>>8), byte(w), 1, 1, 0x11, 0)
	// One code of one bit each: a DC difference of 0, and the end of a band of
	// 16384 blocks or more, followed by 14 bits.
	segment(0xc4, append(append([]byte{0x00, 1}, make([]byte, 15)...), 0x00)...)
	segment(0xc4, append(append([]byte{0x10, 1}, make([]byte, 15)...), 0xe0)...)
	blocks := ((w + 7) / 8) * ((h + 7) / 8)
	segment(0xda, 1, 1, 0, 0, 0, 0)
	b.Write(make([]byte, blocks/8+1))
	for range n {
		segment(0xda, 1, 1, 0, 1, 63, 0)
		b.Write(make([]byte, (blocks/16384+1)*15/8+1))
	}
	b.Write([]byte{0xff, 0xd9})
	return b.Bytes()
}

func TestManyScans(t *testing.T) {
	// More than any program makes, but harmless.
	if _, err := load(scans(1600, 2400, 20), image.Pt(200, 300)); err != nil {
		t.Errorf("20 scans: %v", err)
	}
	for _, n := range []int{20, 1000, 20000} {
		start := time.Now()
		if _, err := load(scans(8000, 10000, n), image.Pt(200, 300)); !errors.Is(err, errTooBig) {
			t.Errorf("%d scans: %v", n, err)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("%d scans took %v", n, took)
		}
	}
}

func TestCost(t *testing.T) {
	size := image.Rect(0, 0, 8, 8)
	encode := func(img image.Image) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	var photo bytes.Buffer
	jpeg.Encode(&photo, image.NewRGBA(size), nil)
	for name, c := range map[string]struct {
		data []byte
		want int
	}{
		"gray":        {encode(image.NewGray(size)), 1},
		"paletted":    {encode(image.NewPaletted(size, color.Palette{color.Black, color.White})), 1},
		"color":       {encode(image.NewNRGBA(size)), 4},
		"16 bits":     {encode(image.NewNRGBA64(size)), 8},
		"photo":       {photo.Bytes(), 3},
		"progressive": {scans(8, 8, 1), 1 + 4},
	} {
		if got, err := cost(c.data, image.Pt(1000, 1000)); err != nil || got != c.want*1_000_000 {
			t.Errorf("%s: %d, %v", name, got, err)
		}
	}
	if _, err := load(pngBytes(t, 2000, 3000), image.Pt(200, 300)); err != nil {
		t.Errorf("a usual page: %v", err)
	}
}

// TestScale compares with the scaler that needs a lot more memory.
func TestScale(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 613, 907))
	for y := range 907 {
		for x := range 613 {
			src.Set(x, y, color.RGBA{uint8(x / 3), uint8(y / 4), uint8((x/20 + y/30) % 2 * 255), 255})
		}
	}
	for _, size := range []image.Point{{1, 1}, {100, 148}, {300, 444}, {600, 888}, {612, 907}, {613, 300}} {
		got, want := image.NewRGBA(image.Rectangle{Max: size}), image.NewRGBA(image.Rectangle{Max: size})
		scale(got, src)
		draw.CatmullRom.Scale(want, want.Rect, src, src.Rect, draw.Src, nil)
		for i, v := range got.Pix {
			if d := int(v) - int(want.Pix[i]); d > 2 || d < -2 {
				t.Fatalf("%v: %d differs from %d at %d", size, v, want.Pix[i], i)
			}
		}
	}
}

// load is what the cache does with a file.
func load(data []byte, box image.Point) (*image.RGBA, error) {
	size, err := Size(data)
	if err != nil {
		return nil, err
	}
	if _, err := cost(data, size); err != nil {
		return nil, err
	}
	return decode(data, box)
}
