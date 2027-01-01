package ui

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
	"cbzread/internal/settings"
)

type panelKind int

const (
	noPanel panelKind = iota
	helpPanel
	settingsPanel
)

// These are the tabs of the settings.
const (
	lookTab = iota
	readingTab
	libraryTab
	keysTab
	settingsTabs
)

// panel is shown on top of everything else.
type panel struct {
	kind   panelKind
	list   widget.List
	close  button
	reset  button
	other  button // to the other panel
	scrim  bool   // tag for what is around it
	inside bool   // tag for the panel itself

	// The settings are rows of chips, in tabs.
	tabs     [settingsTabs]button
	tab      int
	group    int // of keys, on the tab for those
	hovers   map[int]*gesture.Hover
	row, col int
	reveal   bool
	clicks   map[[2]int]*gesture.Click
	asking   keys.Action // the action that the next key press is for
	pair     bool        // and the one after that
	first    keys.Chord
	message  string

	// What the user is typing: a new name for the pin with this ID, or a filter for
	// the color schemes.
	field   widget.Editor
	renamed string
	schemes []string // to choose from; nil if the user is not
}

func (a *App) openPanel(kind panelKind) {
	a.panel = panel{
		field: newSearch(),
		tabs:  [settingsTabs]button{{label: "Look"}, {label: "Reading"}, {label: "Library"}, {label: "Keys"}}, tab: a.panel.tab, group: a.panel.group,
		hovers: map[int]*gesture.Hover{},
		kind:   kind, list: widget.List{List: layout.List{Axis: layout.Vertical}}, clicks: map[[2]int]*gesture.Click{},
		close: button{label: "Close"}, reset: button{label: "Reset all keys"}, other: button{label: "Settings"},
	}
	if kind == settingsPanel {
		a.panel.other.label = "Show keys"
	}
	a.host.Invalidate()
}

// showSettings switches to a tab, and to a group of keys on that.
func (a *App) showSettings(tab, group int) {
	p := &a.panel
	p.tab, p.group, p.row, p.col = tab, group, 0, 0
	p.renamed, p.schemes = "", nil
	a.ask("", false)
	p.list.Position = layout.Position{BeforeEnd: true}
	clear(p.clicks)
	clear(p.hovers)
	a.host.Invalidate()
}

func (a *App) closePanel() {
	a.panel.kind = noPanel
	a.host.Invalidate()
}

// layoutPanel draws the open panel over the rest of the window.
func (a *App) layoutPanel(gtx layout.Context) {
	p, view := &a.panel, gtx.Constraints.Max
	a.panelKeys(gtx)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &p.scrim, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Buttons == pointer.ButtonPrimary {
			a.closePanel()
		}
	}
	area := clip.Rect{Max: view}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, color.NRGBA{A: 0xa0})
	event.Op(gtx.Ops, &p.scrim)
	pointer.CursorDefault.Add(gtx.Ops)
	area.Pop()

	margin := gtx.Dp(24)
	most := image.Pt(gtx.Dp(880), gtx.Dp(740))
	if p.kind == settingsPanel {
		most = image.Pt(gtx.Dp(720), gtx.Dp(660))
	}
	size := image.Pt(min(most.X, view.X-2*margin), min(most.Y, view.Y-2*margin))
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	r := center(size, image.Rectangle{Max: view})
	shape := corners(gtx, r, 10)
	fillShape(gtx, shape.Op(gtx.Ops), colBg)
	paint.FillShape(gtx.Ops, colHover, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(1))}.Op())
	within(gtx, r, func(gtx layout.Context) {
		event.Op(gtx.Ops, &p.inside) // Keep clicks from reaching the scrim.
		title, status, right := "Keys", "", []*button{&p.other, &p.close}
		if p.kind == settingsPanel {
			title, status, right = "Settings", p.message, []*button{&p.close}
			if p.tab == keysTab {
				right = []*button{&p.reset, &p.other, &p.close}
			}
		}
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.header(gtx, title, status, nil, right) }),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if p.kind == helpPanel {
					a.layoutHelp(gtx)
				} else {
					a.layoutSettingsTabs(gtx)
				}
				return layout.Dimensions{Size: gtx.Constraints.Max}
			}),
		)
	})
	switch {
	case p.close.clicked:
		a.closePanel()
	case p.kind == settingsPanel && p.tab == keysTab && p.reset.clicked:
		a.offerKeys("All keys are as usual again")
		a.resetKeys()
	case (p.kind == helpPanel || p.tab == keysTab) && p.other.clicked:
		a.openPanel(helpPanel + settingsPanel - p.kind)
	}
}

