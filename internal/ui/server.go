package ui

import (
	"context"
	"fmt"
	"image"
	"log"
	"slices"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/widget/material"

	"cbzread/internal/comic"
	"cbzread/internal/keys"
	"cbzread/internal/opds"
	"cbzread/internal/pix"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// maxListed limits how much of an endless catalog is loaded.
const maxListed = 20000

// Source is a server to read from. Open is called in the background, when the
// user first looks at the server, and may take a while.
type Source struct {
	Name  string
	Fixed bool // it is in the config file
	Open  func() (*opds.Client, error)
}

// server is a tab: a whole server, or a pinned page of one.
type server struct {
	*connection
	tab     button
	pin     settings.Pin // empty for a whole server
	folders []*folder    // the start, then the way to what is open

	likely      string // the address that the user may open next
	likelySince time.Time
	ahead       *opds.Ahead
}

// connection is shared by the tabs of one server.
type connection struct {
	Source
	index   int // in the list that SetSources got
	client  *opds.Client
	opening bool
	err     error
	saves   int // how often progress was changed here

	resume      *folder  // what the server says the user is in the middle of
	lists       []string // the addresses that tell; nil if not known yet
	outdated    bool     // resume has to be fetched again
	resuming    bool     // it is being fetched
	resumeAt    time.Time
	resumeSaves int // the value of saves when it was fetched
}

func (s *server) pinned() bool { return s.pin != settings.Pin{} }

// id identifies the tab in the saved view.
func (s *server) id() string {
	if s.pinned() {
		return s.Name + ": " + s.pin.Page
	}
	return s.Name
}

// canResume reports whether to show what to continue with: on the first page of
// a tab, unless that is a pin of just this.
func (s *server) canResume() bool {
	return len(s.folders) == 1 && !opds.Entry{Feed: s.pin.Page}.IsUnfinished()
}

const localTab = "local"

// folder is an open feed of the catalog, loaded as far as the user has
// scrolled.
type folder struct {
	server *server
	title  string
	page   string      // for a pin; empty if this cannot be pinned
	about  *opds.Entry // the entry that led here, if any
	load   func(ctx context.Context) (*opds.Feed, error)
	ahead  *opds.Ahead // if it was fetched before it was opened
	ctx    context.Context
	cancel context.CancelFunc

	entries []opds.Entry
	next    string
	search  string
	loading bool
	loaded  bool // the first part
	err     error
	covers  bool // at least one entry has a cover
	comics  bool // there are only comics, so this is a series or a list
	single  bool // a series with only one, which was opened right away
	grid    grid
	detail  detail

	fetched    time.Time // when the entries were asked for
	refreshing bool
	then       func() // to do when a part has arrived
	facets     []opds.Link
	lists      []opds.Link
	getting    bool  // download all when all parts have arrived
	marking    *bool // mark all as read or unread when all parts have arrived
}

// SetSources adds servers. It must be called before the first call of Layout.
// If restore is set, the tab last used is shown again. Without local folders,
// that is a server at first.
func (a *App) SetSources(sources []Source, restore, folders bool) {
	for i, s := range sources {
		a.servers = append(a.servers, &server{connection: &connection{Source: s, index: i}, tab: button{label: s.Name}})
	}
	v := a.progress.View()
	for _, p := range slices.Concat(a.prefs.config.Pins, v.Pins) {
		a.addPin(p)
	}
	a.syncPins()
	if t := a.prefs.StartTab; t != "" {
		if _, ok := a.findTab(t); ok {
			v.Tab = t
		} else if t == a.prefs.config.StartTab {
			a.addProblem(problem{text: fmt.Sprintf("There is no tab %q, which is the start_tab in config.json", t)})
		}
	}
	for _, t := range a.prefs.config.HiddenTabs {
		if _, ok := a.findTab(t); !ok {
			a.addProblem(problem{text: fmt.Sprintf("There is no tab %q, which is one of the hidden_tabs in config.json", t)})
		}
	}
	tabs := a.allTabs()
	if !folders {
		tabs = tabs[1:]
	}
	if !restore || len(tabs) == 0 {
		return
	}
	at, _ := a.findTab(v.Tab)
	if !slices.Contains(tabs, at) {
		at = tabs[0]
	}
	if i := slices.IndexFunc(tabs, func(i int) bool { return !a.isHidden(i) }); i >= 0 && a.isHidden(at) {
		at = tabs[i]
	}
	if at != -1 {
		a.show(at)
	}
}

// tab returns the button of a tab. Tabs go by their index in servers, or -1 for
// the local library, or those of pinTab.
func (a *App) tab(i int) *button {
	if i == -1 {
		return &a.local
	} else if i < 0 {
		return &a.folderPins[pinTab(i)].tab
	}
	return &a.servers[i].tab
}

func (a *App) tabID(i int) string {
	if i == -1 {
		return localTab
	} else if i < 0 {
		return folderPinID(a.folderPins[pinTab(i)].Folder)
	}
	return a.servers[i].id()
}

// findTab finds a tab by its ID or else by its name.
func (a *App) findTab(name string) (int, bool) {
	for _, of := range []func(int) string{a.tabID, func(i int) string { return a.tab(i).label }} {
		for _, i := range a.allTabs() {
			if of(i) == name {
				return i, true
			}
		}
	}
	return -1, false
}

func (a *App) isHidden(i int) bool {
	return slices.ContainsFunc(a.prefs.HiddenTabs, func(name string) bool {
		return name == a.tabID(i) || name == a.tab(i).label
	})
}

// shownTabs returns those that are not hidden. The one in use is always there.
func (a *App) shownTabs() []int {
	var tabs []int
	for _, i := range a.allTabs() {
		if i == a.source || !a.isHidden(i) {
			tabs = append(tabs, i)
		}
	}
	return tabs
}

func (a *App) hideTab(i int, hide bool) {
	id, label := a.tabID(i), a.tab(i).label
	if hide {
		others := slices.DeleteFunc(a.shownTabs(), func(t int) bool { return t == i || a.isHidden(t) })
		if len(others) == 0 {
			a.panel.message = "One tab has to stay"
			return
		}
		if i == a.source && a.atTop() { // Else it goes away once the user leaves it.
			a.show(others[0])
		}
	}
	a.panel.message = ""
	a.choose(func(s *settings.Settings) {
		s.HiddenTabs = slices.DeleteFunc(slices.Clone(s.HiddenTabs), func(name string) bool { return name == id || name == label })
		if hide {
			s.HiddenTabs = append(s.HiddenTabs, id)
		}
	})
}

// addPin adds a tab. Pins of servers that are not in the config file are kept,
// but not shown.
func (a *App) addPin(p settings.Pin) {
	if p.Folder != "" {
		return // See syncPins.
	}
	if slices.ContainsFunc(a.servers, func(s *server) bool { return s.pin.Server == p.Server && s.pin.Page == p.Page }) {
		return
	}
	for _, s := range a.servers {
		if s.Name == p.Server && !s.pinned() {
			a.servers = append(a.servers, &server{connection: s.connection, pin: p, tab: button{label: p.Title}})
			return
		}
	}
}

// togglePin pins the open page, or removes its pin.
func (a *App) togglePin(s *server, f *folder) {
	if f == nil || f.page == "" {
		return
	}
	a.host.Invalidate()
	is := func(p settings.Pin) bool { return p.Server == s.Name && p.Page == f.page }
	if !a.isPinned(s, f) {
		p := settings.Pin{Server: s.Name, Title: f.title, Page: f.page}
		a.changeView(func(v *progress.View) {
			v.Pins = append(slices.DeleteFunc(slices.Clone(v.Pins), is), p)
		})
		a.addPin(p)
		if i, ok := a.findTab(p.Server + ": " + p.Page); ok && a.isHidden(i) {
			a.hideTab(i, false)
		}
		a.notify("Pinned " + f.title)
		return
	}
	a.unpin(a.servers[slices.IndexFunc(a.servers, func(t *server) bool { return t.connection == s.connection && t.pin.Page == f.page })])
}

// unpin removes the tab of a pin.
func (a *App) unpin(t *server) {
	pin, open := t.pin, (*server)(nil)
	if a.source >= 0 {
		open = a.servers[a.source]
	}
	is := func(p settings.Pin) bool { return p.Server == pin.Server && p.Page == pin.Page }
	a.changeView(func(v *progress.View) { v.Pins = slices.DeleteFunc(slices.Clone(v.Pins), is) })
	a.servers = slices.DeleteFunc(a.servers, func(o *server) bool { return o == t })
	// The tab in use may have moved, or be the one that is gone.
	if open != nil {
		a.source = slices.Index(a.servers, open)
	}
	if open == t {
		a.show(slices.IndexFunc(a.servers, func(o *server) bool { return o.connection == t.connection }))
	}
	text := "Unpinned " + pin.Title
	if slices.ContainsFunc(a.prefs.config.Pins, is) {
		text += " until you quit; it is in config.json"
		a.notify(text)
		return
	}
	a.offer(text, "Undo", func() {
		a.changeView(func(v *progress.View) {
			v.Pins = append(slices.DeleteFunc(slices.Clone(v.Pins), is), pin)
		})
		a.addPin(pin)
	})
}

func (a *App) isPinned(s *server, f *folder) bool {
	return slices.ContainsFunc(a.servers, func(t *server) bool {
		return t.pinned() && t.connection == s.connection && t.pin.Page == f.page
	})
}

// show switches to a tab.
func (a *App) show(source int) {
	if source != a.source {
		a.covers.list.Position = layout.Position{}
	}
	a.source, a.upper, a.resumeAll = source, false, false
	a.view = viewLibrary
	if source >= 0 {
		a.view = viewServer
	}
	a.search.SetText("")
	a.filter()
	tab := a.tabID(source)
	if source >= 0 {
		a.refresh(a.servers[source])
	}
	a.changeView(func(v *progress.View) { v.Tab = tab })
	a.host.Invalidate()
}

// atTop reports whether there is nothing to go back to.
func (a *App) atTop() bool {
	return !a.resumeAll && (a.view == viewLibrary || (a.view == viewServer && len(a.servers[a.source].folders) <= 1))
}

// atStart is the same, also for a comic that is all there is to see.
func (a *App) atStart() bool {
	return a.atTop() || (a.only && a.view == viewReader && !a.reader.guide.on)
}

// async runs work in the background, and then what it returns between frames.
func (a *App) async(work func() func()) {
	a.pending.Add(1)
	go func() {
		done := work()
		a.post(func() {
			a.pending.Add(-1)
			done()
		})
	}()
}

// post runs f before the next frame. It may be called from any goroutine.
func (a *App) post(f func()) {
	a.mu.Lock()
	a.inbox = append(a.inbox, f)
	a.mu.Unlock()
	a.host.Invalidate()
}

func (a *App) runPosted() {
	a.mu.Lock()
	inbox := a.inbox
	a.inbox = nil
	a.mu.Unlock()
	for _, f := range inbox {
		f()
	}
}

func (a *App) connect(s *server) {
	if s.client != nil {
		if len(s.folders) > 0 {
			return
		}
		title, page, address := s.Name, "", s.client.Root()
		if s.pinned() {
			title, page, address = s.pin.Title, s.pin.Page, s.client.Address(s.pin.Page)
		}
		client := s.client
		a.push(s, &folder{title: title, page: page, load: func(ctx context.Context) (*opds.Feed, error) {
			return client.Feed(ctx, address)
		}})
		return
	}
	if s.opening || s.err != nil {
		return
	}
	s.opening = true
	a.async(func() func() {
		client, err := s.Open()
		return func() {
			s.opening = false
			if err != nil {
				log.Printf("%s: %v", s.Name, err)
				s.err = err
				return
			}
			client.SaveFailed = func(err error) {
				log.Printf("%s: could not save progress: %v", s.Name, err)
				a.post(func() {
					p := problem{text: s.Name + " could not save your reading progress", detail: err.Error()}
					if a.addProblem(p) {
						a.offer(p.text, "Details", a.showProblems)
					}
				})
			}
			client.Saved = a.host.Invalidate
			s.client = client
		}
	})
}

// push opens a folder.
func (a *App) push(s *server, f *folder) {
	f.ctx, f.cancel = context.WithCancel(a.ctx)
	f.server, f.detail = s, newDetail(0)
	s.folders = append(s.folders, f)
	a.search.SetText("")
	first := f.load
	if ahead := f.ahead; ahead != nil {
		first = func(ctx context.Context) (*opds.Feed, error) { return s.client.FeedFrom(ctx, ahead, f.about.Feed) }
	}
	a.fetch(f, first)
	a.host.Invalidate()
}

func (a *App) pop(s *server) {
	last := len(s.folders) - 1
	s.folders[last].cancel()
	s.folders = s.folders[:last]
	a.refresh(s)
	a.search.SetText("")
}

func (a *App) reload(s *server, f *folder) {
	s.err = nil
	if f == nil {
		return
	}
	f.cancel()
	f.ctx, f.cancel = context.WithCancel(a.ctx)
	f.entries, f.next, f.err, f.loading, f.loaded, f.refreshing = nil, "", nil, false, false, false
	s.outdated, s.lists = true, nil
	a.fetch(f, f.load)
}

// fetch loads the next part of a folder.
func (a *App) fetch(f *folder, load func(context.Context) (*opds.Feed, error)) {
	f.loading = true
	if !f.loaded {
		f.fetched = time.Now()
		if f.ahead != nil {
			f.fetched = f.ahead.Started()
			f.ahead = nil
		}
	}
	ctx := f.ctx
	a.async(func() func() {
		feed, err := load(ctx)
		return func() {
			if ctx.Err() == nil { // Still wanted.
				a.received(f, feed, err)
			}
		}
	})
}

func (a *App) received(f *folder, feed *opds.Feed, err error) {
	f.loading, f.err = false, err
	if err != nil {
		log.Print(err)
		f.then, f.marking, f.getting = nil, nil, false
		return
	}
	a.addLocal(feed.Entries)
	f.entries = append(f.entries, feed.Entries...)
	f.next = feed.Next
	if len(feed.Entries) == 0 || len(f.entries) > maxListed {
		f.next = "" // A server could go on forever.
	}
	defer func() {
		if f.marking != nil {
			a.markFolder(f.server, f, *f.marking)
		}
		if f.getting {
			a.downloadAll(f.server, f)
		}
		if f.then != nil {
			f.then()
		}
	}()
	if f.loaded {
		return
	}
	f.loaded, f.search, f.facets, f.lists = true, feed.Search, feed.Facets, feed.Lists
	f.covers, f.comics = false, len(f.entries) > 0
	for _, e := range f.entries {
		f.covers = f.covers || e.Thumb != ""
		f.comics = f.comics && e.Feed == ""
	}
	f.grid = grid{tiles: !f.covers}
	f.detail = newDetail(0)
	if next, _, _ := nextUnread(len(f.entries), f.state); next >= 0 && f.comics {
		f.detail.grid.sel(next)
	}
	s := f.server
	if f.comics && len(f.entries) == 1 && f.next == "" && f.about != nil && f.about.IsSeries() && f.entries[0].Stream != "" &&
		a.view == viewServer && a.servers[a.source] == s && s.folders[len(s.folders)-1] == f {
		f.single = true
		a.openRemote(s, f, 0)
	}
}

// more loads the next part of a folder if the user is about to see its end.
func (a *App) more(s *server, f *folder, g *grid) {
	pos := g.list.Position
	if g.cols == 0 || (pos.First+pos.Count+1)*g.cols < len(f.entries) {
		return
	}
	a.loadNext(s, f)
}

func (a *App) loadNext(s *server, f *folder) {
	if f.next == "" || f.loading || f.err != nil {
		return
	}
	next := f.next
	a.fetch(f, func(ctx context.Context) (*opds.Feed, error) { return s.client.Feed(ctx, next) })
}

func (f *folder) state(i int) reading {
	e := f.entries[i]
	return reading{e.Stream != "", e.Page, e.Finished}
}

func (a *App) openEntry(s *server, f *folder, i int) {
	e := f.entries[i]
	switch {
	case e.Feed != "":
		ahead := s.ahead
		s.ahead, s.likely = nil, ""
		a.push(s, &folder{
			title: e.Info.Title, page: s.client.Reference(e.Feed), about: &e, ahead: ahead,
			load: func(ctx context.Context) (*opds.Feed, error) { return s.client.Feed(ctx, e.Feed) },
		})
	case e.Stream != "":
		a.openRemote(s, f, i)
	default:
		a.openOther(s, f, i)
	}
}

func (a *App) openRemote(s *server, f *folder, i int) {
	e := f.entries[i]
	remote := s.client.Open(e)
	b := newOpenBook(a.ctx, remote, func(page int) error {
		f.entries[i].Page, f.entries[i].Finished = page, page == e.Pages-1
		s.saves++
		remote.Save(page)
		if e.Tracks() {
			return nil
		}
		return a.progress.Set(e.ID(), page)
	}, a.host.Invalidate)
	b.mark = func(read bool) { a.markRemote(s, f, read, i) }
	b.known = func() int { return f.entries[i].Page }
	b.entry = func() opds.Entry { return f.entries[i] }
	b.get = func() { a.toggleDownload(s, f.series(), f.entries[i]) }
	if e.Full != "" {
		a.completeEntry(s, f, i, func(e opds.Entry) { remote.Describe(e.Info) })
	}
	if b.series = e.ID(); f.comics && f.page != "" {
		b.series = s.Name + ": " + f.page
	}
	b.folder, b.hold = f, func() bool { return f.refreshing }
	if f.comics { // Else it is a mix, without a next one.
		b.shelf = &shelf{
			at:       i,
			len:      func() int { return len(f.entries) },
			name:     func(i int) string { return f.entries[i].Info.Title },
			cover:    func(i int, box image.Point) *pix.Image { return a.serverCover(s, f.entries[i], box) },
			pages:    func(i int) int { return f.entries[i].Pages },
			readable: func(i int) bool { return f.entries[i].Stream != "" },
			open: func(i int) bool {
				a.openRemote(s, f, i)
				return true
			},
		}
		if i+2 >= len(f.entries) {
			a.loadNext(s, f) // The next one may be in the next part.
		}
	}
	b.preview = func(box image.Point) *pix.Image { return a.serverCover(s, e, box) }
	if f.single {
		b.parent, b.summary = f.title, f.about.Info.Summary
	}
	f.grid.sel(i)
	f.detail.grid.sel(i)
	a.showBook(b, e.Page)
	if a.source >= 0 && len(s.folders) > 0 && s.folders[len(s.folders)-1] == f {
		a.refresh(s)
	}
}

// markRemote marks comics of a folder as read or unread, on the server if that
// keeps the progress. It offers to undo that.
func (a *App) markRemote(s *server, f *folder, read bool, which ...int) {
	before := map[string]opds.Entry{}
	what := ""
	for _, i := range which {
		e := f.entries[i]
		if e.Stream == "" || (e.Finished == read && (read || e.Page < 0)) {
			continue
		}
		before[e.ID()], what = e, e.Info.Title
		page := -1
		if read {
			page = e.Pages - 1
		}
		a.setRemote(s, &f.entries[i], page)
	}
	if len(before) == 0 {
		return
	}
	a.offer(markedText(len(before), what, read), "Undo", func() {
		for i := range f.entries {
			if old, ok := before[f.entries[i].ID()]; ok {
				a.setRemote(s, &f.entries[i], old.Page)
			}
		}
		a.updatePlace()
	})
	a.updatePlace()
	a.host.Invalidate()
}

// setRemote sets the page last read of a comic, or -1 for none.
func (a *App) setRemote(s *server, e *opds.Entry, page int) {
	s.saves++
	e.Page, e.Finished = page, page == e.Pages-1
	if e.Tracks() {
		b := s.client.Open(*e)
		defer b.Close()
		b.Save(max(page, 0)) // For Kavita, the first page means unread.
		return
	}
	if page >= 0 {
		a.progressSaved(a.progress.Set(e.ID(), page))
	} else {
		a.progressSaved(a.progress.Clear(e.ID()))
	}
}

func (a *App) layoutServer(gtx layout.Context) {
	s := a.servers[a.source]
	a.connect(s)
	var f *folder
	if n := len(s.folders); n > 0 {
		f = s.folders[n-1]
	}
	if !gtx.Focused(&a.search) {
		for {
			action, ok := a.in.next(gtx, keys.Refresh, keys.Pin, keys.Download)
			if !ok {
				break
			}
			if action == keys.Refresh {
				a.reload(s, f)
				continue
			}
			if action == keys.Download {
				a.downloadSelected(s, f)
				if a.view != viewServer || a.source < 0 || a.servers[a.source] != s {
					return
				}
				continue
			}
			if a.togglePin(s, f); a.servers[a.source] != s {
				return // It was this tab.
			}
		}
	}
	// What is known about a series can be shown before its issues arrive.
	if f != nil && f.about != nil && ((f.loaded && f.comics) || (!f.loaded && f.err == nil && f.about.IsSeries())) {
		a.layoutFolderDetail(gtx, s, f)
		return
	}

	search := ""
	if f != nil {
		if search = f.search; search == "" {
			search = s.folders[0].search
		}
	}
	typing, open := false, false
	if search != "" {
		typing, open = a.searchKeys(gtx)
		for {
			if _, ok := a.search.Update(gtx); !ok {
				break
			}
		}
	}
	if query := strings.TrimSpace(a.search.Text()); open && query != "" {
		a.push(s, &folder{title: "“" + comic.Clean(query) + "”", load: func(ctx context.Context) (*opds.Feed, error) {
			return s.client.Search(ctx, search, query)
		}})
		return
	}

	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			left := a.tabs
			if len(s.folders) > 1 {
				left = func(gtx layout.Context) layout.Dimensions { return a.backAndWay(gtx, s) }
			}
			pin := f != nil && f.page != ""
			if pin {
				a.pin.pinIcon(a.isPinned(s, f))
			}
			return a.libraryHeader(gtx, left, a.folderStatus(f), search != "", typing, pin)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			size := layout.Dimensions{Size: gtx.Constraints.Max}
			switch {
			case s.err != nil:
				return a.failure(gtx, "Cannot open "+s.Name, s.err.Error(), &a.retry)
			case f == nil:
				return a.centered(gtx, "Connecting…")
			case !f.loaded && f.err != nil:
				return a.failure(gtx, "Cannot load this from "+s.Name, f.err.Error(), &a.retry)
			case !f.loaded:
				return a.centered(gtx, "Loading…")
			case len(f.entries) == 0:
				return a.centered(gtx, "Nothing here.")
			}
			g := &f.grid
			h := textDp(gtx, 12) // between the header and the covers
			if s.canResume() {
				if resume := a.layoutResume(gtx, typing, g, a.serverTiles(s)); resume > 0 {
					if a.resumeAll {
						return size
					}
					h = a.gridTitle(gtx, resume, "All of "+f.title)
					if a.view != viewServer || len(s.folders) != 1 {
						return size
					}
				}
				g.noFocus = a.upper
			} else {
				a.upper = false
			}
			defer op.Offset(image.Pt(0, h)).Push(gtx.Ops).Pop()
			gtx.Constraints = layout.Exact(image.Pt(size.Size.X, max(size.Size.Y-h, 0)))
			if f.covers {
				a.zoomCovers(gtx, g, typing)
			}
			opened := g.layout(gtx, a.th, len(f.entries), a.inputIf(!typing && !a.upper), func(gtx layout.Context, i int) cellSpot {
				return a.entryThumb(gtx, s, f, i)
			})
			if f.covers {
				g.zoomArea(gtx)
			}
			if g.edge < 0 && a.resume.cols > 0 && s.canResume() {
				a.upper = true
				a.host.Invalidate()
			}
			a.more(s, f, g)
			a.lookAhead(gtx, s, f)
			if opened >= 0 {
				a.openEntry(s, f, opened)
			}
			return size
		}),
	)
	if a.retry.clicked || a.refreshing.clicked {
		a.retry.clicked, a.refreshing.clicked = false, false
		a.reload(s, f)
		return
	}
	if f != nil && f.page != "" && a.pin.clicked {
		a.pin.clicked = false
		a.togglePin(s, f)
		return
	}
	if len(s.folders) > 1 && a.back.clicked {
		a.back.clicked = false
		a.goBack()
	}
}

