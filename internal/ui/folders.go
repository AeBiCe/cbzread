package ui

import (
	"image"
	"log"
	"path/filepath"
	"slices"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"

	"cbzread/internal/comic"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// Added is a folder that the user picked for the library. Index is where it is
// among the library's folders. It is empty if they changed their mind.
type Added struct {
	Folder string
	Index  int
}

// folderPin is a tab for one of the folders. Its index among the tabs is negative;
// see pinTab.
type folderPin struct {
	settings.Pin
	tab button
}

// pinTab returns the index among the tabs of a pinned folder, and the other way
// round. That of the whole local library is -1, and servers start at 0.
func pinTab(i int) int { return -2 - i }

// allTabs returns the indexes of all tabs, in their order on screen.
func (a *App) allTabs() []int {
	all := []int{-1}
	for i := range a.folderPins {
		all = append(all, pinTab(i))
	}
	for i := range a.servers {
		all = append(all, i)
	}
	return all
}

// pinnedRoot is the folder whose tab is open, or empty if it is another tab.
func (a *App) pinnedRoot() string {
	if i := pinTab(a.source); i >= 0 && i < len(a.folderPins) {
		return a.folderPins[i].Folder
	}
	return ""
}

func folderPinID(folder string) string { return "folder: " + folder }

// syncPins makes the tabs for the pinned folders that are in the library.
func (a *App) syncPins() {
	open, old := a.pinnedRoot(), a.folderPins
	a.folderPins = nil
	for _, p := range slices.Concat(a.progress.View().Pins, a.prefs.config.Pins) {
		if p.Folder == "" || a.unpinned[p.Folder] || !slices.Contains(a.roots, p.Folder) || a.isPinnedFolder(p.Folder) {
			continue
		}
		t := &folderPin{}
		if i := slices.IndexFunc(old, func(o *folderPin) bool { return o.Folder == p.Folder }); i >= 0 {
			t = old[i]
		}
		t.Pin, t.tab.label = p, p.Title
		a.folderPins = append(a.folderPins, t)
	}
	if open == "" {
		return
	}
	if i := slices.IndexFunc(a.folderPins, func(t *folderPin) bool { return t.Folder == open }); i >= 0 {
		a.source = pinTab(i)
	} else if a.source = -1; a.view == viewLibrary {
		a.show(-1)
	}
}

func (a *App) isPinnedFolder(folder string) bool {
	return slices.ContainsFunc(a.folderPins, func(t *folderPin) bool { return t.Folder == folder })
}

// pinFolder gives a folder its own tab.
func (a *App) pinFolder(p settings.Pin) {
	delete(a.unpinned, p.Folder)
	is := func(o settings.Pin) bool { return o.Folder == p.Folder }
	a.changeView(func(v *progress.View) { v.Pins = append(slices.DeleteFunc(slices.Clone(v.Pins), is), p) })
	a.syncPins()
	if i, ok := a.findTab(folderPinID(p.Folder)); ok && a.isHidden(i) {
		a.hideTab(i, false)
	}
	a.host.Invalidate()
}

func (a *App) togglePinFolder(folder string) {
	i := slices.IndexFunc(a.folderPins, func(t *folderPin) bool { return t.Folder == folder })
	if i < 0 {
		p := settings.Pin{Folder: folder, Title: filepath.Base(folder)}
		a.pinFolder(p)
		a.notify("Pinned " + p.Title)
		return
	}
	pin := a.folderPins[i].Pin
	is := func(o settings.Pin) bool { return o.Folder == folder }
	a.changeView(func(v *progress.View) { v.Pins = slices.DeleteFunc(slices.Clone(v.Pins), is) })
	a.unpinned[folder] = true
	a.syncPins()
	if slices.ContainsFunc(a.prefs.config.Pins, is) {
		a.notify("Unpinned " + pin.Title + " until you quit; it is in config.json")
		return
	}
	a.offer("Unpinned "+pin.Title, "Undo", func() { a.pinFolder(pin) })
}

// ownFolder returns the index of a folder in the library. It reports false if the
// window shows something else than the library.
func (a *App) ownFolder(folder string) (int, bool) {
	i := slices.Index(a.lib.Folders, folder)
	return i, i >= 0 && !a.lib.Named && a.host.ForgetFolder != nil
}

// addFolder lets the user pick a folder, and shows it in the library.
func (a *App) addFolder(pick func() (Added, error)) {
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
				a.added(c)
			}
		}
	})
	a.host.Invalidate()
}

