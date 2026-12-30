package bubbles

import (
	"image"
	"image/color"
	"image/draw"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// page has panels in different shades of gray.
func page(paper color.Color, panels ...image.Rectangle) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 500, 700))
	draw.Draw(img, img.Bounds(), image.NewUniform(paper), image.Point{}, draw.Src)
	for i, p := range panels {
		draw.Draw(img, p, image.NewUniform(color.Gray{uint8(80 + i%3*60)}), image.Point{}, draw.Src)
	}
	return img
}

func at(x, y int) Box {
	return Box{float32(x) / 500, float32(y) / 700, float32(x+60) / 500, float32(y+40) / 700}
}

func TestOrder(t *testing.T) {
	rect := image.Rect
	for name, c := range map[string]struct {
		page image.Image
		want []Box
	}{
		"nothing": {page(color.White), nil},
		// By place alone, the low bubble of the left panel would come late.
		"high panels above a wide one": {
			page(color.White, rect(10, 10, 240, 400), rect(260, 10, 490, 400), rect(10, 420, 490, 690)),
			[]Box{at(30, 30), at(150, 300), at(280, 100), at(400, 340), at(30, 500), at(300, 510)},
		},
		"no space between panels": {
			page(color.White, rect(0, 0, 250, 350), rect(250, 0, 500, 350), rect(0, 350, 500, 700)),
			[]Box{at(30, 30), at(150, 250), at(280, 100), at(400, 290), at(30, 500), at(300, 510)},
		},
		// No line goes all the way across the page.
		"steps": {
			page(color.White, rect(10, 10, 250, 140), rect(20, 150, 165, 640), rect(175, 150, 325, 535), rect(335, 60, 480, 535), rect(200, 545, 490, 690)),
			[]Box{at(180, 60), at(60, 150), at(70, 360), at(230, 220), at(410, 420), at(220, 560), at(300, 630)},
		},
		"a bubble that reaches over a border": {
			page(color.White, rect(10, 10, 240, 690), rect(250, 10, 490, 690)),
			[]Box{at(30, 30), at(195, 400), at(300, 60), at(300, 600)},
		},
		"one panel": {
			page(color.White, rect(10, 10, 490, 690)),
			[]Box{at(30, 60), at(200, 50), at(400, 65), at(60, 300)},
		},
	} {
		for range 20 {
			got := slices.Clone(c.want)
			rand.Shuffle(len(got), func(i, j int) { got[i], got[j] = got[j], got[i] })
			if got = order(c.page, got, false); !slices.Equal(got, c.want) {
				t.Errorf("%s: got %v, want %v", name, got, c.want)
				break
			}
			// Mirrored, that is a page of a manga.
			manga, want := mirrorBoxes(got), mirrorBoxes(mirrorBoxes(mirrorBoxes(c.want)))
			slices.Reverse(manga)
			if manga = order(mirror(c.page), manga, true); !slices.Equal(manga, want) {
				t.Errorf("%s, from right to left: got %v, want %v", name, manga, want)
				break
			}
		}
	}
}

// TestHostileOrder makes sure that no page takes long.
func TestHostileOrder(t *testing.T) {
	var many []Box
	for i := range 300 {
		many = append(many, at(i%7*65, i/7*15))
	}
	for _, size := range []image.Point{{1, 1}, {1, 1280}, {1280, 1}, {500, 700}} {
		if got := order(image.NewRGBA(image.Rectangle{Max: size}), slices.Clone(many), true); len(got) != len(many) {
			t.Errorf("%v: %d are left", size, len(got))
		}
	}
	start := time.Now()
	order(page(color.White), slices.Clone(many[:mostBubbles]), false)
	t.Log(time.Since(start))
}

func TestChoose(t *testing.T) {
	big, inside, loose := Box{0.1, 0.1, 0.5, 0.3}, Box{0.15, 0.12, 0.45, 0.28}, Box{0.6, 0.6, 0.8, 0.7}
	again := Box{0.11, 0.1, 0.5, 0.31}
	got := choose([]candidate{{inside, false}, {big, true}, {again, true}, {loose, false}})
	if !slices.Equal(got, []Box{big, loose}) {
		t.Errorf("got %v", got)
	}
}
