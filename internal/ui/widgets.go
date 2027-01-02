package ui

import (
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
	"cbzread/internal/pix"
	"cbzread/internal/settings"
)

const (
	thumbW = unit.Dp(160)
	gap    = unit.Dp(12) // on both sides of a thumbnail
	cellW  = thumbW + 2*gap
)

// thumbBox is the room for the image in a grid cell.
func thumbBox(gtx layout.Context) image.Point {
	w := max(gtx.Constraints.Max.X-2*gtx.Dp(gap), 1)
	return image.Pt(w, w*3/2)
}

// clicks reports whether c was clicked since the last frame.
func clicks(gtx layout.Context, c *gesture.Click) bool {
	clicked := false
	for {
		e, ok := c.Update(gtx.Source)
		if !ok {
			return clicked
		}
		clicked = clicked || e.Kind == gesture.KindClick
	}
}

// button is a text button. It never takes the keyboard focus, so that the
// reader's keys keep working after a click.
type button struct {
	label string
	// icon is drawn instead of the label. It may be nil.
	icon    icon
	primary bool        // the main action of the page
	small   bool        // as high as others, although it is primary
	active  bool        // stands for what is being shown
	more    bool        // opens a menu
	plain   bool        // has no background; for what matters less
	accent  bool        // has the accent color, but only in its text
	tab     bool        // one of several places, with a line below the current one
	action  keys.Action // what it does, if there is a key for that as well
	click   gesture.Click
	clicked bool // in the current frame
	// tip is shown while the pointer rests on the button, in place of the label.
	tip     string
	end     bool // it is at the right edge of the window
	hovered time.Time
	drop    int       // the buttons with the highest are left out first if there is no room
	seen    time.Time // the last frame that it was in
}

// style is the size and weight of the label, and the room on either side of it.
func (b *button) style() (unit.Sp, font.Weight, unit.Dp) {
	switch {
	case b.plain:
		return 13, font.Medium, 6
	case b.primary:
		return 14, font.SemiBold, 20
	case b.accent || b.tab:
		return 14, font.SemiBold, 12
	}
	return 14, font.Medium, 14
}

func (b *button) layout(gtx layout.Context, th *material.Theme) layout.Dimensions {
	b.clicked, b.seen = clicks(gtx, &b.click), gtx.Now
	gtx.Constraints.Min = image.Point{}
	hovered := b.click.Hovered()
	size := image.Pt(min(b.width(gtx, th), gtx.Constraints.Max.X), textDp(gtx, controlHeight))
	switch {
	case b.plain:
		size.Y = textDp(gtx, 24)
	case b.primary && !b.small:
		size.Y = textDp(gtx, mainHeight)
	}
	area := image.Rectangle{Max: size}
	shape := corners(gtx, area, 6)
	switch {
	case b.primary && hovered:
		fillShape(gtx, shape.Op(gtx.Ops), colAccentHover)
	case b.primary:
		fillShape(gtx, shape.Op(gtx.Ops), colAccent)
	case !b.tab && (hovered || b.active):
		fillShape(gtx, shape.Op(gtx.Ops), colHover)
	}
	c := colText
	switch {
	case b.tab && b.active:
		// On the lower edge of the header.
		y, side := size.Y+gtx.Dp(barPad), gtx.Dp(12)
		fillRect(gtx, image.Rect(side, y-gtx.Dp(2), size.X-side, y), colAccent)
		c = colTitle
	case b.tab && !hovered:
		c = colDim
	case b.tab:
	case b.primary:
		c = colOnAccent
	case b.accent || b.plain:
		c = colAccent
	case b.icon == nil:
		outline(gtx, area, 6, colChosen)
	case !hovered && !b.active:
		c = colDim
	}
	defer b.showTip(gtx, th, size)
	defer shape.Push(gtx.Ops).Pop()
	pointer.CursorPointer.Add(gtx.Ops)
	b.click.Add(gtx.Ops)
	if b.icon != nil {
		b.icon(gtx, center(image.Pt(gtx.Dp(iconSize), gtx.Dp(iconSize)), area), c)
		return layout.Dimensions{Size: size}
	}
	text, weight, side := b.style()
	room, x := size.X-2*gtx.Dp(side), gtx.Dp(side)
	if b.more {
		room -= gtx.Dp(moreWidth)
		d, at := float32(gtx.Dp(4)), layout.FPt(image.Pt(size.X-x, size.Y/2))
		line(gtx, colDim, float32(gtx.Dp(2))*0.8, at.Add(f32.Pt(-2*d, -d/2)), at.Add(f32.Pt(-d, d/2)), at.Add(f32.Pt(0, -d/2)))
	}
	l := material.Label(th, text, b.label)
	l.MaxLines, l.Color, l.Font.Weight = 1, c, weight
	lgtx := gtx
	lgtx.Constraints = layout.Constraints{Max: image.Pt(max(room, 1), size.Y)}
	macro := op.Record(gtx.Ops)
	dims := l.Layout(lgtx)
	call := macro.Stop()
	defer op.Offset(image.Pt(x, (size.Y-dims.Size.Y)/2)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

// outline draws a thin line just inside of r.
func outline(gtx layout.Context, r image.Rectangle, radius unit.Dp, c color.NRGBA) {
	shape := corners(gtx, r, radius)
	defer shape.Push(gtx.Ops).Pop()
	// Half of the line is outside the shape.
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(2 * max(gtx.Dp(1), 1))}.Op())
}

