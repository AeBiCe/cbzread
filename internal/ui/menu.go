package ui

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
	"cbzread/internal/settings"
)

// menuItem is a line of a menu. Without do, it is the title of those below it.
type menuItem struct {
	label  string
	action keys.Action // to show its key
	active bool        // this is how it is now
	do     func()
}

// menu is a list of things to do that drops down from a button. It is closed if
// there are no items.
type menu struct {
	items  func() []menuItem // as they are now
	x      int               // where it starts, or -1 for the right edge
	clicks []*gesture.Click
	list   widget.List
	sel    int
	scrim  bool // tag for what is around it
	inside bool
}

func (a *App) openMenu(x int, items func() []menuItem) {
	a.popup = menu{items: items, x: x, sel: -1, list: widget.List{List: layout.List{Axis: layout.Vertical}}}
	a.host.Invalidate()
}

func (a *App) closeMenu() {
	a.popup.items = nil
	a.host.Invalidate()
}

// moveInMenu selects the next item that does something.
func (m *menu) move(items []menuItem, step int) {
	for i := m.sel + step; i >= 0 && i < len(items); i += step {
		if items[i].do != nil {
			m.sel = i
			return
		}
	}
}

func (a *App) layoutMenu(gtx layout.Context) {
	m, view := &a.popup, gtx.Constraints.Max
	items := m.items()
	chosen := -1
	for {
		name, _, ok := pressed(gtx, key.Filter{Name: key.NameEscape}, key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
		if !ok {
			break
		}
		switch name {
		case key.NameEscape:
			a.closeMenu()
			return
		case key.NameUpArrow:
			m.move(items, -1)
		case key.NameDownArrow:
			m.move(items, 1)
		default:
			chosen = m.sel
		}
	}
	for {
		action, ok := a.in.next(gtx, keys.Back, keys.Menu, keys.Up, keys.Down, keys.Select)
		if !ok {
			break
		}
		switch action {
		case keys.Back, keys.Menu:
			a.closeMenu()
			return
		case keys.Up:
			m.move(items, -1)
		case keys.Down:
			m.move(items, 1)
		default:
			chosen = m.sel
		}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &m.scrim, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && (e.Source == pointer.Touch || e.Buttons == pointer.ButtonPrimary) {
			a.closeMenu()
			return
		}
	}
	area := clip.Rect{Max: view}.Push(gtx.Ops)
	event.Op(gtx.Ops, &m.scrim)
	pointer.CursorDefault.Add(gtx.Ops)
	area.Pop()

	for len(m.clicks) < len(items) {
		m.clicks = append(m.clicks, new(gesture.Click))
	}
	line, pad, top := textDp(gtx, 30), gtx.Dp(6), gtx.Dp(26)+textDp(gtx, 24)
	w := min(textDp(gtx, 290), view.X)
	h := min(len(items)*line+2*pad, view.Y-top-pad)
	if h <= 2*pad {
		return
	}
	x := min(m.x, view.X-w)
	if m.x < 0 {
		x = max(view.X-w-gtx.Dp(12), 0)
	}
	r := image.Rect(x, top, x+w, top+h)
	shape := corners(gtx, r, 8)
	fillShape(gtx, shape.Op(gtx.Ops), colPanel)
	paint.FillShape(gtx.Ops, colDim, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
	within(gtx, r.Inset(pad), func(gtx layout.Context) {
		event.Op(gtx.Ops, &m.inside) // Keep clicks from reaching the scrim.
		if pos := &m.list.Position; m.sel >= 0 && pos.Count > 0 {
			if m.sel < pos.First {
				pos.First, pos.Offset, pos.BeforeEnd = m.sel, 0, true
			} else if last := (gtx.Constraints.Max.Y+pos.Offset)/line - 1; m.sel > pos.First+last {
				pos.First, pos.Offset, pos.BeforeEnd = m.sel-last, 0, true
			}
		}
		list := scrolling(a.th, &m.list)
		list.AnchorStrategy = material.Overlay
		list.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
			it := items[i]
			if clicks(gtx, m.clicks[i]) && it.do != nil {
				chosen = i
			}
			size := image.Pt(gtx.Constraints.Max.X, line)
			area := corners(gtx, image.Rectangle{Max: size}, 5).Push(gtx.Ops)
			label := func(x int, size unit.Sp, s string, end bool) {
				l := material.Label(a.th, size, s)
				l.MaxLines = 1
				if it.do == nil || end {
					l.Color = colDim
				}
				gtx := gtx
				gtx.Constraints = layout.Constraints{Max: image.Pt(max(gtx.Constraints.Max.X-x-gtx.Dp(10), 0), line)}
				macro := op.Record(gtx.Ops)
				dims := l.Layout(gtx)
				call := macro.Stop()
				if end {
					x = gtx.Constraints.Max.X - dims.Size.X
				}
				defer op.Offset(image.Pt(x, (line-dims.Size.Y)/2)).Push(gtx.Ops).Pop()
				call.Add(gtx.Ops)
			}
			if it.do == nil {
				label(gtx.Dp(8), 12, it.label, false)
			} else {
				if m.clicks[i].Hovered() || i == m.sel {
					paint.Fill(gtx.Ops, colHover)
				}
				if it.active {
					dot := gtx.Dp(7)
					fillShape(gtx, clip.Ellipse(center(image.Pt(dot, dot), image.Rect(0, 0, gtx.Dp(24), line))).Op(gtx.Ops), colAccent)
				}
				label(gtx.Dp(24), 14, it.label, false)
				label(0, 12, firstKey(it.action), true)
				pointer.CursorPointer.Add(gtx.Ops)
				m.clicks[i].Add(gtx.Ops)
			}
			area.Pop()
			return layout.Dimensions{Size: size}
		})
	})
	if chosen >= 0 && chosen < len(items) && items[chosen].do != nil {
		a.closeMenu()
		items[chosen].do()
	}
}

