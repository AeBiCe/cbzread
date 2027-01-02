package ui

import (
	"math"
	"time"

	"gioui.org/layout"
)

const (
	// glideRate sets how quickly a glide settles. At 18 per second, most of the
	// distance is covered within a fifth of a second.
	glideRate = 18.0
	// typicalFrame is assumed for the first frame of a movement.
	typicalFrame = 1.0 / 60
)

// glide eases a movement along one axis. It behaves like a critically damped
// spring: speed changes gradually, also when more distance is added on the
// way, and it never overshoots.
type glide struct {
	left  float64 // distance still to go
	speed float64 // pixels per second
	part  float64 // movement smaller than a pixel, kept for later
}

func (g *glide) add(d float32) { g.left += float64(d) }

func (g *glide) stop() { *g = glide{} }

func (g *glide) moving() bool { return g.left != 0 || g.speed != 0 }

// step advances by dt seconds and returns how many whole pixels to move.
func (g *glide) step(dt float64) int {
	if g.moving() {
		before := g.left
		k := glideRate*g.left - g.speed
		decay := math.Exp(-glideRate * dt)
		g.left = (g.left + k*dt) * decay
		g.speed = (g.speed + glideRate*k*dt) * decay
		if math.Abs(g.left) < 0.5 && math.Abs(g.speed) < 10 {
			g.left, g.speed = 0, 0
		}
		g.part += before - g.left
	}
	return g.whole()
}

// direct moves right away, for input that is already smooth.
func (g *glide) direct(d float32) int {
	g.part += float64(d)
	return g.whole()
}

// wheelNotch is the least that Gio reports for one step of a mouse wheel.
// Touchpads send smaller movements, many times a second.
const wheelNotch = 60

// wheel takes a movement as reported by Gio, and returns how many pixels to move right
// away. A mouse wheel moves in steps, which are eased. A touchpad must follow the
// fingers directly.
func (g *glide) wheel(gtx layout.Context, d float32) int {
	px := d * gtx.Metric.PxPerDp // Gio reports distances without the display's scale.
	if d >= wheelNotch || d <= -wheelNotch {
		g.add(px)
		return 0
	}
	g.left, g.speed = 0, 0
	return g.direct(px)
}

func (g *glide) whole() int {
	n := math.Round(g.part)
	g.part -= n
	return int(n)
}

// frameClock measures the time between frames. Frames are shown at a steady
// rate but drawn slightly early or late, and following that jitter would make
// movement look uneven.
type frameClock struct {
	last   time.Time
	usual  float64
	moving bool
}

// tick returns the seconds to advance. moving says whether anything moves in
// this frame; time that passes without movement does not count.
func (c *frameClock) tick(now time.Time, moving bool) float64 {
	dt := now.Sub(c.last).Seconds()
	c.last = now
	if !c.moving {
		dt = typicalFrame
		if c.usual > 0 {
			dt = c.usual
		}
	}
	c.moving = moving
	dt = min(max(dt, 0.001), 0.05)
	if c.usual == 0 {
		c.usual = dt
	}
	if math.Abs(dt-c.usual) < c.usual/2 {
		c.usual += (dt - c.usual) / 10
		return c.usual
	}
	// The rate changed or a frame was missed.
	c.usual += (dt - c.usual) / 4
	return dt
}
