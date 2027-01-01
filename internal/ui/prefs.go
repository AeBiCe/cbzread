package ui

import (
	"log"
	"maps"
	"slices"

	"cbzread/internal/bubbles"
	"cbzread/internal/keys"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

// prefs are the settings in use. The config file comes first and then what the
// user chose in the program, until they choose something else.
type prefs struct {
	settings.Settings
	config  settings.Settings
	stored  settings.Settings // as it was at the start
	session keys.Bindings     // chosen since
	schemes Schemes
}

// Configure sets what the config file has. It must be called before the first
// call of Layout, and before SetSources.
func (a *App) Configure(config settings.Settings, schemes Schemes, wrong []string) {
	view := a.progress.View()
	stored := view.Settings
	schemes.Chosen, schemes.name = view.Scheme, config.Theme
	a.prefs = prefs{Settings: config.Over(stored), config: config, stored: stored, session: keys.Bindings{}, schemes: schemes}
	s := &a.prefs
	if s.CoverSize == nil {
		s.CoverSize = new(int)
	}
	a.Blur = s.BlurThumbnails == nil || *s.BlurThumbnails
	a.SharpOnHover = s.SharpOnHover != nil && *s.SharpOnHover
	useCorners(s.RoundedCorners)
	a.covers.zoom(*s.CoverSize)
	a.in.keys = s.keyMap()
	s.schemes.colors(s.Theme).use(a.th)
	for _, w := range wrong {
		log.Print(w)
		a.addProblem(problem{text: w})
	}
}

func (s *prefs) keyMap() *keys.Map { return keys.NewMap(s.session, s.config.Keys, s.stored.Keys) }

// SetTinty is called when tinty applied another scheme. It may be called from
// any goroutine.
func (a *App) SetTinty(p theme.Palette) {
	a.post(func() {
		a.prefs.schemes.Tinty = &p
		a.prefs.schemes.colors(a.prefs.Theme).use(a.th)
	})
}

// choose changes settings and remembers that. The function must replace what
// the settings refer to rather than change that.
func (a *App) choose(f func(*settings.Settings)) {
	f(&a.prefs.Settings)
	a.changeView(func(v *progress.View) { f(&v.Settings) })
	a.host.Invalidate()
}

func (a *App) changeView(f func(*progress.View)) {
	if err := a.progress.ChangeView(f); err != nil {
		log.Print("could not save the view: ", err)
	}
}

// setMode changes how comics are read, unless something else was chosen for their
// series. It also counts for the open comic.
func (a *App) setMode(m mode) {
	a.choose(func(s *settings.Settings) { s.ReadingMode = settings.Modes[m] })
	if a.book != nil {
		a.changeOwn(func(v *progress.SeriesView) { v.ReadingMode = "" })
		a.reader.setMode(m)
	}
}

// setFit does the same for how pages fill the window.
func (a *App) setFit(f fit) {
	a.choose(func(s *settings.Settings) { s.Fit = settings.Fits[f] })
	if a.book != nil {
		a.changeOwn(func(v *progress.SeriesView) { v.Fit = "" })
		a.reader.setFit(f)
	}
}

// setWebtoonFit does the same for webtoons.
func (a *App) setWebtoonFit(c column) {
	a.choose(func(s *settings.Settings) { s.WebtoonFit = settings.WebtoonFits[c] })
	if a.book != nil {
		a.changeOwn(func(v *progress.SeriesView) { v.WebtoonFit = "" })
		a.reader.setColumn(c)
	}
}

// setBubbleOrder changes from which side speech bubbles are read.
func (a *App) setBubbleOrder(order string) {
	if a.book != nil {
		// A search that is still running adds to the old map.
		a.book.bubbles = map[int][]bubbles.Box{}
		a.reader.guide.stop()
	}
	a.choose(func(s *settings.Settings) { s.BubbleOrder = order })
}

// rightToLeft is how the bubbles of a comic are read.
func (a *App) rightToLeft(b *openBook) bool {
	switch a.prefs.BubbleOrder {
	case "left-to-right":
		return false
	case "right-to-left":
		return true
	}
	return b.Info().RightToLeft
}

func (a *App) readingMode() mode {
	return mode(max(slices.Index(settings.Modes, a.prefs.ReadingMode), 0))
}
func (a *App) pageFit() fit { return fit(max(slices.Index(settings.Fits, a.prefs.Fit), 0)) }

func (a *App) webtoonFit() column {
	return column(max(slices.Index(settings.WebtoonFits, a.prefs.WebtoonFit), 0))
}

func (a *App) setCoverSize(size int) {
	size = min(max(size, settings.MinCoverSize), settings.MaxCoverSize)
	if size != *a.prefs.CoverSize {
		a.choose(func(s *settings.Settings) { s.CoverSize = &size })
	}
}

func (a *App) setBlur(on bool) {
	a.Blur = on
	a.choose(func(s *settings.Settings) { s.BlurThumbnails = &on })
}

func (a *App) setSharp(on bool) {
	a.SharpOnHover = on
	a.choose(func(s *settings.Settings) { s.SharpOnHover = &on })
}

func (a *App) setRounded(on bool) {
	useCorners(&on)
	a.choose(func(s *settings.Settings) { s.RoundedCorners = &on })
}

// setScheme uses colors that came from tinty or a file.
func (a *App) setScheme(name string, p theme.Palette) {
	a.prefs.schemes.Chosen = &p
	a.changeView(func(v *progress.View) { v.Scheme = &p })
	a.setTheme(name)
}

func textScale(percent *int) float32 {
	if percent == nil {
		return 1
	}
	return float32(*percent) / 100
}

func (a *App) setTextSize(percent int) {
	percent = min(max(percent, settings.MinTextSize), settings.MaxTextSize)
	a.choose(func(s *settings.Settings) { s.TextSize = &percent })
}

func (a *App) setTheme(name string) {
	a.choose(func(s *settings.Settings) { s.Theme = name })
	a.prefs.schemes.colors(name).use(a.th)
}

func (a *App) setKeys(b keys.Bindings) {
	maps.Copy(a.prefs.session, b)
	a.in.keys = a.prefs.keyMap()
	a.changeView(func(v *progress.View) {
		all := maps.Clone(v.Keys)
		if all == nil {
			all = keys.Bindings{}
		}
		maps.Copy(all, b)
		v.Keys = all
	})
	a.host.Invalidate()
}

// offerKeys shows a message with a button to go back to the keys as they are now.
func (a *App) offerKeys(text string) {
	session, stored := maps.Clone(a.prefs.session), a.progress.View().Keys
	a.offer(text, "Undo", func() {
		a.prefs.session = session
		a.in.keys = a.prefs.keyMap()
		a.changeView(func(v *progress.View) { v.Keys = stored })
	})
}

func (a *App) resetKeys() {
	a.prefs.session = keys.Defaults()
	a.in.keys = a.prefs.keyMap()
	a.changeView(func(v *progress.View) { v.Keys = nil })
	a.host.Invalidate()
}
