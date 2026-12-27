package ui

import (
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
)

// Movements by half a screen, which no key on the keyboard has.
const (
	halfDown key.Name = "half down"
	halfUp   key.Name = "half up"
)

// vim turns Vim's movement keys into the plain keys that do the same. The keys
// h, j, k and l are not included; they work like arrows everywhere.
type vim struct {
	g time.Time // when the first g of gg was pressed
}

// vimFilters are the filters for the keys that vim translates.
func vimFilters(more ...event.Filter) []event.Filter {
	return append(more,
		key.Filter{Name: "G", Optional: key.ModShift},
		key.Filter{Name: "D", Required: key.ModCtrl}, key.Filter{Name: "U", Required: key.ModCtrl},
		key.Filter{Name: "F", Required: key.ModCtrl}, key.Filter{Name: "B", Required: key.ModCtrl})
}

// translate returns the key to act on. That is "" after the first g of gg.
func (v *vim) translate(now time.Time, name key.Name, mods key.Modifiers) key.Name {
	first := v.g
	v.g = time.Time{}
	switch {
	case name == "G" && mods.Contain(key.ModShift):
		return key.NameEnd
	case name == "G" && !first.IsZero() && now.Sub(first) < time.Second:
		return key.NameHome
	case name == "G":
		v.g = now
		return ""
	case !mods.Contain(key.ModCtrl):
		return name
	case name == "D":
		return halfDown
	case name == "U":
		return halfUp
	case name == "F":
		return key.NamePageDown
	case name == "B":
		return key.NamePageUp
	}
	return name
}
