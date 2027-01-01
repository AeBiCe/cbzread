package ui

import (
	"image"
	"reflect"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

// Nothing is highlighted until the user moves with the keys, and the first key only
// shows where that starts.
func TestHighlight(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	byKeys = false
	d.settle()
	d.shot("no-highlight")
	d.press("L")
	if !byKeys || d.a.covers.selected != 0 {
		t.Errorf("the first key: %v, selected %d", byKeys, d.a.covers.selected)
	}
	d.press("L")
	if d.a.covers.selected != 1 {
		t.Errorf("the second key: selected %d", d.a.covers.selected)
	}
	d.click(1095, 780)
	if byKeys {
		t.Error("still there after a click")
	}

	d.press(",")
	d.shot("no-highlight-settings")
	d.press("J")
	if !byKeys || d.a.panel.row != 0 {
		t.Errorf("settings, the first key: %v, row %d", byKeys, d.a.panel.row)
	}
	d.press("J")
	if d.a.panel.row != 1 {
		t.Errorf("settings, the second key: row %d", d.a.panel.row)
	}
	// Enter does not change what cannot be seen.
	byKeys = false
	before := d.a.progress.View()
	d.press(key.NameReturn)
	if !byKeys || !reflect.DeepEqual(d.a.progress.View(), before) {
		t.Error("Enter changed a setting")
	}
}

func TestMarkShowsFirst(t *testing.T) {
	d := newDriver(t, makeLibrary(t))
	d.settle()
	d.press(key.NameReturn)
	d.want("series", viewSeries, 0)
	byKeys = false
	e := d.a.library[d.a.series].Issues[0]
	d.press("U")
	if d.a.readState(e).finished || !byKeys {
		t.Error("marked before it was shown what")
	}
	d.press("U")
	if !d.a.readState(e).finished {
		t.Error("not marked")
	}
}

// The tip of a button must not stay when something covers it.
func TestTipBelowPanel(t *testing.T) {
	d := openReader(t)
	d.size = image.Pt(1100, 800)
	hover := func() {
		for x := float32(1090); x > 600 && !d.a.full.click.Hovered(); x -= 10 {
			d.queue(mouse(pointer.Move, 0, x, 26))
			d.frame()
		}
		d.now = d.now.Add(time.Second)
		d.frame()
		d.frame()
	}
	hover()
	if d.a.full.hovered.IsZero() {
		t.Fatal("no tip")
	}
	d.press(",")
	if !d.a.full.hovered.IsZero() {
		t.Error("the tip is still there")
	}
}
