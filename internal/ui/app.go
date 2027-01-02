// Package ui draws the reader and handles input. It is the only package, apart
// from the image cache, that knows about the Gio toolkit.
package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"log"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/bubbles"
	"cbzread/internal/comic"
	"cbzread/internal/keys"
	"cbzread/internal/opds"
	"cbzread/internal/pix"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

// cacheBytes limits the memory used for decoded images.
const cacheBytes = 384 << 20

type view int

const (
	viewLibrary view = iota // all series
	viewSeries              // one series: details and its issues
	viewServer              // the catalog of a server
	viewComic               // one comic: details and page thumbnails
	viewReader
	viewProblems
)

// Host is what the UI needs from its window. Invalidate must be safe to call
// from any goroutine.
type Host struct {
	Invalidate       func()
	SetTitle         func(string)
	ToggleFullscreen func()
	Quit             func()
	// Choose lets the user pick a comic or a folder. A comic is opened in a new
	// window, and a folder is added to the library.
	Choose    func() (Added, error)
	AddFolder func() (Added, error)

	// The others are about what belongs to the library; see Library. They take the
	// index of a folder or server, where that matters, and say if the program has
	// to start again to show the change. Those that open a window return when that
	// is closed. AddFolder and AddServer may be nil, and then so are all.
	ForgetFolder, KeepFolder                        func(i int) (bool, error)
	AddServer, EditServer, ForgetServer, KeepServer func(i int) (bool, error)
	// PickDownloads lets the user pick the folder for comics from servers. Its index is -1
	// if it is in one of the library's folders already. PickOnce is for the next downloads
	// only. NewDownload makes a file there, where being the index from PickOnce, or 0.
	// They may be nil.
	PickDownloads func() (Added, error)
	PickOnce      func() (Added, error)
	NewDownload   func(where int, series, name string) (*NewFile, error)
	KeepShown     func(i int) (bool, error) // add the folder on screen
	Restart       func(i int) (bool, error) // once this window is closed
	// Schemes are the names of the color schemes that there are, Scheme gets one,
	// and SchemeFile lets the user pick a file with one. That is nil if they
	// changed their mind.
	Schemes    func() ([]string, error)
	Scheme     func(name string) (*theme.Palette, error)
	SchemeFile func() (*theme.Palette, error)
}

// App is the whole user interface. Its methods must be called from one
// goroutine, apart from the background work it starts itself.
type App struct {
	// Blur hides the details of the unread thumbnails on a comic's page.
	Blur bool
	// SharpOnHover shows a blurred thumbnail sharp while the pointer is on it.
	SharpOnHover bool

	host     Host
	th       *material.Theme
	cache    *pix.Cache
	progress *progress.Store
	prefs    prefs
	in       keyInput
	panel    panel
	notice   notice
	popup    menu
	ctx      context.Context
	cancel   context.CancelFunc
	view     view
	now      time.Time // of the current frame
	lib      library

	servers []*server
	source  int // index in servers, or -1 for the local library
	local   button
	pin     button

	previous  button
	next      button
	nextIssue button       // at the end of a comic
	pending   atomic.Int32 // background work of async

	roots []string // it is replaced rather than changed
	// newRoot is a folder that was just added, until its comics are known.
	newRoot    string
	folderPins []*folderPin
	unpinned   map[string]bool // although they may be in config.json
	tools      map[string]*folderTools
	lookAgain  bool // search again after this time; guarded by mu
	// only is whether the program was started to read one comic. There is no way
	// back to a library from that.
	only bool
	exit button

	mu       sync.Mutex // guards inbox, found, version and scanning
	inbox    []func()
	found    []comic.Entry
	version  int // changes with found
	scanning bool

	downloads   downloads
	localIDs    map[string]bool // the fingerprints of the comics in the library
	get, getAll button          // to download
	facets      button

	problems     []problem
	problemList  widget.List
	problemsFrom view
	problemsTab  button
	dismiss      button
	hide         []*button // for each of them

	started    bool // the first scan has finished
	comics     int
	synced     int // the version of found that library has
	library    []comic.Series
	series     int // index in library
	search     widget.Editor
	shown      []int // indexes in library of the series that match the search
	covers     grid
	issues     detail
	resume     grid // the comics to continue with
	upper      bool // the keyboard is in the row of those
	resumeAll  bool // all of them are shown instead of the library
	allTiles   button
	showAll    button
	tabList    button
	clear      gesture.Click // the search
	open       button
	choosing   bool // the picker is open
	menu       button
	retry      button // on a page that could not be shown
	refreshing button
	mark       button // on a comic's page
	markAll    button // on that of a series

	book      *openBook
	from      view // where the comic was opened
	pages     detail
	reader    reader
	saved     int // page last written to progress, or -1
	savedAt   time.Time
	startPage int // where reading began
	place     place
	backTo    button
	// These are above the covers of the library.
	onlyUnread, order button
	problemsKey       bool // the key for the problems was pressed
	back              button
	window            bool // tag for the mouse buttons that work everywhere
	thumbs            button
	shift             button
	full              button
	leave             button   // to the series, at the end of a comic
	find              findFunc // finds speech bubbles, or nil
	finding           bool
}