// panelKeys handles the keyboard. The arrows, Enter and Escape always work here,
// whatever the user has chosen.
func (a *App) panelKeys(gtx layout.Context) {
	p := &a.panel
	if p.asking != "" {
		a.askKey(gtx)
		return
	}
	if a.panelField(gtx) {
		return
	}
	do := func(action keys.Action) {
		switch action {
		case keys.Quit:
			a.host.Quit()
		case keys.Fullscreen:
			a.host.ToggleFullscreen()
		case keys.Back:
			a.closePanel()
		case keys.Help, keys.Settings:
			if want := map[keys.Action]panelKind{keys.Help: helpPanel, keys.Settings: settingsPanel}[action]; p.kind != want {
				a.openPanel(want)
			} else {
				a.closePanel()
			}
		case keys.NextTab:
			if p.kind == settingsPanel {
				a.showSettings((p.tab+1)%settingsTabs, p.group)
			}
		case keys.PreviousTab:
			if p.kind == settingsPanel {
				a.showSettings((p.tab+settingsTabs-1)%settingsTabs, p.group)
			}
		default:
			if p.kind == settingsPanel {
				a.moveInSettings(action)
				return
			}
			step := map[keys.Action]int{keys.Up: -60, keys.Down: 60, keys.PageUp: -400, keys.PageDown: 400, keys.HalfUp: -200, keys.HalfDown: 200, keys.First: -1e6, keys.Last: 1e6}[action]
			p.list.Position.Offset += gtx.Dp(unit.Dp(step))
			p.list.Position.BeforeEnd = true
		}
	}
	for {
		name, _, ok := pressed(gtx, key.Filter{Name: key.NameEscape}, key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: key.NameLeftArrow}, key.Filter{Name: key.NameRightArrow}, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
		if !ok {
			break
		}
		do(map[key.Name]keys.Action{
			key.NameEscape: keys.Back, key.NameUpArrow: keys.Up, key.NameDownArrow: keys.Down, key.NameLeftArrow: keys.Left,
			key.NameRightArrow: keys.Right, key.NameReturn: keys.Select, key.NameEnter: keys.Select,
		}[name])
	}
	for p.asking == "" {
		action, ok := a.in.next(gtx, keys.Quit, keys.Fullscreen, keys.Help, keys.Settings, keys.Back, keys.NextTab, keys.PreviousTab, keys.Up, keys.Down, keys.Left, keys.Right,
			keys.PageUp, keys.PageDown, keys.HalfUp, keys.HalfDown, keys.First, keys.Last, keys.Select)
		if !ok {
			return
		}
		do(action)
	}
}

// ask waits for a key for an action, or for two to press after each other.
// Without an action, it no longer does.
func (a *App) ask(action keys.Action, pair bool) {
	p := &a.panel
	p.asking, p.pair, p.first, p.message = action, pair, keys.Chord{}, ""
	if action != "" {
		p.message = "Press a key, or Escape to cancel"
	}
	if pair {
		p.message = "Press two keys after each other, or Escape to cancel"
	}
	a.host.Invalidate()
}

