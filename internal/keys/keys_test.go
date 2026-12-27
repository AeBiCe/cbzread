package keys

import (
	"slices"
	"strings"
	"testing"

	"gioui.org/io/key"
)

func TestParse(t *testing.T) {
	for s, want := range map[string]Key{
		"h":            {First: Chord{"H", 0}},
		"H":            {First: Chord{"H", key.ModShift}},
		"Ctrl+f":       {First: Chord{"F", key.ModCtrl}},
		"ctrl+F":       {First: Chord{"F", key.ModCtrl}},
		"Ctrl+Shift+f": {First: Chord{"F", key.ModCtrl | key.ModShift}},
		"Ctrl++":       {First: Chord{"+", key.ModCtrl}},
		"+":            {First: Chord{"+", 0}},
		"$":            {First: Chord{"$", 0}},
		"pagedown":     {First: Chord{key.NamePageDown, 0}},
		"Shift+Space":  {First: Chord{key.NameSpace, key.ModShift}},
		"g g":          {First: Chord{"G", 0}, Then: Chord{"G", 0}},
	} {
		k, err := Parse(s)
		if err != nil || k != want {
			t.Errorf("%q: %+v, %v", s, k, err)
		}
		if again, err := Parse(k.String()); err != nil || again != k {
			t.Errorf("%q became %q", s, k)
		}
	}
	for _, s := range []string{"", "a b c", "Escape", "Hyper+x", "Foo", "é", "ab"} {
		if k, err := Parse(s); err == nil {
			t.Errorf("%q gave %+v", s, k)
		}
	}
}

func TestDefaultsAreClear(t *testing.T) {
	m := NewMap()
	seen := map[Action]bool{}
	for _, g := range Groups {
		for _, i := range g.Actions {
			if seen[i.Action] {
				t.Errorf("%s is there twice", i.Action)
			}
			seen[i.Action] = true
			for _, k := range m.Keys(i.Action) {
				for _, other := range m.rivals(i.Action, k) {
					if pair := []Action{i.Action, other}; !slices.Contains(pair, Search) || !slices.Contains(pair, PageDown) {
						t.Errorf("%s is for %v", k, pair)
					}
				}
			}
			if m.Changed(i.Action) {
				t.Errorf("%s has changed", i.Action)
			}
		}
	}
}

func get(m *Map, a Action) string { return strings.Join(texts(m.Keys(a)), ",") }

func TestLayers(t *testing.T) {
	m := NewMap(Bindings{"next_issue": {"x", "g"}, "blur": {}}, Bindings{"next_issue": {"y"}, "fit": {"x", "z"}, "back": {"z"}})
	for a, want := range map[Action]string{NextIssue: "x,g", Blur: "", Fit: "z", Back: "z", First: "Home"} {
		if got := get(m, a); got != want {
			t.Errorf("%s has %s, want %s", a, got, want)
		}
	}
	// A key from the settings is free elsewhere.
	if m = NewMap(Bindings{"next_issue": {"c"}}); get(m, Continue) != "c" {
		t.Error("c was taken in the library as well")
	}
}

func TestChange(t *testing.T) {
	m := NewMap()
	k, _ := Parse("w")
	b, from := m.Give(NextIssue, k)
	if m = NewMap(b); get(m, NextIssue) != "n,w" || get(m, Fit) != "" || len(from) != 1 || !m.Changed(Fit) {
		t.Errorf("%v from %v", b, from)
	}
	if err := b.Check(); err != nil {
		t.Error(err)
	}
	b2 := m.Reset(Fit)
	for a, k := range b2 {
		b[a] = k
	}
	if m = NewMap(b); get(m, NextIssue) != "n" || get(m, Fit) != "w" {
		t.Errorf("after resetting: %v", b)
	}
	k, _ = Parse("n")
	if m = NewMap(m.Take(NextIssue, k)); get(m, NextIssue) != "" {
		t.Error("not taken")
	}
}

func TestCheck(t *testing.T) {
	for _, b := range []Bindings{{"nope": {"x"}}, {"back": {"Foo"}}, {"fit": {"x"}, "next_issue": {"x"}}, {"fit": {"x"}, "bars": {"x x"}}} {
		if b.Check() == nil {
			t.Errorf("%v is accepted", b)
		}
	}
	for _, b := range []Bindings{nil, {"fit": {"x"}, "continue": {"x"}}, {"search": {"Ctrl+f"}, "page_down": {"Ctrl+f"}}, {"blur": {}}} {
		if err := b.Check(); err != nil {
			t.Errorf("%v: %v", b, err)
		}
	}
}
