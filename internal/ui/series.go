package ui

import (
	"cmp"
	"slices"

	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// A webtoon and an ordinary comic need different ways to show their pages. So
// what the user chooses while reading is for that series; the settings are for
// those where they have chosen nothing.

// mostSeries limits how many series are remembered.
const mostSeries = 500

// own is what the user has chosen for the series of the open comic.
func (a *App) own() progress.SeriesView {
	for _, v := range a.progress.View().Series {
		if v.Series == a.book.series {
			return v
		}
	}
	return progress.SeriesView{Series: a.book.series}
}

// changeOwn changes that. The series used last comes first.
func (a *App) changeOwn(f func(*progress.SeriesView)) {
	own := a.own()
	f(&own)
	a.changeView(func(v *progress.View) {
		all := []progress.SeriesView{}
		if own != (progress.SeriesView{Series: own.Series}) {
			all = append(all, own)
		}
		for _, s := range v.Series {
			if s.Series != own.Series {
				all = append(all, s)
			}
		}
		v.Series = all[:min(len(all), mostSeries)]
	})
	a.host.Invalidate()
}

// useOwn applies what was chosen for the series, or else in the settings.
func (a *App) useOwn() {
	own, r := a.own(), &a.reader
	r.mode = mode(max(slices.Index(settings.Modes, cmp.Or(own.ReadingMode, a.prefs.ReadingMode)), 0))
	r.fit = fit(max(slices.Index(settings.Fits, cmp.Or(own.Fit, a.prefs.Fit)), 0))
	r.column = column(max(slices.Index(settings.WebtoonFits, cmp.Or(own.WebtoonFit, a.prefs.WebtoonFit)), 0))
	r.shifted = own.Shifted
}

func (a *App) setBookMode(m mode) {
	a.reader.setMode(m)
	a.changeOwn(func(v *progress.SeriesView) { v.ReadingMode = settings.Modes[m] })
}

func (a *App) setBookFit(f fit) {
	a.reader.setFit(f)
	a.changeOwn(func(v *progress.SeriesView) { v.Fit = settings.Fits[f] })
}

func (a *App) setBookColumn(c column) {
	a.reader.setColumn(c)
	a.changeOwn(func(v *progress.SeriesView) { v.WebtoonFit = settings.WebtoonFits[c] })
}

func (a *App) shiftPairs() {
	r := &a.reader
	r.shifted = !r.shifted
	a.changeOwn(func(v *progress.SeriesView) { v.Shifted = r.shifted })
}

// differs reports whether the open comic is shown in another way than others.
func (a *App) differs() bool {
	r := &a.reader
	if r.mode == webtoon && r.column != a.webtoonFit() {
		return true
	}
	return r.mode != a.readingMode() || (r.mode != webtoon && r.fit != a.pageFit())
}

// useForAll shows all comics like the open one.
func (a *App) useForAll() {
	mode, fit, strip := settings.Modes[a.reader.mode], settings.Fits[a.reader.fit], settings.WebtoonFits[a.reader.column]
	before, old := a.prefs.Settings, a.progress.View()
	a.offer("All series are now shown like this", "Undo", func() {
		a.prefs.ReadingMode, a.prefs.Fit, a.prefs.WebtoonFit = before.ReadingMode, before.Fit, before.WebtoonFit
		a.changeView(func(v *progress.View) {
			v.ReadingMode, v.Fit, v.WebtoonFit, v.Series = old.ReadingMode, old.Fit, old.WebtoonFit, old.Series
		})
	})
	a.choose(func(s *settings.Settings) { s.ReadingMode, s.Fit, s.WebtoonFit = mode, fit, strip })
	a.changeView(func(v *progress.View) {
		all := []progress.SeriesView{}
		for _, s := range v.Series {
			if s.ReadingMode, s.Fit, s.WebtoonFit = "", "", ""; s.Shifted {
				all = append(all, s)
			}
		}
		v.Series = all
	})
}
