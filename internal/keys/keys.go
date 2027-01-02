// Package keys knows what can be done with the keyboard, and with which keys.
package keys

import (
	"fmt"
	"slices"
	"strings"

	"gioui.org/io/key"
)

// Action is something that a key can do, as named in the settings.
type Action string

const (
	Up       Action = "up"
	Down     Action = "down"
	Left     Action = "left"
	Right    Action = "right"
	PageUp   Action = "page_up"
	PageDown Action = "page_down"
	HalfUp   Action = "half_page_up"
	HalfDown Action = "half_page_down"
	First    Action = "first"
	Last     Action = "last"
	RowStart Action = "row_start"
	RowEnd   Action = "row_end"
	Select   Action = "select"

	Back       Action = "back"
	Quit       Action = "quit"
	Fullscreen Action = "fullscreen"
	Help       Action = "help"
	Settings   Action = "settings"
	Undo       Action = "undo"
	Menu       Action = "menu"

	Search       Action = "search"
	NextTab      Action = "next_tab"
	PreviousTab  Action = "previous_tab"
	Continue     Action = "continue"
	Open         Action = "open"
	Refresh      Action = "refresh"
	Pin          Action = "pin"
	Download     Action = "download"
	DownloadAll  Action = "download_all"
	CoversLarger Action = "covers_larger"
	CoversLess   Action = "covers_smaller"
	CoversNormal Action = "covers_normal"
	Mark         Action = "mark_read"
	MarkAll      Action = "mark_all_read"
	Blur         Action = "blur"
	Problems     Action = "problems"
	Dismiss      Action = "dismiss_problems"

	OnePage       Action = "one_page"
	TwoPages      Action = "two_pages"
	Webtoon       Action = "webtoon"
	NextMode      Action = "next_mode"
	ShiftPairs    Action = "shift_pairs"
	Fit           Action = "fit"
	NextIssue     Action = "next_issue"
	PreviousIssue Action = "previous_issue"
	Thumbnails    Action = "thumbnails"
	Bars          Action = "bars"
	ZoomIn        Action = "zoom_in"
	ZoomOut       Action = "zoom_out"
	ZoomReset     Action = "zoom_reset"

	// These only exist if the program can find bubbles; see bubbles.go.
	NextBubble     Action = "next_bubble"
	PreviousBubble Action = "previous_bubble"
)

// place is a set of parts of the program where an action works. The same key
// can do different things in different places.
type place int

const (
	covers   place = 1 << iota // the library and the pages of a server
	detail                     // a series or a comic
	reading                    // the pages of a comic
	problems                   // the list of problems

	browsing = covers | detail
	anywhere = browsing | reading | problems
)

// Info describes an action.
type Info struct {
	Action Action
	Text   string
	place  place
	keys   string // the default ones, separated by commas
}

// Group is a set of actions that belong together.
type Group struct {
	Name    string
	Actions []Info
}