// New returns the UI and starts looking for comics in roots. If only one comic
// is found, its page is shown straight away, or the comic itself if roots names
// its file rather than a folder.
func New(roots []string, store *progress.Store, host Host) *App {
	th := newTheme()
	a := &App{
		host: host, th: th, progress: store, scanning: true,
		back: button{label: "Back", icon: iconBack, action: keys.Back}, exit: button{label: "Exit", action: keys.Back}, thumbs: button{label: "Thumbnails", icon: iconPages, action: keys.Thumbnails, drop: 4}, shift: button{label: "Shift pairs", action: keys.ShiftPairs, drop: 6},
		backTo: button{solid: true}, leave: button{wide: true, fill: true}, full: button{icon: iconFull, tip: "Full screen", action: keys.Fullscreen, drop: 2}, roots: roots, search: newSearch(),
		source: -1, local: button{label: "Local"}, dismiss: button{label: "Hide all", action: keys.Dismiss},
		previous: button{label: "Previous issue", icon: iconPrevious, action: keys.PreviousIssue, drop: 5}, next: button{label: "Next issue", icon: iconNext, action: keys.NextIssue, drop: 3}, nextIssue: button{primary: true},
		open:     button{icon: iconFolder, tip: "Open a comic, or add a folder", action: keys.Open, drop: 4},
		allTiles: button{plain: true}, showAll: button{label: "Show all series", primary: true}, tabList: button{quiet: true, more: true, tip: "Libraries"}, pin: button{icon: iconPin, action: keys.Pin, drop: 3}, problemsTab: button{action: keys.Problems, drop: 2}, menu: button{icon: iconMenu, tip: "Menu", action: keys.Menu},
		retry: button{label: "Try again", primary: true, action: keys.Refresh}, refreshing: button{icon: iconRefresh, tip: "Look for changes", action: keys.Refresh, drop: 5},
		get: button{fill: true, action: keys.Download}, getAll: button{fill: true, action: keys.DownloadAll}, facets: button{icon: iconFilter, tip: "Filter, order and other lists", drop: 4},
		mark: button{fill: true}, markAll: button{fill: true}, onlyUnread: button{quiet: true}, order: button{quiet: true, more: true},
		resume: grid{tiles: true, low: 112}, lib: newLibrary(), unpinned: map[string]bool{}, tools: map[string]*folderTools{},
	}
	if bubbles.Available {
		a.find = bubbles.Find
	}
	a.Configure(settings.Settings{}, Schemes{}, nil)
	a.ctx, a.cancel = context.WithCancel(context.Background())
	a.cache = pix.NewCache(cacheBytes, host.Invalidate)
	go a.scan(roots)
	return a
}

// Close stops all background work.
func (a *App) Close() {
	a.cancel()
	a.cache.Close()
	a.closeBook()
	a.closeServers()
}

func (a *App) scan(roots []string) {
	comic.Scan(a.ctx, roots, func(e comic.Entry) {
		if e.Err != nil {
			a.scanProblem(e.Err)
		}
		a.mu.Lock()
		a.found = append(a.found, e)
		a.version++
		a.mu.Unlock()
		a.host.Invalidate()
	}, a.scanProblem)
	a.scanned()
}

// rescan looks for comics again. The library stays as it is until that is done.
func (a *App) rescan() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scanning {
		return
	}
	a.scanning = true
	a.problems = slices.DeleteFunc(a.problems, func(p problem) bool { return p.lasting })
	roots := a.roots
	go func() {
		var found []comic.Entry
		comic.Scan(a.ctx, roots, func(e comic.Entry) {
			if e.Err != nil {
				a.scanProblem(e.Err)
			}
			found = append(found, e)
		}, a.scanProblem)
		a.mu.Lock()
		if a.ctx.Err() == nil {
			a.found = found
			a.version++
		}
		a.mu.Unlock()
		a.scanned()
	}()
}

