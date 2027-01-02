package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/layout"

	"cbzread/internal/comic"
	"cbzread/internal/opds"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// NewFile is an empty file for a comic that is being downloaded. Either Keep or Drop
// has to be called in the end. Keep returns the path that it has from then on.
type NewFile struct {
	*os.File
	Keep func() (string, error)
	Drop func()
}

// job is a comic that is to be downloaded.
type job struct {
	server     *server
	entry      opds.Entry
	series     string // the folder to put it in; it may be empty
	to         Added  // and where that is; the index is for NewDownload
	ctx        context.Context
	cancel     context.CancelFunc
	done, size atomic.Int64 // in bytes; the size is 0 if it is not known
}

// downloads is what is being downloaded, one after the other, and what was before.
type downloads struct {
	queue []*job            // the first one is under way
	files map[string]string // the fingerprints of local comics, by the IDs of entries

	kept, failed, all int    // of those since the queue was empty
	last              string // the path of the last one
	folder            string // where that was saved
	shown             bool   // it is in the library
}

// maxDownloaded limits how many downloads are remembered.
const maxDownloaded = 5000

var errNoComic = errors.New("the server did not send a comic that cbzread can read")

// downloadFolder is where downloads go, or "" if the user has to pick a folder first.
func (a *App) downloadFolder() string {
	l := &a.lib
	if l.FixedDownloads {
		return l.Downloads
	}
	for i, f := range l.Folders {
		if l.Downloads != "" && !l.gone[i] && (l.Downloads == f || strings.HasPrefix(l.Downloads, strings.TrimSuffix(f, "/")+"/")) {
			return l.Downloads
		}
	}
	return ""
}

// pickDownloads lets the user pick that folder, and then calls done.
func (a *App) pickDownloads(done func()) {
	a.pickFolder(a.host.PickDownloads, func(c Added) {
		a.lib.Downloads = c.Folder
		if c.Index >= 0 {
			a.addRoot(c)
			a.look(c.Folder)
		}
		done()
	})
}

// pickFolder opens a window to pick a folder, and calls done if the user did.
func (a *App) pickFolder(pick func() (Added, error), done func(Added)) {
	if a.choosing || pick == nil {
		return
	}
	a.choosing = true
	a.async(func() func() {
		c, err := pick()
		return func() {
			a.choosing = false
			if err != nil {
				log.Print(err)
				a.notify(sentence(err.Error()))
			} else if c.Folder != "" {
				done(c)
			}
		}
	})
	a.host.Invalidate()
}

// download puts comics in the queue, apart from those that are there or on this
// computer already.
func (a *App) download(s *server, series string, es ...opds.Entry) {
	if a.host.NewDownload == nil {
		return
	}
	es = slices.DeleteFunc(slices.Clone(es), func(e opds.Entry) bool { return !a.wanted(e) })
	if len(es) == 0 {
		return
	}
	if a.askDownloads() && a.host.PickOnce != nil {
		a.pickFolder(a.host.PickOnce, func(c Added) { a.queueDownloads(s, series, c, es) })
		return
	}
	if a.downloadFolder() == "" {
		// The first one that the user picks is for the next times as well.
		a.pickDownloads(func() { a.queueDownloads(s, series, Added{Folder: a.downloadFolder()}, es) })
		return
	}
	a.queueDownloads(s, series, Added{Folder: a.downloadFolder()}, es)
}

func (a *App) askDownloads() bool { return a.prefs.AskDownloads != nil && *a.prefs.AskDownloads }

func (a *App) setAskDownloads(on bool) {
	a.choose(func(s *settings.Settings) { s.AskDownloads = &on })
}

// queueDownloads puts them in the queue, to be saved in the given folder.
func (a *App) queueDownloads(s *server, series string, to Added, es []opds.Entry) {
	d := &a.downloads
	idle := len(d.queue) == 0
	if idle {
		d.kept, d.failed, d.all = 0, 0, 0
	}
	for _, e := range es {
		j := &job{server: s, entry: e, series: series, to: to}
		j.ctx, j.cancel = context.WithCancel(a.ctx)
		j.size.Store(e.File.Size)
		d.queue = append(d.queue, j)
	}
	if d.all += len(es); idle {
		a.nextDownload()
	}
	a.host.Invalidate()
}

