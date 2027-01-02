package ui

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/comic"
	"cbzread/internal/keys"
	"cbzread/internal/settings"
)

const maxQuery = 200 // characters

func newSearch() widget.Editor {
	return widget.Editor{SingleLine: true, Submit: true, MaxLen: maxQuery}
}

// filter updates which series are shown. It keeps the selected series if that
// still matches, and otherwise selects the first match.
func (a *App) filter() {
	selected := -1
	if a.covers.touched && a.covers.selected < len(a.shown) {
		selected = a.shown[a.covers.selected]
	}
	a.shown = a.arrange()
	a.covers.selected = max(slices.Index(a.shown, selected), 0)
	a.covers.reveal = true
}

// sortNames are for settings.Sorts.
var sortNames = []string{"By name", "Last read", "Newly added"}

func (a *App) sortBy() string { return cmp.Or(a.prefs.Sort, settings.Sorts[0]) }

func (a *App) setSort(by string) {
	a.choose(func(s *settings.Settings) { s.Sort = by })
	a.filter()
}

func (a *App) unreadOnly() bool { return a.prefs.UnreadOnly != nil && *a.prefs.UnreadOnly }

func (a *App) setUnreadOnly(on bool) {
	a.choose(func(s *settings.Settings) { s.UnreadOnly = &on })
	a.filter()
}

// arrange returns the indexes of the series to show, in the order to do that.
func (a *App) arrange() []int {
	shown, when := a.shown[:0], map[int]time.Time{}
	query, by := a.search.Text(), a.sortBy()
	pinned := a.pinnedRoot()
	for i, s := range a.library {
		if (pinned != "" && s.Root != pinned) || !s.Matches(query) {
			continue
		}
		if a.unreadOnly() && query == "" {
			if _, _, read := nextUnread(len(s.Issues), a.stateOf(s)); read == len(s.Issues) {
				continue
			}
		}
		shown = append(shown, i)
		for _, e := range s.Issues {
			at := e.Added
			if by == "last-read" {
				r, _ := a.progress.Get(e.ID)
				at = r.Read
			}
			if at.After(when[i]) {
				when[i] = at
			}
		}
	}
	if by != "name" {
		slices.SortStableFunc(shown, func(x, y int) int { return when[y].Compare(when[x]) })
	}
	a.covers.sections = nil
	if pinned != "" || len(a.roots) == 0 {
		return shown
	}
	if _, own := a.ownFolder(a.roots[0]); len(a.roots) == 1 && !own {
		return shown
	}
	// Each folder has its own section, in the order of the settings.
	order := func(i int) int { return slices.Index(a.roots, a.library[i].Root) }
	slices.SortStableFunc(shown, func(x, y int) int { return order(x) - order(y) })
	if n := howMany(shown, func(i int) bool { return order(i) < 0 }); n > 0 {
		a.covers.sections = append(a.covers.sections, section{n: n}) // Single comics.
	}
	for r, root := range a.roots {
		n := howMany(shown, func(i int) bool { return order(i) == r })
		title := a.rootName(root)
		if n == 0 {
			if query != "" || a.unreadOnly() || isFile(root) {
				continue
			}
			title += " – no comics in this folder"
		}
		a.covers.sections = append(a.covers.sections, section{title, n, root})
	}
	return shown
}

func howMany(all []int, is func(int) bool) (n int) {
	for _, i := range all {
		if is(i) {
			n++
		}
	}
	return n
}

// rootName is what the section of a folder is called: its name, with the rest of
// its path if there is another one of that name.
func (a *App) rootName(root string) string {
	name := filepath.Base(root)
	for _, other := range a.roots {
		if other != root && filepath.Base(other) == name {
			return name + " (" + filepath.Dir(root) + ")"
		}
	}
	return name
}

// searchKeys handles the keys for the search bar. It must run before the bar
// is drawn, because it takes some keys that the text field would use.
func (a *App) searchKeys(gtx layout.Context) (typing, open bool) {
	for {
		name, _, ok := pressed(gtx,
			key.Filter{Focus: &a.search, Name: key.NameDownArrow},
			key.Filter{Focus: &a.search, Name: key.NameReturn}, key.Filter{Focus: &a.search, Name: key.NameEnter})
		if !ok {
			break
		}
		// Continue in the grid.
		gtx.Execute(key.FocusCmd{})
		open = open || name != key.NameDownArrow
		byKeys = byKeys || name == key.NameDownArrow
	}
	typing = gtx.Focused(&a.search)
	if !typing {
		for {
			if _, ok := a.in.next(gtx, keys.Search); !ok {
				break
			}
			gtx.Execute(key.FocusCmd{Tag: &a.search})
			a.search.SetCaret(a.search.Len(), 0) // Select the old query, to replace it.
		}
	}
	return typing, open
}

