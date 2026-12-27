package ui

import (
	"fmt"
	"image"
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
			if _, _, ok := pressed(gtx, key.Filter{Name: "/", Optional: key.ModShift}, key.Filter{Name: "F", Required: key.ModCtrl}); !ok {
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

	status := fmt.Sprintf("%d series · %s", len(a.library), count(a.comics, "comic"))
	if len(a.shown) != len(a.library) {
		status = fmt.Sprintf("%d of %d series", len(a.shown), len(a.library))
	}
	if scanning {
		status = "Searching… " + status
	}

	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.libraryHeader(gtx, a.tabs, status, true, typing)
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
			a.zoomCovers(gtx, &a.covers, typing)
			clicked := a.covers.layout(gtx, a.th, len(a.shown), !typing, func(gtx layout.Context, i int) {
				s := a.library[a.shown[i]]
				sub := ""
				if len(s.Issues) > 1 {
					sub = count(len(s.Issues), "issue")
				}
				a.comicThumb(gtx, s.Cover(), s.Name, sub)
			})
			a.covers.zoomArea(gtx)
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
	v := a.progress.View()
	g.zoom(v.CoverSize)
	for !typing {
		name, _, ok := pressed(gtx,
			key.Filter{Name: "+", Optional: key.ModShift | key.ModCtrl}, key.Filter{Name: "=", Optional: key.ModCtrl},
			key.Filter{Name: "-", Optional: key.ModCtrl}, key.Filter{Name: "0", Required: key.ModCtrl})
		if !ok {
			break
		}
		switch name {
		case "0":
			g.zoom(0)
		case "-":
			g.zoom(g.level - 1)
		default:
			g.zoom(g.level + 1)
		}
	}
	g.zoomInput(gtx)
	v.CoverSize = g.level
	a.saveView(v)
}

// libraryHeader has the search bar in the middle, if there is one, and the
// status on the right.
func (a *App) libraryHeader(gtx layout.Context, left layout.Widget, status string, search, typing bool) layout.Dimensions {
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
					dims := a.searchBar(gtx.Disabled(), false)
					macro.Stop()
					return dims
				}
				return a.searchBar(gtx, typing)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = side, side
				return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.libraryStatus(gtx, status, typing)
				})
			}),
		)
	})
}

// libraryStatus shows the status, after a button for problems if there are any.
func (a *App) libraryStatus(gtx layout.Context, status string, typing bool) layout.Dimensions {
	text := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		l := material.Label(a.th, 14, status)
		l.MaxLines, l.Color = 1, colDim
		return layout.Inset{Left: 12}.Layout(gtx, l.Layout)
	})
	if len(a.problems) == 0 {
		return layout.Flex{}.Layout(gtx, text)
	}
	open := false
	for !typing {
		if _, _, ok := pressed(gtx, key.Filter{Name: "E"}); !ok {
			break
		}
		open = true
	}
	a.problemsTab.label = count(len(a.problems), "problem")
	dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.problemsTab.layout(gtx, a.th)
			})
		}), text)
	if open || a.problemsTab.clicked {
		a.showProblems()
	}
	return dims
}

func (a *App) searchBar(gtx layout.Context, typing bool) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: 7, Bottom: 7, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		e := material.Editor(a.th, &a.search, "Search")
		e.TextSize, e.HintColor = unit.Sp(14), colDim
		e.SelectionColor = colSelection
		return e.Layout(gtx)
	})
	call := macro.Stop()
	shape := clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(6))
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
		a.thumbnail(gtx, nil, e.Err, caption, sub)
		return
	}
	img, err := a.cache.Get(thumbKey(e.Path), thumbBox(gtx), coverFetch(e.Path))
	a.thumbnail(gtx, img, err, caption, sub)
}