func (a *App) folderStatus(f *folder) string {
	switch {
	case f != nil && f.marking != nil:
		return "Loading the whole list…"
	case f != nil && f.server.client.Waiting() > 1:
		return fmt.Sprintf("Telling the server, %d left", f.server.client.Waiting())
	case f == nil || !f.loaded:
		return ""
	case f.loading:
		return "Loading more…"
	case f.err != nil:
		return "Cannot load the rest"
	case f.next != "":
		return f.count() + " so far"
	}
	return f.count()
}

// count says how many there are. What is not a comic may be anything.
func (f *folder) count() string {
	if f.comics {
		return count(len(f.entries), "issue")
	}
	return count(len(f.entries), "item")
}

func (a *App) entryThumb(gtx layout.Context, s *server, f *folder, i int) cellSpot {
	e := f.entries[i]
	sub := ""
	switch {
	case e.Stream != "":
		sub = readStatus(f.state(i), e.Pages)
	case e.Feed == "" && e.Downloads():
		sub = "Only as a download"
	case e.Feed == "":
		sub = "Cannot be streamed"
	}
	if status := a.downloadStatus(e); status != "" {
		sub = status
	}
	if f.grid.tiles {
		if sub == "" {
			sub, _, _ = strings.Cut(e.Info.Summary, "\n")
		}
		return a.tile(gtx, e.Info.Title, sub)
	}
	part, downloading := a.downloadPart(e)
	if !downloading {
		part = f.state(i).part(e.Pages)
	}
	var img *pix.Image
	var err error
	if e.Thumb != "" {
		img, err = a.cache.Get(pix.Key{Book: e.Thumb, Use: pix.Thumb}, thumbBox(gtx), coverFrom(s, e.Thumb))
	}
	if img == nil && (err != nil || e.Thumb == "") {
		return a.nameplate(gtx, e.Info.Title, sub, part)
	}
	at := a.thumbnail(gtx, img, err, e.Info.Title, sub)
	drawPart(gtx, at.cover, part)
	if a.localCopy(e) != "" {
		drawDownloaded(gtx, at.cover)
	}
	return at
}

