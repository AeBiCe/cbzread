package ui

import (
	"fmt"
	"image"
	"slices"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
	"cbzread/internal/pix"
)

// unfinished is a comic to continue with.
type unfinished struct {
	series, issue int // indexes in the library
	read          time.Time
}

// toResume finds the comics to continue with, the latest first: for each series
// the issue last read or, if that is finished, the next one that is not.
func (a *App) toResume() []unfinished {
	var all []unfinished
	root := a.pinnedRoot()
	for i, s := range a.library {
		if root != "" && s.Root != root {
			continue
		}
		last, at := -1, time.Time{}
		for j, e := range s.Issues {
			if r, ok := a.progress.Get(e.ID); ok && e.ID != "" && !r.Read.Before(at) {
				last, at = j, r.Read
			}
		}
		for j := max(last, 0); last >= 0 && j < len(s.Issues); j++ {
			if r := a.readState(s.Issues[j]); r.readable && !r.finished {
				all = append(all, unfinished{i, j, at})
				break
			}
		}
	}
	slices.SortStableFunc(all, func(x, y unfinished) int { return y.read.Compare(x.read) })
	return all
}

// resumeTile is one of the comics to continue with.
type resumeTile struct {
	name, sub string
	cover     func(box image.Point) *pix.Image
	open      func()
}

func (a *App) localTiles() []resumeTile {
	var tiles []resumeTile
	for _, u := range a.toResume() {
		s := a.library[u.series]
		e := s.Issues[u.issue]
		t := resumeTile{
			name: s.Name, sub: readStatus(a.readState(e), e.Pages),
			cover: func(box image.Point) *pix.Image {
				img, _ := a.cache.Get(pix.Key{Book: e.Path, Use: pix.Small}, box, coverFetch(e.Path))
				return img
			},
			open: func() {
				if a.openComic(s, u.issue) {
					a.readOn()
				}
			},
		}
		if e.Info.Number != "" && len(s.Issues) > 1 {
			t.name += " #" + e.Info.Number
		}
		if t.sub == "" {
			t.sub = "Next issue"
		}
		tiles = append(tiles, t)
	}
	return tiles
}

// layoutResume shows a row of comics to continue with above the grid of covers,
// and returns its height. That is 0 if there are none.
func (a *App) layoutResume(gtx layout.Context, typing bool, covers *grid, tiles []resumeTile) int {
	title := textDp(gtx, 26)
	height := title + textDp(gtx, 100)
	if len(tiles) == 0 || gtx.Constraints.Max.Y < 2*height {
		a.upper, a.resume.cols, a.resumeAll = false, 0, false
		return 0
	}
	g := &a.resume
	// It is as wide as the covers below it.
	_, _, left := covers.columns(gtx)
	width := gtx.Constraints.Max.X - 2*left
	cols := max(width/gtx.Dp(260), 1)
	g.width = unit.Dp((float32(width/cols) - 0.5) / gtx.Metric.PxPerDp)
	all := len(tiles)
	if a.resumeAll = a.resumeAll && all > cols; a.resumeAll {
		height, a.upper = gtx.Constraints.Max.Y, true
	} else {
		tiles = tiles[:min(len(tiles), cols)]
	}
	g.selected = min(g.selected, len(tiles)-1)
	g.noFocus = !a.upper
	open := -1
	for !typing {
		if _, ok := a.in.next(gtx, keys.Continue); !ok {
			break
		}
		open = 0
	}
	l := material.Label(a.th, 13, "Continue reading")
	l.Color = colDim
	at := op.Offset(image.Pt(left+gtx.Dp(gap), gtx.Dp(4))).Push(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints.Min = image.Point{}
	dims := l.Layout(lgtx)
	if all > cols {
		a.allTiles.label = fmt.Sprintf("Show all %d", all)
		if a.resumeAll {
			a.allTiles.label = "Show fewer"
		}
		next := op.Offset(image.Pt(dims.Size.X+gtx.Dp(8), -gtx.Dp(3))).Push(gtx.Ops)
		a.allTiles.layout(gtx, a.th)
		next.Pop()
		if a.allTiles.clicked {
			a.allTiles.clicked = false
			a.resumeAll, a.upper = !a.resumeAll, !a.resumeAll
			g.sel(0)
			a.host.Invalidate()
		}
	}
	at.Pop()
	within(gtx, image.Rect(left, title, left+width, height), func(gtx layout.Context) {
		clicked := g.layout(gtx, a.th, len(tiles), a.inputIf(!typing && a.upper), func(gtx layout.Context, i int) {
			a.drawResumeTile(gtx, tiles[i])
		})
		if clicked >= 0 {
			open = clicked
		}
	})
	if g.edge > 0 && !a.resumeAll {
		a.upper = false
		a.host.Invalidate()
	}
	if open >= 0 {
		g.selected = 0 // It is the latest from now on.
		tiles[open].open()
	}
	return height
}

// gridTitle puts a title above the covers, below the row of comics to continue
// with. It returns the height of both.
func (a *App) gridTitle(gtx layout.Context, covers *grid, h int, title string) int {
	if a.resumeAll {
		return h
	}
	_, _, left := covers.columns(gtx)
	l := material.Label(a.th, 13, title)
	l.Color, l.MaxLines = colDim, 1
	defer op.Offset(image.Pt(left+gtx.Dp(gap), h+gtx.Dp(8))).Push(gtx.Ops).Pop()
	l.Layout(gtx)
	return h + textDp(gtx, 28)
}

// drawResumeTile shows a small cover with the text next to it.
func (a *App) drawResumeTile(gtx layout.Context, t resumeTile) {
	size, pad := gtx.Constraints.Max, gtx.Dp(8)
	cover := image.Rect(gtx.Dp(gap), pad, gtx.Dp(gap)+(size.Y-2*pad)*2/3, size.Y-pad)
	if img := t.cover(cover.Size()); img != nil {
		drawCover(gtx, img, cover)
	} else {
		fillRect(gtx, cover, colPanel)
	}
	area := image.Rect(cover.Max.X+gtx.Dp(12), pad, size.X-pad, size.Y-pad)
	if area.Empty() {
		return
	}
	within(gtx, area, func(gtx layout.Context) {
		layout.Flex{Axis: layout.Vertical, Spacing: layout.SpaceSides}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 14, t.name)
				l.MaxLines, l.Alignment, l.Color = 3, text.Start, colText
				return l.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 12, t.sub)
				l.MaxLines, l.Color = 1, colDim
				return layout.Inset{Top: 2}.Layout(gtx, l.Layout)
			}),
		)
	})
}