func (a *App) scanProblem(err error) {
	log.Print(err)
	a.post(func() { a.addProblem(comicProblem(err)) })
}

// syncLibrary takes newly found comics from the scanner.
func (a *App) syncLibrary() (scanning bool) {
	a.mu.Lock()
	found, version, scanning := a.found, a.version, a.scanning
	a.mu.Unlock()
	if version == a.synced {
		return scanning
	}
	a.synced = version
	// Older versions kept progress by path.
	ids := map[string]string{}
	a.localIDs = map[string]bool{}
	for _, e := range found {
		if e.ID != "" {
			a.localIDs[e.ID] = true
		}
		if _, old := a.progress.Get(e.Path); old && e.ID != "" {
			ids[e.Path] = e.ID
		}
	}
	if len(ids) > 0 {
		a.progressSaved(a.progress.Rename(ids))
	}
	// Series can move as more are found, so keep the user's place by name.
	type place struct{ root, name string }
	at := func(i int) place { return place{a.library[i].Root, a.library[i].Name} }
	open, selected := place{}, place{}
	if a.series < len(a.library) {
		open = at(a.series)
	}
	if a.covers.touched && a.covers.selected < len(a.shown) {
		selected = at(a.shown[a.covers.selected])
	}
	a.comics = len(found)
	a.library = comic.GroupSeries(found)
	a.shown = a.arrange()
	gone := open != place{}
	for i := range a.library {
		if at(i) == open {
			a.series, gone = i, false
		}
	}
	a.covers.selected = max(slices.IndexFunc(a.shown, func(i int) bool { return at(i) == selected }), 0)
	if gone {
		// Its comics may have been moved or deleted since.
		a.series = 0
		if a.view == viewSeries {
			a.view = viewLibrary
		}
		if a.from == viewSeries {
			a.from = viewLibrary
		}
	}
	return scanning
}

// Layout handles input and draws one frame.
func (a *App) Layout(gtx layout.Context) {
	frames++
	a.runPosted()
	tipKeys, a.now = a.in.keys, gtx.Now
	gtx.Metric.PxPerSp *= textScale(a.prefs.TextSize)
	scanning := a.syncLibrary()
	if !scanning {
		a.showNew()
	}
	if !scanning && !a.started {
		a.started = true
		if a.comics == 1 && a.view == viewLibrary {
			a.openSeries(0)
			if a.view == viewComic && len(a.roots) == 1 && isFile(a.roots[0]) {
				a.readOn()
				a.only = true
			}
		}
	}
	// Everything is inside this area, so it sees all presses without keeping
	// them from anything else.
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &a.window)
	a.mouseBack(gtx)
	defer a.layoutNotice(gtx) // Above all else.
	if a.panel.kind != noPanel {
		// The panel is drawn last, and gets all input.
		defer a.layoutPanel(gtx)
		gtx = gtx.Disabled()
	} else if a.popup.items != nil {
		defer a.layoutMenu(gtx)
		gtx = gtx.Disabled()
	}
	paint.Fill(gtx.Ops, colBg)
	if a.lib.Wrong != "" {
		a.layoutWrong(gtx)
		return
	}
	a.globalKeys(gtx)
	a.sourceKeys(gtx)
	switch a.view {
	case viewLibrary:
		a.layoutLibrary(gtx, scanning)
	case viewSeries:
		a.layoutSeries(gtx)
	case viewServer:
		a.layoutServer(gtx)
	case viewProblems:
		a.layoutProblems(gtx)
	case viewComic:
		a.layoutComic(gtx)
	case viewReader:
		a.layoutReader(gtx)
		a.saveProgress(gtx.Now, false)
	}
	if a.menu.clicked { // It is on every page.
		a.menu.clicked = false
		a.openMenu(-1, a.mainMenu)
	}
	a.cache.EndFrame()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// mouseBack goes back with the mouse's back button. At the top it does nothing:
// unlike Q, it is easily pressed once too often to quit with.
func (a *App) mouseBack(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &a.window, Kinds: pointer.Press})
		if !ok {
			return
		}
		if e, ok := ev.(pointer.Event); ok && e.Buttons == pointer.ButtonQuaternary {
			if a.popup.items != nil {
				a.closeMenu()
			} else if a.panel.kind != noPanel {
				a.closePanel()
			} else if !a.atStart() {
				a.goBack()
			}
		}
	}
}

