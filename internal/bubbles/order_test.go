package bubbles

import (
	"image"
	"image/color"
	"image/draw"
	"math/rand/v2"
	"slices"
	"testing"
)

// page has gray panels on white paper.
func page(panels ...image.Rectangle) gaps {
	img := image.NewRGBA(image.Rect(0, 0, 500, 700))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for _, p := range panels {
		draw.Draw(img, p, image.NewUniform(color.Gray{120}), image.Point{}, draw.Src)
	}
	return newGaps(img)
}

func at(x, y int) Box {
	return Box{float32(x) / 500, float32(y) / 700, float32(x+60) / 500, float32(y+40) / 700}
}

func TestOrder(t *testing.T) {
	// Two high panels above a wide one. By place alone, the low bubble of the
	// left one would come after the right one's.
	g := page(image.Rect(10, 10, 240, 400), image.Rect(260, 10, 490, 400), image.Rect(10, 420, 490, 690))
	want := []Box{at(30, 30), at(150, 300), at(280, 100), at(400, 340), at(30, 500), at(300, 510)}
	for range 50 {
		got := slices.Clone(want)
		rand.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
		if got = g.order(got); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if got := page().order(nil); len(got) != 0 {
		t.Errorf("no bubbles gave %v", got)
	}
}

func TestChoose(t *testing.T) {
	big, inside, loose := Box{0.1, 0.1, 0.5, 0.3}, Box{0.15, 0.12, 0.45, 0.28}, Box{0.6, 0.6, 0.8, 0.7}
	again := Box{0.11, 0.1, 0.5, 0.31}
	got := choose([]candidate{{inside, false}, {big, true}, {again, true}, {loose, false}})
	if !slices.Equal(got, []Box{big, loose}) {
		t.Errorf("got %v", got)
	}
}