func (a *App) clearSearch() {
	a.search.SetText("")
	a.filter()
}

// pinKeys pins the folder of the selected series, or unpins the one whose tab this is.
func (a *App) pinKeys(gtx layout.Context, typing bool) {
	root := a.pinnedRoot()
	for !typing {
		if _, ok := a.in.next(gtx, keys.Pin); !ok {
			break
		}
		a.pin.clicked = true
		if g := &a.covers; root == "" && byKeys && !a.upper && g.selected < len(a.shown) {
			root = a.library[a.shown[g.selected]].Root
		}
	}
	if !a.pin.clicked {
		return
	}
	a.pin.clicked = false
	if _, ok := a.ownFolder(root); ok {
		a.togglePinFolder(root)
	}
}

func (a *App) layoutLibrary(gtx layout.Context, scanning bool) {
	typing, open := a.searchKeys(gtx)
	for {
		e, ok := a.search.Update(gtx)
		if !ok {
			break
		}
		if _, changed := e.(widget.ChangeEvent); changed {
			a.filter()
		}
	}

	for !typing {
		if _, ok := a.in.next(gtx, keys.Refresh); !ok {
			break
		}
		a.refreshing.clicked = true
	}
	a.pinKeys(gtx, typing)
	if a.refreshing.clicked {
		a.refreshing.clicked, scanning = false, true
		a.rescan()
	}

	root := a.pinnedRoot()
	all, comics := len(a.library), a.comics
	if root != "" {
		a.pin.pinIcon(true)
		all, comics = 0, 0
		for _, s := range a.library {
			if s.Root == root {
				all, comics = all+1, comics+len(s.Issues)
			}
		}
	}
	status := fmt.Sprintf("%d series · %s", all, count(comics, "comic"))
	if len(a.shown) != all {
		status = fmt.Sprintf("%d of %d series", len(a.shown), all)
	}
	if scanning {
		status = "Searching… " + status
	}
	some := len(a.library) > 0 || scanning // Else there is nothing to search.
	if !some {
		status = ""
	}

	window := gtx.Constraints.Max
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.libraryHeader(gtx, a.tabs, status, some, typing, root != "")
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			size := layout.Dimensions{Size: gtx.Constraints.Max}
			switch {
			case len(a.library) == 0 && scanning:
				return size
			case len(a.library) == 0:
				return a.layoutEmpty(gtx, typing)
			case len(a.shown) == 0:
				if a.search.Text() != "" {
					return a.centered(gtx, "Nothing matches your search.")
				}
				if all == 0 {
					return a.centered(gtx, "There are no comics in this folder.")
				}
				dims := a.failure(gtx, "You have read everything", "Only unread series are shown.", &a.showAll)
				if a.showAll.clicked {
					a.setUnreadOnly(false)
				}
				return dims
			}
			h := textDp(gtx, 12) // between the header and the covers
			if a.search.Text() == "" {
				resume := a.layoutResume(gtx, typing, &a.covers, a.localTiles())
				if a.resumeAll {
					return size
				}
				if a.covers.sections == nil { // Those have titles of their own.
					title := "All series"
					if a.unreadOnly() {
						title = "Unread series"
					}
					if resume == 0 {
						resume = textDp(gtx, 8)
					}
					a.layoutOrder(gtx, resume, window.Y-gtx.Constraints.Max.Y)
					h = a.gridTitle(gtx, resume, title)
				} else {
					h += resume
				}
				if a.view != viewLibrary {
					return size
				}
			} else {
				a.upper = false
			}
			defer op.Offset(image.Pt(0, h)).Push(gtx.Ops).Pop()
			gtx.Constraints = layout.Exact(image.Pt(size.Size.X, max(size.Size.Y-h, 0)))
			lower := !typing && !a.upper
			a.covers.noFocus = a.upper
			a.covers.tools = a.layoutFolderTools
			a.zoomCovers(gtx, &a.covers, typing)
			clicked := a.covers.layout(gtx, a.th, len(a.shown), a.inputIf(lower), func(gtx layout.Context, i int) cellSpot {
				s := a.library[a.shown[i]]
				part, sub := a.seriesPart(s)
				return a.comicThumb(gtx, s.Cover(), s.Name, sub, part)
			})
			a.covers.zoomArea(gtx)
			if a.covers.edge < 0 && a.resume.cols > 0 {
				a.upper = true
				a.host.Invalidate()
			}
			if clicked < 0 && open {
				clicked = a.covers.selected
			}
			if clicked >= 0 {
				a.covers.touched = true
				a.openSeries(a.shown[clicked])
				a.host.Invalidate()
			}
			return size
		}),
	)
}