// inputIf returns the keyboard's input, or nil if that is for something else.
func (a *App) inputIf(on bool) *keyInput {
	if on {
		return &a.in
	}
	return nil
}

func (a *App) globalKeys(gtx layout.Context) {
	typing := gtx.Focused(&a.search)
	for {
		if _, _, ok := pressed(gtx, key.Filter{Name: key.NameEscape}); !ok {
			break
		}
		if a.atStart() || typing {
			gtx.Execute(key.FocusCmd{})
			a.clearSearch()
			continue
		}
		a.goBack()
	}
	for {
		action, ok := a.in.whileTyping(gtx, keys.Quit, keys.Fullscreen)
		if !ok && !typing {
			action, ok = a.in.next(gtx, keys.Quit, keys.Fullscreen, keys.Help, keys.Menu, keys.Settings, keys.Back)
		}
		if !ok {
			return
		}
		switch action {
		case keys.Quit:
			a.host.Quit()
		case keys.Fullscreen:
			a.host.ToggleFullscreen()
		case keys.Help:
			a.openPanel(helpPanel)
		case keys.Settings:
			a.openPanel(settingsPanel)
		case keys.Menu:
			a.openMenu(-1, a.mainMenu)
			a.popup.move(a.mainMenu(), 1)
		case keys.Back:
			if a.atStart() {
				// Backspace is easily pressed once too often.
				if a.in.last.Name != key.NameDeleteBackward {
					a.host.Quit()
				}
			} else {
				a.goBack()
			}
		}
	}
}

func (a *App) goBack() {
	switch a.view {
	case viewReader:
		if open := a.reader.guide.open(); a.reader.guide.on {
			a.reader.guide.stop()
			if open {
				break
			}
		}
		a.saveProgress(time.Time{}, true)
		a.pages.grid.sel(a.reader.page)
		a.view = viewComic
	case viewLibrary:
		a.resumeAll, a.upper = false, false
	case viewServer:
		if s := a.servers[a.source]; a.resumeAll {
			a.resumeAll, a.upper = false, false
		} else if !a.atTop() {
			a.pop(s)
		}
	case viewComic:
		a.closeBook()
		a.view = a.from
		a.host.SetTitle("cbzread")
		if a.view == viewServer {
			s := a.servers[a.source]
			if n := len(s.folders); n > 1 && s.folders[n-1].single {
				a.pop(s) // That page has nothing more to show.
			} else {
				a.refresh(s)
			}
		} else if a.view == viewLibrary {
			a.filter()
		}
	case viewSeries:
		a.view = viewLibrary
		a.filter() // What was read can change the order.
	case viewProblems:
		a.view = a.problemsFrom
	}
	a.host.Invalidate()
}

func thumbKey(path string) pix.Key { return pix.Key{Book: path, Use: pix.Thumb} }

// openSeries shows the page of a series, or that of the comic if there is only one.
func (a *App) openSeries(i int) {
	a.series = i
	a.issues = newDetail(0)
	if len(a.library[i].Issues) == 1 {
		a.openComic(a.library[i], 0)
		return
	}
	if next, _, _ := nextUnread(len(a.library[i].Issues), a.stateOf(a.library[i])); next >= 0 {
		a.issues.grid.sel(next)
	}
	a.view = viewSeries
}

// openComic shows the page of a comic in a series. It reports whether that
// worked.
func (a *App) openComic(s comic.Series, i int) bool {
	e := s.Issues[i]
	defer a.host.Invalidate()
	f, err := comic.Open(e.Path)
	if err != nil {
		log.Print(err)
		p := comicProblem(err)
		a.addProblem(p)
		a.notify(p.text)
		return false
	}
	page := a.readState(e).page
	b := newOpenBook(a.ctx, f, func(page int) error {
		return a.progress.Set(e.ID, page)
	}, a.host.Invalidate)
	b.mark = func(read bool) { a.markLocal(read, e) }
	b.known = func() int { return a.readState(e).page }
	b.series = localTab + ": " + s.Name
	b.shelf = &shelf{
		at:       i,
		len:      func() int { return len(s.Issues) },
		name:     func(i int) string { return s.Issues[i].Info.IssueName() },
		cover:    func(i int, box image.Point) *pix.Image { return a.smallCover(s.Issues[i].Path, box) },
		pages:    func(i int) int { return s.Issues[i].Pages },
		readable: func(i int) bool { return s.Issues[i].Err == nil },
		open:     func(i int) bool { return a.openComic(s, i) },
	}
	b.preview = func(image.Point) *pix.Image { return a.cache.Peek(thumbKey(e.Path)) }
	if all := a.besides(e); all != nil && len(s.Issues) == 1 {
		b.shelf = all
	}
	a.issues.grid.sel(i)
	a.showBook(b, page)
	return true
}