func (a *App) added(c Added) {
	a.addRoot(c)
	if a.view == viewLibrary || a.atTop() {
		a.closePanel()
		a.show(-1)
	}
	a.newRoot = c.Folder
	a.look(c.Folder)
}

// addRoot makes a folder part of the library.
func (a *App) addRoot(c Added) {
	if c.Index >= len(a.lib.Folders) {
		a.lib.Folders = append(slices.Clone(a.lib.Folders), c.Folder)
	}
	delete(a.lib.gone, c.Index)
	if !slices.Contains(a.roots, c.Folder) {
		a.roots = append(slices.Clone(a.roots), c.Folder)
	}
	a.syncPins()
}

// showNew goes to the folder that was just added, once its comics are known.
func (a *App) showNew() {
	root := a.newRoot
	if root == "" {
		return
	}
	a.newRoot = ""
	a.filter() // It may have no comics, which is worth knowing too.
	if i := slices.IndexFunc(a.shown, func(i int) bool { return a.library[i].Root == root }); i >= 0 {
		a.covers.sel(i)
		a.upper = false
	}
	text := "Added " + filepath.Base(root) + " to the library"
	if i, ok := a.ownFolder(root); ok && i >= a.lib.Fixed {
		a.offer(text, "Undo", func() { a.forgetFolder(i) })
	} else {
		a.notify(text)
	}
}

// look searches one folder for comics, and adds them to the others as it finds them.
func (a *App) look(root string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scanning {
		a.lookAgain = true
		return
	}
	a.scanning = true
	roots := a.roots
	go func() {
		comic.ScanSome(a.ctx, roots, []string{root}, func(e comic.Entry) {
			if e.Err != nil {
				a.scanProblem(e.Err)
			}
			a.mu.Lock()
			// It is there already if this folder is inside another one.
			if i := slices.IndexFunc(a.found, func(o comic.Entry) bool { return o.Path == e.Path }); i >= 0 {
				a.found = slices.Delete(slices.Clone(a.found), i, i+1)
			}
			a.found = append(a.found, e)
			a.version++
			a.mu.Unlock()
			a.host.Invalidate()
		}, a.scanProblem)
		a.scanned()
	}()
}

// scanned is called at the end of a search. Another one may have been asked for
// meanwhile.
func (a *App) scanned() {
	a.mu.Lock()
	a.scanning = false
	again := a.lookAgain
	a.lookAgain = false
	a.mu.Unlock()
	if again && a.ctx.Err() == nil {
		a.post(a.rescan)
	}
	a.host.Invalidate()
}

// folderTools are the buttons next to the name of a folder.
type folderTools struct {
	hover       gesture.Hover
	pin, remove button
}

// layoutFolderTools draws those while the pointer is on the name's row. x is where
// the name ends.
func (a *App) layoutFolderTools(gtx layout.Context, root string, x int) {
	i, ok := a.ownFolder(root)
	if !ok {
		return
	}
	t := a.tools[root]
	if t == nil {
		t = &folderTools{pin: button{plain: true}, remove: button{plain: true, label: "Remove"}}
		a.tools[root] = t
	}
	size := gtx.Constraints.Max
	on := t.hover.Update(gtx.Source)
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	pass := pointer.PassOp{}.Push(gtx.Ops)
	t.hover.Add(gtx.Ops)
	pass.Pop()
	if !on {
		return
	}
	t.pin.label = "Pin"
	if a.isPinnedFolder(root) {
		t.pin.label = "Unpin"
	}
	buttons := []*button{&t.pin}
	if i >= a.lib.Fixed {
		buttons = append(buttons, &t.remove)
	}
	gtx.Constraints.Min = image.Point{}
	x += gtx.Dp(8)
	for _, b := range buttons {
		at := op.Offset(image.Pt(x, textDp(gtx, 7))).Push(gtx.Ops)
		x += b.layout(gtx, a.th).Size.X + gtx.Dp(2)
		at.Pop()
	}
	// These change what is being drawn, so not now.
	if t.pin.clicked {
		a.post(func() { a.togglePinFolder(root) })
	}
	if t.remove.clicked {
		a.post(func() { a.forgetFolder(i) })
	}
}