// askKey waits for the key that the user wants to add to an action.
func (a *App) askKey(gtx layout.Context) {
	p := &a.panel
	any := key.ModCtrl | key.ModShift | key.ModAlt | key.ModSuper
	for {
		// Some keys only reach those who ask for them by name.
		name, mods, ok := pressed(gtx, key.Filter{Optional: any}, key.Filter{Name: key.NameTab, Optional: any},
			key.Filter{Name: key.NameUpArrow, Optional: any}, key.Filter{Name: key.NameDownArrow, Optional: any},
			key.Filter{Name: key.NameLeftArrow, Optional: any}, key.Filter{Name: key.NameRightArrow, Optional: any})
		if !ok {
			return
		}
		if name == key.NameEscape {
			a.ask("", false)
			return
		}
		c, ok := keys.Pressed(name, mods)
		if !ok {
			continue // Such as Shift itself.
		}
		if p.pair && p.first == (keys.Chord{}) {
			p.first, p.message = c, "Now press the second one"
			a.host.Invalidate()
			continue
		}
		k := keys.Key{First: c}
		if p.pair {
			k = keys.Key{First: p.first, Then: c}
		}
		b, from := a.in.keys.Give(p.asking, k)
		a.ask("", false)
		if len(from) > 0 {
			a.offerKeys(fmt.Sprintf("%s was for: %s", shown(k), strings.Join(from, "; ")))
		}
		a.setKeys(b)
		return
	}
}

// keysHere returns the keys for an action, without those that do something else
// on the page that is open.
func (a *App) keysHere(action keys.Action) []keys.Key {
	all := slices.Clone(a.in.keys.Keys(action))
	other := map[keys.Action]keys.Action{keys.Search: keys.PageDown}
	if a.view == viewLibrary || a.view == viewServer {
		other = map[keys.Action]keys.Action{keys.PageDown: keys.Search}
	}
	if o, ok := other[action]; ok {
		all = slices.DeleteFunc(all, func(k keys.Key) bool { return slices.Contains(a.in.keys.Keys(o), k) })
	}
	return all
}

// layoutHelp lists all keys in two columns, with those for the open page first.
func (a *App) layoutHelp(gtx layout.Context) {
	group := func(g keys.Group) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			rows := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 14, g.Name)
				l.Color, l.Font.Weight = colAccent, font.Bold
				return layout.Inset{Bottom: 4}.Layout(gtx, l.Layout)
			})}
			for _, i := range g.Actions {
				text := "–"
				if all := a.keysHere(i.Action); len(all) > 0 {
					var s []string
					for _, k := range all {
						s = append(s, shown(k))
					}
					text = strings.Join(s, "  ")
				}
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{}.Layout(gtx,
							layout.Flexed(0.58, func(gtx layout.Context) layout.Dimensions {
								l := material.Label(a.th, 13, i.Text)
								l.Color = colDim
								return layout.Inset{Right: 10}.Layout(gtx, l.Layout)
							}),
							layout.Flexed(0.42, material.Label(a.th, 13, text).Layout),
						)
					})
				}))
			}
			return layout.Inset{Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
			})
		})
	}
	mouse := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		l := material.Label(a.th, 13, "Escape goes back everywhere.\n\nWith the mouse: click the left or right of a page to turn it, and the middle for the bars. On a touchscreen, swipe to turn a page and use two fingers to zoom. "+
			"Ctrl with the wheel zooms, or changes the size of the covers. The back button goes back.")
		l.Color = colDim
		return l.Layout(gtx)
	})
	scrolling(a.th, &a.panel.list).Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return layout.Inset{Left: 16, Right: 16, Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			g := slices.Clone(keys.Groups)
			if a.view == viewReader {
				g[2], g[3] = g[3], g[2]
			}
			column := func(rows ...layout.FlexChild) layout.Widget {
				return func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
				}
			}
			if gtx.Constraints.Max.X < gtx.Dp(640) {
				return column(group(g[2]), group(g[0]), group(g[1]), group(g[3]), mouse)(gtx)
			}
			return layout.Flex{}.Layout(gtx,
				layout.Flexed(0.5, column(group(g[2]), group(g[3]))),
				layout.Rigid(layout.Spacer{Width: 24}.Layout),
				layout.Flexed(0.5, column(group(g[0]), group(g[1]), mouse)),
			)
		})
	})
}

