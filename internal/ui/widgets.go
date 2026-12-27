package ui

import (
	"image"
	"image/color"
	"math"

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

	"cbzread/internal/pix"
)

var (
	colBg     = color.NRGBA{R: 0x18, G: 0x18, B: 0x1b, A: 0xff}
	colPanel  = color.NRGBA{R: 0x27, G: 0x27, B: 0x2a, A: 0xff}
	colHover  = color.NRGBA{R: 0x3f, G: 0x3f, B: 0x46, A: 0xff}
	colWhite  = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	colText   = color.NRGBA{R: 0xe4, G: 0xe4, B: 0xe7, A: 0xff}
	colDim    = color.NRGBA{R: 0xa1, G: 0xa1, B: 0xaa, A: 0xff}
	colAccent = color.NRGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 0xff}

	colSelection   = color.NRGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 0x60}
	colAccentHover = color.NRGBA{R: 0xfb, G: 0xbf, B: 0x24, A: 0xff}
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
	label   string
	primary bool // the main action of the page
	active  bool // stands for what is being shown
	click   gesture.Click
	clicked bool // in the current frame
}

func (b *button) layout(gtx layout.Context, th *material.Theme) layout.Dimensions {
	b.clicked = clicks(gtx, &b.click)
	gtx.Constraints.Min = image.Point{}
	macro := op.Record(gtx.Ops)
	l := material.Label(th, 14, b.label)
	l.MaxLines = 1
	inset := layout.Inset{Top: 6, Bottom: 6, Left: 14, Right: 14}
	if b.primary {
		l.TextSize, l.Color, l.Font.Weight = 16, colBg, font.Bold
		inset = layout.Inset{Top: 10, Bottom: 10, Left: 28, Right: 28}
	}
	dims := inset.Layout(gtx, l.Layout)
	call := macro.Stop()
	defer clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(6)).Push(gtx.Ops).Pop()
	bg := colPanel
	switch {
	case b.primary && b.click.Hovered():
		bg = colAccentHover
	case b.primary:
		bg = colAccent
	case b.click.Hovered() || b.active:
		bg = colHover
	}
	paint.Fill(gtx.Ops, bg)
	pointer.CursorPointer.Add(gtx.Ops)
	b.click.Add(gtx.Ops)
	call.Add(gtx.Ops)
	return dims
}