// nameplate is a thumbnail with a title where the cover would be, for what has
// none. Kavita's libraries, for example, usually have no cover.
func (a *App) nameplate(gtx layout.Context, title, sub string, part float32) cellSpot {
	at := a.thumbnail(gtx, nil, nil, "", sub)
	drawPart(gtx, at.cover, part)
	within(gtx, at.cover.Inset(gtx.Dp(12)), func(gtx layout.Context) {
		layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(a.th, 16, title)
			l.Alignment, l.MaxLines, l.Font.Weight, l.Color = text.Middle, 5, font.SemiBold, colTitle
			return l.Layout(gtx)
		})
	})
	return at
}

func coverFrom(s *server, address string) pix.Fetch {
	return func(ctx context.Context) ([]byte, error) { return s.client.Cover(ctx, address) }
}

// tile fills a grid cell with a title, for entries without a cover. It returns where
// that is.
func (a *App) tile(gtx layout.Context, title, sub string) cellSpot {
	size := gtx.Constraints.Max
	area := image.Rect(gtx.Dp(gap), gtx.Dp(8), size.X-gtx.Dp(gap), size.Y-gtx.Dp(8))
	if area.Empty() {
		return cellSpot{}
	}
	fillShape(gtx, corners(gtx, area, coverRadius).Op(gtx.Ops), colPanel)
	inner := area.Inset(gtx.Dp(12))
	within(gtx, inner, func(gtx layout.Context) {
		macro := op.Record(gtx.Ops)
		dims := a.captions(gtx, title, sub, 2)
		call := macro.Stop()
		defer op.Offset(image.Pt(0, max((inner.Dy()-dims.Size.Y)/2, 0))).Push(gtx.Ops).Pop()
		call.Add(gtx.Ops)
	})
	return cellSpot{area, area}
}

