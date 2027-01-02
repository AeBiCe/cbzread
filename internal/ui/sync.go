package ui

import (
	"context"
	"image"
	"log"
	"slices"
	"time"

	"cbzread/internal/opds"
	"cbzread/internal/pix"
)

// What is read on another device changes the progress on the server. So that
// cbzread neither shows nor saves something older, it asks the server again when
// the user comes back to the window, a tab or a series, or opens a comic.

// fresh is how long the progress from the server is taken to be right.
var fresh = 15 * time.Second

// Focused is called when the user comes back to the window.
func (a *App) Focused() {
	a.post(func() {
		if a.source < 0 || a.view == viewLibrary {
			return
		}
		a.refresh(a.servers[a.source])
	})
}

// refresh updates what is known about the open folder of a server, and the
// comics to continue with.
func (a *App) refresh(s *server) {
	if len(s.folders) == 0 {
		return
	}
	s.outdated = s.outdated || time.Since(s.resumeAt) > fresh
	f := s.folders[len(s.folders)-1]
	if !f.comics || !f.loaded || f.loading || f.refreshing || time.Since(f.fetched) < fresh || s.client.Waiting() > 0 {
		return
	}
	f.refreshing = true
	saves, count, ctx := s.saves, len(f.entries), f.ctx
	a.async(func() func() {
		at := time.Now()
		var all []opds.Entry
		feed, err := f.load(ctx)
		for err == nil {
			all = append(all, feed.Entries...)
			if feed.Next == "" || len(feed.Entries) == 0 || len(all) >= count {
				break
			}
			feed, err = s.client.Feed(ctx, feed.Next)
		}
		return func() {
			f.refreshing = false
			switch {
			case ctx.Err() != nil || f.loading:
			case err != nil:
				log.Print(err)
			case s.saves != saves || s.client.Waiting() > 0:
				// What was read here since is newer.
			default:
				f.fetched = at
				a.addLocal(all)
				a.replace(f, all, feed.Next)
			}
		}
	})
}

// replace updates the entries of a folder.
func (a *App) replace(f *folder, all []opds.Entry, next string) {
	id := func(e opds.Entry) string { return e.Feed + " " + e.Stream }
	if a.book == nil || a.book.folder != f {
		selected := ""
		if i := f.detail.grid.selected; i < len(f.entries) {
			selected = id(f.entries[i])
		}
		f.entries, f.next = all, next
		f.detail.grid.selected = max(slices.IndexFunc(all, func(e opds.Entry) bool { return id(e) == selected }), 0)
		return
	}
	// The open comic refers to the entries by number, so they have to stay.
	for i := range f.entries {
		old := &f.entries[i]
		at := slices.IndexFunc(all, func(e opds.Entry) bool { return id(e) == id(*old) })
		if at < 0 || old.Stream == "" {
			continue
		}
		old.Page, old.Finished = all[at].Page, all[at].Finished
		if old.ID() == a.book.ID() && old.Page != a.saved {
			a.continueAt(old.Page)
		}
	}
}

// continueAt takes over the page that was reached on another device, unless the
// user has already gone on from the one known here.
func (a *App) continueAt(page int) {
	switch {
	case a.view == viewComic:
		a.saved = page
		a.pages.grid.sel(a.resumePage())
	case a.view == viewReader && a.place.looking && !a.place.again:
		a.saved = page
		if !a.finished() {
			a.place.back = page
		}
	case a.view == viewReader && a.reader.page == a.startPage:
		a.saved = page
		a.startReading(a.resumePage())
	}
}

// addLocal adds the progress that is kept on this computer, for servers that do
// not keep it themselves.
func (a *App) addLocal(entries []opds.Entry) {
	for i := range entries {
		e := &entries[i]
		if e.Stream == "" || e.Tracks() {
			continue
		}
		if page, ok := a.progress.Page(e.ID()); ok && page > e.Page {
			e.Page = min(page, e.Pages-1)
			e.Finished = e.Page == e.Pages-1
		}
	}
}

// maxResume limits how many comics to continue with are shown.
const maxResume = 12

