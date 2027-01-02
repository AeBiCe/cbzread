package ui

import (
	"cmp"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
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
		a.pin.label = "Unpin"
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

	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.libraryHeader(gtx, a.tabs, status, true, typing, root != "")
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
			if a.search.Text() == "" {
				if h := a.layoutResume(gtx, typing, &a.covers, a.localTiles()); h > 0 {
					title := "All series"
					if a.unreadOnly() {
						title = "Unread series"
					}
					if a.covers.sections == nil { // Those have titles of their own.
						h = a.gridTitle(gtx, &a.covers, h, title)
					}
					if a.resumeAll {
						return size
					}
					defer op.Offset(image.Pt(0, h)).Push(gtx.Ops).Pop()
					gtx.Constraints = layout.Exact(gtx.Constraints.Max.Sub(image.Pt(0, h)))
					if a.view != viewLibrary {
						return size
					}
				}
			} else {
				a.upper = false
			}
			lower := !typing && !a.upper
			a.covers.noFocus = a.upper
			a.covers.tools = a.layoutFolderTools
			a.zoomCovers(gtx, &a.covers, typing)
			clicked := a.covers.layout(gtx, a.th, len(a.shown), a.inputIf(lower), func(gtx layout.Context, i int) {
				s := a.library[a.shown[i]]
				part, sub := a.seriesPart(s)
				a.comicThumb(gtx, s.Cover(), s.Name, sub, part)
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
			g.zoom(g.level - 1)
		default:
			g.zoom(g.level + 1)
		}
	}
	g.zoomInput(gtx)
	a.setCoverSize(g.level)
}

// libraryHeader has the search bar in the middle, if there is one, and the
// status on the right. In a narrow window the search bar is below the rest. The pin
// button is there if this can be pinned.
func (a *App) libraryHeader(gtx layout.Context, left layout.Widget, status string, search, typing, pin bool) layout.Dimensions {
	return layout.Inset{Top: barPad, Bottom: barPad, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		width := gtx.Constraints.Max.X
		part := func(w int, side layout.Direction, in layout.Widget) layout.FlexChild {
			return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints = layout.Constraints{Max: image.Pt(w, gtx.Constraints.Max.Y)}
				macro := op.Record(gtx.Ops)
				dims := in(gtx)
				call := macro.Stop()
				if side == layout.E {
					defer op.Offset(image.Pt(w-dims.Size.X, 0)).Push(gtx.Ops).Pop()
				}
				call.Add(gtx.Ops)
				return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
			})
		}
		right := func(gtx layout.Context) layout.Dimensions { return a.libraryStatus(gtx, status, typing, pin) }
		if width < textDp(gtx, 680) {
			l := max(width-textDp(gtx, 230), width/2)
			rows := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, part(l, layout.W, left), part(width-l, layout.E, right))
			})}
			if search {
				rows = append(rows, layout.Rigid(layout.Spacer{Height: 10}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.searchField(gtx, typing) }))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		}
		bar := min(textDp(gtx, 280), width/3)
		side := (width - bar) / 2
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			part(side-gtx.Dp(8), layout.W, left),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = bar, bar
				if !search {
					// Leave the same room, so that nothing jumps.
					macro := op.Record(gtx.Ops)
					dims := searchBar(gtx.Disabled(), a.th, &a.search, "Search", false)
					macro.Stop()
					return dims
				}
				return a.searchField(gtx, typing)
			}),
			part(side, layout.E, right),
		)
	})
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
	dims := searchBar(gtx, a.th, &a.search, hint, typing)
	if a.search.Len() == 0 {
		return dims
	}
	side := dims.Size.Y
	r := image.Rect(dims.Size.X-side, 0, dims.Size.X, side)
	if clicks(gtx, &a.clear) {
		a.clearSearch()
		a.host.Invalidate()
	}
	area := clip.Rect(r.Inset(gtx.Dp(1))).Push(gtx.Ops)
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

// libraryStatus shows the status, and buttons for whatever is not about a single
// comic. What does not fit is only in the menu.
func (a *App) libraryStatus(gtx layout.Context, status string, typing, pin bool) layout.Dimensions {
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
	problems := a.problemsTab.clicked
	var buttons []*button
	if len(a.problems) > 0 {
		a.problemsTab.label = count(len(a.problems), "problem")
		buttons = append(buttons, &a.problemsTab)
	}
	buttons = append(buttons, &a.refreshing)
	if pick {
		buttons = append(buttons, &a.open)
	}
	if pin {
		buttons = append(buttons, &a.pin)
	}
	status, _, buttons = a.makeRoom(gtx, gtx.Dp(16), status, nil, append(buttons, &a.menu))
	row := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		l := material.Label(a.th, 14, status)
		l.MaxLines, l.Color = 1, colDim
		return layout.Inset{Left: 8}.Layout(gtx, l.Layout)
	})}
	for _, b := range buttons {
		b.end = true
		row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, a.th) })
		}))
	}
	dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
	switch {
	case problems || (len(a.problems) > 0 && a.problemsTab.clicked):
		a.problemsTab.clicked = false
		a.showProblems()
	case pick && a.open.clicked:
		a.open.clicked = false
		a.pickFile()
	}
	return dims
}

// pickFile asks for a comic to open in a new window, or a folder for the library.
func (a *App) pickFile() { a.addFolder(a.host.Choose) }

func searchBar(gtx layout.Context, th *material.Theme, field *widget.Editor, hint string, typing bool) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 10, Bottom: 9, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		e := material.Editor(th, field, hint)
		e.TextSize, e.HintColor = unit.Sp(14), colDim
		e.SelectionColor = colSelection
		return e.Layout(gtx)
	})
	call := macro.Stop()
	shape := corners(gtx, image.Rectangle{Max: dims.Size}, 6)
	fillShape(gtx, shape.Op(gtx.Ops), colPanel)
	if typing {
		paint.FillShape(gtx.Ops, colAccent, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
	}
	call.Add(gtx.Ops)
	return dims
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

// comicThumb fills a grid cell with a comic's cover.
func (a *App) comicThumb(gtx layout.Context, e comic.Entry, caption, sub string, part float32) {
	if e.Err != nil {
		a.thumbnail(gtx, nil, nil, caption, sub)
		area := image.Rectangle{Max: thumbBox(gtx)}.Add(image.Pt(gtx.Dp(gap), gtx.Dp(8)))
		a.textIn(gtx, area.Inset(gtx.Dp(8)), comicProblem(e.Err).text, 13, colDim, 6)
		return
	}
	img, err := a.cache.Get(thumbKey(e.Path), thumbBox(gtx), coverFetch(e.Path))
	drawPart(gtx, a.thumbnail(gtx, img, err, caption, sub), part)
}