// layoutFolderDetail shows a series, or another list of comics, like a local
// series.
func (a *App) layoutFolderDetail(gtx layout.Context, s *server, f *folder) {
	next, started, read := nextUnread(len(f.entries), f.state)
	info := f.about.Info
	t := detailText{title: info.Title, lines: info.Details(), summary: info.Summary, status: a.folderStatus(f), what: "Issues"}
	if f.loaded && t.status == f.count() {
		t.status = issueCount(read, len(f.entries))
	}
	if !f.loaded {
		t.status, t.action = "Loading…", "Read" // Else the text would jump.
	} else if next >= 0 {
		t.action = readAction(started, read == len(f.entries))
	}
	if f.loaded && next >= 0 {
		a.markAll.label = markLabel("all ", read == len(f.entries))
		t.buttons = []*button{&a.markAll}
	}
	if a.getAll.label = a.downloadAllLabel(f); f.loaded && a.getAll.label != "" {
		t.buttons = append(t.buttons, &a.getAll)
	}
	if f.hasFacets() {
		t.right = []*button{&a.facets}
	}
	a.markAll.clicked, a.getAll.clicked, a.facets.clicked = false, false, false
	marking, reading, getting := false, false, false
	for f.loaded {
		action, ok := a.in.next(gtx, keys.Mark, keys.MarkAll, keys.Continue, keys.DownloadAll)
		if !ok {
			break
		}
		if action == keys.Continue {
			reading = true
			continue
		}
		if action == keys.DownloadAll {
			getting = true
			continue
		}
		if action == keys.MarkAll {
			marking = next >= 0
			continue
		}
		if !byKeys {
			byKeys = true // First show which one it would be.
			continue
		}
		if i := f.detail.grid.selected; i < len(f.entries) {
			a.markRemote(s, f, !f.entries[i].Finished, i)
		}
	}
	open := a.layoutDetail(gtx, &f.detail, t, func(box image.Point) (*pix.Image, error) {
		// Like that of a local series, the cover is the first page of the first
		// issue, exactly as on that issue's own page. The server's covers are
		// small, and often cut to another shape.
		var page *pix.Image
		var err error
		first := slices.IndexFunc(f.entries, func(e opds.Entry) bool { return e.Stream != "" })
		if first >= 0 {
			e := f.entries[first]
			page, err = a.cache.Get(pix.Key{Book: e.ID(), Use: pix.Cover}, box, func(ctx context.Context) ([]byte, error) {
				b := s.client.Open(e)
				defer b.Close()
				return b.Page(ctx, 0, box.X)
			})
		}
		about := *f.about
		if about.Cover == "" && len(f.entries) > 0 {
			about = f.entries[0]
		}
		return sharper(page, a.serverCover(s, about, box)), err
	}, len(f.entries), func(gtx layout.Context, i int) cellSpot { return a.entryThumb(gtx, s, f, i) })
	a.more(s, f, &f.detail.grid)
	if marking || a.markAll.clicked {
		a.markFolder(s, f, read != len(f.entries))
		a.host.Invalidate()
	}
	if getting || a.getAll.clicked {
		a.downloadAll(s, f)
	}
	switch {
	case a.facets.clicked:
		a.facets.clicked = false
		a.openMenu(-1, a.facetMenu)
	case open >= 0:
		a.openEntry(s, f, open)
	case (f.detail.read.clicked || reading) && next >= 0:
		f.detail.grid.sel(next)
		a.openRemote(s, f, next)
		a.readOn()
	case a.back.clicked:
		a.goBack()
	}
}

