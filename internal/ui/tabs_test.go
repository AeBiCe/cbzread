package ui

import (
	"testing"

	"gioui.org/io/key"

	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// pinned opens a Kavita that has a pinned page.
func pinned(t *testing.T, config settings.Settings) (*fakeKavita, *driver) {
	k := newKavita(t)
	k.elsewhere(30, pagesPerIssue)
	k.elsewhere(31, 5)
	d := newDriver(t, makeLibrary(t))
	d.a.progress.ChangeView(func(v *progress.View) {
		v.Pins = []settings.Pin{{Server: "Kavita", Title: "Comics", Page: "/api/opds/{key0}/libraries"}}
		v.Tab = "Kavita: /api/opds/{key0}/libraries"
	})
	d.a.Configure(config, Schemes{}, nil)
	d.a.SetSources([]Source{k.source()}, true, true)
	d.settle()
	return k, d
}

func TestPinContinues(t *testing.T) {
	k, d := pinned(t, settings.Settings{})
	d.shot("pin-continue")
	if d.a.source != 1 || len(d.a.servers[0].folders) != 0 {
		t.Fatalf("tab %d; the server's own was used", d.a.source)
	}
	if r := d.a.servers[1].resume; r == nil || len(r.entries) != 1 {
		t.Fatalf("to continue: %+v", r)
	}
	d.press("K")
	if !d.a.upper {
		t.Error("up did not go to the row")
	}
	d.press("C")
	d.want("c", viewReader, 5)
	d.press(key.NameEnd, "Q", "Q", "Q")
	k.want(t, "finished", d, 31, pagesPerIssue)
	if !d.a.atTop() || d.a.source != 1 {
		t.Error("not back at the pin")
	}
	// The server's own tab shows the same.
	d.a.show(0)
	d.settle()
	if n := len(d.a.servers[0].resume.entries); n != 1 || d.a.resume.cols == 0 {
		t.Errorf("%d to continue in the other tab", n)
	}
}

func TestSquareCorners(t *testing.T) {
	defer useCorners(nil)
	_, d := pinned(t, settings.Settings{})
	d.press(",")
	d.choose("Rounded corners", 1)
	if rounded {
		t.Error("still round")
	}
	d.shot("settings-square")
	d.press(key.NameEscape)
	d.shot("pin-square")
	d.a.Configure(settings.Settings{}, Schemes{}, nil)
	if rounded {
		t.Error("forgotten")
	}
	d.a.Configure(settings.Settings{RoundedCorners: new(true)}, Schemes{}, nil)
	if !rounded {
		t.Error("the config file does not come first")
	}
}
