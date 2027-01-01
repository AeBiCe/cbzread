package ui

import (
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"

	"cbzread/internal/keys"
)

// keyInput turns key presses into actions.
type keyInput struct {
	keys *keys.Map
	// The first of two chords, and when it was pressed.
	first   keys.Chord
	pressed time.Time
	last    keys.Chord // that led to an action
}

// between is how much time there may be between two chords that belong together.
const between = time.Second

// next returns the next of the given actions that the user asks for. If a key is
// for more than one of them, the first counts.
func (in *keyInput) next(gtx layout.Context, actions ...keys.Action) (keys.Action, bool) {
	return in.read(gtx, false, actions)
}

// whileTyping is next for when keys that make text must be left alone.
func (in *keyInput) whileTyping(gtx layout.Context, actions ...keys.Action) (keys.Action, bool) {
	return in.read(gtx, true, actions)
}

func (in *keyInput) read(gtx layout.Context, typing bool, actions []keys.Action) (keys.Action, bool) {
	for {
		waiting := in.first != keys.Chord{} && gtx.Now.Sub(in.pressed) < between
		var filters []event.Filter
		add := func(c keys.Chord) {
			for _, f := range c.Filters() {
				filters = append(filters, f)
			}
		}
		type use struct {
			action keys.Action
			key    keys.Key
		}
		var uses []use
		for _, a := range actions {
			for _, k := range in.keys.Keys(a) {
				if typing && k.First.Types() {
					continue
				}
				uses = append(uses, use{a, k})
				add(k.First)
				if waiting && k.Double() && k.First == in.first {
					add(k.Then)
				}
			}
		}
		if len(filters) == 0 {
			return "", false
		}
		name, mods, ok := pressed(gtx, filters...)
		if !ok {
			return "", false
		}
		c, _ := keys.Pressed(name, mods)
		first := in.first
		in.first, in.last = keys.Chord{}, c
		if waiting {
			for _, u := range uses {
				if u.key.Double() && u.key.First == first && u.key.Then == c {
					return u.action, true
				}
			}
		}
		for _, u := range uses {
			if u.key.First != c {
				continue
			}
			if !u.key.Double() {
				return u.action, true
			}
			in.first, in.pressed = c, gtx.Now
		}
	}
}

// pressed returns the next key press that matches the filters.
func pressed(gtx layout.Context, filters ...event.Filter) (key.Name, key.Modifiers, bool) {
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return "", 0, false
		}
		if e, isKey := ev.(key.Event); isKey && e.State == key.Press {
			return e.Name, e.Modifiers, true
		}
	}
}
