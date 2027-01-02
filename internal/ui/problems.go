package ui

import (
	"archive/zip"
	"cmp"
	"errors"
	"image"
	"image/color"
	"io"
	"io/fs"
	"path/filepath"
	"slices"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/comic"
	"cbzread/internal/keys"
	"cbzread/internal/progress"
)

// maxDismissed limits how many dismissed problems are remembered.
const maxDismissed = 200

// problem is something that went wrong and may need the user's attention.
type problem struct {
	text   string
	detail string // for those who want to know exactly; it may be empty
	// lasting problems, such as a missing folder, come back with every start.
	// Dismissing one hides it for good.
	lasting bool
}

// id is what a dismissed problem is remembered by.
func (p problem) id() string { return cmp.Or(p.detail, p.text) }

// addProblem reports whether the problem is a new one.
func (a *App) addProblem(p problem) bool {
	if slices.Contains(a.problems, p) || (p.lasting && slices.Contains(a.progress.View().Dismissed, p.id())) {
		return false
	}
	a.problems = append(a.problems, p)
	return true
}

// comicProblem explains why a comic or folder cannot be read.
func comicProblem(err error) problem {
	p := problem{text: "Something could not be read", detail: err.Error(), lasting: true}
	path := ""
	if e := (*fs.PathError)(nil); errors.As(err, &e) {
		path = e.Path
	}
	if e := (*comic.Error)(nil); errors.As(err, &e) {
		path = e.Path
	}
	name := comic.Clean(filepath.Base(path))
	switch {
	case path == "":
	case errors.Is(err, fs.ErrNotExist):
		p.text = name + " does not exist, or not any more"
	case errors.Is(err, fs.ErrPermission):
		p.text = "You have no permission to read " + name
	case errors.Is(err, comic.ErrNoPages):
		p.text = name + " has no pages that cbzread can show"
	case errors.Is(err, zip.ErrFormat), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		p.text = name + " is damaged, or not a CBZ file"
	default:
		p.text = name + " cannot be opened"
	}
	return p
}

func (a *App) showProblems() {
	a.problemsFrom, a.view = a.view, viewProblems
	a.problemList = widget.List{List: layout.List{Axis: layout.Vertical}}
	a.host.Invalidate()
}

// dismiss hides the problem with this index, or all for -1.
func (a *App) dismissProblem(i int) {
	gone := a.problems
	left := []problem(nil)
	if i >= 0 {
		gone, left = a.problems[i:i+1], slices.Concat(a.problems[:i], a.problems[i+1:])
	}
	before := a.problems
	old := a.progress.View().Dismissed
	a.changeView(func(v *progress.View) {
		all := slices.Clone(v.Dismissed)
		for _, p := range gone {
			if p.lasting {
				all = append(all, p.id())
			}
		}
		v.Dismissed = all[max(len(all)-maxDismissed, 0):]
	})
	a.offer("Hidden for good: "+count(len(gone), "problem"), "Undo", func() {
		a.changeView(func(v *progress.View) { v.Dismissed = old })
		a.problems = before
	})
	a.problems = left
	if len(left) == 0 {
		a.goBack()
	}
}

func (a *App) layoutProblems(gtx layout.Context) {
	all := false
	for {
		action, ok := a.in.next(gtx, keys.Dismiss, keys.Down, keys.Up)
		if !ok {
			break
		}
		step := gtx.Dp(60)
		switch action {
		case keys.Dismiss:
			all = true
			continue
		case keys.Up:
			step = -step
		}
		a.problemList.Position.Offset += step
		a.problemList.Position.BeforeEnd = true
	}
	for len(a.hide) < len(a.problems) {
		a.hide = append(a.hide, &button{label: "Hide"})
	}
	one := -1
	a.withHeader(gtx, "Problems", "", []*button{&a.back}, []*button{&a.dismiss}, func(gtx layout.Context) {
		scrolling(a.th, &a.problemList).Layout(gtx, len(a.problems)+1, func(gtx layout.Context, i int) layout.Dimensions {
			side := unit.Dp(float32(pageMargin(gtx)) / gtx.Metric.PxPerDp)
			return layout.Inset{Top: 12, Bottom: 12, Left: side, Right: side}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if i == len(a.problems) {
					l := material.Label(a.th, 13, "Problems that you hide do not come back, even if they are still there.")
					l.Color = colDim
					return l.Layout(gtx)
				}
				p := a.problems[i]
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(material.Label(a.th, 15, p.text).Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if p.detail == "" {
									return layout.Dimensions{}
								}
								l := material.Label(a.th, 12, p.detail)
								l.Color = colDim
								return layout.Inset{Top: 2}.Layout(gtx, l.Layout)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims := layout.Inset{Left: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return a.hide[i].layout(gtx, a.th) })
						if a.hide[i].clicked {
							one = i
						}
						return dims
					}),
				)
			})
		})
	})
	switch {
	case all || a.dismiss.clicked:
		a.dismissProblem(-1)
	case one >= 0:
		a.dismissProblem(one)
	case a.back.clicked:
		a.goBack()
	}
}

// failure fills the page with what went wrong, and buttons to do something about
// it.
func (a *App) failure(gtx layout.Context, what, detail string, buttons ...*button) layout.Dimensions {
	size := gtx.Constraints.Max
	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(620))
		return layout.UniformInset(24).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			label := func(size unit.Sp, s string, c color.NRGBA) layout.FlexChild {
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if s == "" {
						return layout.Dimensions{}
					}
					l := material.Label(a.th, size, s)
					l.Alignment, l.Color = text.Middle, c
					if size == 18 {
						l.Font.Weight = font.SemiBold
					}
					return layout.Inset{Bottom: 10}.Layout(gtx, l.Layout)
				})
			}
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				label(18, what, colTitle), label(14, detail, colDim),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					var row []layout.FlexChild
					for _, b := range buttons {
						row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.UniformInset(6).Layout(gtx, func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, a.th) })
						}))
					}
					axis := layout.Horizontal
					if gtx.Constraints.Max.X < gtx.Dp(420) {
						axis = layout.Vertical
					}
					return layout.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: axis, Alignment: layout.Middle}.Layout(gtx, row...)
					})
				}),
			)
		})
	})
	return layout.Dimensions{Size: size}
}