// width is how wide the button is, without drawing it.
func (b *button) width(gtx layout.Context, th *material.Theme) int {
	if b.icon != nil {
		return textDp(gtx, controlHeight)
	}
	text, weight, side := b.style()
	w := labelWidth(gtx, th, text, b.label, weight) + 2*gtx.Dp(side)
	if b.more {
		w += gtx.Dp(moreWidth)
	}
	return w
}

// textDp is a length that grows with the text.
func textDp(gtx layout.Context, v unit.Dp) int {
	return gtx.Dp(v * unit.Dp(max(gtx.Metric.PxPerSp/max(gtx.Metric.PxPerDp, 0.1), 1)))
}

// moreWidth is the room for the sign that a button opens a menu.
const moreWidth = unit.Dp(16)

func labelWidth(gtx layout.Context, th *material.Theme, size unit.Sp, s string, weight ...font.Weight) int {
	if s == "" {
		return 0
	}
	l := material.Label(th, size, s)
	l.MaxLines = 1
	if len(weight) > 0 {
		l.Font.Weight = weight[0]
	}
	gtx.Constraints = layout.Constraints{Max: image.Pt(1e5, 1e5)}
	macro := op.Record(gtx.Ops)
	dims := l.Layout(gtx)
	macro.Stop()
	return dims.Size.X
}

// makeRoom leaves out what does not fit next to the title: first the status, and
// then the buttons that can best be missed. All of those are in the menu too.
func (a *App) makeRoom(gtx layout.Context, title int, status string, left, right []*button) (string, []*button, []*button) {
	gap := gtx.Dp(8)
	total := func() int {
		w := title + labelWidth(gtx, a.th, 14, status)
		for _, b := range slices.Concat(left, right) {
			w += b.width(gtx, a.th) + gap
		}
		return w
	}
	if total() > gtx.Constraints.Max.X {
		status = ""
	}
	for total() > gtx.Constraints.Max.X {
		worst := 0
		for _, b := range slices.Concat(left, right) {
			worst = max(worst, b.drop)
		}
		if worst == 0 {
			break
		}
		gone := func(b *button) bool {
			if b.drop == worst {
				b.clicked = false
			}
			return b.drop == worst
		}
		left, right = slices.DeleteFunc(slices.Clone(left), gone), slices.DeleteFunc(slices.Clone(right), gone)
	}
	return status, left, right
}

// header has a title between two groups of buttons. The status is next to the
// right one.
func (a *App) header(gtx layout.Context, title, status string, left, right []*button) layout.Dimensions {
	return a.headerWith(gtx, title, status, false, left, right)
}

// headerWith can have the title in the middle of the header, or as close to that as
// the buttons allow.
func (a *App) headerWith(gtx layout.Context, title, status string, middle bool, left, right []*button) layout.Dimensions {
	return layout.Inset{Top: barPad, Bottom: barPad, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		room := min(labelWidth(gtx, a.th, 18, title), gtx.Dp(160)) + gtx.Dp(20)
		status, left, right := a.makeRoom(gtx, room, status, left, right)
		var row []layout.FlexChild
		width, x := gtx.Constraints.Max.X, gtx.Dp(12)
		for _, b := range left {
			row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims := layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return b.layout(gtx, a.th)
				})
				x += dims.Size.X
				return dims
			}))
		}
		row = append(row,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 18, title)
				l.MaxLines, l.Font.Weight = 1, font.Bold
				before, after := gtx.Dp(4), gtx.Dp(12)
				if free := gtx.Constraints.Max.X; middle {
					w := labelWidth(gtx, a.th, 18, title, font.Bold)
					before = max(min((width-w)/2-(x-gtx.Dp(12)), free-w-after), before)
				}
				defer op.Offset(image.Pt(before, 0)).Push(gtx.Ops).Pop()
				room := gtx
				room.Constraints = layout.Constraints{Max: image.Pt(max(gtx.Constraints.Max.X-before-after, 0), gtx.Constraints.Max.Y)}
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, l.Layout(room).Size.Y)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X /= 2
				l := material.Label(a.th, 14, status)
				l.MaxLines, l.Color = 1, colDim
				return l.Layout(gtx)
			}),
		)
		for _, b := range right {
			b.end = true
			row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return b.layout(gtx, a.th)
				})
			}))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
	})
}