// Groups has all actions, in the order to show them.
var Groups = []Group{
	{"Everywhere", []Info{
		{Help, "Show the keys", anywhere, "H,?"},
		{Menu, "Show what can be done here", anywhere, "F10"},
		{Settings, "Settings", anywhere, "comma"},
		{Back, "Go back; in the library, quit", anywhere, "q,Backspace"},
		{Quit, "Quit", anywhere, "Ctrl+q"},
		{Fullscreen, "Full screen", anywhere, "f,F11"},
		{Undo, "Undo, while a message offers it", anywhere, "Ctrl+z"},
	}},
	{"Move", []Info{
		{Left, "Left, or previous page", anywhere, "Left,h"},
		{Right, "Right, or next page", anywhere, "Right,l"},
		{Up, "Up", anywhere, "Up,k"},
		{Down, "Down", anywhere, "Down,j"},
		{PageDown, "A screen down", anywhere, "PageDown,Space,Ctrl+f"},
		{PageUp, "A screen up", anywhere, "PageUp,Shift+Space,Ctrl+b"},
		{HalfDown, "Half a screen down", anywhere, "Ctrl+d"},
		{HalfUp, "Half a screen up", anywhere, "Ctrl+u"},
		{First, "To the first", anywhere, "Home,g g"},
		{Last, "To the last", anywhere, "End,G"},
		{RowStart, "Start of the row", browsing, "0"},
		{RowEnd, "End of the row", browsing, "$"},
		{Select, "Open; at the end of an issue, the next", anywhere, "Enter"},
	}},
	{"Library and servers", []Info{
		{Search, "Search", covers, "/,Ctrl+f"},
		{NextTab, "Next tab", covers, "Tab"},
		{PreviousTab, "Previous tab", covers, "Shift+Tab"},
		{Continue, "Continue reading", browsing, "c"},
		{Open, "Open a comic, or add a folder", covers, "o"},
		{Refresh, "Look for changes", browsing, "r"},
		{Pin, "Pin a folder, or a page of a server, as a tab", browsing, "p"},
		{CoversLarger, "Larger covers", covers, "+,=,Ctrl++,Ctrl+="},
		{CoversLess, "Smaller covers", covers, "-,Ctrl+-"},
		{CoversNormal, "Normal covers", covers, "Ctrl+0"},
		{Mark, "Mark a comic as read or unread", detail, "u"},
		{MarkAll, "Mark the whole series", detail, "U"},
		{Download, "Download a comic from a server, or stop that", browsing | reading, "d"},
		{DownloadAll, "Download the whole series", detail, "D"},
		{Blur, "Blur unread pages, or not", detail, "b"},
		{Problems, "Show what went wrong", covers, "e"},
		{Dismiss, "Hide what went wrong", problems, "d"},
	}},
	{"Reading", []Info{
		{OnePage, "One page", reading, "1"},
		{TwoPages, "Two pages", reading, "2"},
		{Webtoon, "Webtoon", reading, "3"},
		{NextMode, "Next way to show pages", reading, "m"},
		{ShiftPairs, "Shift the pairs of pages", reading, "s"},
		{Fit, "Fit the page or its width", reading, "w"},
		{NextIssue, "Next issue", reading, "n"},
		{PreviousIssue, "Previous issue", reading, "N"},
		{Thumbnails, "Thumbnails beside the page", reading, "t,F9"},
		{Bars, "Show or hide the bars", reading, "i"},
		{ZoomIn, "Zoom in", reading, "+,=,Ctrl++,Ctrl+="},
		{ZoomOut, "Zoom out", reading, "-,Ctrl+-"},
		{ZoomReset, "Normal size", reading, "0,Ctrl+0"},
	}},
}

func find(a Action) (Info, bool) {
	for _, g := range Groups {
		for _, i := range g.Actions {
			if i.Action == a {
				return i, true
			}
		}
	}
	return Info{}, false
}

func (i Info) defaults() []Key {
	var all []Key
	for s := range strings.SplitSeq(i.keys, ",") {
		k, err := Parse(strings.ReplaceAll(s, "comma", ","))
		if err != nil {
			panic(err)
		}
		all = append(all, k)
	}
	return all
}

// Chord is a key with the modifiers held down.
type Chord struct {
	Name key.Name
	Mods key.Modifiers
}

// Key is what has to be pressed: one chord, or two after each other.
type Key struct {
	First, Then Chord // Then is empty if there is only one
}

// Double reports whether two chords have to be pressed.
func (k Key) Double() bool { return k.Then != Chord{} }

var names = []struct {
	text string
	name key.Name
}{
	{"Left", key.NameLeftArrow}, {"Right", key.NameRightArrow}, {"Up", key.NameUpArrow}, {"Down", key.NameDownArrow},
	{"Enter", key.NameReturn}, {"Home", key.NameHome}, {"End", key.NameEnd},
	{"PageUp", key.NamePageUp}, {"PageDown", key.NamePageDown},
	{"Backspace", key.NameDeleteBackward}, {"Delete", key.NameDeleteForward},
	{"Tab", key.NameTab}, {"Space", key.NameSpace},
	{"F1", key.NameF1}, {"F2", key.NameF2}, {"F3", key.NameF3}, {"F4", key.NameF4}, {"F5", key.NameF5}, {"F6", key.NameF6},
	{"F7", key.NameF7}, {"F8", key.NameF8}, {"F9", key.NameF9}, {"F10", key.NameF10}, {"F11", key.NameF11}, {"F12", key.NameF12},
}

var modifiers = []struct {
	text string
	mod  key.Modifiers
}{{"Ctrl", key.ModCtrl}, {"Alt", key.ModAlt}, {"Super", key.ModSuper}, {"Shift", key.ModShift}}

// Parse reads a key as written in the settings, such as "h", "H", "Ctrl+f",
// "PageDown" or "g g".
func Parse(s string) (Key, error) {
	parts := strings.Fields(s)
	if len(parts) == 0 || len(parts) > 2 {
		return Key{}, fmt.Errorf("%q is not a key, nor two keys with a space between them", s)
	}
	var k Key
	for i, p := range parts {
		c, err := parseChord(p)
		if err != nil {
			return Key{}, err
		}
		if i == 0 {
			k.First = c
		} else {
			k.Then = c
		}
	}
	return k, nil
}

