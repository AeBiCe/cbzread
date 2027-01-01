package ui

import (
	"fmt"
	"image"
	"log"
	"slices"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/comic"
	"cbzread/internal/keys"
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
	query := a.search.Text()
	a.shown = a.shown[:0]
	for i, s := range a.library {
		if s.Matches(query) {
			a.shown = append(a.shown, i)
		}
	}
	a.covers.selected = max(slices.Index(a.shown, selected), 0)
	a.covers.reveal = true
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
	if a.refreshing.clicked {
		a.refreshing.clicked, scanning = false, true
		a.rescan()
	}

	status := fmt.Sprintf("%d series · %s", len(a.library), count(a.comics, "comic"))
	if len(a.shown) != len(a.library) {
		status = fmt.Sprintf("%d of %d series", len(a.shown), len(a.library))
	}
	if scanning {
		status = "Searching… " + status
	}

	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.libraryHeader(gtx, a.tabs, status, true, typing, false)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			size := layout.Dimensions{Size: gtx.Constraints.Max}
			switch {
			case len(a.library) == 0 && scanning:
				return size
			case len(a.library) == 0:
				return a.centered(gtx, a.empty)
			case len(a.shown) == 0:
				return a.centered(gtx, "Nothing matches your search.")
			}
			if a.search.Text() == "" {
				if h := a.layoutResume(gtx, typing, &a.covers, a.localTiles()); h > 0 {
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
			a.zoomCovers(gtx, &a.covers, typing)
			clicked := a.covers.layout(gtx, a.th, len(a.shown), a.inputIf(lower), func(gtx layout.Context, i int) {
				s := a.library[a.shown[i]]
				sub := ""
				if len(s.Issues) > 1 {
					sub = count(len(s.Issues), "issue")
				}
				a.comicThumb(gtx, s.Cover(), s.Name, sub)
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
// status on the right. The pin button is there if this can be pinned.
func (a *App) libraryHeader(gtx layout.Context, left layout.Widget, status string, search, typing, pin bool) layout.Dimensions {
	return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bar := min(gtx.Dp(360), gtx.Constraints.Max.X/2)
		side := (gtx.Constraints.Max.X - bar) / 2
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints = layout.Constraints{Min: image.Pt(side, 0), Max: image.Pt(side, gtx.Constraints.Max.Y)}
				defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
				dims := left(gtx)
				dims.Size.X = side
				return dims
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = bar, bar
				if !search {
					// Leave the same room, so that nothing jumps.
					macro := op.Record(gtx.Ops)
					dims := searchBar(gtx.Disabled(), a.th, &a.search, "Search", false)
					macro.Stop()
					return dims
				}
				return searchBar(gtx, a.th, &a.search, "Search", typing)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = side, side
				return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.libraryStatus(gtx, status, typing, pin)
				})
			}),
		)
	})
}

// libraryStatus shows the status, and buttons for whatever is not about a single
// comic.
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
	row := []layout.FlexChild{layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(a.th, 14, status)
			l.MaxLines, l.Color = 1, colDim
			return layout.Inset{Left: 12}.Layout(gtx, l.Layout)
		})
	})}
	add := func(b *button) {
		row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, a.th) })
		}))
	}
	if len(a.problems) > 0 {
		a.problemsTab.label = count(len(a.problems), "problem")
		add(&a.problemsTab)
	}
	add(&a.refreshing)
	if pick {
		add(&a.open)
	}
	if pin {
		add(&a.pin)
	}
	add(&a.menu)
	dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
	switch {
	case problems || (len(a.problems) > 0 && a.problemsTab.clicked):
		a.problemsTab.clicked = false
		a.showProblems()
	case pick && a.open.clicked:
		a.pickFile()
	}
	return dims
}

// pickFile asks for a comic or a folder to open in a new window.
func (a *App) pickFile() {
	if a.choosing || a.host.Choose == nil {
		return
	}
	a.choosing = true
	a.async(func() func() {
		err := a.host.Choose()
		return func() {
			a.choosing = false
			if err != nil {
				log.Print(err)
				p := problem{text: "The file picker did not work", detail: err.Error()}
				a.addProblem(p)
				a.notify(p.text)
			}
		}
	})
	a.host.Invalidate()
}

func searchBar(gtx layout.Context, th *material.Theme, field *widget.Editor, hint string, typing bool) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 7, Bottom: 7, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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

// comicThumb fills a grid cell with a comic's cover.
func (a *App) comicThumb(gtx layout.Context, e comic.Entry, caption, sub string) {
	if e.Err != nil {
		a.thumbnail(gtx, nil, nil, caption, sub)
		area := image.Rectangle{Max: thumbBox(gtx)}.Add(image.Pt(gtx.Dp(gap), gtx.Dp(8)))
		a.textIn(gtx, area.Inset(gtx.Dp(8)), comicProblem(e.Err).text, 13, colDim, 6)
		return
	}
	img, err := a.cache.Get(thumbKey(e.Path), thumbBox(gtx), coverFetch(e.Path))
	a.thumbnail(gtx, img, err, caption, sub)
}
