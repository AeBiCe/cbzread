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
	downloadsTab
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
		tabs:  [settingsTabs]button{{label: "Look", item: true}, {label: "Reading", item: true}, {label: "Library", item: true}, {label: "Downloads", item: true}, {label: "Keys", item: true}}, tab: a.panel.tab, group: a.panel.group,
		hovers: map[int]*gesture.Hover{},
		kind:   kind, list: widget.List{List: layout.List{Axis: layout.Vertical}}, clicks: map[[2]int]*gesture.Click{},
		close: button{icon: iconClose, tip: "Close", action: keys.Back}, reset: button{label: "Reset all keys"}, other: button{label: "Settings"},
	}
	if kind == settingsPanel {
		a.panel.other.label = "Show all"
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
		most = image.Pt(textDp(gtx, 780), textDp(gtx, 580))
	}
	size := image.Pt(min(most.X, view.X-2*margin), min(most.Y, view.Y-2*margin))
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	r := center(size, image.Rectangle{Max: view})
	shape := floating(gtx, r, 12).Push(gtx.Ops)
	within(gtx, r, func(gtx layout.Context) {
		event.Op(gtx.Ops, &p.inside) // Keep clicks from reaching the scrim.
		if p.kind == helpPanel {
			a.panelPage(gtx, "Keys", []*button{&p.other, &p.close}, a.layoutHelp)
			return
		}
		a.layoutSettingsTabs(gtx)
	})
	shape.Pop()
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
				return layout.Inset{Bottom: 6}.Layout(gtx, heading(a.th, g.Name).Layout)
			})}
			for _, i := range g.Actions {
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(0.58, func(gtx layout.Context) layout.Dimensions {
								l := material.Label(a.th, 13, i.Text)
								l.Color = colDim
								return layout.Inset{Right: 10}.Layout(gtx, l.Layout)
							}),
							layout.Flexed(0.42, func(gtx layout.Context) layout.Dimensions { return a.keycaps(gtx, a.keysHere(i.Action)) }),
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
		return layout.Inset{Left: 24, Right: 24, Bottom: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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

// keycaps shows keys next to each other, on more lines if needed.
func (a *App) keycaps(gtx layout.Context, all []keys.Key) layout.Dimensions {
	x, y, line, space := 0, 0, textDp(gtx, 20), gtx.Dp(4)
	for _, k := range all {
		macro := op.Record(gtx.Ops)
		size := keycap(gtx, a.th, shown(k), colChosen, colText).Size
		call := macro.Stop()
		if x > 0 && x+size.X > gtx.Constraints.Max.X {
			x, y = 0, y+line+space
		}
		at := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		at.Pop()
		x += size.X + space
	}
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, y+line)}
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

// control is how the chips of a row look.
type control int

const (
	buttonRow control = iota // things to do
	choiceRow                // one of them is active
	pillRow                  // any of them can be active
	stepRow                  // smaller, the size, which goes back to normal, and larger
	switchRow                // on or off
	keyRow                   // keys that can be removed
)

type settingsRow struct {
	title string
	note  string
	kind  control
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
	case downloadsTab:
		return a.downloadRows()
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

// onOff is a row with a switch.
func onOff(title, note string, on bool, set func(bool)) settingsRow {
	return settingsRow{title: title, note: note, kind: switchRow, chips: []chip{{active: on, do: func() { set(!on) }}}}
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
	var schemes []chip
	if a.lib.Schemes {
		schemes = append(schemes, chip{label: "Choose…", do: a.listSchemes})
	}
	if a.host.SchemeFile != nil {
		schemes = append(schemes, chip{label: "From a file…", do: a.pickScheme})
	}
	percent := int(textScale(s.TextSize)*100 + 0.5)
	rows := []settingsRow{{title: "Theme", note: setNote(s.config.Theme != "", ""), kind: choiceRow, chips: themes}}
	if len(schemes) > 0 {
		rows = append(rows, settingsRow{title: "Color scheme", note: "Other colors instead of a theme", chips: schemes})
	}
	return append(rows,
		settingsRow{title: "Size of the text", note: setNote(s.config.TextSize != nil, ""), kind: stepRow, chips: steps(fmt.Sprintf("%d%%", percent),
			func() { a.setTextSize(percent - 10) }, func() { a.setTextSize(100) }, func() { a.setTextSize(percent + 10) })},
		settingsRow{title: "Size of the covers", note: setNote(s.config.CoverSize != nil, ""), kind: stepRow, chips: steps(sizeName(size),
			func() { a.stepCovers(-1) }, func() { a.setCoverSize(0) }, func() { a.stepCovers(1) })},
		onOff("Rounded corners", setNote(s.config.RoundedCorners != nil, ""), rounded, a.setRounded))
}

// steps are for a size: smaller, the one in use, which goes back to normal, and
// larger.
func steps(now string, less, normal, more func()) []chip {
	return []chip{{label: "−", do: less}, {label: now, active: true, do: normal}, {label: "+", do: more}}
}

func sizeName(steps int) string {
	if steps == 0 {
		return "Normal"
	}
	return fmt.Sprintf("%+d", steps)
}

func (a *App) readingRows() []settingsRow {
	c := &a.prefs.config
	var modeChips, fitChips []chip
	for m := range modes {
		modeChips = append(modeChips, chip{label: m.String(), active: a.readingMode() == m, do: func() { a.setMode(m) }})
	}
	for f := range fits {
		fitChips = append(fitChips, chip{label: f.String(), active: a.pageFit() == f, do: func() { a.setFit(f) }})
	}
	rows := []settingsRow{
		{title: "Pages", note: setNote(c.ReadingMode != "", "Unless you chose otherwise for a series"), kind: choiceRow, chips: modeChips},
		{title: "Size of the pages", note: setNote(c.Fit != "", "Unless you chose otherwise for a series"), kind: choiceRow, chips: fitChips},
		onOff("Blur the thumbnails of unread pages", setNote(c.BlurThumbnails != nil, "So that they do not give anything away"), a.Blur, a.setBlur),
	}
	if a.Blur {
		rows = append(rows, onOff("Show a page clearly when pointing at it", setNote(c.SharpOnHover != nil, ""), a.SharpOnHover, a.setSharp))
	}
	if a.find != nil {
		var orders []chip
		for i, label := range []string{"Automatic", "Left to right", "Right to left"} {
			order := settings.Orders[i]
			active := a.prefs.BubbleOrder == order || a.prefs.BubbleOrder == "" && i == 0
			orders = append(orders, chip{label: label, active: active, do: func() { a.setBubbleOrder(order) }})
		}
		rows = append(rows, settingsRow{title: "Speech bubbles", note: setNote(c.BubbleOrder != "", "Automatic is left to right, unless the comic says otherwise"), kind: choiceRow, chips: orders})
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
	rows := []settingsRow{{title: "Keys for", note: "Point at a row to add one", kind: choiceRow, chips: groups}}
	for _, i := range keys.Groups[p.group].Actions {
		_, set := a.prefs.config.Keys[string(i.Action)]
		row := settingsRow{title: i.Text, note: setNote(set, ""), kind: keyRow}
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
		for _, k := range a.in.keys.Keys(i.Action) {
			row.chips = append(row.chips, chip{label: shown(k), remove: func() {
				a.offerKeys(fmt.Sprintf("%s no longer does this: %s", shown(k), i.Text))
				a.setKeys(a.in.keys.Take(i.Action, k))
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

// panelPage has a title with buttons above the body.
func (a *App) panelPage(gtx layout.Context, title string, buttons []*button, body func(gtx layout.Context)) {
	size, side, h := gtx.Constraints.Max, gtx.Dp(24), textDp(gtx, 60)
	gtx.Constraints.Min = image.Point{}
	within(gtx, image.Rect(side, 0, size.X-gtx.Dp(14), h), func(gtx layout.Context) {
		room := gtx.Constraints.Max.X
		for _, b := range buttons {
			room -= b.width(gtx, a.th) + gtx.Dp(8)
		}
		layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Point{}
				macro := op.Record(gtx.Ops)
				dims := a.panelTitle(gtx, title)
				call := macro.Stop()
				defer op.Offset(image.Pt(0, (h-dims.Size.Y)/2)).Push(gtx.Ops).Pop()
				call.Add(gtx.Ops)
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.row(gtx, buttons) }))
	})
	within(gtx, image.Rect(0, min(h, size.Y), size.X, size.Y), body)
}

// panelTitle is the title, unless there is something that the user has to know now.
func (a *App) panelTitle(gtx layout.Context, title string) layout.Dimensions {
	if title == "" {
		return layout.Dimensions{}
	}
	l := material.Label(a.th, 16, title)
	l.Color, l.Font.Weight, l.MaxLines = colTitle, font.SemiBold, 1
	if s := a.panel.message; s != "" {
		l.Text, l.TextSize, l.Color, l.Font.Weight = s, 14, colAccent, font.Medium
	}
	return l.Layout(gtx)
}

// layoutSettingsTabs has the tabs on the left, or at the top if there is not enough
// room for that.
func (a *App) layoutSettingsTabs(gtx layout.Context) {
	p, size := &a.panel, gtx.Constraints.Max
	buttons := []*button{&p.close}
	if p.tab == keysTab {
		buttons = []*button{&p.reset, &p.other, &p.close}
	}
	side := textDp(gtx, 184)
	beside := size.X > side+textDp(gtx, 380)
	page := image.Rectangle{Max: size}
	if beside {
		fillRect(gtx, image.Rect(0, 0, side, size.Y), colSide)
		title := material.Label(a.th, 16, "Settings")
		title.Color, title.Font.Weight = colTitle, font.SemiBold
		within(gtx, image.Rect(gtx.Dp(22), textDp(gtx, 20), side, size.Y), func(gtx layout.Context) { title.Layout(gtx) })
		page.Min.X = side
	}
	x, y := gtx.Dp(12), gtx.Dp(12)
	if beside {
		y = textDp(gtx, 58)
	}
	for i := range p.tabs {
		b := &p.tabs[i]
		b.active, b.wide = i == p.tab, beside
		tgtx := gtx
		tgtx.Constraints = layout.Constraints{Max: image.Pt(side-2*gtx.Dp(12), size.Y)}
		at := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		dims := b.layout(tgtx, a.th)
		at.Pop()
		if beside {
			y += dims.Size.Y + gtx.Dp(2)
		} else {
			x += dims.Size.X + gtx.Dp(2)
		}
	}
	within(gtx, page, func(gtx layout.Context) {
		if beside {
			a.panelPage(gtx, p.tabs[p.tab].label, buttons, a.layoutSettings)
			return
		}
		a.panelPage(gtx, "", []*button{&p.close}, func(gtx layout.Context) {
			if p.tab != keysTab && p.message == "" {
				a.layoutSettings(gtx)
				return
			}
			// What is next to the title elsewhere gets a line of its own.
			h := textDp(gtx, 44)
			at := op.Offset(image.Pt(gtx.Dp(24), 0)).Push(gtx.Ops)
			rgtx := gtx
			rgtx.Constraints = layout.Constraints{Max: image.Pt(max(gtx.Constraints.Max.X-2*gtx.Dp(24), 1), h)}
			if p.message != "" {
				a.panelTitle(rgtx, p.message)
			} else {
				a.row(rgtx, buttons[:len(buttons)-1])
			}
			at.Pop()
			within(gtx, image.Rect(0, min(h, gtx.Constraints.Max.Y), gtx.Constraints.Max.X, gtx.Constraints.Max.Y), a.layoutSettings)
		})
	})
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
		dims := a.layoutSettingsRow(gtx, i, rows[i], on, &do)
		call := macro.Stop()
		defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
		hover.Add(gtx.Ops)
		call.Add(gtx.Ops)
		if i < len(rows)-1 {
			side := gtx.Dp(24)
			fillRect(gtx, image.Rect(side, dims.Size.Y-max(gtx.Dp(1), 1), dims.Size.X-side, dims.Size.Y), colLine)
		}
		return dims
	})
	if do != nil {
		do()
		a.host.Invalidate()
	}
}

// layoutSettingsRow draws a row, with all of its chips if the user is on it. They are
// at the right edge, or below the text if they need more room.
func (a *App) layoutSettingsRow(gtx layout.Context, i int, r settingsRow, on bool, do *func()) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	side, pad := gtx.Dp(24), gtx.Dp(10)
	width := gtx.Constraints.Max.X - 2*side
	kind := r.kind
	need := a.chipsWidth(gtx, kind, r.chips)
	if kind == choiceRow && need > width {
		kind = pillRow
		need = a.chipsWidth(gtx, kind, r.chips)
	}
	field := 0
	if r.field != "" {
		field = textDp(gtx, 220)
		if need > 0 {
			need += gtx.Dp(8)
		}
		need += field
	}
	beside := need <= width*3/5
	room := width
	if beside {
		room = width - need - gtx.Dp(24)
	}
	macro := op.Record(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints.Max.X = max(room, 1)
	label := layout.Flex{Axis: layout.Vertical}.Layout(lgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(a.th, 14, r.title)
			l.Color = colTitle
			return l.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if r.note == "" {
				return layout.Dimensions{}
			}
			l := material.Label(a.th, 12, r.note)
			l.Color = colDim
			return layout.Inset{Top: 2}.Layout(gtx, l.Layout)
		}),
	).Size.Y
	drawLabel := macro.Stop()

	macro = op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Max.X = width
	x := 0
	if field > 0 {
		fgtx := gtx
		fgtx.Constraints = layout.Exact(image.Pt(min(field, width), textDp(gtx, controlHeight)))
		searchBar(fgtx, a.th, &a.panel.field, r.field, nil, colWell, gtx.Focused(&a.panel.field))
		x = field + gtx.Dp(8)
	}
	chips := a.layoutChips(cgtx, i, x, kind, r.chips, on, !beside, do)
	if field > 0 {
		chips = max(chips, textDp(gtx, controlHeight))
	}
	drawChips := macro.Stop()

	least := textDp(gtx, 60)
	if r.kind == keyRow {
		least = textDp(gtx, 46)
	}
	put := func(x, y int, call op.CallOp) {
		defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
		call.Add(gtx.Ops)
	}
	h := 0
	if beside {
		h = max(label+2*pad, chips+2*pad, least)
		put(side, (h-label)/2, drawLabel)
		put(side+width-need, (h-chips)/2, drawChips)
	} else {
		h = label + 3*pad + chips + pad/2
		put(side, pad, drawLabel)
		put(side, label+2*pad, drawChips)
	}
	if byKeys && i == a.panel.row && len(r.chips) == 0 { // Else there is a line around one.
		fillShape(gtx, corners(gtx, image.Rect(gtx.Dp(12), pad, gtx.Dp(15), h-pad), 1).Op(gtx.Ops), colAccent)
	}
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

// chipSize is how large a chip is, with what is between it and the next one.
func (a *App) chipSize(gtx layout.Context, kind control, c chip) (size image.Point, space int) {
	label := labelWidth(gtx, a.th, 13, c.label, font.Medium)
	h := textDp(gtx, 32)
	switch {
	case kind == switchRow:
		return image.Pt(textDp(gtx, 44), textDp(gtx, 26)), 0
	case kind == stepRow && c.active:
		return image.Pt(max(label+gtx.Dp(12), textDp(gtx, 64)), h), 0
	case kind == stepRow:
		return image.Pt(h, h), 0
	case kind == choiceRow:
		return image.Pt(label+gtx.Dp(28), h), 0
	case c.remove != nil:
		return image.Pt(label+gtx.Dp(34), textDp(gtx, 26)), gtx.Dp(6)
	case kind == keyRow:
		return image.Pt(label+gtx.Dp(20), textDp(gtx, 26)), gtx.Dp(4)
	}
	return image.Pt(label+gtx.Dp(24), h), gtx.Dp(6)
}

// chipsWidth is how much room chips need to be next to each other.
func (a *App) chipsWidth(gtx layout.Context, kind control, chips []chip) int {
	w, space := 0, 0
	for _, c := range chips {
		var size image.Point
		w += space
		size, space = a.chipSize(gtx, kind, c)
		w += size.X
	}
	if kind == choiceRow || kind == stepRow {
		w += 2 * gtx.Dp(2)
	}
	return w
}

// layoutChips draws the chips of a row from x, on more lines if needed. It returns
// their height. Without all, the extra ones are left out, but there is room for them;
// below the text that is at the end, and else at the start.
func (a *App) layoutChips(gtx layout.Context, row, x int, kind control, chips []chip, all, below bool, do *func()) int {
	p := &a.panel
	if len(chips) == 0 {
		return 0
	}
	first, y, line := x, 0, 0
	if kind == choiceRow || kind == stepRow { // These have one background.
		size, _ := a.chipSize(gtx, kind, chips[0])
		edge := gtx.Dp(2)
		r := image.Rect(x, 0, x+a.chipsWidth(gtx, kind, chips), size.Y+2*edge)
		fillShape(gtx, corners(gtx, r, 8).Op(gtx.Ops), colWell)
		x, y = x+edge, edge
	}
	get := func(id [2]int) *gesture.Click {
		if p.clicks[id] == nil {
			p.clicks[id] = new(gesture.Click)
		}
		return p.clicks[id]
	}
	order := make([]int, len(chips))
	for i := range order {
		order[i] = i
	}
	if below {
		slices.SortStableFunc(order, func(i, j int) int {
			switch {
			case chips[i].extra == chips[j].extra:
				return 0
			case chips[i].extra:
				return 1
			}
			return -1
		})
	}
	for _, i := range order {
		c := chips[i]
		size, space := a.chipSize(gtx, kind, c)
		if x > first && x+size.X > gtx.Constraints.Max.X && kind != choiceRow && kind != stepRow {
			x, y = 0, y+line+gtx.Dp(6)
			first = 0
		}
		r := image.Rectangle{Max: size}.Add(image.Pt(x, y))
		x, line = x+size.X+space, size.Y
		if c.extra && !all {
			continue
		}
		click, cross := get([2]int{row, i}), (*gesture.Click)(nil)
		if clicks(gtx, click) {
			p.row, p.col, byKeys = row, i, false
			if c.do != nil {
				*do = c.do
			}
		}
		if c.remove != nil {
			if cross = get([2]int{row, -1 - i}); clicks(gtx, cross) {
				p.row, p.col, byKeys, *do = row, i, false, c.remove
			}
		}
		area := corners(gtx, r, 6).Push(gtx.Ops)
		if c.remove == nil {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		click.Add(gtx.Ops)
		area.Pop()
		a.drawChip(gtx, r, kind, c, click.Hovered(), byKeys && row == p.row && i == p.col)
		if cross != nil {
			part := image.Rect(r.Max.X-gtx.Dp(24), r.Min.Y, r.Max.X, r.Max.Y)
			area := clip.Rect(part).Push(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			cross.Add(gtx.Ops)
			area.Pop()
			c := colDim
			if cross.Hovered() {
				c = colAccent
			}
			s := textDp(gtx, 7)
			drawCross(gtx, center(image.Pt(s, s), part), c)
		}
	}
	if kind == choiceRow || kind == stepRow {
		line += gtx.Dp(2)
	}
	return y + line
}

// drawChip draws what a chip looks like, without the × of one that can be removed.
func (a *App) drawChip(gtx layout.Context, r image.Rectangle, kind control, c chip, hovered, selected bool) {
	shape, color, weight := corners(gtx, r, 6), colText, font.Medium
	switch {
	case kind == switchRow:
		drawSwitch(gtx, r, c.active, hovered, selected)
		return
	case kind == choiceRow:
		segment(gtx, a.th, r, c.label, c.active, hovered, selected)
		return
	case kind == stepRow && c.active:
		color = colTitle
	case kind == stepRow:
		if hovered {
			fillShape(gtx, shape.Op(gtx.Ops), colChosen)
		}
	case c.remove != nil:
		fillShape(gtx, shape.Op(gtx.Ops), colChosen)
		r.Max.X -= gtx.Dp(16)
	case c.active:
		fillShape(gtx, shape.Op(gtx.Ops), colChosen)
		color = colTitle
	case kind == keyRow:
		if color = colDim; hovered {
			fillShape(gtx, shape.Op(gtx.Ops), colLine)
			color = colTitle
		}
	default:
		if hovered {
			fillShape(gtx, shape.Op(gtx.Ops), colLine)
		}
		if outline(gtx, r, 6, colChosen); kind == pillRow {
			color = colDim
		}
	}
	if selected {
		ring(gtx, shape.Rect.Inset(gtx.Dp(2)), 4, 0, colAccent)
	}
	l := material.Label(a.th, 13, c.label)
	l.MaxLines, l.Color, l.Font.Weight = 1, color, weight
	gtx.Constraints = layout.Constraints{Max: r.Size()}
	macro := op.Record(gtx.Ops)
	dims := l.Layout(gtx)
	call := macro.Stop()
	defer op.Offset(center(dims.Size, r).Min).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

func drawSwitch(gtx layout.Context, r image.Rectangle, on, hovered, selected bool) {
	track, knob := mix(colRaised, colDim, 0.45), colRaised
	if hovered {
		track = mix(colRaised, colDim, 0.6)
	}
	x := r.Min.X
	if on {
		track, knob, x = colAccent, colOnAccent, r.Max.X-r.Dy()
	}
	if on && hovered {
		track = colAccentHover
	}
	shaped := func(r image.Rectangle) clip.RRect {
		if !rounded {
			return clip.UniformRRect(r, 0)
		}
		return clip.UniformRRect(r, r.Dy()/2)
	}
	round := func(r image.Rectangle, c color.NRGBA) {
		fillShape(gtx, shaped(r).Op(gtx.Ops), c)
	}
	round(r, track)
	round(image.Rect(x, r.Min.Y, x+r.Dy(), r.Max.Y).Inset(gtx.Dp(3)), knob)
	if selected {
		shape := shaped(r.Inset(-gtx.Dp(4)))
		paint.FillShape(gtx.Ops, colAccent, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(2))}.Op())
	}
}