// withHeader draws a header with the rest of the window as body below it.
func (a *App) withHeader(gtx layout.Context, title, status string, left, right []*button, body func(gtx layout.Context)) {
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.header(gtx, title, status, left, append(slices.Clone(right), &a.menu))
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			body(gtx)
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}),
	)
}

func (a *App) centered(gtx layout.Context, msg string) layout.Dimensions {
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(24).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(a.th, 16, msg)
			l.Alignment, l.Color = text.Middle, colDim
			return l.Layout(gtx)
		})
	})
}

// thumbnail fills a grid cell with an image, a caption and a subtle line. It
// returns where the image is.
func (a *App) thumbnail(gtx layout.Context, img *pix.Image, err error, caption, sub string) image.Rectangle {
	box := thumbBox(gtx)
	left := (gtx.Constraints.Max.X - box.X) / 2
	area := image.Rectangle{Max: box}.Add(image.Pt(left, gtx.Dp(8)))
	shown := area
	if img != nil {
		shown = center(pix.Fit(img.Size, box), area)
		drawImage(gtx, img, shown)
	} else {
		fillRect(gtx, area, colPanel)
		if err != nil {
			a.textIn(gtx, area, "Cannot show this image", 13, colDim, 3)
		}
	}
	below := image.Rect(area.Min.X, area.Max.Y+gtx.Dp(4), area.Max.X, gtx.Constraints.Max.Y)
	h := a.textIn(gtx, below, caption, 13, colText, 2)
	below.Min.Y += h
	a.textIn(gtx, below, sub, 12, colDim, 1)
	return shown
}

// drawPart shows on a cover how much has been read, from 0 to 1.
func drawPart(gtx layout.Context, cover image.Rectangle, part float32) {
	if part <= 0 {
		return
	}
	cover.Min.Y = cover.Max.Y - gtx.Dp(5)
	fillRect(gtx, cover, color.NRGBA{A: 0xb0})
	cover.Min.Y += gtx.Dp(1)
	cover.Max.X = cover.Min.X + max(int(min(part, 1)*float32(cover.Dx())), gtx.Dp(4))
	fillRect(gtx, cover, colAccent)
}

// textIn draws centered text at the top of r and returns its height.
func (a *App) textIn(gtx layout.Context, r image.Rectangle, s string, size unit.Sp, c color.NRGBA, lines int) int {
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Constraints{Min: image.Pt(r.Dx(), 0), Max: r.Size()}
	l := material.Label(a.th, size, s)
	l.Alignment, l.Color, l.MaxLines = text.Middle, c, lines
	return l.Layout(gtx).Size.Y
}

// center places a rectangle of the given size in the middle of r.
func center(size image.Point, r image.Rectangle) image.Rectangle {
	at := r.Min.Add(r.Size().Sub(size).Div(2))
	return image.Rectangle{Min: at, Max: at.Add(size)}
}

// drawImage draws img over dst, scaling it if the sizes differ.
func drawImage(gtx layout.Context, img *pix.Image, dst image.Rectangle) {
	// Every tile starts and ends on a whole pixel, or the background would
	// shine through between tiles when scaling.
	edge := func(y int) int { return dst.Min.Y + (y*dst.Dy()+img.Size.Y/2)/img.Size.Y }
	for i, tile := range img.Tiles {
		size := tile.Size()
		y := i * pix.TileHeight
		r := image.Rect(dst.Min.X, edge(y), dst.Max.X, edge(y+size.Y))
		if r.Empty() {
			continue
		}
		area := clip.Rect(r).Push(gtx.Ops)
		at := op.Offset(r.Min).Push(gtx.Ops)
		scale := f32.Pt(float32(r.Dx())/float32(size.X), float32(r.Dy())/float32(size.Y))
		tr := op.Affine(f32.AffineId().Scale(f32.Point{}, scale)).Push(gtx.Ops)
		tile.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		tr.Pop()
		at.Pop()
		area.Pop()
	}
}

