package bubbles

import (
	"image"

	"golang.org/x/image/draw"
)

// borders tells in which order to read bubbles by the edges of the panels:
// straight lines that are nearly horizontal or vertical. It does not try to find
// whole panels, as those overlap, slant, or have no edge on some sides. It only
// looks for a line between two bubbles.
type borders struct {
	size image.Point
	// edge says for each pixel whether the color changes there from left to
	// right (0), or from top to bottom (1).
	edge   [2][]bool
	hidden []bool // by a bubble
}

const (
	borderWidth = 500 // of the picture that is searched
	// slant is how far a border may be from straight, as a part of its length.
	slant = 0.08
	// lineLeast is how long a line has to be. Shorter ones are easily something
	// in the picture.
	lineLeast = borderWidth * 3 / 10
	// mostBubbles is more than any real page has. Comparing all pairs of them
	// takes time.
	mostBubbles = 40
	// border is how much of a line has to be an edge, for it to be the border
	// of a panel. Most have more than 0.9, but not dark panels on dark paper.
	// Lines in the pictures rarely get there.
	border = 0.86
	// stepLeast is the same for a border next to one bubble only, which has to
	// be at least stepWidth long, for bubbles that are stepApart.
	stepLeast = 0.87
	stepWidth = 110
	stepApart = 0.15
)

func newBorders(page image.Image, all []Box) *borders {
	from := page.Bounds().Size()
	size := image.Pt(borderWidth, min(max(from.Y*borderWidth/max(from.X, 1), 1), 10*borderWidth))
	img := image.NewRGBA(image.Rectangle{Max: size})
	draw.BiLinear.Scale(img, img.Bounds(), page, page.Bounds(), draw.Src, nil)
	n := size.X * size.Y
	b := &borders{size: size, hidden: make([]bool, n), edge: [2][]bool{make([]bool, n), make([]bool, n)}}
	differ := func(p, q int) int {
		most := 0
		for c := range 3 {
			d := int(img.Pix[p+c]) - int(img.Pix[q+c])
			most = max(most, d, -d)
		}
		return most
	}
	for y := 1; y < size.Y-1; y++ {
		for x := 1; x < size.X-1; x++ {
			across := differ(img.PixOffset(x-1, y), img.PixOffset(x+1, y))
			down := differ(img.PixOffset(x, y-1), img.PixOffset(x, y+1))
			// A small difference is an edge if it is dark there. The borders of
			// night scenes are hard to see.
			light := 0
			for _, o := range [4]int{img.PixOffset(x-1, y), img.PixOffset(x+1, y), img.PixOffset(x, y-1), img.PixOffset(x, y+1)} {
				for c := range 3 {
					light = max(light, int(img.Pix[o+c]))
				}
			}
			least := min(max(light*3/10, 5), 40)
			// Hair and the like has edges in all directions.
			b.edge[0][y*size.X+x] = across > least && across > down
			b.edge[1][y*size.X+x] = down > least && down > across
		}
	}
	for _, box := range all {
		r := b.pixels(box)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				b.hidden[y*size.X+x] = true
			}
		}
	}
	return b
}

func (b *borders) pixels(box Box) image.Rectangle {
	w, h := float32(b.size.X), float32(b.size.Y)
	return image.Rect(int(box.X0*w), int(box.Y0*h), int(box.X1*w), int(box.Y1*h)).Intersect(image.Rectangle{Max: b.size})
}

// between looks for a border between two bubbles: a horizontal one below p if row
// is set, or else a vertical one to the right of p. It returns how much of the
// best line is an edge, from 0 to 1.
func (b *borders) between(p, q Box, row bool) float64 {
	l := line{edge: b.edge[0], hidden: b.hidden, along: b.size.X, across: 1, length: b.size.Y, width: b.size.X}
	rp, rq := b.pixels(p), b.pixels(q)
	if row {
		l = line{edge: b.edge[1], hidden: b.hidden, along: 1, across: b.size.X, length: b.size.X, width: b.size.Y}
	} else {
		// Turn them, so that the line runs along X below.
		turn := func(r image.Rectangle) image.Rectangle { return image.Rect(r.Min.Y, r.Min.X, r.Max.Y, r.Max.X) }
		rp, rq = turn(rp), turn(rq)
	}
	// It has to pass both all along, and may cut off a little of a bubble that
	// reaches into the next panel.
	l.from, l.to = min(rp.Min.X, rq.Min.X), max(rp.Max.X, rq.Max.X)
	first, last := rp.Max.Y-rp.Dy()*3/10, rq.Min.Y+rq.Dy()*3/10
	more := max(lineLeast-(l.to-l.from), 0)
	best := 0.0
	for _, before := range []int{0, more / 2, more} {
		best = max(best, l.best(l.from-before, l.to+more-before, first, last))
		if more == 0 {
			break
		}
	}
	return best
}