// wanted reports whether a comic can be downloaded and was not yet.
func (a *App) wanted(e opds.Entry) bool {
	return e.Downloads() && a.jobOf(e) == nil && a.localCopy(e) == ""
}

func (a *App) jobOf(e opds.Entry) *job {
	if len(a.downloads.queue) == 0 || !e.Downloads() {
		return nil
	}
	id := e.ID()
	if i := slices.IndexFunc(a.downloads.queue, func(j *job) bool { return j.entry.ID() == id }); i >= 0 {
		return a.downloads.queue[i]
	}
	return nil
}

// localCopy returns the fingerprint of a comic that was downloaded, if it is still in
// the library.
func (a *App) localCopy(e opds.Entry) string {
	if !e.Downloads() {
		return ""
	}
	if a.downloads.files == nil {
		a.downloads.files = map[string]string{}
		for _, d := range a.progress.View().Downloaded {
			a.downloads.files[d.Comic] = d.File
		}
	}
	if id := a.downloads.files[e.ID()]; a.localIDs[id] {
		return id
	}
	return ""
}

func (a *App) nextDownload() {
	if len(a.downloads.queue) == 0 {
		a.downloadsDone()
		return
	}
	j, roots := a.downloads.queue[0], a.roots
	a.async(func() func() {
		id, pages, path, err := a.fetchFile(j)
		var local comic.Entry
		shown := false
		if err == nil {
			local, shown = comic.ScanFile(roots, path)
		}
		return func() {
			a.downloads.queue = slices.DeleteFunc(a.downloads.queue, func(o *job) bool { return o == j })
			stopped := j.ctx.Err() != nil
			j.cancel()
			switch {
			case err == nil:
				a.downloaded(j, id, pages, path)
				if a.downloads.shown = shown; shown {
					a.foundOne(local)
				}
			case stopped:
			default:
				a.downloadFailed(j, err)
			}
			a.nextDownload()
			a.host.Invalidate()
		}
	})
}

// justNumber matches titles that do not say what the comic is.
var justNumber = regexp.MustCompile(`(?i)^(?:(?:issue|chapter|volume|vol\.?|ch\.?|book|part) *)?#?[\d.]*$`)

// downloadName is what to call the file: the name that the comic has on screen, with
// that of its series. What the file is called on the server can be something else
// entirely. That is only better if the title is just a number, of an unknown series.
func downloadName(series, title, sent string) string {
	switch {
	case series != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(series)):
		return series + " - " + title
	case series == "" && sent != "" && justNumber.MatchString(title):
		return sent
	}
	return title
}

// fetchFile runs in the background. It returns what the comic is known by, and its path.
func (a *App) fetchFile(j *job) (id string, pages int, path string, err error) {
	var to *NewFile
	shown := time.Time{}
	err = j.server.client.Download(j.ctx, j.entry, func(name string, size int64) (io.Writer, error) {
		j.size.Store(size)
		if to, err = a.host.NewDownload(j.to.Index, j.series, downloadName(j.series, j.entry.Info.Title, name)); err != nil {
			return nil, err
		}
		return to, nil
	}, func(n int64) {
		j.done.Store(n)
		if now := time.Now(); now.Sub(shown) > 200*time.Millisecond {
			shown = now
			a.host.Invalidate()
		}
	})
	if to == nil {
		return "", 0, "", err
	}
	defer to.Close()
	if err == nil {
		if id, pages, err = comic.Identify(to.File); err != nil {
			log.Print(err)
			err = errNoComic
		}
	}
	if err == nil {
		err = to.Sync()
	}
	if err == nil {
		err = j.ctx.Err()
	}
	if err != nil {
		to.Drop()
		return "", 0, "", err
	}
	path, err = to.Keep()
	return id, pages, path, err
}

// downloaded remembers which local comic it is, and how far the user was.
func (a *App) downloaded(j *job, id string, pages int, path string) {
	a.downloads.kept++
	a.downloads.last, a.downloads.folder = path, j.to.Folder
	comicID := j.entry.ID()
	a.localCopy(j.entry) // This reads the others.
	a.downloads.files[comicID] = id
	a.changeView(func(v *progress.View) {
		all := slices.DeleteFunc(slices.Clone(v.Downloaded), func(d progress.Downloaded) bool { return d.Comic == comicID })
		all = append(all, progress.Downloaded{Comic: comicID, File: id})
		v.Downloaded = all[max(len(all)-maxDownloaded, 0):]
	})
	if _, known := a.progress.Page(id); !known && j.entry.Page >= 0 && pages == j.entry.Pages {
		a.progressSaved(a.progress.Set(id, j.entry.Page))
	}
}