// serverCover is the server's own cover of an entry. Unlike a page, for which
// Kavita first unpacks the whole comic, that is quick to get. Until it is here,
// the thumbnail that the user clicked has to do.
func (a *App) serverCover(s *server, e opds.Entry, box image.Point) *pix.Image {
	if e.Cover == "" {
		return nil
	}
	if img, _ := a.cache.Get(pix.Key{Book: e.Cover, Use: pix.Cover}, box, coverFrom(s, e.Cover)); img != nil {
		return img
	}
	return a.cache.Peek(pix.Key{Book: e.Thumb, Use: pix.Thumb})
}

// aheadAfter is how long the pointer or selection has to rest on an entry
// before that is fetched ahead.
const aheadAfter = 80 * time.Millisecond

// lookAhead fetches the feed that the user will probably open next. That does
// not change anything on the server.
func (a *App) lookAhead(gtx layout.Context, s *server, f *folder) {
	at := f.grid.selected
	for i := range f.grid.clicks {
		if f.grid.clicks[i].Hovered() {
			at = i
		}
	}
	address := ""
	if at < len(f.entries) {
		address = f.entries[at].Feed
	}
	if address != s.likely {
		s.likely, s.likelySince = address, gtx.Now
	}
	if address == "" || (s.ahead != nil && s.ahead.Address == address) {
		return
	}
	if when := s.likelySince.Add(aheadAfter); gtx.Now.Before(when) {
		gtx.Execute(op.InvalidateCmd{At: when})
		return
	}
	if s.ahead != nil {
		s.ahead.Drop()
	}
	s.ahead = s.client.FetchAhead(a.ctx, address)
}

