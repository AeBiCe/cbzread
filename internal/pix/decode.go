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

// decode decodes an image and scales it down to fit in box. Enlarging is left to
// the GPU, which saves memory. The caller must have checked the dimensions with
// Size.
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
	size := src.Bounds().Size()
	if fit := Fit(size, box); fit.X < size.X || fit.Y < size.Y {
		size = fit
	}
	if size.X > maxWidth {
		size = Fit(size, image.Pt(maxWidth, 0))
	}
	if size.X <= 0 || size.Y <= 0 {
		return nil, errors.New("empty image")
	}
	if jpeg, ok := src.(*image.YCbCr); ok {
		src = shrink(jpeg, size)
	}
	dst := image.NewRGBA(image.Rectangle{Max: size})
	// Transparent pages are drawn on white paper.
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if size == src.Bounds().Size() {
		draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
	} else {
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	}
	return dst, nil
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
