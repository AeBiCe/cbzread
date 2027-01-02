package ui

import (
	"cmp"
	"image"
	"slices"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
)

// menuItem is a line of a menu. Without do, it is the title of those below it, or a
// line if it has no label either.
type menuItem struct {
	label  string
	action keys.Action // to show its key
	active bool        // this is how it is now
	beside bool        // is next to others like it, in one line
	short  string      // the label for that
	do     func()
}

// menu is a list of things to do that drops down from a button. It is closed if
// there are no items.
type menu struct {
	items  func() []menuItem // as they are now
	x      int               // where it starts, or -1 for the right edge
	y      int               // where it starts; 0 means below the header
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

// sideways selects another choice in the same line.
func (m *menu) sideways(items []menuItem, step int) {
	if i := m.sel; i >= 0 && i < len(items) && items[i].beside {
		if i += step; i >= 0 && i < len(items) && items[i].beside {
			m.sel = i
		}
	}
}

// menuLines puts the items in lines. It returns the index of the first item of
// each, and that after the last one.
func menuLines(items []menuItem) []int {
	var all []int
	for i, it := range items {
		if i == 0 || !it.beside || !items[i-1].beside {
			all = append(all, i)
		}
	}
	return append(all, len(items))
}

func (a *App) layoutMenu(gtx layout.Context) {
	m, view := &a.popup, gtx.Constraints.Max
	items := m.items()
	chosen := -1
	for {
		name, _, ok := pressed(gtx, key.Filter{Name: key.NameEscape}, key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameLeftArrow}, key.Filter{Name: key.NameRightArrow}, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
		if !ok {
			break
		}
		switch name {
		case key.NameEscape:
			a.closeMenu()
			return
		case key.NameLeftArrow:
			m.sideways(items, -1)
		case key.NameRightArrow:
			m.sideways(items, 1)
		case key.NameUpArrow:
			m.move(items, -1)
		case key.NameDownArrow:
			m.move(items, 1)
		default:
			chosen = m.sel
		}
	}
	for {
		action, ok := a.in.next(gtx, keys.Back, keys.Menu, keys.Up, keys.Down, keys.Left, keys.Right, keys.Select)
		if !ok {
			break
		}
		switch action {
		case keys.Back, keys.Menu:
			a.closeMenu()
			return
		case keys.Left:
			m.sideways(items, -1)
		case keys.Right:
			m.sideways(items, 1)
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
	lines := menuLines(items)
	height := func(line int) int {
		switch it := items[lines[line]]; {
		case it.beside:
			return textDp(gtx, 36) + gtx.Dp(6)
		case it.do != nil:
			return textDp(gtx, 34)
		case it.label == "":
			return gtx.Dp(13)
		}
		return textDp(gtx, 30)
	}
	pad, top, all := gtx.Dp(6), headerHeight(gtx)+gtx.Dp(8), 0
	if m.y > 0 {
		top = m.y
	}
	for i := range lines[1:] {
		all += height(i)
	}
	w := min(textDp(gtx, 296), view.X)
	h := min(all+2*pad, view.Y-top-pad)
	if h <= 2*pad {
		return
	}
	x := min(m.x, view.X-w-gtx.Dp(16))
	if m.x < 0 {
		x = max(view.X-w-gtx.Dp(16), 0)
	}
	r := image.Rect(x, top, x+w, top+h)
	floating(gtx, r, 10)
	within(gtx, r.Inset(pad), func(gtx layout.Context) {
		event.Op(gtx.Ops, &m.inside) // Keep clicks from reaching the scrim.
		if m.sel >= 0 {
			m.show(slices.IndexFunc(lines[1:], func(end int) bool { return m.sel < end }), height, gtx.Constraints.Max.Y)
		}
		list := scrolling(a.th, &m.list)
		list.AnchorStrategy = material.Overlay
		list.Layout(gtx, len(lines)-1, func(gtx layout.Context, i int) layout.Dimensions {
			size, first := image.Pt(gtx.Constraints.Max.X, height(i)), lines[i]
			all := items[first:lines[i+1]]
			clicked := -1
			if all[0].beside {
				line := image.Rect(gtx.Dp(8), 0, size.X-gtx.Dp(8), size.Y-gtx.Dp(6))
				for j, r := range segments(gtx, line, len(all)) {
					it, click := all[j], m.clicks[first+j]
					if clicks(gtx, click) {
						clicked = first + j
					}
					segment(gtx, a.th, r, cmp.Or(it.short, it.label), it.active, click.Hovered(), first+j == m.sel)
					area := clip.Rect(r).Push(gtx.Ops)
					pointer.CursorPointer.Add(gtx.Ops)
					click.Add(gtx.Ops)
					area.Pop()
				}
			} else if all[0].do != nil {
				if clicks(gtx, m.clicks[first]) {
					clicked = first
				}
				a.menuLine(gtx, size, all[0], m.clicks[first], first == m.sel)
			} else if all[0].label == "" {
				y := size.Y / 2
				fillRect(gtx, image.Rect(-pad, y, size.X+pad, y+max(gtx.Dp(1), 1)), colChosen)
			} else {
				l := material.Label(a.th, 12, all[0].label)
				l.MaxLines, l.Color = 1, colDim
				gtx.Constraints = layout.Constraints{Max: image.Pt(max(size.X-gtx.Dp(20), 0), size.Y)}
				at := op.Offset(image.Pt(gtx.Dp(10), gtx.Dp(6))).Push(gtx.Ops)
				l.Layout(gtx)
				at.Pop()
			}
			if clicked >= 0 {
				chosen = clicked
			}
			return layout.Dimensions{Size: size}
		})
	})
	if chosen >= 0 && chosen < len(items) && items[chosen].do != nil {
		a.closeMenu()
		items[chosen].do()
	}
}

// show scrolls so that a line is in view.
func (m *menu) show(line int, height func(line int) int, room int) {
	pos := &m.list.Position
	if line < 0 || pos.Count == 0 {
		return
	}
	if line <= pos.First {
		pos.First, pos.Offset, pos.BeforeEnd = line, 0, true
		return
	}
	end := -pos.Offset
	for i := pos.First; i <= line; i++ {
		end += height(i)
	}
	if end > room {
		pos.Offset, pos.BeforeEnd = pos.Offset+end-room, true
	}
}

// menuLine draws an item with its key, or a tick if it is active.
func (a *App) menuLine(gtx layout.Context, size image.Point, it menuItem, click *gesture.Click, selected bool) {
	defer corners(gtx, image.Rectangle{Max: size}, 6).Push(gtx.Ops).Pop()
	if click.Hovered() || selected {
		paint.Fill(gtx.Ops, colLine)
	}
	pointer.CursorPointer.Add(gtx.Ops)
	click.Add(gtx.Ops)
	gtx.Constraints = layout.Constraints{Max: size}
	pad, end := gtx.Dp(10), size.X-gtx.Dp(10)
	if k := firstKey(it.action); k != "" {
		macro := op.Record(gtx.Ops)
		cap := keycap(gtx, a.th, k, colChosen, colText).Size
		call := macro.Stop()
		end -= cap.X
		at := op.Offset(image.Pt(end, (size.Y-cap.Y)/2)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		at.Pop()
		end -= gtx.Dp(8)
	}
	if it.active {
		s := textDp(gtx, 16)
		iconCheck(gtx, image.Rect(end-s, (size.Y-s)/2, end, (size.Y+s)/2), colAccent)
		end -= s + gtx.Dp(8)
	}
	l := material.Label(a.th, 14, it.label)
	l.MaxLines = 1
	gtx.Constraints.Max.X = max(end-pad, 1)
	macro := op.Record(gtx.Ops)
	dims := l.Layout(gtx)
	call := macro.Stop()
	defer op.Offset(image.Pt(pad, (size.Y-dims.Size.Y)/2)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

// mainMenu has what can be done on the page, apart from what there is a button for
// on screen.
func (a *App) mainMenu() []menuItem {
	var all []menuItem
	add := func(on bool, label string, action keys.Action, do func()) {
		if on {
			all = append(all, menuItem{label: label, action: action, do: do})
		}
	}
	// A button can be missing because the window is narrow or the bars are hidden.
	missing := func(b *button) bool { return !b.seen.Equal(a.now) }
	switch a.view {
	case viewLibrary:
		add(missing(&a.refreshing), "Look for changes", keys.Refresh, func() { a.refreshing.clicked = true })
		add(a.host.Choose != nil && missing(&a.open), "Open…", keys.Open, a.pickFile)
		if root := a.pinnedRoot(); root != "" {
			add(missing(&a.pin), "Unpin", keys.Pin, func() { a.togglePinFolder(root) })
		}
		add(a.lib.Keep, "Add this folder to the library", "", a.keepShown)
		if len(a.library) > 1 {
			all = append(all, menuItem{label: "Order of the series"})
			for _, it := range a.orderMenu() {
				it.beside = true
				all = append(all, it)
			}
			all = append(all, menuItem{label: "Only unread", active: a.unreadOnly(), do: func() { a.setUnreadOnly(!a.unreadOnly()) }})
		}
	case viewServer:
		s := a.servers[a.source]
		if len(s.folders) == 0 {
			add(missing(&a.refreshing), "Connect again", keys.Refresh, func() { a.reload(s, nil) })
		}
		if n := len(s.folders); n > 0 {
			f := s.folders[n-1]
			add(missing(&a.refreshing), "Load again", keys.Refresh, func() { a.reload(s, f) })
			pin := "Pin as a tab"
			if a.isPinned(s, f) {
				pin = "Unpin"
			}
			add(f.hasFacets() && missing(&a.facets), "Filter, order and other lists", "", func() { a.openMenu(-1, a.facetMenu) })
			add(f.page != "" && missing(&a.pin), pin, keys.Pin, func() { a.togglePin(s, f) })
		}
	case viewComic:
		blur := "Blur unread pages"
		if a.Blur {
			blur = "Do not blur unread pages"
		}
		add(true, blur, keys.Blur, func() { a.setBlur(!a.Blur) })
	case viewReader:
		add(missing(&a.next) && a.book.shelf.beside(1) >= 0, "Next issue", keys.NextIssue, func() { a.readBeside(1) })
		add(missing(&a.previous) && a.book.shelf.beside(-1) >= 0, "Previous issue", keys.PreviousIssue, func() { a.readBeside(-1) })
		if missing(&a.thumbs) {
			all = append(all, menuItem{label: "Thumbnails", action: keys.Thumbnails, active: a.reader.showPane, do: a.reader.togglePane})
		}
		if a.book.get != nil {
			label := a.downloadLabel(a.book.entry())
			add(label != "" && a.localCopy(a.book.entry()) == "", label, keys.Download, a.book.get)
		}
		add(missing(&a.full), "Full screen", keys.Fullscreen, a.host.ToggleFullscreen)
		all = append(all, a.viewMenu()...)
	}
	if a.view == viewLibrary || a.view == viewServer {
		add(len(a.problems) > 0 && missing(&a.problemsTab), count(len(a.problems), "problem"), keys.Problems, a.showProblems)
	}
	if len(all) > 0 {
		all = append(all, menuItem{})
	}
	add(true, "Keys", keys.Help, func() { a.openPanel(helpPanel) })
	add(true, "Settings", keys.Settings, func() { a.openPanel(settingsPanel) })
	add(missing(&a.exit), "Quit", keys.Quit, a.host.Quit)
	return all
}

// viewMenu is about how the pages of the open comic are shown.
func (a *App) viewMenu() []menuItem {
	r := &a.reader
	all := []menuItem{{label: "Pages, for this series"}}
	for m, action := range []keys.Action{keys.OnePage, keys.TwoPages, keys.Webtoon} {
		m := mode(m)
		all = append(all, menuItem{label: m.String(), short: [...]string{"One", "Two", "Webtoon"}[m], beside: true, action: action, active: r.mode == m, do: func() { a.setBookMode(m) }})
	}
	if r.mode == twoPages && !a.shift.seen.Equal(a.now) {
		all = append(all, menuItem{label: "Shift pairs", action: keys.ShiftPairs, active: r.shifted, do: a.shiftPairs})
	}
	all = append(all, menuItem{label: "Size, for this series"})
	for f := range fits {
		it := menuItem{label: f.String(), beside: true, active: r.fit == f, do: func() { a.setBookFit(f) }}

		all = append(all, it)
	}
	if a.differs() {
		all = append(all, menuItem{label: "Use this for all series", do: a.useForAll})
	}
	return all
}