// layoutOrder has the choices of what the library shows, level with the title of the
// grid. y is where that is, and top where the page starts in the window. They are in
// the menu too, for the keyboard.
func (a *App) layoutOrder(gtx layout.Context, y, top int) {
	a.onlyUnread.label, a.onlyUnread.active = "Only unread", a.unreadOnly()
	a.order.label = sortNames[max(slices.Index(settings.Sorts, a.sortBy()), 0)]
	buttons := []*button{&a.onlyUnread, &a.order}
	x := gtx.Constraints.Max.X - pageMargin(gtx) + gtx.Dp(10) // Their text ends at the margin.
	for _, b := range buttons {
		x -= b.width(gtx, a.th)
	}
	if x < gtx.Constraints.Max.X/3 {
		return
	}
	gtx.Constraints.Min = image.Point{}
	y += gtx.Dp(6)
	for _, b := range buttons {
		at := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		size := b.layout(gtx, a.th).Size
		at.Pop()
		if b == &a.order && b.clicked {
			a.openMenu(x, a.orderMenu)
			a.popup.y = top + y + size.Y + gtx.Dp(4)
		}
		x += size.X
	}
	if a.onlyUnread.clicked {
		a.post(func() { a.setUnreadOnly(!a.unreadOnly()) }) // Not while it is being drawn.
	}
	a.onlyUnread.clicked, a.order.clicked = false, false
}

// orderMenu has the orders that the library can have.
func (a *App) orderMenu() []menuItem {
	var all []menuItem
	for i, label := range sortNames {
		by := settings.Sorts[i]
		all = append(all, menuItem{label: label, active: a.sortBy() == by, do: func() { a.setSort(by) }})
	}
	return all
}

// zoomCovers changes the size of the covers, and remembers it.
func (a *App) zoomCovers(gtx layout.Context, g *grid, typing bool) {
	g.zoom(*a.prefs.CoverSize)
	for !typing {
		action, ok := a.in.next(gtx, keys.CoversLarger, keys.CoversLess, keys.CoversNormal)
		if !ok {
			break
		}
		switch action {
		case keys.CoversNormal:
			g.zoom(0)
		case keys.CoversLess:
			g.step(-1)
		default:
			g.step(1)
		}
	}
	g.zoomInput(gtx)
	a.setCoverSize(g.level)
}

// libraryHeader has the tabs on the left, and on the right the status, the search bar
// if there is one, and the buttons. In a narrow window the search bar is below the
// rest. The pin button is there if this can be pinned.
func (a *App) libraryHeader(gtx layout.Context, left layout.Widget, status string, search, typing, pin bool) layout.Dimensions {
	side := barSides(gtx)
	dims := layout.Inset{Top: barPad, Bottom: barPad, Left: side, Right: side}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		width, gap := gtx.Constraints.Max.X, gtx.Dp(12)
		gtx.Constraints.Min = image.Point{}
		// record lays out a part in at most so much room, to be drawn later.
		record := func(room int, w layout.Widget) (image.Point, op.CallOp) {
			gtx := gtx
			gtx.Constraints = layout.Constraints{Max: image.Pt(max(room, 1), gtx.Constraints.Max.Y)}
			macro := op.Record(gtx.Ops)
			dims := w(gtx)
			return dims.Size, macro.Stop()
		}
		height := textDp(gtx, controlHeight)
		draw := func(x int, size image.Point, call op.CallOp) {
			defer op.Offset(image.Pt(x, (height-size.Y)/2)).Push(gtx.Ops).Pop()
			call.Add(gtx.Ops)
		}
		narrow := width < textDp(gtx, 640)
		bar := 0
		if search && !narrow {
			bar = min(textDp(gtx, 280), width/3) + gap
		}
		others := textDp(gtx, 230) // for the buttons on the right
		if narrow {
			others = textDp(gtx, 130)
		}
		leftSize, drawLeft := record(max((width-bar)/2, width-bar-others), left)
		status, buttons := a.libraryStatus(gtx, width-bar-leftSize.X-gap, status, typing, pin)
		rightSize, drawRight := record(width, func(gtx layout.Context) layout.Dimensions { return a.row(gtx, buttons) })
		draw(0, leftSize, drawLeft)
		x := width - rightSize.X
		draw(x, rightSize, drawRight)
		if bar > 0 {
			x -= bar
			size, call := record(bar-gap, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return a.searchField(gtx, typing)
			})
			draw(x, size, call)
		}
		if status != "" {
			size, call := record(width, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 13, status)
				l.MaxLines, l.Color = 1, colDim
				return l.Layout(gtx)
			})
			draw(x-size.X-gap, size, call)
		}
		a.libraryButtons()
		if search && narrow {
			top := height + gtx.Dp(barPad)
			defer op.Offset(image.Pt(0, top)).Push(gtx.Ops).Pop()
			in := pageMargin(gtx) - gtx.Dp(side) // Level with the covers.
			defer op.Offset(image.Pt(in, 0)).Push(gtx.Ops).Pop()
			width := width - 2*in
			gtx.Constraints = layout.Constraints{Min: image.Pt(width, 0), Max: image.Pt(width, gtx.Constraints.Max.Y)}
			height = top + a.searchField(gtx, typing).Size.Y
		}
		return layout.Dimensions{Size: image.Pt(width, height)}
	})
	barLine(gtx, dims.Size.Y)
	return dims
}