// byKeys is whether the user moves around with the keyboard. Only then is it shown
// what the keys are about. Like the colors, it is the same for the whole window.
var byKeys bool

// grid is a scrolling grid of equal cells with a keyboard selection.
type grid struct {
	caption  unit.Dp // room for text below each thumbnail; 0 means the default
	list     widget.List
	clicks   []*gesture.Click // pointers, as Gio loses a press if its Click moves
	mouse    bool             // tag for presses anywhere in the grid
	pressed  int              // the cell where the button went down, plus one, or 0
	pressAt  f32.Point        // in the grid
	selected int
	touched  bool    // the user has moved the selection
	reveal   bool    // scroll to the selection in the next frame
	width    unit.Dp // of a cell; 0 means that it depends on level
	edge     int     // -1 or 1 if the user moved past the first or last row in this frame
	always   bool    // show the selection also if the keyboard is not used
	noFocus  bool    // the keyboard is elsewhere, so do not show the selection
	tiles    bool    // cells have only text and are low
	height   unit.Dp // of a cell; 0 means that it depends on the above

	// level is the size of the thumbnails, in steps from the normal size.
	level int
	// sections divide the cells, if there are any. Together they have all cells.
	sections []section
	// tools draws on a title that ends at x. It may be nil.
	tools func(gtx layout.Context, root string, x int)
	// The cells of the last frame, to keep the place when they change.
	cols  int
	size  image.Point
	rows  []gridRow
	wheel float32 // wheel movement towards the next step
	part  glide   // scrolling by less than a pixel
}

// section is a part of a grid with a title above it.
type section struct {
	title string
	n     int    // of cells
	root  string // the folder that it is for
}

// gridRow is a row of cells, or a title if it has one.
type gridRow struct {
	title    string
	first, n int
	root     string // as in the section
}

func (g *grid) layRows(n, cols int) []gridRow {
	all := g.sections
	if all == nil {
		all = []section{{n: n}}
	}
	var rows []gridRow
	first := 0
	for _, s := range all {
		if s.title != "" {
			rows = append(rows, gridRow{title: s.title, first: first, root: s.root})
		}
		for end := first + s.n; first < end; first += cols {
			rows = append(rows, gridRow{first: first, n: min(cols, end-first)})
			if end-first < cols {
				first = end
				break
			}
		}
	}
	return rows
}

// rowOf returns the row that a cell is in.
func (g *grid) rowOf(cell int) int {
	for i, r := range g.rows {
		if cell >= r.first && cell < r.first+r.n {
			return i
		}
	}
	return 0
}

// upDown returns the cell some rows further. It stops at the first and the last.
func (g *grid) upDown(cell, by, n int) int {
	at := g.rowOf(cell)
	col, step := cell-g.rows[at].first, sign(float32(by))
	for by != 0 {
		if at += step; at < 0 {
			return 0
		} else if at >= len(g.rows) {
			return n - 1
		}
		if g.rows[at].n > 0 {
			by -= step
		}
	}
	return g.rows[at].first + min(col, g.rows[at].n-1)
}

func (g *grid) sel(i int) {
	g.selected, g.touched, g.reveal = i, true, true
}

// intoView selects the first cell on screen if the selected one is not there, as
// after scrolling with the mouse.
func (g *grid) intoView(n int) {
	pos := g.list.Position
	if row := g.rowOf(g.selected); pos.Count > 0 && (row < pos.First || row >= pos.First+pos.Count) {
		first := pos.First
		if pos.Offset > 0 && pos.Count > 1 {
			first++ // This one is cut off.
		}
		g.selected = min(g.rows[min(first, len(g.rows)-1)].first, n-1)
	}
	g.sel(g.selected)
}

func (g *grid) zoom(level int) {
	g.level = min(max(level, settings.MinCoverSize), settings.MaxCoverSize)
}

