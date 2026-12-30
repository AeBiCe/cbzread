// Package bubbles finds the speech bubbles on a page. The detector is only there
// if the program is built with the tag "bubbles", as it needs a large library.
package bubbles

import (
	"cmp"
	"image"
	"slices"

	"golang.org/x/image/draw"
)

// Box is a part of a page. The page's width and height are 1.
type Box struct{ X0, Y0, X1, Y1 float32 }

func (b Box) area() float32 { return max(0, b.X1-b.X0) * max(0, b.Y1-b.Y0) }

// shared is the area that is in both.
func (b Box) shared(o Box) float32 {
	return Box{max(b.X0, o.X0), max(b.Y0, o.Y0), min(b.X1, o.X1), min(b.Y1, o.Y1)}.area()
}

type candidate struct {
	Box
	bubble bool // else it is text
}

// choose takes candidates, the best first, and returns each bubble once, and
// text that is in no bubble.
func choose(all []candidate) []Box {
	var out []Box
	for _, bubble := range []bool{true, false} {
		for _, c := range all {
			if c.bubble == bubble && !slices.ContainsFunc(out, func(o Box) bool {
				return c.shared(o) > 0.6*min(c.area(), o.area())
			}) {
				out = append(out, c.Box)
			}
		}
	}
	return out
}

// gaps looks for the space between panels.
type gaps struct {
	page *image.Gray
	leaf func([]Box) []Box // orders boxes that have no gap between them
}

func newGaps(page image.Image) gaps {
	const width = 500
	size := page.Bounds().Size()
	g := image.NewGray(image.Rect(0, 0, width, min(max(size.Y*width/max(size.X, 1), 1), 10*width)))
	draw.BiLinear.Scale(g, g.Bounds(), page, page.Bounds(), draw.Src, nil)
	return gaps{g, byPlace}
}

// plain reports whether a row or column of r is black, or white, all along.
func (g gaps) plain(r image.Rectangle, at int, row bool) bool {
	start, step, n := g.page.PixOffset(at, r.Min.Y), g.page.Stride, r.Dy()
	if row {
		start, step, n = g.page.PixOffset(r.Min.X, at), 1, r.Dx()
	}
	black, white := 0, 0
	for i := range n {
		switch v := g.page.Pix[start+i*step]; {
		case v < 28:
			black++
		case v > 232:
			white++
		}
	}
	return max(black, white)*100 >= n*97
}

// order puts the bubbles of a page in the order to read them.
func order(page image.Image, all []Box, rightToLeft bool) []Box {
	if rightToLeft {
		// Such a page is like any other in a mirror.
		all = order(mirror(page), mirrorBoxes(all), false)
		return mirrorBoxes(all)
	}
	g := newGaps(page)
	g.leaf = newBorders(page, all).order
	return g.order(all)
}

func mirror(page image.Image) image.Image {
	img := image.NewRGBA(image.Rectangle{Max: page.Bounds().Size()})
	draw.Draw(img, img.Bounds(), page, page.Bounds().Min, draw.Src)
	for y := range img.Rect.Dy() {
		row := img.Pix[y*img.Stride:][:img.Rect.Dx()*4]
		for i, j := 0, len(row)-4; i < j; i, j = i+4, j-4 {
			p, q := [4]byte(row[i:]), [4]byte(row[j:])
			copy(row[i:], q[:])
			copy(row[j:], p[:])
		}
	}
	return img
}

func mirrorBoxes(all []Box) []Box {
	var out []Box
	for _, b := range all {
		out = append(out, Box{1 - b.X1, b.Y0, 1 - b.X0, b.Y1})
	}
	return out
}

func (g gaps) order(all []Box) []Box { return g.split(all, g.page.Bounds()) }

// split orders the boxes in r, a part of the page. It divides that at a gap
// between panels that has boxes on both sides, or else between the boxes.
func (g gaps) split(all []Box, r image.Rectangle) []Box {
	if len(all) < 2 {
		return all
	}
	size := g.page.Bounds().Size()
	for _, row := range []bool{true, false} {
		from, to, scale := r.Min.X, r.Max.X, float32(size.X)
		if row {
			from, to, scale = r.Min.Y, r.Max.Y, float32(size.Y)
		}
		for at := from + 1; at < to-1; at++ {
			before, after, ok := divide(all, float32(at)/scale, row, 0.15) // Boxes are not exact.
			if !ok || !g.plain(r, at, row) {
				continue
			}
			first, second := r, r
			if row {
				first.Max.Y, second.Min.Y = at, at
			} else {
				first.Max.X, second.Min.X = at, at
			}
			return append(g.split(before, first), g.split(after, second)...)
		}
	}
	return g.leaf(all)
}

func (b Box) span(row bool) (from, to float32) {
	if row {
		return b.Y0, b.Y1
	}
	return b.X0, b.X1
}

// divide sorts boxes by the side of a line they are on. It is not ok if one side
// is empty, or if the line cuts off more than slack of any box.
func divide(all []Box, at float32, row bool, slack float32) (before, after []Box, ok bool) {
	for _, b := range all {
		from, to := b.span(row)
		switch in := (to - from) * slack; {
		case to-in <= at:
			before = append(before, b)
		case from+in >= at:
			after = append(after, b)
		default:
			return nil, nil, false
		}
	}
	return before, after, len(before) > 0 && len(after) > 0
}

// byPlace orders boxes without looking at the page: by rows, then by columns.
func byPlace(all []Box) []Box {
	if len(all) < 2 {
		return all
	}
	for _, row := range []bool{true, false} {
		for _, b := range all {
			_, at := b.span(row)
			if before, after, ok := divide(all, at, row, 0); ok {
				return append(byPlace(before), byPlace(after)...)
			}
		}
	}
	return slices.SortedStableFunc(slices.Values(all), func(a, b Box) int { return cmp.Compare(a.X0+a.Y0, b.X0+b.Y0) })
}
