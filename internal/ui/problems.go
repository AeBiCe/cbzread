package ui

import (
	"slices"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
	"cbzread/internal/progress"
)

// maxDismissed limits how many dismissed problems are remembered.
const maxDismissed = 200

// problem is something that went wrong and may need the user's attention.
type problem struct {
	text string
	// lasting problems, such as a missing folder, come back with every start.
	// Dismissing one hides it for good.
	lasting bool
}

func (a *App) addProblem(p problem) {
	if slices.Contains(a.problems, p) || (p.lasting && slices.Contains(a.progress.View().Dismissed, p.text)) {
		return
	}
	a.problems = append(a.problems, p)
}

func (a *App) showProblems() {
	a.problemsFrom, a.view = a.view, viewProblems
	a.problemList = widget.List{List: layout.List{Axis: layout.Vertical}}
	a.host.Invalidate()
}

func (a *App) dismissProblems() {
	a.changeView(func(v *progress.View) {
		all := slices.Clone(v.Dismissed)
		for _, p := range a.problems {
			if p.lasting {
				all = append(all, p.text)
			}
		}
		v.Dismissed = all[max(len(all)-maxDismissed, 0):]
	})
	a.problems = nil
	a.message = ""
	a.goBack()
}

func (a *App) layoutProblems(gtx layout.Context) {
	dismiss := false
	for {
		action, ok := a.in.next(gtx, keys.Dismiss, keys.Down, keys.Up)
		if !ok {
			break
		}
		step := gtx.Dp(60)
		switch action {
		case keys.Dismiss:
			dismiss = true
			continue
		case keys.Up:
			step = -step
		}
		a.problemList.Position.Offset += step
		a.problemList.Position.BeforeEnd = true
	}
	a.withHeader(gtx, "Problems", "", []*button{&a.back, &a.dismiss}, func(gtx layout.Context) {
		material.List(a.th, &a.problemList).Layout(gtx, len(a.problems), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Inset{Top: 8, Bottom: 8, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return material.Label(a.th, 15, a.problems[i].text).Layout(gtx)
			})
		})
	})
	switch {
	case dismiss || a.dismiss.clicked:
		a.dismissProblems()
	case a.back.clicked:
		a.goBack()
	}
}