// zoomInput handles Ctrl with the mouse wheel. To get at that, it has to take
// all other scrolling too, and pass it on to the list. zoomArea must follow
// after the grid is drawn.
func (g *grid) zoomInput(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &g.wheel, Kinds: pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6},
		})
		if !ok {
			return
		}
		e, ok := ev.(pointer.Event)
		if !ok || e.Kind != pointer.Scroll {
			continue
		}
		if !e.Modifiers.Contain(key.ModCtrl) {
			g.wheel = 0
			g.list.Position.Offset += g.part.direct(e.Scroll.Y)
			g.list.Position.BeforeEnd = true
			continue
		}
		// Touchpads send many small movements, so collect them.
		g.wheel += e.Scroll.Y
		if limit := float32(40); g.wheel >= limit || g.wheel <= -limit {
			g.zoom(g.level - sign(g.wheel))
			g.wheel = 0
		}
	}
}

func (g *grid) zoomArea(gtx layout.Context) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &g.wheel)
}

// columns returns the width of a cell, how many fit next to each other, and
// where the first one starts.
func (g *grid) columns(gtx layout.Context) (cell, cols, left int) {
	view := gtx.Constraints.Max.X
	thumb := float64(thumbW) * math.Pow(zoomStep, float64(g.level))
	cell = max(min(gtx.Dp(unit.Dp(thumb)+2*gap), view), 1)
	if g.width > 0 {
		cell = max(min(gtx.Dp(g.width), view), 1)
	}
	cols = max(view/cell, 1)
	return cell, cols, (view - cols*cell) / 2
}

// keepPlace corrects the scroll position after the cells changed size.
func (g *grid) keepPlace(n, cols int, size image.Point) {
	pos, old := &g.list.Position, g.rows
	g.rows = g.layRows(n, cols)
	if g.cols != 0 && (g.cols != cols || g.size != size) && len(old) > 0 {
		at := min(pos.First, len(old)-1)
		for i, r := range old {
			if r.n > 0 && g.selected >= r.first && g.selected < r.first+r.n && i >= at && i < at+pos.Count {
				g.reveal = true
			}
		}
		row := g.rowOf(old[at].first)
		if old[at].title != "" && row > 0 {
			row-- // Its title.
		}
		pos.First = row
		pos.Offset = pos.Offset * size.Y / g.size.Y
	}
	g.cols, g.size = cols, size
}