var arrows = strings.NewReplacer("Left", "←", "Right", "→", "Up", "↑", "Down", "↓", "PageUp", "PageUp", "PageDown", "PageDown")

// shown is how a key is written on screen.
func shown(k keys.Key) string {
	s := k.String()
	if strings.Contains(s, "Page") {
		return s
	}
	return arrows.Replace(s)
}

// chip is something to choose in the settings.
type chip struct {
	label  string
	active bool
	do     func()
	extra  bool   // only shown while the user is on its row
	remove func() // if set, there is a × to do this, and do is not used
}

// run does what the chip is for.
func (c chip) run() {
	if c.remove != nil {
		c.remove()
	} else if c.do != nil {
		c.do()
	}
}

type settingsRow struct {
	title string
	note  string
	chips []chip
	field string // if set, the text field is there instead, with this hint
}

const configNote = "Set in config.json, so changes last until you quit"

// settingsRows returns those of the open tab.
func (a *App) settingsRows() []settingsRow {
	if a.panel.schemes != nil {
		return a.schemeRows()
	}
	switch a.panel.tab {
	case lookTab:
		return a.lookRows()
	case readingTab:
		return a.readingRows()
	case libraryTab:
		return a.libraryRows()
	}
	return a.keyRows()
}

// setNote is what to say about a setting: that the config file has it, or else
// something other.
func setNote(set bool, other string) string {
	if set {
		return configNote
	}
	return other
}

func onOff(on bool, set func(bool)) []chip {
	return []chip{{label: "On", active: on, do: func() { set(true) }}, {label: "Off", active: !on, do: func() { set(false) }}}
}

func (a *App) lookRows() []settingsRow {
	s := &a.prefs
	size := *s.CoverSize
	theme := func(label, name string) chip {
		return chip{label: label, active: s.Theme == name || (s.Theme == "" && name == "default"), do: func() { a.setTheme(name) }}
	}
	themes := []chip{theme("Dark", "default"), theme("Light", "light")}
	if t := s.schemes.Tinty; t != nil {
		themes = append(themes, theme("Follow tinty: "+t.Name, "tinty"))
	}
	if t := s.schemes.Config; t != nil {
		themes = append(themes, theme(t.Name, s.config.Theme))
	}
	if t := s.schemes.Chosen; t != nil && s.Theme != "" && s.Theme != s.config.Theme && !slices.Contains([]string{"default", "light", "tinty"}, s.Theme) {
		themes = append(themes, theme(t.Name, s.Theme))
	}
	if a.lib.Schemes {
		themes = append(themes, chip{label: "Choose a scheme…", do: a.listSchemes})
	}
	if a.host.SchemeFile != nil {
		themes = append(themes, chip{label: "From a file…", do: a.pickScheme})
	}
	percent := int(textScale(s.TextSize)*100 + 0.5)
	return []settingsRow{
		{title: "Theme", note: setNote(s.config.Theme != "", ""), chips: themes},
		{title: "Size of the text", note: setNote(s.config.TextSize != nil, ""), chips: steps(fmt.Sprintf("%d%%", percent), percent != 100,
			func() { a.setTextSize(percent - 10) }, func() { a.setTextSize(100) }, func() { a.setTextSize(percent + 10) })},
		{title: "Size of the covers", note: setNote(s.config.CoverSize != nil, ""), chips: steps(sizeName(size), size != 0,
			func() { a.setCoverSize(size - 1) }, func() { a.setCoverSize(0) }, func() { a.setCoverSize(size + 1) })},
		{title: "Rounded corners", note: setNote(s.config.RoundedCorners != nil, ""), chips: onOff(rounded, a.setRounded)},
	}
}

