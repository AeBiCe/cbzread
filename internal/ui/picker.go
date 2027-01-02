package ui

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/comic"
	"cbzread/internal/keys"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// PickKind is what the user should pick.
type PickKind int

const (
	PickAny       PickKind = iota // a comic or a folder, to open it
	PickFolder                    // one for the library
	PickScheme                    // a file with colors
	PickDownloads                 // a folder to save comics in
)

// Title is that of the window.
func (k PickKind) Title() string {
	return [...]string{"Open a comic, or add a folder", "Add a folder to the library", "Choose a color scheme", "Choose a folder for downloads"}[k]
}

// Takes reports whether a file can be picked.
func (k PickKind) Takes(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch k {
	case PickAny:
		return ext == ".cbz"
	case PickScheme:
		return ext == ".yaml" || ext == ".yml"
	}
	return false
}

// Picker lets the user choose a comic or a folder. The desktop's own dialog can
// only offer one or the other. It must be used from one goroutine.
type Picker struct {
	th         *material.Theme
	in         keyInput
	invalidate func()
	done       func(path string)

	kind     PickKind
	dir      string
	version  int // changes with dir
	all      []pickable
	shown    []int
	comics   int
	loading  bool
	err      error
	back     string // the folder that the user came out of, to select it
	grid     grid
	filter   widget.Editor
	places   []shortcut
	up       button
	open     button
	cancel   button
	usual    button // goes for usualDir, if there is one
	usualDir string
	finished bool
	deaf     time.Time // until then, input is ignored
	scale    float32   // of the text

	mu    sync.Mutex // guards inbox
	inbox []func()
}

type pickable struct {
	name   string
	folder bool
}

type shortcut struct {
	path string
	button
}

// NewPicker starts in the folder start. Besides the user's home, folders are
// offered to go to directly. Once the user has chosen, done is called with the
// path, or with nothing if they changed their mind.
func NewPicker(kind PickKind, start string, folders []string, invalidate func(), done func(string)) *Picker {
	th := newTheme()
	p := &Picker{
		scale: 1,
		kind:  kind, th: th, in: keyInput{keys: keys.NewMap()}, invalidate: invalidate, done: done, filter: newSearch(),
		up: button{label: "Up"}, open: button{primary: true, small: true}, cancel: button{label: "Cancel"}, usual: button{label: "Use default location"},
	}
	darkColors.use(th)
	home, _ := os.UserHomeDir()
	add := func(label, path string) {
		if path != "" && !slices.ContainsFunc(p.places, func(o shortcut) bool { return o.path == path }) {
			p.places = append(p.places, shortcut{path, button{label: label}})
		}
	}
	add("Home", home)
	if kind == PickScheme {
		folders = nil
	}
	for _, f := range folders[:min(len(folders), 4)] {
		add(filepath.Base(f), f)
	}
	add("Computer", "/")
	if start == "" {
		start = "/"
	}
	p.show(filepath.Clean(start))
	return p
}

// SetUsual offers a folder with a button of its own, unless it is empty.
func (p *Picker) SetUsual(dir string) { p.usualDir, p.usual.tip = dir, dir }

// Configure sets the keys and the theme. It must be called before Layout. Keys that the
// user chose in the program do not count, as the reader stores those: one that was taken
// over could give any key the meaning of adding a folder.
func (p *Picker) Configure(config settings.Settings, stored progress.View, schemes Schemes) {
	p.in.keys = keys.NewMap(config.Keys)
	s := config.Over(stored.Settings)
	schemes.Chosen, schemes.name, p.scale = stored.Scheme, config.Theme, textScale(s.TextSize)
	schemes.colors(s.Theme).use(p.th)
	useCorners(s.RoundedCorners)
}

func (p *Picker) finish(path string) {
	if !p.finished {
		p.finished = true
		p.done(path)
	}
}

// show lists a folder.
func (p *Picker) show(dir string) {
	p.version++
	p.back, p.dir = p.dir, dir
	p.all, p.shown, p.comics, p.err, p.loading = nil, nil, 0, nil, true
	p.grid = grid{list: widget.List{List: layout.List{Axis: layout.Vertical}}, width: 1e5, height: 36}
	p.filter.SetText("")
	version, kind := p.version, p.kind
	go func() {
		all, err := listFolder(dir, kind)
		p.mu.Lock()
		p.inbox = append(p.inbox, func() {
			if p.version != version {
				return
			}
			p.all, p.err, p.loading = all, err, false
			for _, e := range all {
				if !e.folder {
					p.comics++
				}
			}
			p.search()
			for i, j := range p.shown {
				if filepath.Join(dir, all[j].name) == p.back {
					p.grid.sel(i)
				}
			}
		})
		p.mu.Unlock()
		p.invalidate()
	}()
}