// layout draws n cells and returns the cell the user opened, or -1. It uses the
// keyboard only if in is not nil.
func (g *grid) layout(gtx layout.Context, th *material.Theme, n int, in *keyInput, cell func(gtx layout.Context, i int)) int {
	g.list.Axis, g.edge = layout.Vertical, 0
	for len(g.clicks) < n {
		g.clicks = append(g.clicks, new(gesture.Click))
	}
	caption := g.caption
	if caption == 0 {
		caption = 64
	}
	view := gtx.Constraints.Max
	width, cols, left := g.columns(gtx)
	size := image.Pt(width, gtx.Dp(8)+textDp(gtx, caption))
	cgtx := gtx
	cgtx.Constraints.Max.X = size.X
	size.Y += thumbBox(cgtx).Y
	if g.tiles {
		size.Y = textDp(gtx, 100)
	}
	if g.height > 0 {
		size.Y = textDp(gtx, g.height)
	}
	g.keepPlace(n, cols, size)
	open := -1
	if n == 0 {
		return open
	}

	page, half := max(view.Y/size.Y, 1), max(view.Y/size.Y/2, 1)
	for in != nil {
		action, ok := in.next(gtx, keys.Left, keys.Right, keys.Up, keys.Down, keys.PageUp, keys.PageDown,
			keys.HalfUp, keys.HalfDown, keys.First, keys.Last, keys.RowStart, keys.RowEnd, keys.Select)
		if !ok {
			break
		}
		if !byKeys && action != keys.Select {
			byKeys = true
			switch action {
			case keys.Left, keys.Right, keys.Up, keys.Down:
				// The first key only shows where the user is.
				g.intoView(n)
				continue
			}
		}
		to := g.selected
		switch action {
		case keys.Left:
			to--
		case keys.Right:
			to++
		case keys.Up:
			if g.rows[g.rowOf(to)].first == 0 {
				g.edge = -1
			}
			to = g.upDown(to, -1, n)
		case keys.Down:
			if g.rowOf(to) == g.rowOf(n-1) {
				g.edge = 1
			}
			to = g.upDown(to, 1, n)
		case keys.PageUp:
			to = g.upDown(to, -page, n)
		case keys.PageDown:
			to = g.upDown(to, page, n)
		case keys.HalfUp:
			to = g.upDown(to, -half, n)
		case keys.HalfDown:
			to = g.upDown(to, half, n)
		case keys.RowStart:
			to = g.rows[g.rowOf(to)].first
		case keys.RowEnd:
			row := g.rows[g.rowOf(to)]
			to = row.first + row.n - 1
		case keys.First:
			to = 0
		case keys.Last:
			to = n - 1
		default:
			open = g.selected
			continue
		}
		g.sel(min(max(to, 0), n-1))
	}
	titleY := textDp(gtx, 36)
	height := func(r gridRow) int {
		if r.title != "" {
			return titleY
		}
		return size.Y
	}
	if g.reveal {
		g.reveal = false
		pos := &g.list.Position
		row := g.rowOf(g.selected)
		// The title goes with the first row below it.
		first := row
		if row > 0 && g.rows[row-1].title != "" {
			first--
		}
		top := -pos.Offset
		for i := pos.First; i < first; i++ {
			top += height(g.rows[i])
		}
		if first < pos.First {
			top = -1
		}
		if top < 0 {
			pos.First, pos.Offset = first, 0
		} else if (row > first && top+titleY+size.Y > view.Y) || (row == first && top+size.Y > view.Y) {
			pos.First, pos.Offset = row, min(size.Y-view.Y, 0)
		}
		pos.BeforeEnd = true
	}

	defer clip.Rect{Max: view}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &g.mouse)
	list := scrolling(th, &g.list)
	list.AnchorStrategy = material.Overlay // Else it would cut off the last column.
	list.Layout(gtx, len(g.rows), func(gtx layout.Context, row int) layout.Dimensions {
		if title := g.rows[row].title; title != "" {
			l := material.Label(th, 15, title)
			l.MaxLines, l.Font.Weight = 1, font.Bold
			lgtx := gtx
			x := left + gtx.Dp(gap)
			room := view.X - 2*x
			if g.tools != nil {
				room -= textDp(gtx, 130)
			}
			lgtx.Constraints = layout.Constraints{Max: image.Pt(max(room, 1), titleY)}
			at := op.Offset(image.Pt(x, textDp(gtx, 10))).Push(gtx.Ops)
			dims := l.Layout(lgtx)
			at.Pop()
			if root := g.rows[row].root; g.tools != nil && root != "" {
				lgtx.Constraints = layout.Constraints{Max: image.Pt(view.X, titleY)}
				g.tools(lgtx, root, x+dims.Size.X)
			}
			return layout.Dimensions{Size: image.Pt(view.X, titleY)}
		}
		for col := range g.rows[row].n {
			i := g.rows[row].first + col
			for {
				e, ok := g.clicks[i].Update(gtx.Source)
				if !ok {
					break
				}
				switch e.Kind {
				case gesture.KindPress:
					g.pressed = i + 1
				case gesture.KindClick:
					open = i
				}
			}
			at := op.Offset(image.Pt(left+col*size.X, 0)).Push(gtx.Ops)
			shape := corners(gtx, image.Rectangle{Max: size}, 8)
			area := shape.Push(gtx.Ops)
			if g.clicks[i].Hovered() {
				paint.Fill(gtx.Ops, colHover)
			}
			pointer.CursorPointer.Add(gtx.Ops)
			g.clicks[i].Add(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(size)
			cell(cgtx, i)
			if i == g.selected && !g.noFocus && (byKeys || g.always) {
				// Half of the line is outside the area.
				paint.FillShape(gtx.Ops, colAccent, clip.Stroke{Path: shape.Path(gtx.Ops), Width: float32(gtx.Dp(4))}.Op())
			}
			area.Pop()
			at.Pop()
		}
		return layout.Dimensions{Size: image.Pt(view.X, size.Y)}
	})
	if i := g.released(gtx); i >= 0 && i < n {
		open = i
	}
	if open >= 0 {
		g.selected, g.touched = open, true
	}
	return open
}

// released returns the cell that was clicked, or -1. Unlike a cell itself, it
// also sees a click during which the pointer slipped over the cell's edge, or
// the list scrolled. The pointer must have stayed close to where it was.
func (g *grid) released(gtx layout.Context) int {
	cell := -1
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &g.mouse, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			return cell
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Press:
			if e.Source == pointer.Touch || e.Buttons == pointer.ButtonPrimary {
				g.pressAt = e.Position
				byKeys = false
			}
		case pointer.Release:
			moved, slop := e.Position.Sub(g.pressAt), float32(gtx.Dp(24))
			if e.Source == pointer.Mouse && moved.X*moved.X+moved.Y*moved.Y <= slop*slop {
				cell = g.pressed - 1
			}
			g.pressed = 0
		case pointer.Cancel:
			g.pressed = 0
		}
	}
}