// mainMenu has everything that can be done on the page, also what has no button
// or no room for one.
func (a *App) mainMenu() []menuItem {
	var all []menuItem
	add := func(on bool, label string, action keys.Action, do func()) {
		if on {
			all = append(all, menuItem{label: label, action: action, do: do})
		}
	}
	// press does what the page does if its button is clicked.
	press := func(b *button) func() { return func() { b.clicked = true } }
	switch a.view {
	case viewLibrary:
		add(true, "Look for changes", keys.Refresh, press(&a.refreshing))
		add(a.host.Choose != nil, "Open…", keys.Open, a.pickFile)
		add(a.lib.Keep, "Add this folder to the library", "", a.keepShown)
		if len(a.library) > 1 {
			all = append(all, menuItem{label: "Order of the series"})
			for i, label := range sortNames {
				by := settings.Sorts[i]
				all = append(all, menuItem{label: label, active: a.sortBy() == by, do: func() { a.setSort(by) }})
			}
			all = append(all, menuItem{label: "Only unread", active: a.unreadOnly(), do: func() { a.setUnreadOnly(!a.unreadOnly()) }})
		}
	case viewServer:
		s := a.servers[a.source]
		if len(s.folders) == 0 {
			add(true, "Connect again", keys.Refresh, func() { a.reload(s, nil) })
		}
		if n := len(s.folders); n > 0 {
			f := s.folders[n-1]
			add(true, "Load again", keys.Refresh, func() { a.reload(s, f) })
			pin := "Pin as a tab"
			if a.isPinned(s, f) {
				pin = "Unpin"
			}
			add(f.page != "", pin, keys.Pin, func() { a.togglePin(s, f) })
			_, _, read := nextUnread(len(f.entries), f.state)
			add(f.loaded && f.comics, a.markAll.label, keys.MarkAll, func() { a.markFolder(s, f, read != len(f.entries)) })
		}
	case viewSeries:
		add(true, a.markAll.label, keys.MarkAll, press(&a.markAll))
	case viewComic:
		add(true, a.mark.label, keys.Mark, press(&a.mark))
		blur := "Blur unread pages"
		if a.Blur {
			blur = "Do not blur unread pages"
		}
		add(true, blur, keys.Blur, func() { a.setBlur(!a.Blur) })
	case viewReader:
		// These have buttons, unless there is no room for them.
		add(a.next.dropped && a.book.shelf.beside(1) >= 0, "Next issue", keys.NextIssue, func() { a.readBeside(1) })
		add(a.previous.dropped && a.book.shelf.beside(-1) >= 0, "Previous issue", keys.PreviousIssue, func() { a.readBeside(-1) })
		if a.thumbs.dropped {
			all = append(all, menuItem{label: "Thumbnails", action: keys.Thumbnails, active: a.reader.showPane, do: a.reader.togglePane})
		}
		all = append(all, a.viewMenu()...)
	}
	all = append(all, menuItem{label: "cbzread"})
	if a.view != viewProblems && len(a.problems) > 0 {
		add(true, count(len(a.problems), "problem"), keys.Problems, a.showProblems)
	}
	add(true, "Full screen", keys.Fullscreen, a.host.ToggleFullscreen)
	add(true, "Keys", keys.Help, func() { a.openPanel(helpPanel) })
	add(true, "Settings", keys.Settings, func() { a.openPanel(settingsPanel) })
	add(true, "Quit", keys.Quit, a.host.Quit)
	return all
}

// viewMenu is about how the pages of the open comic are shown.
func (a *App) viewMenu() []menuItem {
	r := &a.reader
	all := []menuItem{{label: "Pages, for this series"}}
	for m, action := range []keys.Action{keys.OnePage, keys.TwoPages, keys.Webtoon} {
		m := mode(m)
		all = append(all, menuItem{label: m.String(), action: action, active: r.mode == m, do: func() { a.setBookMode(m) }})
	}
	if r.mode == twoPages {
		all = append(all, menuItem{label: "Shift pairs", action: keys.ShiftPairs, active: r.shifted, do: a.shiftPairs})
	}
	all = append(all, menuItem{label: "Size, for this series"})
	if r.mode == webtoon {
		for c := range columns {
			it := menuItem{label: c.String(), active: r.column == c, do: func() { a.setBookColumn(c) }}
			if c == (r.column+1)%columns {
				it.action = keys.Fit
			}
			all = append(all, it)
		}
	} else {
		for f := range fits {
			it := menuItem{label: f.String(), active: r.fit == f, do: func() { a.setBookFit(f) }}
			if f == (r.fit+1)%fits {
				it.action = keys.Fit // That is where it leads.
			}
			all = append(all, it)
		}
	}
	if a.differs() {
		all = append(all, menuItem{label: "All series"}, menuItem{label: "Use this for all", do: a.useForAll})
	}
	return all
}
