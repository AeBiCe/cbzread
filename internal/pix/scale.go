package pix

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/draw"
)

// scale draws src into all of dst, on white, with the Catmull-Rom filter. Unlike
// that of x/image/draw, which keeps a copy of 32 bytes per pixel, it only has as
// many rows in memory as it needs at once.
func scale(dst *image.RGBA, src image.Image) {
	from, to := src.Bounds(), dst.Rect.Size()
	columns, rows := filter(from.Dx(), to.X), filter(from.Dy(), to.Y)
	most := 0
	for _, r := range rows {
		most = max(most, len(r.weights))
	}
	// kept has the latest rows of src, already scaled to the width of dst.
	kept := make([][]float32, most)
	for i := range kept {
		kept[i] = make([]float32, 3*to.X)
	}
	line := image.NewRGBA(image.Rect(0, 0, from.Dx(), 1))
	white := image.NewUniform(color.White)
	sum := make([]float32, 3*to.X)
	next := 0
	for y, r := range rows {
		for ; next < r.first+len(r.weights); next++ {
			if next < r.first {
				continue
			}
			draw.Draw(line, line.Rect, white, image.Point{}, draw.Src)
			draw.Draw(line, line.Rect, src, image.Pt(from.Min.X, from.Min.Y+next), draw.Over)
			out := kept[next%most]
			for x, c := range columns {
				var red, green, blue float32
				pix := line.Pix[4*c.first:][:4*len(c.weights)]
				for i, w := range c.weights {
					p := pix[4*i:][:3]
					red += w * float32(p[0])
					green += w * float32(p[1])
					blue += w * float32(p[2])
				}
				o := out[3*x:][:3]
				o[0], o[1], o[2] = red, green, blue
			}
		}
		clear(sum)
		for i, w := range r.weights {
			row := kept[(r.first+i)%most][:len(sum)]
			for x := range sum {
				sum[x] += w * row[x]
			}
		}
		out := dst.Pix[y*dst.Stride:][:4*to.X]
		for x := range to.X {
			for c := range 3 {
				out[4*x+c] = uint8(min(max(sum[3*x+c]+0.5, 0), 255))
			}
			out[4*x+3] = 255
		}
	}
}

// taps says how to make one pixel: the first one to use, and how much of that and
// the following ones.
type taps struct {
	first   int
	weights []float32
}

func filter(from, to int) []taps {
	ratio := float64(from) / float64(to)
	wide := max(ratio, 1)
	all := make([]taps, to)
	for i := range all {
		center := (float64(i)+0.5)*ratio - 0.5
		first := max(int(math.Ceil(center-2*wide)), 0)
		last := min(int(math.Floor(center+2*wide)), from-1)
		weights, total := make([]float32, last-first+1), 0.0
		for j := range weights {
			w := catmullRom(math.Abs(float64(first+j)-center) / wide)
			weights[j] = float32(w)
			total += w
		}
		for j := range weights {
			weights[j] /= float32(total)
		}
		all[i] = taps{first, weights}
	}
	return all
}

func catmullRom(t float64) float64 {
	switch {
	case t < 1:
		return (1.5*t-2.5)*t*t + 1
	case t < 2:
		return ((-0.5*t+2.5)*t-4)*t + 2
	}
	return 0
}