// foundOne adds a comic to the library.
func (a *App) foundOne(e comic.Entry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.found = append(slices.DeleteFunc(slices.Clone(a.found), func(o comic.Entry) bool { return o.Path == e.Path }), e)
	a.version++
	// A search that is under way may have passed its folder already.
	a.lookAgain = a.lookAgain || a.scanning
}

func (a *App) downloadFailed(j *job, err error) {
	log.Printf("%s: download: %v", j.server.Name, err)
	d := &a.downloads
	d.failed++
	a.addProblem(problem{text: "Could not download " + j.entry.Info.Title, detail: sentence(err.Error())})
	if !errors.Is(err, opds.ErrMissing) && !errors.Is(err, errNoComic) {
		// The others would fail as well, for example because the disk is full.
		d.failed += len(d.queue)
		for _, j := range d.queue {
			j.cancel()
		}
		d.queue = nil
	}
}

// downloadsDone says how it went.
func (a *App) downloadsDone() {
	d := &a.downloads
	text := "Downloaded " + count(d.kept, "comic")
	if d.kept == 1 {
		text = "Downloaded " + strings.TrimSuffix(filepath.Base(d.last), filepath.Ext(d.last))
	}
	switch {
	case d.failed > 0:
		if d.kept == 0 {
			text = "Could not download " + map[bool]string{true: "it", false: count(d.failed, "comic")}[d.failed == 1]
		} else {
			text += fmt.Sprintf(", but not %d more", d.failed)
		}
		a.offer(text, "Details", a.showProblems)
	case d.kept < d.all:
		if text = "Stopped downloading"; d.kept > 0 {
			text += fmt.Sprintf(". %d of %d are in %s", d.kept, d.all, d.folder)
		}
		a.notify(text)
	case d.kept == 1 && d.shown:
		path := d.last
		a.offer(text, "Show", func() { a.showLocal(func(e comic.Entry) bool { return e.Path == path }) })
	default:
		a.notify(text + " to " + d.folder)
	}
}

// stopDownloads removes comics from the queue.
func (a *App) stopDownloads(which func(opds.Entry) bool) {
	d := &a.downloads
	for i, j := range d.queue {
		if which(j.entry) {
			j.cancel()
			if i > 0 { // The first one goes when it has noticed.
				d.queue[i] = nil
			}
		}
	}
	d.queue = slices.DeleteFunc(d.queue, func(j *job) bool { return j == nil })
	a.host.Invalidate()
}

// showLocal shows a comic in the local library.
func (a *App) showLocal(is func(comic.Entry) bool) {
	a.syncLibrary()
	for i, s := range a.library {
		n := slices.IndexFunc(s.Issues, is)
		if n < 0 {
			continue
		}
		a.closeBook()
		a.show(-1)
		if a.openSeries(i); a.view == viewSeries {
			a.openComic(s, n)
		}
		return
	}
	a.notify("This window does not show the folder that it is in")
}

// percent is how much of a download is done, in words.
func (j *job) percent() string {
	done, size := j.done.Load(), j.size.Load()
	switch {
	case done == 0:
		return ""
	case size <= 0 || done > size:
		return fmt.Sprintf("%d MB", done>>20)
	}
	return fmt.Sprintf("%d%%", done*100/size)
}

// downloadPart is how much of a comic has been downloaded, for its button. It is 0 if it
// is not being downloaded.
func (a *App) downloadPart(e opds.Entry) float32 {
	j := a.jobOf(e)
	if j == nil {
		return 0
	}
	return max(j.part(), leastPart)
}

// downloadsPart is the same for all that are being downloaded, if some of them are in
// the folder.
func (a *App) downloadsPart(f *folder) float32 {
	d := &a.downloads
	if !slices.ContainsFunc(f.entries, func(e opds.Entry) bool { return a.jobOf(e) != nil }) {
		return 0
	}
	return max((float32(d.kept+d.failed)+d.queue[0].part())/float32(max(d.all, 1)), leastPart)
}

// leastPart shows the bar before there is anything to show in it.
const leastPart = 0.001

