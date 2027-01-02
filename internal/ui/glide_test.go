package ui

import (
	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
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

// A grid must not jump by a whole step of the wheel, nor by a row for a key.
func TestGridScrollsSmoothly(t *testing.T) {
	d := openKavita(t, newKavita(t))
	d.steps(key.NameEnd, key.NameReturn)
	g := &d.top().grid
	d.settle()
	at := func() int { // in pixels, as all rows are equally high
		return g.list.Position.First*g.size.Y + g.list.Position.Offset
	}
	// move returns how far it went, and the largest step of a single frame.
	move := func() (far, most int) {
		start, last := at(), at()
		for range 100 {
			d.frame()
			most = max(most, at()-last, last-at())
			last = at()
		}
		if g.glide.moving() {
			t.Error("it never stops")
		}
		return last - start, most
	}
	notch := func(y float32) {
		d.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(550, 400), Scroll: f32.Pt(0, y)})
	}
	notch(100)
	if far, most := move(); far != 100 || most > 20 {
		t.Errorf("a step of the wheel: %d px, %d at once", far, most)
	}
	notch(7)
	d.frame()
	if at() != 107 {
		t.Errorf("a touchpad: at %d", at())
	}
	notch(-1000)
	if move(); at() != 0 {
		t.Errorf("at the top: %d", at())
	}
	notch(-100)
	d.frame()
	d.frame()
	if g.glide.moving() {
		t.Error("it goes on past the top")
	}

	// Going down by keys, faster than it scrolls.
	g.sel(0)
	d.frame()
	most := 0
	for range 5 {
		d.router.Queue(key.Event{Name: key.NameDownArrow, State: key.Press})
		for range 2 {
			last := at()
			d.frame()
			most = max(most, at()-last)
		}
	}
	_, more := move()
	if row := g.rowOf(g.selected); row != 5 || (row+1)*g.size.Y > at()+800 || row*g.size.Y < at() {
		t.Errorf("row %d is not in view at %d", row, at())
	}
	if most = max(most, more); most > g.size.Y/2 {
		t.Errorf("a key moved it by %d px at once", most)
	}
}
