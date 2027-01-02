package ui

import (
	"fmt"
	"image"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"

	"cbzread/internal/comic"
	"cbzread/internal/keys"
	"cbzread/internal/pix"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

// Library is what the library consists of, and where that is written down. Only
// another process can change it; see Host.
type Library struct {
	Folders []string
	Fixed   int  // so many of them, the first ones, are in the config file
	Schemes bool // there are color schemes to choose from
	// ConfigPath is the config file, and Wrong is why it cannot be used, if so.
	ConfigPath, Wrong string
	Keep              bool     // the folder on screen can be added to the library
	Beside            []string // the other comics in the folder of the one on screen
	Downloads         string   // the folder for comics from servers, or ""
	FixedDownloads    bool     // that is in the config file
	Tab               string   // the tab to show, if not the one last used
	Named             bool     // the user named what is on screen, so it is not the library
}

// library is that, with what belongs to it on screen.
type library struct {
	Library
	gone      map[int]bool // folders that were removed since
	addFolder button
	addServer button
	without   button
}

func newLibrary() library {
	return library{
		gone: map[int]bool{}, addFolder: button{label: "Add a folder", primary: true},
		addServer: button{label: "Add a server"}, without: button{label: "Go on without it"},
	}
}

// SetLibrary must be called before the first call of Layout, and after SetSources.
func (a *App) SetLibrary(l Library) {
	a.lib.Library = l
	if at, ok := a.findTab(l.Tab); ok && l.Tab != "" {
		a.show(at)
	}
	if l.Keep {
		a.offer("This folder is not in your library", "Add it", a.keepShown)
	}
}

// layoutWrong tells that the config file cannot be used.
func (a *App) layoutWrong(gtx layout.Context) {
	l := &a.lib
	again, on := false, false
	for {
		name, _, ok := pressed(gtx, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter}, key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		again, on = name != key.NameEscape, name == key.NameEscape
	}
	for {
		action, ok := a.in.next(gtx, keys.Refresh, keys.Quit)
		if !ok {
			break
		}
		if action == keys.Quit {
			a.host.Quit()
			return
		}
		again = true
	}
	a.failure(gtx, "There is a mistake in config.json", l.Wrong+"\n\n"+l.ConfigPath, &a.retry, &l.without)
	switch {
	case again || a.retry.clicked:
		a.retry.clicked = false
		a.restart()
	case on || l.without.clicked:
		a.addProblem(problem{text: "config.json is not used, because of a mistake in it", detail: l.Wrong})
		l.Wrong = ""
		a.host.Invalidate()
	}
}

// layoutEmpty is the library before there is anything in it.
func (a *App) layoutEmpty(gtx layout.Context, typing bool) layout.Dimensions {
	if a.lib.Named || a.host.AddFolder == nil {
		return a.centered(gtx, "There are no comics here. cbzread can read CBZ files.")
	}
	what, detail := "Where are your comics?", "cbzread shows the CBZ files in your folders, and the comics on a server such as Kavita."
	if len(a.roots) > 0 {
		what, detail = "There are no comics in your folders", "cbzread looked for CBZ files in "+strings.Join(a.roots, ", ")+"."
	}
	for !typing {
		if _, ok := a.in.next(gtx, keys.Select); !ok {
			break
		}
		a.lib.addFolder.clicked = true
		a.addFolder(a.host.AddFolder)
	}
	dims := a.welcome(gtx, what, detail+" You can add both.")
	switch {
	case a.lib.addFolder.clicked:
		a.addFolder(a.host.AddFolder)
	case a.lib.addServer.clicked:
		a.change(a.host.AddServer, 0, nil)
	}
	return dims
}

// change asks for a change to the library, which may take as long as the user
// does, and then calls done. If needed, the program starts again.
func (a *App) change(f func(int) (bool, error), i int, done func()) {
	if a.choosing || f == nil {
		return
	}
	a.choosing = true
	a.async(func() func() {
		again, err := f(i)
		return func() {
			a.choosing = false
			if err != nil {
				log.Print(err)
				a.notify(sentence(err.Error()))
			} else if done != nil {
				done()
			}
			if again {
				a.restart()
			}
		}
	})
	a.host.Invalidate()
}

func sentence(s string) string {
	r := []rune(s)
	if len(r) == 0 || r[0] == '/' {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// restart closes this window and opens another one. What the program may reach is
// fixed when it starts, so there is no other way to use a new folder or server.
func (a *App) restart() {
	if a.host.Restart == nil {
		return
	}
	a.async(func() func() {
		_, err := a.host.Restart(0)
		return func() {
			if err != nil {
				a.notify(sentence(err.Error()))
				return
			}
			a.host.Quit()
		}
	})
}

func (a *App) keepShown() {
	a.change(a.host.KeepShown, 0, func() {
		a.lib.Keep = false
		a.notify("Added to your library")
	})
}

// useFolders looks for comics in the folders that were not removed.
func (a *App) useFolders() {
	if a.lib.Named {
		return // Something else is on screen.
	}
	a.roots = nil
	for i, f := range a.lib.Folders {
		if !a.lib.gone[i] {
			a.roots = append(a.roots, f)
		}
	}
	a.syncPins()
	a.mu.Lock()
	a.lookAgain = a.scanning // That one is for other folders.
	a.mu.Unlock()
	a.rescan()
}

func (a *App) forgetFolder(i int) {
	a.change(a.host.ForgetFolder, i, func() {
		a.lib.gone[i] = true
		a.useFolders()
		a.offer("Removed "+a.lib.Folders[i]+" from the library. Its comics are still there.", "Undo", func() {
			a.change(a.host.KeepFolder, i, func() {
				delete(a.lib.gone, i)
				a.useFolders()
			})
		})
	})
}

func (a *App) forgetServer(c *connection) {
	a.change(a.host.ForgetServer, c.index, func() {
		before := slices.Clone(a.servers)
		if a.source >= 0 && a.servers[a.source].connection == c {
			a.closeBook()
			a.show(-1)
		}
		at := a.source
		for i, s := range before {
			if s.connection == c && i < a.source {
				at--
			}
		}
		a.servers = slices.DeleteFunc(a.servers, func(s *server) bool { return s.connection == c })
		a.source = at
		a.offer("Removed the server "+c.Name, "Undo", func() {
			a.change(a.host.KeepServer, c.index, func() {
				open := (*server)(nil)
				if a.source >= 0 {
					open = a.servers[a.source]
				}
				a.servers = before
				if open != nil {
					a.source = slices.Index(before, open)
				}
			})
		})
	})
}

// libraryRows are the settings for what is in the library, and its tabs.
func (a *App) libraryRows() []settingsRow {
	s := &a.prefs
	var rows []settingsRow
	for i, f := range a.lib.Folders {
		if a.lib.gone[i] {
			continue
		}
		row := settingsRow{title: filepath.Base(f), note: f}
		if i < a.lib.Fixed {
			row.note += "\nIn config.json, so it can only be removed there"
		} else {
			row.chips = []chip{{label: "Remove", do: func() { a.forgetFolder(i) }}}
		}
		if _, ok := a.ownFolder(f); ok {
			pin := chip{label: "Pin as a tab", do: func() { a.togglePinFolder(f) }}
			if at, ok := a.findTab(folderPinID(f)); ok {
				if t := a.folderPins[pinTab(at)]; a.panel.renamed == folderPinID(f) {
					row.field = "A new name, then Enter"
				} else if !slices.Contains(s.config.Pins, t.Pin) {
					row.chips = append(row.chips, a.renameChip(folderPinID(f), t.Title))
				}
				pin.label = "Unpin"
			}
			row.chips = append([]chip{pin}, row.chips...)
		}
		rows = append(rows, row)
	}
	for _, t := range a.servers {
		if t.pinned() {
			continue
		}
		row := settingsRow{title: t.Name, note: "Server"}
		if t.Fixed {
			row.note += ", in config.json, so it can only be changed there"
		} else if a.host.AddServer != nil {
			row.chips = []chip{
				{label: "Change…", do: func() { a.change(a.host.EditServer, t.index, nil) }},
				{label: "Remove", do: func() { a.forgetServer(t.connection) }},
			}
		}
		rows = append(rows, row)
	}
	if a.host.AddFolder != nil {
		rows = append([]settingsRow{{title: "Add to the library", note: "cbzread starts again to show a server", chips: []chip{
			{label: "Folder…", do: func() { a.addFolder(a.host.AddFolder) }},
			{label: "Server…", do: func() { a.change(a.host.AddServer, 0, nil) }},
		}}}, rows...)
	}
	if len(a.servers) > 0 && a.host.PickDownloads != nil {
		rows = append(rows, a.downloadRow())
	}
	var sorts []chip
	for i, label := range sortNames {
		sorts = append(sorts, chip{label: label, active: a.sortBy() == settings.Sorts[i], do: func() { a.setSort(settings.Sorts[i]) }})
	}
	rows = append(rows,
		settingsRow{title: "Order of the series", note: setNote(s.config.Sort != "", "For your folders"), kind: choiceRow, chips: sorts},
		onOff("Only unread series", setNote(s.config.UnreadOnly != nil, ""), a.unreadOnly(), a.setUnreadOnly))
	if len(a.allTabs()) == 1 {
		return rows
	}
	at, set := a.findTab(s.StartTab)
	set = set && s.StartTab != ""
	starts := []chip{{label: "The tab last used", active: !set, do: func() { a.setStart("") }}}
	var tabs []chip
	for _, i := range a.allTabs() {
		label, id, hidden := a.tab(i).label, a.tabID(i), a.isHidden(i)
		starts = append(starts, chip{label: label, active: set && at == i, do: func() { a.setStart(id) }})
		tabs = append(tabs, chip{label: label, active: !hidden, do: func() { a.hideTab(i, !hidden) }})
	}
	rows = append(rows,
		settingsRow{title: "Start with", note: setNote(s.config.StartTab != "", ""), kind: choiceRow, chips: starts},
		settingsRow{title: "Tabs at the top", note: setNote(s.config.HiddenTabs != nil, "Select one to show or hide it"), kind: pillRow, chips: tabs})
	for _, t := range a.servers {
		if !t.pinned() {
			continue
		}
		row := settingsRow{title: t.pin.Title, note: "Pinned from " + t.Name}
		switch {
		case slices.Contains(s.config.Pins, t.pin):
			row.note += ", in config.json"
		case a.panel.renamed == t.id():
			row.field = "A new name, then Enter"
		default:
			row.chips = []chip{a.renameChip(t.id(), t.pin.Title), {label: "Unpin", do: func() { a.unpin(t) }}}
		}
		rows = append(rows, row)
	}
	return rows
}

func (a *App) setStart(tab string) { a.choose(func(s *settings.Settings) { s.StartTab = tab }) }

// renameChip lets the user type another name for a tab.
func (a *App) renameChip(id, title string) chip {
	return chip{label: "Rename", do: func() {
		a.panel.renamed = id
		a.panel.field.SetText(title)
		a.panel.field.SetCaret(a.panel.field.Len(), 0)
	}}
}

// renamePin changes what the tab of a pin is called.
func (a *App) renamePin(id, title string) {
	for _, t := range a.folderPins {
		if folderPinID(t.Folder) == id {
			a.pinFolder(settings.Pin{Folder: t.Folder, Title: title})
			return
		}
	}
	for _, t := range a.servers {
		if t.pinned() && t.id() == id {
			old := t.pin
			t.pin.Title, t.tab.label = title, title
			a.changeView(func(v *progress.View) {
				v.Pins = slices.Clone(v.Pins)
				for i := range v.Pins {
					if v.Pins[i] == old {
						v.Pins[i].Title = title
					}
				}
			})
		}
	}
}

// panelField handles the text field of the settings, if there is one. It reports
// whether the keyboard is for that.
func (a *App) panelField(gtx layout.Context) bool {
	p := &a.panel
	if p.renamed == "" && p.schemes == nil {
		return false
	}
	focused := gtx.Focused(&p.field)
	for {
		name, _, ok := pressed(gtx, key.Filter{Name: key.NameEscape}, key.Filter{Focus: &p.field, Name: key.NameDownArrow})
		if !ok {
			break
		}
		gtx.Execute(key.FocusCmd{})
		if name == key.NameEscape {
			p.renamed, p.schemes = "", nil
		}
		a.host.Invalidate()
		return true
	}
	for {
		e, ok := p.field.Update(gtx)
		if !ok {
			break
		}
		if e, ok := e.(widget.SubmitEvent); ok {
			gtx.Execute(key.FocusCmd{})
			if title := strings.TrimSpace(e.Text); p.renamed != "" && title != "" {
				a.renamePin(p.renamed, title)
			}
			p.renamed = ""
			a.host.Invalidate()
			return true
		}
	}
	if !focused && p.renamed != "" {
		gtx.Execute(key.FocusCmd{Tag: &p.field})
	}
	return focused || p.renamed != ""
}

// listSchemes lets the user choose one of tinty's color schemes.
func (a *App) listSchemes() {
	p := &a.panel
	a.async(func() func() {
		all, err := a.host.Schemes()
		return func() {
			if err != nil {
				a.notify(sentence(err.Error()))
				return
			}
			if p.kind == settingsPanel && len(all) > 0 {
				p.field.SetText("")
				p.schemes, p.row, p.col, p.list.Position = all, 0, 0, layout.Position{BeforeEnd: true}
			}
		}
	})
}

// schemeRows has the schemes by their first letter, because there are hundreds.
func (a *App) schemeRows() []settingsRow {
	p := &a.panel
	rows := []settingsRow{{title: "Color schemes", field: "Filter", chips: []chip{{label: "Done", do: func() { p.schemes = nil }}}}}
	query := strings.ToLower(strings.TrimSpace(p.field.Text()))
	for _, name := range p.schemes {
		kind, short, _ := strings.Cut(name, "-")
		if !strings.Contains(name, query) || short == "" {
			continue
		}
		title := fmt.Sprintf("%s – %s", strings.ToUpper(short[:1]), kind)
		if rows[len(rows)-1].title != title {
			rows = append(rows, settingsRow{title: title, kind: pillRow})
		}
		row := &rows[len(rows)-1]
		row.chips = append(row.chips, chip{label: short, active: a.prefs.Theme == name, do: func() {
			a.async(func() func() {
				c, err := a.host.Scheme(name)
				return func() { a.useScheme(name, c, err) }
			})
		}})
	}
	return rows
}

// pickScheme lets the user choose a file with colors.
func (a *App) pickScheme() {
	if a.choosing {
		return
	}
	a.choosing = true
	a.async(func() func() {
		c, err := a.host.SchemeFile()
		return func() {
			a.choosing = false
			a.useScheme("file", c, err)
		}
	})
}

func (a *App) useScheme(name string, c *theme.Palette, err error) {
	if err != nil {
		log.Print(err)
		a.notify(sentence(err.Error()))
	} else if c != nil {
		a.setScheme(name, *c)
	}
}

// besides are the comics in the folder of the one that the user opened by its name,
// so that there is a next one. It is nil if that is something else.
func (a *App) besides(e comic.Entry) *shelf {
	all := slices.Clone(a.lib.Beside)
	slices.SortFunc(all, func(x, y string) int {
		if comic.Less(x, y) {
			return -1
		}
		return 1
	})
	at := slices.IndexFunc(all, func(p string) bool { return filepath.Base(p) == filepath.Base(e.Path) })
	if at < 0 || len(all) < 2 {
		return nil
	}
	return &shelf{
		at:  at,
		len: func() int { return len(all) },
		name: func(i int) string {
			return comic.Clean(strings.TrimSuffix(filepath.Base(all[i]), filepath.Ext(all[i])))
		},
		cover:    func(i int, box image.Point) *pix.Image { return a.smallCover(all[i], box) },
		pages:    func(int) int { return 0 },
		readable: func(int) bool { return true },
		open: func(i int) bool {
			var found []comic.Entry
			comic.Scan(a.ctx, all[i:i+1], func(e comic.Entry) { found = append(found, e) }, a.scanProblem)
			return len(found) == 1 && a.openComic(comic.GroupSeries(found)[0], 0)
		},
	}
}