// steps are for a size: smaller, the one in use, which goes back to normal, and
// larger.
func steps(now string, changed bool, less, normal, more func()) []chip {
	all := []chip{{label: "−", do: less}, {label: now, active: true, do: normal}, {label: "+", do: more}}
	if changed {
		all = append(all, chip{label: "Normal", extra: true, do: normal})
	}
	return all
}

func sizeName(steps int) string {
	if steps == 0 {
		return "Normal"
	}
	return fmt.Sprintf("%+d", steps)
}

func (a *App) readingRows() []settingsRow {
	c := &a.prefs.config
	var modeChips, fitChips, columnChips []chip
	for m := range modes {
		modeChips = append(modeChips, chip{label: m.String(), active: a.readingMode() == m, do: func() { a.setMode(m) }})
	}
	for f := range fits {
		fitChips = append(fitChips, chip{label: f.String(), active: a.pageFit() == f, do: func() { a.setFit(f) }})
	}
	for w := range columns {
		columnChips = append(columnChips, chip{label: w.String(), active: a.webtoonFit() == w, do: func() { a.setWebtoonFit(w) }})
	}
	rows := []settingsRow{
		{title: "Pages", note: setNote(c.ReadingMode != "", "Unless you chose otherwise for a series"), chips: modeChips},
		{title: "Size of the pages", note: setNote(c.Fit != "", "The same, except for webtoons"), chips: fitChips},
		{title: "Size of webtoons", note: setNote(c.WebtoonFit != "", "Unless you chose otherwise for a series"), chips: columnChips},
		{title: "Blur the thumbnails of unread pages", note: setNote(c.BlurThumbnails != nil, ""), chips: onOff(a.Blur, a.setBlur)},
	}
	if a.Blur {
		rows = append(rows, settingsRow{title: "Show a page clearly when pointing at it", note: setNote(c.SharpOnHover != nil, ""), chips: onOff(a.SharpOnHover, a.setSharp)})
	}
	if a.find != nil {
		var orders []chip
		for i, label := range []string{"Automatic", "Left to right", "Right to left"} {
			order := settings.Orders[i]
			active := a.prefs.BubbleOrder == order || a.prefs.BubbleOrder == "" && i == 0
			orders = append(orders, chip{label: label, active: active, do: func() { a.setBubbleOrder(order) }})
		}
		rows = append(rows, settingsRow{title: "Speech bubbles", note: setNote(c.BubbleOrder != "", "Automatic is left to right, unless the comic says otherwise"), chips: orders})
	}
	return rows
}

// keyRows has one group of keys at a time, because there are many.
func (a *App) keyRows() []settingsRow {
	p := &a.panel
	var groups []chip
	for i, g := range keys.Groups {
		groups = append(groups, chip{label: g.Name, active: i == p.group, do: func() {
			a.showSettings(keysTab, i)
			p.col = i
		}})
	}
	rows := []settingsRow{{title: "Keys for", note: "Point at a row to add one", chips: groups}}
	for _, i := range keys.Groups[p.group].Actions {
		_, set := a.prefs.config.Keys[string(i.Action)]
		row := settingsRow{title: i.Text, note: setNote(set, "")}
		for _, k := range a.in.keys.Keys(i.Action) {
			row.chips = append(row.chips, chip{label: shown(k), remove: func() {
				a.offerKeys(fmt.Sprintf("%s no longer does this: %s", shown(k), i.Text))
				a.setKeys(a.in.keys.Take(i.Action, k))
			}})
		}
		if p.asking == i.Action {
			row.chips = append(row.chips, chip{label: "Press a key…", active: true, do: func() { a.ask("", false) }})
		} else {
			row.chips = append(row.chips, chip{label: "Add", extra: true, do: func() { a.ask(i.Action, false) }},
				chip{label: "Add two", extra: true, do: func() { a.ask(i.Action, true) }})
		}
		if a.in.keys.Changed(i.Action) {
			row.chips = append(row.chips, chip{label: "Reset", extra: true, do: func() {
				a.offerKeys("The usual keys again: " + i.Text)
				a.setKeys(a.in.keys.Reset(i.Action))
			}})
		}
		rows = append(rows, row)
	}
	return rows
}