// row lays out buttons next to each other, at the right edge of the window.
func (a *App) row(gtx layout.Context, buttons []*button) layout.Dimensions {
	var row []layout.FlexChild
	for i, b := range buttons {
		b.end = true
		if i > 0 {
			row = append(row, layout.Rigid(layout.Spacer{Width: 4}.Layout))
		}
		row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, a.th) }))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
}

// searchField is the search bar, with a button to clear it. What it does depends
// on the place, so it says that.
func (a *App) searchField(gtx layout.Context, typing bool) layout.Dimensions {
	hint := "Filter your library"
	if root := a.pinnedRoot(); root != "" {
		hint = "Filter " + a.tab(a.source).label
	}
	if a.source >= 0 {
		hint = "Search " + a.servers[a.source].Name + ", then Enter"
	}
	dims := searchBar(gtx, a.th, &a.search, hint, iconSearch, colPanel, typing)
	if a.search.Len() == 0 {
		if k := firstKey(keys.Search); !typing && labelWidth(gtx, a.th, 14, hint) < dims.Size.X-gtx.Dp(80) {
			macro := op.Record(gtx.Ops)
			size := keycap(gtx, a.th, k, colChosen, colText).Size
			call := macro.Stop()
			defer op.Offset(image.Pt(dims.Size.X-size.X-gtx.Dp(8), (dims.Size.Y-size.Y)/2)).Push(gtx.Ops).Pop()
			call.Add(gtx.Ops)
		}
		return dims
	}
	side := dims.Size.Y
	r := image.Rect(dims.Size.X-side, 0, dims.Size.X, side)
	if clicks(gtx, &a.clear) {
		a.clearSearch()
		a.host.Invalidate()
	}
	area := clip.Rect(r.Inset(gtx.Dp(4))).Push(gtx.Ops)
	paint.Fill(gtx.Ops, colPanel) // The text ends before it.
	c := colDim
	if a.clear.Hovered() {
		c = colAccent
	}
	drawCross(gtx, center(image.Pt(gtx.Dp(10), gtx.Dp(10)), r), c)
	pointer.CursorPointer.Add(gtx.Ops)
	a.clear.Add(gtx.Ops)
	area.Pop()
	return dims
}

// pinIcon shows what the button does now.
func (b *button) pinIcon(pinned bool) {
	b.label, b.icon = "Pin as a tab", iconPin
	if pinned {
		b.label, b.icon = "Unpin", iconUnpin
	}
}