func (j *job) part() float32 {
	if size := j.size.Load(); size > 0 {
		return min(float32(j.done.Load())/float32(size), 1)
	}
	return 0
}

// downloadStatus says what is happening with a comic, or nothing.
func (a *App) downloadStatus(e opds.Entry) string {
	j := a.jobOf(e)
	switch {
	case j == nil:
		return ""
	case j != a.downloads.queue[0]:
		return "Waiting to download"
	}
	return strings.TrimSpace("Downloading " + j.percent())
}

// toggleDownload starts to download a comic, or stops it. It shows one that is already
// here.
func (a *App) toggleDownload(s *server, series string, e opds.Entry) {
	id := e.ID()
	switch copied := a.localCopy(e); {
	case a.host.NewDownload == nil:
	case a.jobOf(e) != nil:
		a.stopDownloads(func(o opds.Entry) bool { return o.ID() == id })
	case copied != "":
		a.showLocal(func(e comic.Entry) bool { return e.ID == copied })
	case e.Downloads():
		a.download(s, series, e)
	default:
		a.notify(e.Why())
	}
}

// downloadLabel says what toggleDownload would do, or "" if it can do nothing.
func (a *App) downloadLabel(e opds.Entry) string {
	j := a.jobOf(e)
	switch {
	case a.host.NewDownload == nil || !e.Downloads():
		return ""
	case j != nil:
		return "Stop downloading"
	case a.localCopy(e) != "":
		return "Show download"
	}
	return "Download"
}

// series is the name for a folder with the comics of this one, if they belong together.
func (f *folder) series() string {
	if f.about != nil && f.about.IsSeries() {
		return f.title
	}
	return ""
}

// downloadAllLabel is the same for all comics of a folder.
func (a *App) downloadAllLabel(f *folder) string {
	if a.host.NewDownload == nil {
		return ""
	}
	wanted, queued := 0, 0
	for _, e := range f.entries {
		if a.jobOf(e) != nil {
			queued++
		} else if a.wanted(e) {
			wanted++
		}
	}
	switch {
	case f.getting:
		return "Loading the list…"
	case queued > 0:
		return fmt.Sprintf("Stop downloading (%d left)", queued)
	case wanted > 0 && len(f.entries) > 1:
		return "Download all"
	}
	return ""
}

// downloadAll downloads all comics of a folder, or stops that. The server sends long
// lists in parts, so the rest may have to be fetched first.
func (a *App) downloadAll(s *server, f *folder) {
	queued := map[string]bool{}
	for _, e := range f.entries {
		if a.jobOf(e) != nil {
			queued[e.ID()] = true
		}
	}
	if len(queued) > 0 {
		f.getting = false
		a.stopDownloads(func(e opds.Entry) bool { return queued[e.ID()] })
		return
	}
	if f.next != "" || f.loading {
		f.getting = true
		a.loadNext(s, f)
		return
	}
	f.getting = false
	a.download(s, f.series(), f.entries...)
}

// completeEntry gets what the feed left out about a comic, and then calls done if the
// folder is still as it was.
func (a *App) completeEntry(s *server, f *folder, i int, done func(opds.Entry)) {
	e := f.entries[i]
	ctx := f.ctx
	if ctx == nil {
		ctx = a.ctx
	}
	a.async(func() func() {
		full, err := s.client.Complete(ctx, e)
		return func() {
			if err != nil {
				log.Print(err)
				full.Full = "" // Once is enough.
			}
			if ctx.Err() != nil || i >= len(f.entries) || f.entries[i].Full != e.Full {
				return
			}
			// The user may have read on meanwhile.
			if e.Stream != "" {
				full.Page, full.Finished = f.entries[i].Page, f.entries[i].Finished
			}
			f.entries[i] = full
			done(full)
			a.host.Invalidate()
		}
	})
}

// openOther is for a comic that the server cannot stream.
func (a *App) openOther(s *server, f *folder, i int) {
	e := f.entries[i]
	copied := a.localCopy(e)
	switch {
	case copied != "":
		a.showLocal(func(e comic.Entry) bool { return e.ID == copied })
	case a.jobOf(e) != nil:
		a.notify(a.downloadStatus(e))
	case e.Downloads() && a.host.NewDownload != nil:
		a.offer("The server cannot stream this one, but you can download it", "Download", func() { a.download(s, f.series(), e) })
	case e.Full != "":
		a.completeEntry(s, f, i, func(opds.Entry) { a.openEntry(s, f, i) })
	case e.Downloads():
		a.notify("The server cannot stream this one")
	default:
		a.notify("The server cannot stream this one. " + e.Why())
	}
}

