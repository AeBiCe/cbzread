package pix

import "image"

// blur makes an image unrecognizable apart from its colors and rough shapes.
// Three box blurs are close to a Gaussian one, and their cost does not depend
// on the radius.
func blur(img *image.RGBA) {
	size := img.Rect.Size()
	r := max(max(size.X, size.Y)/30, 1)
	line := make([]uint8, 4*max(size.X, size.Y))
	for range 3 {
		for y := range size.Y {
			blurLine(img.Pix[y*img.Stride:], line, size.X, 4, r)
		}
		for x := range size.X {
			blurLine(img.Pix[4*x:], line, size.Y, img.Stride, r)
		}
	}
}

// blurLine averages each of n pixels, which are step bytes apart, with the r
// pixels on both sides of it. Pixels past the ends are taken to be like the
// last one. The line is only working space.
func blurLine(pix, line []uint8, n, step, r int) {
	for i := range n {
		copy(line[4*i:4*i+4], pix[i*step:])
	}
	width := 2*r + 1
	for c := range 4 {
		at := func(i int) int { return int(line[4*min(max(i, 0), n-1)+c]) }
		sum := 0
		for i := -r; i <= r; i++ {
			sum += at(i)
		}
		for i := range n {
			pix[i*step+c] = uint8((sum + width/2) / width)
			sum += at(i+r+1) - at(i-r)
		}
	}
}