// step looks for horizontal borders that are not at the same height: one below
// p, and one above q. It returns the weaker one.
func (b *borders) step(p, q Box) float64 {
	rp, rq := b.pixels(p), b.pixels(q)
	first, last := rp.Max.Y-rp.Dy()*3/10, rq.Min.Y+rq.Dy()*3/10
	weaker := 1.0
	for _, r := range []image.Rectangle{rp, rq} {
		l := line{edge: b.edge[1], hidden: b.hidden, along: 1, across: b.size.X, length: b.size.X, width: b.size.Y, from: r.Min.X, to: r.Max.X}
		more := max(stepWidth-r.Dx(), 0)
		best := 0.0
		for _, before := range []int{0, more / 2, more} {
			best = max(best, l.best(l.from-before, l.to+more-before, first, last))
		}
		weaker = min(weaker, best)
	}
	return weaker
}

// line looks for a line along an axis.
type line struct {
	edge, hidden  []bool
	along, across int // the distance between pixels in those directions
	length, width int // of the picture
	from, to      int // the part next to the bubbles
}

// best is how much of the best line from lo to hi is an edge, among those that
// are between first and last in the middle.
func (l *line) best(lo, hi, first, last int) float64 {
	lo, hi = max(lo, 0), min(hi, l.length-1)
	n := hi - lo
	if n < lineLeast/2 {
		return 0
	}
	best, most := 0.0, int(slant*float64(n))
	end := max((l.to-l.from)/7, 16)
	for at := max(first, 0) + 1; at < last; at++ {
		for lean := -most; lean <= most; lean += 2 {
			// Most lines are nowhere near. Look at a few points first.
			on, points := 0, 0
			for i := n / 16; i < n; i += max(n/8, 1) {
				x := at + lean*(2*i-n)/(2*n)
				if x < 1 || x >= l.width-1 {
					continue
				}
				o := (lo+i)*l.along + x*l.across
				if points++; l.hidden[o] || l.edge[o] || l.edge[o-l.across] || l.edge[o+l.across] {
					on++
				}
			}
			if on*2 < points {
				continue
			}
			// All of it counts, and so does each end of the part next to the
			// bubbles: a border that stops halfway does not separate them.
			var yes, seen [3]int
			for i := 0; i <= n; i += 2 {
				x := at + lean*(2*i-n)/(2*n)
				if x < 1 || x >= l.width-1 {
					continue
				}
				o := (lo+i)*l.along + x*l.across
				if l.hidden[o] {
					continue
				}
				on := l.edge[o] || l.edge[o-l.across] || l.edge[o+l.across]
				for part, in := range [3]bool{true, lo+i >= l.from && lo+i <= l.from+end, lo+i >= l.to-end && lo+i <= l.to} {
					if in {
						seen[part]++
						if on {
							yes[part]++
						}
					}
				}
			}
			if seen[0]*4 < n/2 {
				continue // Bubbles hide most of it.
			}
			score := float64(yes[0]) / float64(seen[0])
			for part := 1; part < 3; part++ {
				if seen[part] > 0 {
					score = min(score, 0.5+0.5*float64(yes[part])/float64(seen[part]))
				}
			}
			best = max(best, score)
		}
	}
	return best
}

// before says which of two bubbles comes first, and how sure that is.
func (b *borders) before(p, q Box) (first bool, sure float64) {
	if p.Y0+p.Y1 > q.Y0+q.Y1 {
		first, sure = b.before(q, p)
		return !first, sure
	}
	// Now p is the upper one.
	const guess = 0.2
	left := p.X0+p.X1 <= q.X0+q.X1
	row, column := b.between(p, q, true), 0.0
	if left {
		column = b.between(p, q, false)
	} else {
		column = b.between(q, p, false)
		if q.Y0-p.Y1 >= stepApart {
			if s := b.step(p, q); s >= stepLeast {
				row = max(row, s)
			}
		}
	}
	switch {
	case left:
		if max(row, column) >= border {
			return true, max(row, column)
		}
		return true, guess
	case row >= 0.9 && row >= column-0.05:
		return true, row // In a grid there are borders both ways, and rows go first.
	case column >= border && column > row+0.125: // If in doubt, the upper one.
		return false, column
	case row >= border:
		return true, row
	case column >= 0.7 && column-row >= 0.25:
		return false, guess
	}
	// They are in the same panel, as far as can be seen.
	level := min(p.Y1, q.Y1)-max(p.Y0, q.Y0) > 0.4*min(p.Y1-p.Y0, q.Y1-q.Y0)
	return !level, guess
}

// order puts bubbles in the order to read them. The borders may contradict each
// other, so it takes the bubble that has the least against it each time.
func (b *borders) order(all []Box) []Box {
	n := len(all)
	all = byPlace(all)
	if n < 2 || n > mostBubbles {
		return all
	}
	against := make([][]float64, n) // how sure it is that j comes before i
	for i := range against {
		against[i] = make([]float64, n)
	}
	for i := range n {
		for j := range i {
			if first, sure := b.before(all[i], all[j]); first {
				against[j][i] = sure
			} else {
				against[i][j] = sure
			}
		}
	}
	out, done := []Box{}, make([]bool, n)
	for range n {
		best, least := -1, 0.0
		for i := range n {
			if done[i] {
				continue
			}
			sum := 0.0
			for j := range n {
				if !done[j] {
					sum += against[i][j]
				}
			}
			if best < 0 || sum < least {
				best, least = i, sum
			}
		}
		done[best] = true
		out = append(out, all[best])
	}
	return out
}