func (a *App) moveInSettings(action keys.Action) {
	p, rows := &a.panel, a.settingsRows()
	if !byKeys {
		// The first key only shows where the user is.
		byKeys, p.reveal = true, true
		return
	}
	move := func(by int) { p.row = min(max(p.row+by, 0), len(rows)-1) }
	switch action {
	case keys.Up:
		move(-1)
	case keys.Down:
		move(1)
	case keys.PageUp, keys.HalfUp:
		move(-8)
	case keys.PageDown, keys.HalfDown:
		move(8)
	case keys.First:
		move(-len(rows))
	case keys.Last:
		move(len(rows))
	case keys.Left:
		p.col = max(min(p.col, len(rows[p.row].chips)-1)-1, 0)
	case keys.Right:
		p.col++
	case keys.Select:
		if chips := rows[p.row].chips; len(chips) > 0 {
			chips[min(p.col, len(chips)-1)].run()
		}
		a.host.Invalidate()
		rows = a.settingsRows()
		move(0)
	}
	p.col = max(min(p.col, len(rows[p.row].chips)-1), 0)
	p.reveal = true
}

func (a *App) layoutSettingsTabs(gtx layout.Context) {
	p := &a.panel
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var row []layout.FlexChild
			for i := range p.tabs {
				b := &p.tabs[i]
				b.active = i == p.tab
				row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, a.th) })
				}))
			}
			return layout.Inset{Left: 12, Right: 12, Bottom: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{}.Layout(gtx, row...)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			a.layoutSettings(gtx)
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}),
	)
	for i := range p.tabs {
		if p.tabs[i].clicked && i != p.tab {
			a.showSettings(i, p.group)
			break
		}
	}
}

func (a *App) layoutSettings(gtx layout.Context) {
	p, rows := &a.panel, a.settingsRows()
	if pos := &p.list.Position; p.reveal {
		if p.reveal = false; p.row <= pos.First {
			pos.First, pos.Offset = max(p.row-1, 0), 0
		} else if last := pos.First + pos.Count - 2; p.row > last {
			pos.First += p.row - last
		}
		pos.BeforeEnd = true
	}
	var do func()
	scrolling(a.th, &p.list).Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		hover := p.hovers[i]
		if hover == nil {
			hover = new(gesture.Hover)
			p.hovers[i] = hover
		}
		on := hover.Update(gtx.Source) || (byKeys && i == p.row)
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: 16, Right: 16, Top: 5, Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return a.layoutSettingsRow(gtx, i, rows[i], on, &do)
		})
		call := macro.Stop()
		defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
		hover.Add(gtx.Ops)
		call.Add(gtx.Ops)
		return dims
	})
	if do != nil {
		do()
		a.host.Invalidate()
	}
}

