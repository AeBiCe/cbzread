// Package pix decodes, scales and caches page images.
package pix

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// maxPixels allows a 10000x8000 scan or an 800x100000 webtoon strip.
	maxPixels = 80_000_000
	maxSide   = 200_000
	// maxWidth is a texture width that every GPU can handle.
	maxWidth = 8192
	// maxBytes is how much memory the images being decoded may take together. It
	// is enough for the largest image of 4 bytes per pixel, but not for one of 8.
	maxBytes = 384 << 20
	// maxScans and maxScanned limit how often a JPEG can go over its pixels. All
	// programs make about 10 scans, and an empty one takes hardly any space.
	maxScans   = 100
	maxScanned = 800_000_000
)

var errTooBig = errors.New("image dimensions exceed the limit")

// Size reads an image's dimensions without decoding it.
func Size(data []byte) (image.Point, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Point{}, err
	}
	if c.Width <= 0 || c.Height <= 0 || c.Width > maxSide || c.Height > maxSide ||
		int64(c.Width)*int64(c.Height) > maxPixels {
		return image.Point{}, errTooBig
	}
	return image.Pt(c.Width, c.Height), nil
}

// cost is about how much memory it takes to decode an image of a size, which must
// be from Size. It is an error if that, or the time, would be too much.
func cost(data []byte, size image.Point) (int, error) {
	c, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	pixels, each := size.X*size.Y, 4
	gray := c.ColorModel == color.GrayModel
	switch format {
	case "gif":
		each = 1
	case "webp":
		if each = 8; c.ColorModel == color.YCbCrModel && !bytes.Contains(data, []byte("VP8L")) {
			each = 2
		}
	case "png":
		_, paletted := c.ColorModel.(color.Palette)
		switch {
		case c.ColorModel == color.RGBA64Model || c.ColorModel == color.NRGBA64Model:
			each = 8
		case bytes.Contains(data, []byte("tRNS")) && !paletted: // It gets transparency.
			if each = 4; c.ColorModel == color.Gray16Model {
				each = 8
			}
		case c.ColorModel == color.Gray16Model:
			each = 2
		case gray || paletted:
			each = 1
		}
		if len(data) > 28 && data[28] != 0 { // Interlaced, in parts that are put together.
			each *= 2
		}
	case "jpeg":
		// Counting these bytes anywhere may find too many, but never too few.
		n := bytes.Count(data, []byte{0xff, 0xda})
		if n > maxScans || n*pixels > maxScanned {
			return 0, errTooBig
		}
		channels := 3
		switch {
		case gray:
			channels = 1
		case c.ColorModel == color.CMYKModel:
			channels = 4
		}
		if each = channels; c.ColorModel != color.YCbCrModel && !gray {
			each += 4 // It is converted.
		}
		if bytes.Contains(data, []byte{0xff, 0xc2}) { // Progressive, which keeps all coefficients.
			each += 4 * channels
		}
	}
	if pixels*each > maxBytes {
		return 0, errTooBig
	}
	return pixels * each, nil
}

// decode decodes an image and scales it down to fit in box. Enlarging is left to
// the GPU, which saves memory. The caller must have checked it with Size and
// cost.
func decode(data []byte, box image.Point) (img *image.RGBA, err error) {
	// A bug in a decoder should cost one page, not the whole program.
	defer func() {
		if r := recover(); r != nil {
			img, err = nil, fmt.Errorf("image decoder failed: %v", r)
		}
	}()
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	size := result(src.Bounds().Size(), box)
	if size.X <= 0 || size.Y <= 0 {
		return nil, errors.New("empty image")
	}
	if jpeg, ok := src.(*image.YCbCr); ok {
		src = shrink(jpeg, size)
	}
	dst := image.NewRGBA(image.Rectangle{Max: size})
	// Transparent pages are drawn on white paper.
	if size == src.Bounds().Size() {
		draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
	} else {
		scale(dst, src)
	}
	return dst, nil
}

// result is the size that an image gets for a box.
func result(size, box image.Point) image.Point {
	if fit := Fit(size, box); fit.X < size.X || fit.Y < size.Y {
		size = fit
	}
	if size.X > maxWidth {
		size = Fit(size, image.Pt(maxWidth, 0))
	}
	return size
}

// Fit scales size, up or down, to the largest that fits in box while keeping
// its proportions. A zero box dimension is unlimited.
func Fit(size, box image.Point) image.Point {
	if size.X <= 0 || size.Y <= 0 {
		return image.Point{}
	}
	w, h := size.X, size.Y
	switch {
	case box.X <= 0 && box.Y <= 0:
		return size
	case box.Y <= 0 || (box.X > 0 && int64(box.X)*int64(h) <= int64(box.Y)*int64(w)):
		w, h = box.X, int((int64(h)*int64(box.X)+int64(w)/2)/int64(w))
	default:
		w, h = int((int64(w)*int64(box.Y)+int64(h)/2)/int64(h)), box.Y
	}
	return image.Pt(max(w, 1), max(h, 1))
}