func parseChord(s string) (Chord, error) {
	var c Chord
	rest := s
	for {
		// The key itself may be a plus sign.
		before, after, ok := strings.Cut(rest, "+")
		if !ok || before == "" || after == "" {
			break
		}
		at := slices.IndexFunc(modifiers, func(m struct {
			text string
			mod  key.Modifiers
		}) bool {
			return strings.EqualFold(m.text, before)
		})
		if at < 0 {
			return c, fmt.Errorf("%q in %q is not one of Ctrl, Alt, Super and Shift", before, s)
		}
		c.Mods |= modifiers[at].mod
		rest = after
	}
	if len(rest) == 1 && rest[0] > ' ' && rest[0] <= '~' {
		c.Name = key.Name(strings.ToUpper(rest))
		if c.letter() && c.Mods == 0 && rest[0] < 'a' {
			c.Mods = key.ModShift
		}
		return c.tidy(), nil
	}
	for _, n := range names {
		if strings.EqualFold(n.text, rest) {
			c.Name = n.name
			return c, nil
		}
	}
	if strings.EqualFold(rest, "Escape") || strings.EqualFold(rest, "Esc") {
		return c, fmt.Errorf("Escape always goes back and cannot be used for anything else")
	}
	return c, fmt.Errorf("there is no key %q", rest)
}

func (c Chord) letter() bool { return len(c.Name) == 1 && c.Name[0] >= 'A' && c.Name[0] <= 'Z' }

// symbol reports whether this is a character that is not a letter. Whether that
// takes the Shift key depends on the keyboard.
func (c Chord) symbol() bool { return len(c.Name) == 1 && !c.letter() }

// tidy makes chords for the same thing equal.
func (c Chord) tidy() Chord {
	if c.symbol() {
		c.Mods &^= key.ModShift
	}
	if c.Name == key.NameEnter {
		c.Name = key.NameReturn // The one of the number pad.
	}
	return c
}

// Pressed returns the chord of a key press. It is not ok if that cannot be used
// for an action.
func Pressed(name key.Name, mods key.Modifiers) (c Chord, ok bool) {
	c = Chord{name, mods}.tidy()
	return c, c.letter() || c.symbol() || slices.ContainsFunc(names, func(n struct {
		text string
		name key.Name
	}) bool {
		return n.name == c.Name
	})
}

// Filters matches presses of the chord.
func (c Chord) Filters() []key.Filter {
	f := key.Filter{Name: c.Name, Required: c.Mods}
	if c.symbol() {
		f.Optional = key.ModShift
	}
	if c.Name == key.NameReturn {
		pad := f
		pad.Name = key.NameEnter
		return []key.Filter{f, pad}
	}
	return []key.Filter{f}
}

func (c Chord) String() string {
	if c.letter() {
		switch c.Mods {
		case 0:
			return strings.ToLower(string(c.Name))
		case key.ModShift:
			return string(c.Name)
		}
	}
	text := string(c.Name)
	if c.letter() {
		text = strings.ToLower(text)
	}
	for _, n := range names {
		if n.name == c.Name {
			text = n.text
		}
	}
	for _, m := range slices.Backward(modifiers) {
		if c.Mods.Contain(m.mod) {
			text = m.text + "+" + text
		}
	}
	return text
}

func (k Key) String() string {
	if k.Double() {
		return k.First.String() + " " + k.Then.String()
	}
	return k.First.String()
}

// clashes reports whether two keys cannot be told apart, or only by waiting
// for another key press.
func (k Key) clashes(other Key) bool {
	return k == other || (k.First == other.First && k.Double() != other.Double())
}

// Bindings are keys by action, as in the settings.
type Bindings map[string][]string

// Check reports mistakes.
func (b Bindings) Check() error {
	type use struct {
		info Info
		key  Key
	}
	var uses []use
	names := slices.Sorted(func(yield func(string) bool) {
		for n := range b {
			if !yield(n) {
				return
			}
		}
	})
	for _, name := range names {
		info, ok := find(Action(name))
		if !ok {
			return fmt.Errorf(`"keys": there is no action %q`, name)
		}
		usual := info.defaults()
		for _, s := range b[name] {
			k, err := Parse(s)
			if err != nil {
				return fmt.Errorf(`"keys": %q: %w`, name, err)
			}
			for _, u := range uses {
				// Some defaults overlap on purpose.
				if u.info.Action != info.Action && u.info.place&info.place != 0 && k.clashes(u.key) &&
					!(slices.Contains(usual, k) && slices.Contains(u.info.defaults(), u.key)) {
					return fmt.Errorf(`"keys": %q cannot be used for both %q and %q`, s, u.info.Action, name)
				}
			}
			uses = append(uses, use{info, k})
		}
	}
	return nil
}