// layoutSettingsRow draws a row, with all of its chips if the user is on it.
func (a *App) layoutSettingsRow(gtx layout.Context, i int, r settingsRow, on bool, do *func()) layout.Dimensions {
	width := gtx.Constraints.Max.X
	left := gtx
	left.Constraints.Min = image.Point{}
	left.Constraints.Max.X = width * 2 / 5
	label := layout.Flex{Axis: layout.Vertical}.Layout(left,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			// Level with the chips.
			return layout.Inset{Top: 5}.Layout(gtx, material.Label(a.th, 14, r.title).Layout)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if r.note == "" {
				return layout.Dimensions{}
			}
			l := material.Label(a.th, 12, r.note)
			l.Color = colDim
			return l.Layout(gtx)
		}),
	)
	x0 := width*2/5 + gtx.Dp(12)
	right := gtx
	right.Constraints = layout.Constraints{Max: image.Pt(max(width-x0, 1), gtx.Constraints.Max.Y)}
	at := op.Offset(image.Pt(x0, 0)).Push(gtx.Ops)
	h := 0
	if r.field != "" {
		right.Constraints.Min.X = min(gtx.Dp(260), right.Constraints.Max.X)
		right.Constraints.Max.X = right.Constraints.Min.X
		h = searchBar(right, a.th, &a.panel.field, r.field, gtx.Focused(&a.panel.field)).Size.Y + gtx.Dp(6)
		right.Constraints = layout.Constraints{Max: image.Pt(max(width-x0, 1), max(gtx.Constraints.Max.Y-h, 0))}
	}
	if len(r.chips) > 0 {
		below := op.Offset(image.Pt(0, h)).Push(gtx.Ops)
		h += a.layoutChips(right, i, r.chips, on, do)
		below.Pop()
	}
	at.Pop()
	return layout.Dimensions{Size: image.Pt(width, max(label.Size.Y, h))}
}

// layoutChips draws the chips of a row, on more lines if needed. It returns
// their height. Without all, the extra ones are left out.
func (a *App) layoutChips(gtx layout.Context, row int, chips []chip, all bool, do *func()) int {
	p := &a.panel
	// A row without keys is as high as the others.
	x, y, line, space := 0, 0, gtx.Dp(26), gtx.Dp(6)
	for i, c := range chips {
		if c.extra && !all {
			continue
		}
		id := [2]int{row, i}
		click := p.clicks[id]
		if click == nil {
			click = new(gesture.Click)
			p.clicks[id] = click
		}
		if clicks(gtx, click) {
			p.row, p.col, byKeys = row, i, false
			if c.do != nil {
				*do = c.do
			}
		}
		var cross *gesture.Click
		if c.remove != nil {
			id[1] = -1 - i
			if cross = p.clicks[id]; cross == nil {
				cross = new(gesture.Click)
				p.clicks[id] = cross
			}
			if clicks(gtx, cross) {
				p.row, p.col, byKeys, *do = row, i, false, c.remove
			}
		}
		macro := op.Record(gtx.Ops)
		l := material.Label(a.th, 14, c.label)
		l.MaxLines = 1
		if c.active {
			l.Color = colOnAccent
		}
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		dims := layout.Inset{Top: 4, Bottom: 4, Left: 10, Right: 10}.Layout(cgtx, l.Layout)
		call := macro.Stop()
		label := dims.Size.X
		if cross != nil {
			dims.Size.X += gtx.Dp(16)
		}
		if x > 0 && x+dims.Size.X > gtx.Constraints.Max.X {
			x, y = 0, y+line+space
		}
		at := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		shape := corners(gtx, image.Rectangle{Max: dims.Size}, 6)
		bg := colPanel
		if c.active {
			bg = colAccent
		} else if click.Hovered() {
			bg = colHover
		}
		fillShape(gtx, shape.Op(gtx.Ops), bg)
		if byKeys && row == p.row && i == p.col {
			paint.FillShape(gtx.Ops, colText, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(2))}.Op())
		}
		area := shape.Push(gtx.Ops)
		pointer.CursorPointer.Add(gtx.Ops)
		click.Add(gtx.Ops)
		call.Add(gtx.Ops)
		if cross != nil {
			r := image.Rect(label-gtx.Dp(8), 0, dims.Size.X, dims.Size.Y)
			part := clip.Rect(r).Push(gtx.Ops)
			cross.Add(gtx.Ops)
			part.Pop()
			color := colDim
			if cross.Hovered() {
				color = colAccent
			}
			drawCross(gtx, center(image.Pt(gtx.Dp(8), gtx.Dp(8)), r), color)
		}
		area.Pop()
		at.Pop()
		x, line = x+dims.Size.X+space, dims.Size.Y
	}
	return y + line
}