// header has a title between two groups of buttons. The status is next to the
// right one.
func (a *App) header(gtx layout.Context, title, status string, left, right []*button) layout.Dimensions {
	return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		var row []layout.FlexChild
		for _, b := range left {
			row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return b.layout(gtx, a.th)
				})
			}))
		}
		row = append(row,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(a.th, 18, title)
				l.MaxLines, l.Font.Weight = 1, font.Bold
				return layout.Inset{Left: 4, Right: 12}.Layout(gtx, l.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X /= 2
				l := material.Label(a.th, 14, status)
				l.MaxLines, l.Color = 1, colDim
				return l.Layout(gtx)
			}),
		)
		for _, b := range right {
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
func (a *App) withHeader(gtx layout.Context, title, status string, buttons []*button, body func(gtx layout.Context)) {
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.header(gtx, title, status, buttons, nil)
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

// thumbnail fills a grid cell with an image, a caption and a subtle line.
func (a *App) thumbnail(gtx layout.Context, img *pix.Image, err error, caption, sub string) {
	box := thumbBox(gtx)
	left := (gtx.Constraints.Max.X - box.X) / 2
	area := image.Rectangle{Max: box}.Add(image.Pt(left, gtx.Dp(8)))
	if img != nil {
		drawImage(gtx, img, center(pix.Fit(img.Size, box), area))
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

// grid is a scrolling grid of equal cells with a keyboard selection.
type grid struct {
	caption  unit.Dp // room for text below each thumbnail; 0 means the default
	list     widget.List
	clicks   []*gesture.Click // pointers, as Gio loses a press if its Click moves
	mouse    bool             // tag for presses anywhere in the grid
	pressed  int              // the cell where the button went down, plus one, or 0
	pressAt  f32.Point        // in the grid
	selected int
	touched  bool // the user has moved the selection
	reveal   bool // scroll to the selection in the next frame
	tiles    bool // cells have only text and are low
	vim      vim

	// level is the size of the thumbnails, in steps from the normal size.
	level int
	// The cells of the last frame, to keep the place when they change.
	cols  int
	size  image.Point
	wheel float32 // wheel movement towards the next step
	part  glide   // scrolling by less than a pixel
}

func (g *grid) sel(i int) {
	g.selected, g.touched, g.reveal = i, true, true
}

const (
	minLevel, maxLevel = -2, 5 // about 100 to 490 dp wide
)

func (g *grid) zoom(level int) { g.level = min(max(level, minLevel), maxLevel) }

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
	cols = max(view/cell, 1)
	return cell, cols, (view - cols*cell) / 2
}

// keepPlace corrects the scroll position after the cells changed size.
func (g *grid) keepPlace(cols int, size image.Point) {
	pos := &g.list.Position
	if g.cols != 0 && (g.cols != cols || g.size != size) {
		row := g.selected / g.cols
		if row >= pos.First && row < pos.First+pos.Count {
			g.reveal = true
		}
		pos.First = pos.First * g.cols / cols
		pos.Offset = pos.Offset * size.Y / g.size.Y
	}
	g.cols, g.size = cols, size
}

// layout draws n cells and returns the cell the user opened, or -1. It uses the
// keyboard only if keys is set.
func (g *grid) layout(gtx layout.Context, th *material.Theme, n int, keys bool, cell func(gtx layout.Context, i int)) int {
	g.list.Axis = layout.Vertical
	for len(g.clicks) < n {
		g.clicks = append(g.clicks, new(gesture.Click))
	}
	caption := g.caption
	if caption == 0 {
		caption = 64
	}
	view := gtx.Constraints.Max
	width, cols, left := g.columns(gtx)
	size := image.Pt(width, gtx.Dp(8+caption))
	cgtx := gtx
	cgtx.Constraints.Max.X = size.X
	size.Y += thumbBox(cgtx).Y
	if g.tiles {
		size.Y = gtx.Dp(100)
	}
	g.keepPlace(cols, size)
	open := -1
	if n == 0 {
		return open
	}

	page := max(view.Y/size.Y, 1) * cols
	half := max(view.Y/size.Y/2, 1) * cols
	for keys {
		name, mods, ok := pressed(gtx, vimFilters(
			key.Filter{Name: key.NameLeftArrow}, key.Filter{Name: key.NameRightArrow},
			key.Filter{Name: key.NameUpArrow}, key.Filter{Name: key.NameDownArrow},
			key.Filter{Name: "H"}, key.Filter{Name: "J"}, key.Filter{Name: "K"}, key.Filter{Name: "L"},
			key.Filter{Name: key.NamePageUp}, key.Filter{Name: key.NamePageDown},
			key.Filter{Name: key.NameHome}, key.Filter{Name: key.NameEnd},
			key.Filter{Name: "0"}, key.Filter{Name: "$", Optional: key.ModShift},
			key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})...)
		if !ok {
			break
		}
		to := g.selected
		switch g.vim.translate(gtx.Now, name, mods) {
		case "":
			continue
		case key.NameLeftArrow, "H":
			to--
		case key.NameRightArrow, "L":
			to++
		case key.NameUpArrow, "K":
			to -= cols
		case key.NameDownArrow, "J":
			to += cols
		case key.NamePageUp:
			to -= page
		case key.NamePageDown:
			to += page
		case halfUp:
			to -= half
		case halfDown:
			to += half
		case "0":
			to -= to % cols
		case "$":
			to += cols - 1 - to%cols
		case key.NameHome:
			to = 0
		case key.NameEnd:
			to = n - 1
		default:
			open = g.selected
			continue
		}
		g.sel(min(max(to, 0), n-1))
	}
	if g.reveal {
		g.reveal = false
		pos := &g.list.Position
		row := g.selected / cols
		top := (row-pos.First)*size.Y - pos.Offset
		if top < 0 {
			pos.First, pos.Offset = row, 0
		} else if top+size.Y > view.Y {
			pos.First, pos.Offset = row, min(size.Y-view.Y, 0)
		}
		pos.BeforeEnd = true
	}

	defer clip.Rect{Max: view}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &g.mouse)
	rows := (n + cols - 1) / cols
	material.List(th, &g.list).Layout(gtx, rows, func(gtx layout.Context, row int) layout.Dimensions {
		for col := range cols {
			i := row*cols + col
			if i >= n {
				break
			}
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
			area := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Push(gtx.Ops)
			if i == g.selected || g.clicks[i].Hovered() {
				paint.Fill(gtx.Ops, colHover)
			}
			pointer.CursorPointer.Add(gtx.Ops)
			g.clicks[i].Add(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(size)
			cell(cgtx, i)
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