// serverTiles returns what the server says the user is in the middle of. It asks
// the server again if that may have changed.
func (a *App) serverTiles(s *server) []resumeTile {
	root := s.folders[0]
	if s.resume == nil {
		s.resume, s.outdated = &folder{server: s}, true
	}
	if (s.outdated || s.resumeSaves != s.saves) && !s.resuming && root.loaded && s.client.Waiting() == 0 {
		if !s.pinned() {
			s.lists = unfinishedLists(root.entries)
		}
		a.fetchUnfinished(s)
	}
	var tiles []resumeTile
	for _, e := range s.resume.entries {
		tiles = append(tiles, resumeTile{
			name: e.Info.Title, sub: "Continue",
			cover: func(box image.Point) *pix.Image {
				if e.Thumb == "" {
					return nil
				}
				img, _ := a.cache.Get(pix.Key{Book: e.Thumb, Use: pix.Small}, box, coverFrom(s, e.Thumb))
				return img
			},
			open: func() { a.continueEntry(s, e) },
		})
		if e.Stream != "" {
			tiles[len(tiles)-1].sub = readStatus(reading{true, e.Page, e.Finished}, e.Pages)
			tiles[len(tiles)-1].part = reading{true, e.Page, e.Finished}.part(e.Pages)
		}
	}
	return tiles
}

// unfinishedLists finds the lists of what the user is in the middle of among the
// entries of a server's first page. It never returns nil.
func unfinishedLists(entries []opds.Entry) []string {
	addresses := []string{}
	for _, e := range entries {
		if e.IsUnfinished() && len(addresses) < 3 {
			addresses = append(addresses, e.Feed)
		}
	}
	return addresses
}

func (a *App) fetchUnfinished(s *server) {
	s.outdated, s.resumeSaves, s.resumeAt = false, s.saves, time.Now()
	addresses := s.lists
	if addresses != nil && len(addresses) == 0 {
		return
	}
	s.resuming = true
	a.async(func() func() {
		if addresses == nil { // A pin was opened before the server's first page.
			first, err := s.client.Feed(a.ctx, s.client.Root())
			if err != nil {
				log.Print(err)
				return func() { s.resuming = false }
			}
			addresses = unfinishedLists(first.Entries)
		}
		var all []opds.Entry
		ok := false
		for _, address := range addresses {
			feed, err := s.client.Feed(a.ctx, address)
			if err != nil {
				log.Print(err)
				continue
			}
			ok = true
			for _, e := range feed.Entries {
				if (e.Feed != "" || e.Stream != "") && !e.Finished && len(all) < maxResume {
					all = append(all, e)
				}
			}
		}
		return func() {
			s.resuming, s.lists = false, addresses
			if ok {
				s.resume = &folder{entries: all, server: s}
			}
		}
	})
}

// continueEntry goes on reading a comic, or the next one of a series.
func (a *App) continueEntry(s *server, e opds.Entry) {
	if e.Stream != "" {
		i := slices.IndexFunc(s.resume.entries, func(o opds.Entry) bool { return o.Stream == e.Stream })
		a.openRemote(s, s.resume, i)
		a.readOn()
		return
	}
	f := &folder{title: e.Info.Title, page: s.client.Reference(e.Feed), about: &e, load: func(ctx context.Context) (*opds.Feed, error) {
		return s.client.Feed(ctx, e.Feed)
	}}
	f.then = func() {
		if a.view != viewServer || a.servers[a.source] != s || s.folders[len(s.folders)-1] != f {
			f.then = nil // The user has gone somewhere else.
			return
		}
		next, _, read := nextUnread(len(f.entries), f.state)
		if read == len(f.entries) && f.next != "" {
			a.loadNext(s, f)
			return
		}
		if f.then = nil; f.comics && next >= 0 {
			a.openRemote(s, f, next)
			a.readOn()
		}
	}
	a.push(s, f)
}

// markFolder marks all comics of a folder as read or unread. The server sends
// long lists in parts, so the rest may have to be fetched first.
func (a *App) markFolder(s *server, f *folder, read bool) {
	if f.next != "" || f.loading {
		f.marking = &read
		a.loadNext(s, f)
		return
	}
	f.marking = nil
	all := make([]int, len(f.entries))
	for i := range all {
		all[i] = i
	}
	a.markRemote(s, f, read, all...)
}
