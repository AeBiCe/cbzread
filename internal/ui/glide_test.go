package ui

import (
	"math"
	"testing"
	"time"
)

func TestGlideIsSmooth(t *testing.T) {
	var g glide
	const notch, frames = 150, 90
	total, last, largest := 0, 0, 0
	for i := range frames {
		if i < 30 && i%6 == 0 { // Five notches, a tenth of a second apart.
			g.add(notch)
		}
		n := g.step(1.0 / 60)
		if n < 0 {
			t.Fatalf("frame %d moved backwards by %d", i, n)
		}
		largest = max(largest, int(math.Abs(float64(n-last))))
		last = n
		total += n
	}
	if total != 5*notch || g.moving() {
		t.Errorf("moved %d px, still moving: %v", total, g.moving())
	}
	// Unanimated, each notch would change the speed by 150 px per frame.
	if largest > 15 {
		t.Errorf("speed changed by %d px per frame", largest)
	}
}

func TestSmallMovementsAreNotLost(t *testing.T) {
	var g glide
	total := 0
	for range 100 {
		total += g.direct(0.3)
	}
	if total != 30 {
		t.Errorf("moved %d px, want 30", total)
	}
}

func TestFrameClockIgnoresJitter(t *testing.T) {
	var c frameClock
	now := time.Now()
	c.tick(now, true)
	for i := range 100 {
		jitter := time.Duration(i%3-1) * 2 * time.Millisecond
		dt := c.tick(now.Add(time.Duration(i+1)*16667*time.Microsecond+jitter), true)
		if math.Abs(dt-1.0/60) > 0.0015 {
			t.Fatalf("frame %d advanced by %v s", i, dt)
		}
	}
	if dt := c.tick(now.Add(time.Hour), true); dt > 0.05 {
		t.Errorf("advanced by %v s after a pause", dt)
	}
}