// listFolder returns the folders and files to pick in a folder, apart from hidden
// ones.
func listFolder(dir string, kind PickKind) ([]pickable, error) {
	entries, err := os.ReadDir(dir)
	var all []pickable
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		folder := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(dir, name))
			folder = err == nil && info.IsDir()
		}
		// The comics in a folder show that it is the right one.
		if folder || kind.Takes(name) || ((kind == PickFolder || kind == PickDownloads) && PickAny.Takes(name)) {
			all = append(all, pickable{name, folder})
		}
	}
	slices.SortStableFunc(all, func(x, y pickable) int {
		if x.folder != y.folder {
			if x.folder {
				return -1
			}
			return 1
		}
		if comic.Less(x.name, y.name) {
			return -1
		}
		return 1
	})
	if len(entries) > 0 {
		err = nil // Better a part than nothing.
	}
	return all, err
}

// typedPath returns the path that the user has typed instead of a filter.
func (p *Picker) typedPath() string {
	s := strings.TrimSpace(p.filter.Text())
	if rest, ok := strings.CutPrefix(s, "~"); ok && (rest == "" || rest[0] == '/') {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, rest)
	}
	if strings.HasPrefix(s, "/") {
		return filepath.Clean(s)
	}
	return ""
}

func (p *Picker) search() {
	query := strings.ToLower(strings.TrimSpace(p.filter.Text()))
	if p.typedPath() != "" {
		query = ""
	}
	p.shown = p.shown[:0]
	for i, e := range p.all {
		if strings.Contains(strings.ToLower(e.name), query) {
			p.shown = append(p.shown, i)
		}
	}
	p.grid.sel(0)
}

// enter opens a folder here, or finishes with a comic.
func (p *Picker) enter(i int) {
	if i < 0 || i >= len(p.shown) {
		return
	}
	e := p.all[p.shown[i]]
	if path := filepath.Join(p.dir, e.name); e.folder {
		p.show(path)
	} else if p.kind.Takes(path) {
		p.finish(path)
	}
}

func (p *Picker) goUp() {
	if parent := filepath.Dir(p.dir); parent != p.dir {
		p.show(parent)
	}
}

func (p *Picker) keys(gtx layout.Context) (typing bool) {
	for {
		name, _, ok := pressed(gtx, key.Filter{Name: key.NameEscape},
			key.Filter{Focus: &p.filter, Name: key.NameDownArrow}, key.Filter{Focus: &p.filter, Name: key.NameReturn}, key.Filter{Focus: &p.filter, Name: key.NameEnter})
		if !ok {
			break
		}
		focused := gtx.Focused(&p.filter)
		gtx.Execute(key.FocusCmd{})
		switch {
		case name == key.NameEscape && !focused:
			p.finish("")
		case name == key.NameEscape:
			p.filter.SetText("")
			p.search()
		case name == key.NameDownArrow:
			byKeys = true
		case p.typedPath() == "":
			p.enter(p.grid.selected)
		default:
			if path := p.typedPath(); p.kind.Takes(path) {
				p.finish(path)
			} else {
				p.show(path)
			}
		}
	}
	if gtx.Focused(&p.filter) {
		return true
	}
	for {
		if _, _, ok := pressed(gtx, key.Filter{Name: key.NameDeleteBackward}); !ok {
			break
		}
		p.goUp()
	}
	for {
		action, ok := p.in.next(gtx, keys.Search, keys.Back, keys.Quit, keys.Open, keys.Left, keys.Right)
		if !ok {
			return false
		}
		switch action {
		case keys.Search:
			gtx.Execute(key.FocusCmd{Tag: &p.filter})
			p.filter.SetCaret(p.filter.Len(), 0)
		case keys.Back, keys.Quit:
			p.finish("")
		case keys.Open:
			if p.kind != PickScheme {
				p.finish(p.dir)
			}
		case keys.Left:
			p.goUp()
		case keys.Right:
			if i := p.grid.selected; i < len(p.shown) && p.all[p.shown[i]].folder {
				p.enter(i)
			}
		}
	}
}

// settleTime is how long the window ignores input at first.
const settleTime = 500 * time.Millisecond

// listen turns off all input at first, and while a key from before is held down. The
// window can appear at any time, and what the user presses then is not meant for it.
func (p *Picker) listen(gtx layout.Context) layout.Context {
	if p.deaf.IsZero() {
		p.deaf = gtx.Now.Add(settleTime)
	}
	if !gtx.Now.Before(p.deaf) {
		return gtx
	}
	for {
		_, _, ok := pressed(gtx, key.Filter{Optional: key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper})
		if !ok {
			break
		}
		p.deaf = gtx.Now.Add(settleTime)
	}
	gtx.Execute(op.InvalidateCmd{At: p.deaf})
	return gtx.Disabled()
}