// Map says which keys to use for each action.
type Map struct{ keys map[Action][]Key }

// NewMap combines settings, the most important first, with the defaults for
// everything that is in none. A key that is given to an action is no longer used
// for others that have it from less important settings.
func NewMap(layers ...Bindings) *Map {
	m := &Map{keys: map[Action][]Key{}}
	level := map[Action]int{}
	for _, g := range Groups {
		for _, info := range g.Actions {
			a := info.Action
			level[a] = len(layers)
			m.keys[a] = info.defaults()
			for i, l := range layers {
				list, ok := l[string(a)]
				if !ok {
					continue
				}
				level[a], m.keys[a] = i, nil
				for _, s := range list {
					if k, err := Parse(s); err == nil && !slices.Contains(m.keys[a], k) {
						m.keys[a] = append(m.keys[a], k)
					}
				}
				break
			}
		}
	}
	for a := range m.keys {
		m.keys[a] = slices.DeleteFunc(m.keys[a], func(k Key) bool {
			for _, b := range m.rivals(a, k) {
				if level[b] < level[a] {
					return true
				}
			}
			return false
		})
	}
	return m
}

// rivals returns the other actions that have a key like k in the same place.
func (m *Map) rivals(a Action, k Key) []Action {
	var all []Action
	info, _ := find(a)
	for _, g := range Groups {
		for _, other := range g.Actions {
			if other.Action != a && other.place&info.place != 0 && slices.ContainsFunc(m.keys[other.Action], k.clashes) {
				all = append(all, other.Action)
			}
		}
	}
	return all
}

// Keys returns the keys for an action.
func (m *Map) Keys(a Action) []Key { return m.keys[a] }

// Changed reports whether an action has other keys than by default.
func (m *Map) Changed(a Action) bool {
	info, _ := find(a)
	return !slices.Equal(m.keys[a], info.defaults())
}

func texts(all []Key) []string {
	out := []string{} // An empty list means no keys at all.
	for _, k := range all {
		out = append(out, k.String())
	}
	return out
}

// Give returns the changes that add a key to an action, and take it from
// others. The names of those are returned too.
func (m *Map) Give(a Action, k Key) (Bindings, []string) {
	b, from := Bindings{}, []string(nil)
	if !slices.Contains(m.keys[a], k) {
		b[string(a)] = append(texts(m.keys[a]), k.String())
	}
	for _, other := range m.rivals(a, k) {
		b[string(other)] = texts(slices.DeleteFunc(slices.Clone(m.keys[other]), k.clashes))
		info, _ := find(other)
		from = append(from, info.Text)
	}
	return b, from
}

// Take returns the change that removes a key from an action.
func (m *Map) Take(a Action, k Key) Bindings {
	return Bindings{string(a): texts(slices.DeleteFunc(slices.Clone(m.keys[a]), func(o Key) bool { return o == k }))}
}

// Reset returns the changes that give an action its usual keys.
func (m *Map) Reset(a Action) Bindings {
	info, _ := find(a)
	b := Bindings{string(a): texts(info.defaults())}
	for _, k := range info.defaults() {
		for _, other := range m.rivals(a, k) {
			oinfo, _ := find(other)
			if slices.Contains(oinfo.defaults(), k) {
				continue // They share it.
			}
			left, ok := b[string(other)]
			if !ok {
				left = texts(m.keys[other])
			}
			b[string(other)] = slices.DeleteFunc(left, func(s string) bool {
				o, _ := Parse(s)
				return o.clashes(k)
			})
		}
	}
	return b
}

// Types reports whether the chord makes or edits text in a text field.
func (c Chord) Types() bool {
	if c.Mods&(key.ModCtrl|key.ModAlt|key.ModSuper) != 0 {
		return c.Mods == key.ModCtrl && len(c.Name) == 1 && slices.Contains([]key.Name{"A", "C", "V", "X", "Z"}, c.Name)
	}
	return !(len(c.Name) > 1 && c.Name[0] == 'F')
}

// Defaults returns the usual keys of every action.
func Defaults() Bindings {
	b, m := Bindings{}, NewMap()
	for a, k := range m.keys {
		b[string(a)] = texts(k)
	}
	return b
}