// sourceKeys switches between the local library and the servers.
func (a *App) sourceKeys(gtx layout.Context) {
	if len(a.allTabs()) == 1 || !a.atTop() || gtx.Focused(&a.search) {
		return
	}
	for {
		action, ok := a.in.next(gtx, keys.NextTab, keys.PreviousTab)
		if !ok {
			return
		}
		tabs, step := a.shownTabs(), 1
		if action == keys.PreviousTab {
			step = len(tabs) - 1
		}
		if len(tabs) > 1 {
			a.show(tabs[(slices.Index(tabs, a.source)+step)%len(tabs)])
		}
	}
}

// tabs shows where to read from, or just a title if there is only one place.
func (a *App) tabs(gtx layout.Context) layout.Dimensions {
	if len(a.allTabs()) == 1 {
		return a.title(gtx, "Library")
	}
	tabs := a.shownTabs()
	if len(tabs) == 1 {
		return a.title(gtx, a.tab(tabs[0]).label)
	}
	room := 0
	for _, i := range tabs {
		a.tab(i).tab = true
		room += a.tab(i).width(gtx, a.th)
	}
	if b := &a.tabList; room > gtx.Constraints.Max.X {
		b.label = a.tab(a.source).label
		dims := b.layout(gtx, a.th)
		if b.clicked {
			b.clicked = false
			a.openMenu(gtx.Dp(12), a.tabMenu)
		}
		return dims
	}
	var row []layout.FlexChild
	for _, i := range tabs {
		b := a.tab(i)
		b.active = i == a.source
		row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, a.th) }))
	}
	dims := layout.Flex{}.Layout(gtx, row...)
	for _, i := range tabs {
		if b := a.tab(i); b.clicked && !b.active {
			a.show(i)
			break
		}
	}
	return dims
}