// drawDownloaded marks the cover of a comic that is on this computer too.
func drawDownloaded(gtx layout.Context, cover image.Rectangle) {
	size, in := gtx.Dp(22), gtx.Dp(6)
	r := image.Rectangle{Max: image.Pt(size, size)}.Add(cover.Min.Add(image.Pt(in, in)))
	fillShape(gtx, corners(gtx, r, 11).Op(gtx.Ops), onCover)
	iconDownload(gtx, center(image.Pt(gtx.Dp(14), gtx.Dp(14)), r), rgb(0xfafafa))
}

// hasFacets reports whether there is something in facetMenu.
func (f *folder) hasFacets() bool { return f != nil && len(f.facets)+len(f.lists) > 0 }

// openFolder is the one of a server that is on screen, or nil.
func (a *App) openFolder() *folder {
	if a.view != viewServer || a.source < 0 || len(a.servers[a.source].folders) == 0 {
		return nil
	}
	s := a.servers[a.source]
	return s.folders[len(s.folders)-1]
}

// facetMenu has the other selections and orders that the server offers for the open
// folder, and other lists.
func (a *App) facetMenu() []menuItem {
	f := a.openFolder()
	if f == nil {
		return nil
	}
	s := f.server
	var groups []string
	for _, l := range f.facets {
		if !slices.Contains(groups, l.Group) {
			groups = append(groups, l.Group)
		}
	}
	var all []menuItem
	for _, g := range groups {
		title := g
		if title == "" {
			title = "Show"
		}
		all = append(all, menuItem{label: title})
		for _, l := range f.facets {
			if l.Group != g {
				continue
			}
			label := l.Title
			if l.Count > 0 {
				label += fmt.Sprintf(" (%d)", l.Count)
			}
			all = append(all, menuItem{label: label, active: l.Active, do: func() { a.useFacet(s, f, l) }})
		}
	}
	if len(f.lists) > 0 {
		all = append(all, menuItem{label: "Also on this server"})
	}
	for _, l := range f.lists {
		all = append(all, menuItem{label: l.Title, do: func() {
			about := opds.Entry{Feed: l.Address, Page: -1}
			about.Info.Title = l.Title
			a.push(s, &folder{title: l.Title, page: s.client.Reference(l.Address), about: &about, load: func(ctx context.Context) (*opds.Feed, error) {
				return s.client.Feed(ctx, l.Address)
			}})
		}})
	}
	return all
}

// useFacet shows another selection in place of this one, so that going back leads to
// where the user came from.
func (a *App) useFacet(s *server, f *folder, l opds.Link) {
	if f.page != "" {
		f.page = s.client.Reference(l.Address)
	}
	f.load = func(ctx context.Context) (*opds.Feed, error) { return s.client.Feed(ctx, l.Address) }
	a.reload(s, f)
}

// downloadRows are the settings for downloads.
func (a *App) downloadRows() []settingsRow {
	folder := settingsRow{title: "Default location", note: a.downloadFolder()}
	switch {
	case a.lib.FixedDownloads:
		folder.note += "\nIn config.json, so it can only be changed there"
	case folder.note == "":
		folder.note = "Not chosen yet. The folder that you choose becomes part of your library"
		folder.chips = []chip{{label: "Choose…", do: func() { a.pickDownloads(func() {}) }}}
	default:
		folder.chips = []chip{{label: "Change…", do: func() { a.pickDownloads(func() {}) }}}
	}
	return []settingsRow{
		folder,
		onOff("Ask where to save each download", setNote(a.prefs.config.AskDownloads != nil, "Otherwise they go to the default location"), a.askDownloads(), a.setAskDownloads),
	}
}

// downloadSelected is for the key.
func (a *App) downloadSelected(s *server, f *folder) {
	if f == nil || !f.loaded || a.upper {
		return
	}
	i := f.grid.selected
	if f.about != nil && f.comics {
		i = f.detail.grid.selected
	}
	if !byKeys {
		byKeys = true // First show which one it would be.
		return
	}
	if i < len(f.entries) && f.entries[i].Feed == "" {
		a.toggleDownload(s, f.series(), f.entries[i])
	}
}