// libraryStatus returns as much of the status as there is room for, and the buttons
// for whatever is not about a single comic. What does not fit is only in the menu.
func (a *App) libraryStatus(gtx layout.Context, room int, status string, typing, pin bool) (string, []*button) {
	pick := a.host.Choose != nil && a.view == viewLibrary
	for !typing {
		action, ok := a.in.next(gtx, keys.Problems, keys.Open)
		if !ok {
			break
		}
		if action == keys.Open {
			a.pickFile()
		} else if len(a.problems) > 0 {
			a.problemsTab.clicked = true
		}
	}
	// The keys were looked at before the buttons, which forget what was clicked.
	a.problemsKey = a.problemsTab.clicked
	var buttons []*button
	if len(a.problems) > 0 {
		a.problemsTab.label = count(len(a.problems), "problem")
		buttons = append(buttons, &a.problemsTab)
	}
	if a.openFolder().hasFacets() {
		buttons = append(buttons, &a.facets)
	}
	if pin {
		buttons = append(buttons, &a.pin)
	}
	buttons = append(buttons, &a.refreshing)
	if pick {
		buttons = append(buttons, &a.open)
	}
	a.open.clicked = a.open.clicked && pick
	gtx.Constraints.Max.X = max(room, 1)
	status, _, buttons = a.makeRoom(gtx, gtx.Dp(24), status, nil, append(buttons, &a.menu))
	return status, buttons
}

// libraryButtons does what the buttons of the header are for, once they are drawn.
func (a *App) libraryButtons() {
	switch {
	case a.problemsKey || (len(a.problems) > 0 && a.problemsTab.clicked):
		a.problemsTab.clicked, a.problemsKey = false, false
		a.showProblems()
	case a.facets.clicked:
		a.facets.clicked = false
		a.openMenu(-1, a.facetMenu)
	case a.host.Choose != nil && a.view == viewLibrary && a.open.clicked:
		a.open.clicked = false
		a.pickFile()
	}
}

// pickFile asks for a comic to open in a new window, or a folder for the library.
func (a *App) pickFile() { a.addFolder(a.host.Choose) }

// searchBar is a field for text on a background. It has a sign in front, unless
// that is nil.
func searchBar(gtx layout.Context, th *material.Theme, field *widget.Editor, hint string, sign icon, bg color.NRGBA, typing bool) layout.Dimensions {
	height := textDp(gtx, controlHeight)
	size := image.Pt(gtx.Constraints.Max.X, height)
	r := image.Rectangle{Max: size}
	fillShape(gtx, corners(gtx, r, 6).Op(gtx.Ops), bg)
	x := gtx.Dp(12)
	if sign != nil {
		s := textDp(gtx, 16)
		sign(gtx, image.Rect(x, (height-s)/2, x+s, (height-s)/2+s), colDim)
		x += s + gtx.Dp(8)
	}
	e := material.Editor(th, field, hint)
	e.TextSize, e.HintColor, e.SelectionColor = 14, colDim, colSelection
	egtx := gtx
	egtx.Constraints = layout.Exact(image.Pt(max(size.X-x-gtx.Dp(12), 1), height))
	egtx.Constraints.Min.Y = 0
	macro := op.Record(gtx.Ops)
	dims := e.Layout(egtx)
	call := macro.Stop()
	at := op.Offset(image.Pt(x, (height-dims.Size.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	at.Pop()
	if typing {
		ring(gtx, r.Inset(gtx.Dp(2)), 6, 0, colAccent)
	}
	return layout.Dimensions{Size: size}
}

// seriesPart is how much of a series has been read, from 0 to 1, and in words.
func (a *App) seriesPart(s comic.Series) (float32, string) {
	n, sum := len(s.Issues), float32(0)
	if n == 1 {
		r := a.readState(s.Issues[0])
		return r.part(s.Issues[0].Pages), readStatus(r, s.Issues[0].Pages)
	}
	_, started, read := nextUnread(n, a.stateOf(s))
	for _, e := range s.Issues {
		sum += a.readState(e).part(e.Pages)
	}
	switch {
	case read == n:
		return 1, "Read"
	case started:
		return sum / float32(n), fmt.Sprintf("%d of %d read", read, n)
	}
	return 0, count(n, "issue")
}

// comicThumb fills a grid cell with a comic's cover, and returns where that is.
func (a *App) comicThumb(gtx layout.Context, e comic.Entry, caption, sub string, part float32) cellSpot {
	if e.Err != nil {
		at := a.thumbnail(gtx, nil, nil, caption, sub)
		a.textIn(gtx, at.cover.Inset(gtx.Dp(8)), comicProblem(e.Err).text, 13, colDim, 6)
		return at
	}
	img, err := a.cache.Get(thumbKey(e.Path), thumbBox(gtx), coverFetch(e.Path))
	at := a.thumbnail(gtx, img, err, caption, sub)
	drawPart(gtx, at.cover, part)
	return at
}
