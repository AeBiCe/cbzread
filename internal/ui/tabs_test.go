package ui

import (
	"slices"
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
	d.press(key.NameEnd, key.NameRightArrow, "Q", "Q", "Q")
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

func TestHiddenTabs(t *testing.T) {
	_, d := pinned(t, settings.Settings{})
	want := func(what string, source int, tabs ...int) {
		t.Helper()
		if got := d.a.shownTabs(); d.a.source != source || !slices.Equal(got, tabs) {
			t.Errorf("%s: in tab %d of %v", what, d.a.source, got)
		}
	}
	want("start", 1, -1, 0, 1)
	d.press(",")
	d.choose("Tabs at the top", 1)
	want("without Kavita", 1, -1, 1)
	d.shot("settings-tabs")
	d.choose("Tabs at the top", 2)
	want("without the open one", -1, -1)
	d.choose("Tabs at the top", 0)
	if want("without any", -1, -1); d.a.isHidden(-1) || d.a.panel.message == "" {
		t.Error("all are hidden")
	}
	d.choose("Tabs at the top", 2)
	d.press(key.NameEscape, key.NameTab)
	want("Tab leaves out Kavita", 1, -1, 1)
	d.chord(key.ModShift, key.NameTab)
	want("and back", -1, -1, 1)

	// Without its pin, the server is shown although it is hidden.
	d.press(key.NameTab, ",")
	d.choose("Tabs at the top", 0)
	want("only the pin", 1, 1)
	d.press(key.NameEscape)
	d.shot("one-tab")
	d.press("P")
	want("its server has to do", 0, 0)
	d.a.hideTab(0, false)
	if got := d.a.progress.View().HiddenTabs; !slices.Equal(got, []string{localTab}) {
		t.Errorf("stored %v", got)
	}
}

func TestHiddenTabsInConfig(t *testing.T) {
	_, d := pinned(t, settings.Settings{HiddenTabs: []string{"Comics", "local", "Nothing"}})
	if d.a.source != 0 || !slices.Equal(d.a.shownTabs(), []int{0}) {
		t.Errorf("in tab %d of %v", d.a.source, d.a.shownTabs())
	}
	if !slices.ContainsFunc(d.a.problems, func(p problem) bool {
		return p.text == `There is no tab "Nothing", which is one of the hidden_tabs in config.json`
	}) {
		t.Errorf("problems: %v", d.a.problems)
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