// showBook shows a comic's page. The page last read is -1 if there is none.
func (a *App) showBook(b *openBook, page int) {
	a.closeBook()
	a.book = b
	if a.view != viewReader { // Else this is the next comic of the same list.
		a.from = a.view
	}
	a.pages = newDetail(44) // Only a page number below each thumbnail.
	a.reader = newReader()
	a.useOwn()
	a.saved = -1
	if page >= 0 {
		a.saved = min(page, b.PageCount()-1)
		a.pages.grid.sel(a.resumePage())
	}
	a.view = viewComic
	a.host.SetTitle(b.Info().Name() + " – cbzread")
	a.host.Invalidate()
}

// resumePage is where reading continues. A finished comic starts again.
func (a *App) resumePage() int {
	if a.saved < 0 || a.finished() {
		return 0
	}
	return a.saved
}

func (a *App) closeBook() {
	if a.book != nil {
		a.saveProgress(time.Time{}, true)
		a.book.close()
		a.book = nil
	}
}

// smallCover is the cover of a local comic.
func (a *App) smallCover(path string, box image.Point) *pix.Image {
	img, _ := a.cache.Get(pix.Key{Book: path, Use: pix.Small}, box, coverFetch(path))
	return img
}

func coverFetch(path string) pix.Fetch {
	return func(ctx context.Context) ([]byte, error) {
		f, err := comic.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return f.Page(ctx, 0, 0)
	}
}

// openBook is the comic being read, with the page dimensions known so far.
type openBook struct {
	comic.Book
	cancel  context.CancelFunc
	save    func(page int) error // remembers the page last read
	shelf   *shelf               // nil if there is none
	mark    func(read bool)      // as read or unread
	folder  *folder              // of a server, or nil
	get     func()               // download it, or stop that; nil for a local one
	entry   func() opds.Entry    // what the server says about it; nil for a local one
	series  string               // what it belongs to; see SeriesView
	parent  string               // the series of which it is the only one, or empty
	summary string               // of that
	hold    func() bool          // whether to wait with saving; it may be nil
	known   func() int           // the page last read, or -1
	// preview shows a cover until the first page has loaded. It may be nil.
	preview func(box image.Point) *pix.Image

	ctx     context.Context            // until it is closed
	bubbles map[pagePart][]bubbles.Box // as far as they are known

	mu    sync.Mutex
	sizes []image.Point
}

func newOpenBook(ctx context.Context, f comic.Book, save func(int) error, invalidate func()) *openBook {
	ctx, cancel := context.WithCancel(ctx)
	b := &openBook{Book: f, ctx: ctx, cancel: cancel, save: save, sizes: make([]image.Point, f.PageCount()), bubbles: map[pagePart][]bubbles.Box{}}
	local, ok := f.(*comic.File)
	if !ok {
		return b // It would mean fetching every page.
	}
	// Knowing the dimensions early keeps webtoon scrolling from jumping when
	// pages load.
	go func() {
		for i := range b.sizes {
			if ctx.Err() != nil {
				return
			}
			data, err := local.PageHeader(i)
			if err != nil {
				continue
			}
			if size, err := pix.Size(data); err == nil {
				b.setSize(i, size)
			}
		}
		invalidate()
	}()
	return b
}

func (b *openBook) setSize(i int, size image.Point) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sizes[i] = size
}

func (b *openBook) size(i int) (image.Point, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sizes[i], b.sizes[i] != image.Point{}
}

// fetch gets page i. More pixels than width are of no use.
func (b *openBook) fetch(i, width int) pix.Fetch {
	return func(ctx context.Context) ([]byte, error) { return b.Page(ctx, i, width) }
}

func (b *openBook) close() {
	b.cancel()
	b.Close()
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func fillRect(gtx layout.Context, r image.Rectangle, c color.NRGBA) {
	fillShape(gtx, clip.Rect(r).Op(), c)
}

func fillShape(gtx layout.Context, s clip.Op, c color.NRGBA) {
	paint.FillShape(gtx.Ops, c, s)
}