// Layout handles input and draws one frame.
func (p *Picker) Layout(gtx layout.Context) {
	frames++
	p.mu.Lock()
	inbox := p.inbox
	p.inbox = nil
	p.mu.Unlock()
	for _, f := range inbox {
		f()
	}
	gtx = p.listen(gtx)
	gtx.Metric.PxPerSp *= p.scale
	tipKeys = p.in.keys
	typing := p.keys(gtx)
	for {
		e, ok := p.filter.Update(gtx)
		if !ok {
			break
		}
		if _, changed := e.(widget.ChangeEvent); changed {
			p.search()
		}
	}
	paint.Fill(gtx.Ops, colBg)
	row := func(b *button) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, p.th) })
		})
	}
	bar := func(top bool, children ...layout.FlexChild) layout.FlexChild {
		inset := layout.Inset{Left: 20, Right: 20, Top: 6, Bottom: 6}
		if top {
			inset.Top = 12
		}
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
			})
		})
	}
	first := []layout.FlexChild{row(&p.up)}
	for i := range p.places {
		p.places[i].active = p.places[i].path == p.dir
		first = append(first, row(&p.places[i].button))
	}
	first = append(first, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return searchBar(gtx, p.th, &p.filter, "Filter, or type a path", iconSearch, colPanel, typing)
	}))
	p.open.label = "Add this folder"
	if p.comics > 0 {
		p.open.label += " (" + count(p.comics, "comic") + ")"
	}
	if p.kind == PickDownloads {
		p.open.label = "Download to this folder"
	}
	last := row(&p.open)
	if p.kind == PickScheme {
		last = layout.Rigid(layout.Spacer{}.Layout)
		p.open.clicked = false
	}
	usual := layout.Rigid(layout.Spacer{}.Layout)
	if p.usualDir != "" {
		usual = row(&p.usual)
	}
	opened := -1
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		bar(true, first...),
		bar(false, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(p.th, 14, ending(p.dir, 80))
			l.Color, l.Font.Weight, l.MaxLines = colTitle, font.SemiBold, 1
			return l.Layout(gtx)
		})),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			size := layout.Dimensions{Size: gtx.Constraints.Max}
			msg := ""
			switch {
			case p.loading:
				return size
			case p.err != nil:
				msg = fmt.Sprintf("Cannot look into this folder: %v", p.err)
			case len(p.all) == 0:
				msg = "There are no folders or CBZ files here."
				if p.kind == PickScheme {
					msg = "There are no folders or YAML files here."
				}
			case len(p.shown) == 0:
				msg = "Nothing matches the filter."
			}
			if msg != "" {
				p.message(gtx, msg)
				return size
			}
			var in *keyInput
			if !typing {
				in = &p.in
			}
			opened = p.grid.layout(gtx, p.th, len(p.shown), in, func(gtx layout.Context, i int) cellSpot {
				p.item(gtx, p.all[p.shown[i]])
				side, size := gtx.Dp(14), gtx.Constraints.Max
				r := image.Rect(side, gtx.Dp(5), size.X-side, size.Y-gtx.Dp(5))
				return cellSpot{r, image.Rectangle{Max: size}} // There are no gaps in a list.
			})
			return size
		}),
		bar(true, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			hint, here := "Click a comic to open it", ", or press %s for this folder"
			switch p.kind {
			case PickFolder:
				hint, here = "Go to the folder with your comics", ", and press %s to add it"
			case PickDownloads:
				hint, here = "Go to the folder for your downloads", ", and press %s to use it"
			case PickScheme:
				hint, here = "Click a base16 or base24 scheme to use it", ""
			}
			if all := p.in.keys.Keys(keys.Open); len(all) > 0 && here != "" {
				hint += fmt.Sprintf(here, shown(all[0]))
			}
			l := material.Label(p.th, 12, hint)
			l.Color = colDim
			return l.Layout(gtx)
		}), row(&p.cancel), usual, last),
	)
	switch {
	case p.up.clicked:
		p.goUp()
	case p.cancel.clicked:
		p.finish("")
	case p.usual.clicked:
		p.finish(p.usualDir)
	case p.open.clicked:
		p.finish(p.dir)
	case opened >= 0:
		p.enter(opened)
	default:
		for i := range p.places {
			if p.places[i].clicked {
				p.show(p.places[i].path)
				break
			}
		}
	}
}

// ending returns the last part of a text that is too long.
func ending(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return "…" + string(r[len(r)-most:])
	}
	return s
}

func (p *Picker) message(gtx layout.Context, msg string) {
	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Label(p.th, 15, msg)
		l.Color, l.Alignment = colDim, text.Middle
		return layout.UniformInset(24).Layout(gtx, l.Layout)
	})
}

// item draws a line of the list, with a small sign for a folder or a comic.
func (p *Picker) item(gtx layout.Context, e pickable) {
	size := gtx.Constraints.Max
	x, w := gtx.Dp(22), textDp(gtx, 18)
	sign, color := iconPage, colDim
	if e.folder {
		sign, color = iconFolder, colAccent
	}
	sign(gtx, image.Rect(x, (size.Y-w)/2, x+w, (size.Y+w)/2), color)
	l := material.Label(p.th, 14, e.name)
	l.MaxLines = 1
	area := image.Rect(x+w+gtx.Dp(12), 0, size.X-gtx.Dp(12), size.Y)
	if area.Empty() {
		return
	}
	within(gtx, area, func(gtx layout.Context) {
		layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			return l.Layout(gtx)
		})
	})
}
