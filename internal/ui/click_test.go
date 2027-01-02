package ui

import (
	"fmt"
	"image"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"cbzread/internal/comic"
	"cbzread/internal/opds"
)

func mouse(k pointer.Kind, b pointer.Buttons, x, y float32) pointer.Event {
	return pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(x, y)}
}

// Every click on an issue has to open it, whatever happens around it.
func TestClicksAreNotLost(t *testing.T) {
	dir := t.TempDir()
	for i := range 6 {
		makeComic(t, filepath.Join(dir, fmt.Sprintf("Book %d.cbz", i)), "<Series>Some</Series>", 3, image.Pt(200, 300))
	}
	d := newDriver(t, dir)
	d.settle()
	d.press(key.NameReturn)
	for _, wait := range []int{0, 1, 5} { // frames after going back
		for _, held := range []int{0, 1, 5} { // frames with the button down
			for _, shake := range []float32{0, 3, 12} {
				for _, back := range []string{"key", "mouse"} {
					d.want("before", viewSeries, 0)
					// The pointer has not moved since the last click.
					d.router.Queue(mouse(pointer.Press, pointer.ButtonPrimary, 180, 500))
					for range held {
						d.frame()
					}
					if shake != 0 {
						d.router.Queue(mouse(pointer.Move, pointer.ButtonPrimary, 180+shake, 500))
					}
					d.router.Queue(mouse(pointer.Release, 0, 180+shake, 500))
					d.frame()
					d.frame()
					if d.a.view != viewComic {
						t.Errorf("lost: wait %d, held %d, shake %v, back by %s", wait, held, shake, back)
						continue
					}
					if back == "key" {
						d.queue(key.Event{Name: "Q", State: key.Press})
					} else {
						d.queue(mouse(pointer.Press, pointer.ButtonQuaternary, 180, 500))
						d.queue(mouse(pointer.Release, 0, 180, 500))
					}
					for range wait {
						d.frame()
					}
				}
			}
		}
	}
}

// More issues can arrive while the button is down.
func TestClickWhileLoadingMore(t *testing.T) {
	k := newKavita(t)
	d := openKavita(t, k)
	d.press(key.NameEnd, key.NameReturn)
	d.press(key.NameReturn)
	f := d.top()
	if len(f.entries) != 3 || !f.comics {
		t.Fatalf("opened %+v", f)
	}
	d.queue(mouse(pointer.Move, 0, 180, 500))
	d.frame()
	d.queue(mouse(pointer.Press, pointer.ButtonPrimary, 180, 500))
	more := &opds.Feed{}
	for i := range 30 {
		more.Entries = append(more.Entries, opds.Entry{Info: comic.Info{Title: fmt.Sprint("More ", i)}})
	}
	d.a.received(f, more, nil)
	d.frame()
	d.queue(mouse(pointer.Release, 0, 180, 500))
	d.frame()
	d.want("clicked while loading", viewComic, 0)
}

// A click counts if the pointer slips over a cell's edge or the list scrolls
// under it, but not if the user drags away on purpose.
func TestUnsteadyClicks(t *testing.T) {
	dir := t.TempDir()
	for i := range 40 {
		makeComic(t, filepath.Join(dir, fmt.Sprintf("Book %02d.cbz", i)), "<Series>Some</Series>", 2, image.Pt(200, 300))
	}
	press := func(x, y float32) pointer.Event { return mouse(pointer.Press, pointer.ButtonPrimary, x, y) }
	move := func(x, y float32) pointer.Event { return mouse(pointer.Move, pointer.ButtonPrimary, x, y) }
	release := func(x, y float32) pointer.Event { return mouse(pointer.Release, 0, x, y) }
	notch := pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(180, 600), Scroll: f32.Pt(0, 120)}
	for _, c := range []struct {
		name   string
		open   int // the selected issue, or -1 if nothing opens
		events []pointer.Event
	}{
		{"over the edge", 0, []pointer.Event{press(186, 600), move(190, 600), release(190, 600)}},
		{"off the grid", 0, []pointer.Event{press(34, 600), move(28, 600), release(28, 600)}},
		{"scrolled", 0, []pointer.Event{press(180, 600), notch, notch, notch, release(180, 600)}},
		{"dragged away", -1, []pointer.Event{press(180, 600), move(300, 600), release(300, 600)}},
		{"pressed beside the cells", -1, []pointer.Event{press(28, 600), move(34, 600), release(34, 600)}},
		{"right button", -1, []pointer.Event{mouse(pointer.Press, pointer.ButtonSecondary, 180, 600), release(180, 600)}},
	} {
		for _, each := range []bool{false, true} {
			d := newDriver(t, dir)
			d.settle()
			d.press(key.NameReturn)
			d.queue(mouse(pointer.Move, 0, c.events[0].Position.X, 600))
			d.frame()
			for _, e := range c.events {
				d.router.Queue(e)
				if each {
					d.frame()
				}
			}
			d.frame()
			d.frame()
			opened := -1
			if d.a.view == viewComic {
				opened = d.a.issues.grid.selected
			}
			if opened != c.open {
				t.Errorf("%s (frames between: %v): opened %d, want %d", c.name, each, opened, c.open)
			}
		}
	}
}

// Only a cover and its text can be clicked, not the empty room around them.
func TestClickBesideText(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	g := &d.a.covers
	hovered := func(x, y float32) bool {
		d.queue(mouse(pointer.Move, 0, x, y))
		d.frame()
		return g.clicks[0].Hovered()
	}
	// The cover ends at 346, and the two lines below it at about 392.
	for _, c := range []struct {
		x, y float32
		want bool
	}{{110, 200, true}, {110, 350, true}, {110, 385, true}, {110, 400, false}, {110, 420, false}, {24, 200, false}, {196, 200, false}} {
		if got := hovered(c.x, c.y); got != c.want {
			t.Errorf("at %v, %v: %v", c.x, c.y, got)
		}
	}
	d.click(110, 420)
	d.want("below the text", viewLibrary, 0)
	d.click(110, 385)
	d.want("the text", viewSeries, 0)
}