// tabMenu has the tabs when there is no room for them.
func (a *App) tabMenu() []menuItem {
	var all []menuItem
	for _, i := range a.shownTabs() {
		all = append(all, menuItem{label: a.tab(i).label, active: i == a.source, do: func() { a.show(i) }})
	}
	return all
}

func (a *App) title(gtx layout.Context, s string) layout.Dimensions {
	l := material.Label(a.th, 18, s)
	l.MaxLines, l.Font.Weight, l.Color = 1, font.SemiBold, colTitle
	return layout.Inset{Left: 12, Right: 12}.Layout(gtx, l.Layout)
}

// backAndWay shows where the user is on a server, as far as there is room.
func (a *App) backAndWay(gtx layout.Context, s *server) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.back.layout(gtx, a.th)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			var way []string
			for _, f := range s.folders {
				way = append(way, f.title)
			}
			text := strings.Join(way, " › ")
			for len(way) > 1 && labelWidth(gtx, a.th, 18, text, font.SemiBold)+gtx.Dp(28) > gtx.Constraints.Max.X {
				way = way[1:]
				text = "… › " + strings.Join(way, " › ")
			}
			return a.title(gtx, text)
		}),
	)
}

// closeServers waits a moment for progress that is still being saved.
func (a *App) closeServers() {
	for _, s := range a.servers {
		if s.client != nil {
			// Marking a long series may take the server a while.
			s.client.Close(min(5*time.Second+time.Duration(s.client.Waiting())*2*time.Second, 2*time.Minute))
		}
	}
}
