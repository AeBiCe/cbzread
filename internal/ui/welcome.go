package ui

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"sync"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
)

// logoShape is the logo in white.
//
//go:embed logo.png
var logoShape []byte

var logo struct {
	sync.Mutex
	color color.NRGBA
	op    paint.ImageOp
}

// logoIn returns the logo in a color.
func logoIn(c color.NRGBA) paint.ImageOp {
	logo.Lock()
	defer logo.Unlock()
	if logo.color == c {
		return logo.op
	}
	img, err := png.Decode(bytes.NewReader(logoShape))
	if err != nil {
		panic(err) // It is part of the program.
	}
	shape := img.(*image.NRGBA)
	for i := 0; i < len(shape.Pix); i += 4 {
		shape.Pix[i], shape.Pix[i+1], shape.Pix[i+2] = c.R, c.G, c.B
	}
	logo.color, logo.op = c, paint.NewImageOp(shape)
	return logo.op
}

// welcome is what the library shows before there is anything in it: what can be
// added.
func (a *App) welcome(gtx layout.Context, what, detail string) layout.Dimensions {
	size := gtx.Constraints.Max
	gtx.Constraints.Min = image.Point{}
	space := func(h int) layout.FlexChild {
		return layout.Rigid(func(layout.Context) layout.Dimensions { return layout.Dimensions{Size: image.Pt(0, h)} })
	}
	label := func(l material.LabelStyle, c color.NRGBA) layout.FlexChild {
		l.Color = c
		return layout.Rigid(l.Layout)
	}
	title := material.Label(a.th, 30, what)
	if size.X < textDp(gtx, 500) {
		title.TextSize = 22
	}
	title.Font.Weight = font.Bold
	text := material.Label(a.th, 14, detail)
	text.LineHeight = 22
	file := material.Label(a.th, 12, "If you prefer a file, both can also be listed in "+a.lib.ConfigPath)
	file.LineHeight = 18
	var rows []layout.FlexChild
	if size.Y > gtx.Dp(560) {
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(72), gtx.Dp(72)))
			return widget.Image{Src: logoIn(colTitle), Fit: widget.Contain}.Layout(gtx)
		}), space(gtx.Dp(28)))
	}
	rows = append(rows, label(title, colTitle), space(gtx.Dp(8)), label(text, colDim), space(gtx.Dp(28)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.bigButton(gtx, &a.lib.addFolder, iconFolder, "Comics on this computer", firstKey(keys.Select))
		}), space(gtx.Dp(10)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.bigButton(gtx, &a.lib.addServer, iconServer, "Kavita, Komga, Codex or another with OPDS", "")
		}), space(gtx.Dp(28)), label(file, colDim))
	gtx.Constraints.Max.X = max(min(textDp(gtx, 440), size.X-2*pageMargin(gtx)), 1)
	macro := op.Record(gtx.Ops)
	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	call := macro.Stop()
	// Slightly above the middle looks like the middle.
	defer op.Offset(image.Pt((size.X-gtx.Constraints.Max.X)/2, max((size.Y-dims.Size.Y)*9/20, 0))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

// bigButton has an icon, and explains itself.
func (a *App) bigButton(gtx layout.Context, b *button, sign icon, detail, key string) layout.Dimensions {
	b.click.update(gtx)
	b.clicked, b.seen = clicks(gtx, &b.click.Click), gtx.Now
	size := image.Pt(gtx.Constraints.Max.X, textDp(gtx, 66))
	r := image.Rectangle{Max: size}
	bg, title, text, back := colRaised, colTitle, colDim, colChosen
	if b.primary {
		bg, title, text, back = colAccent, colOnAccent, colOnAccent, colOnAccent
		back.A = 0x28
	}
	if b.click.Hovered() {
		if bg = colHover; b.primary {
			bg = colAccentHover
		}
	}
	shape := corners(gtx, r, 8)
	fillShape(gtx, shape.Op(gtx.Ops), bg)
	if !b.primary {
		outline(gtx, r, 8, colChosen)
	}
	s, x := textDp(gtx, 22), gtx.Dp(16)
	sign(gtx, image.Rect(x, (size.Y-s)/2, x+s, (size.Y+s)/2), title)
	macro := op.Record(gtx.Ops)
	cap := keycap(gtx, a.th, key, back, title).Size
	call := macro.Stop()
	at := op.Offset(image.Pt(size.X-cap.X-gtx.Dp(16), (size.Y-cap.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	at.Pop()

	left := x + s + gtx.Dp(14)
	tgtx := gtx
	tgtx.Constraints = layout.Constraints{Max: image.Pt(max(size.X-left-cap.X-gtx.Dp(24), 1), size.Y)}
	name, more := material.Label(a.th, 14, b.label), material.Label(a.th, 13, detail)
	name.Color, name.Font.Weight, name.MaxLines = title, font.SemiBold, 1
	more.Color, more.MaxLines = text, 1
	macro = op.Record(gtx.Ops)
	dims := layout.Flex{Axis: layout.Vertical}.Layout(tgtx, layout.Rigid(name.Layout), layout.Rigid(layout.Spacer{Height: 2}.Layout), layout.Rigid(more.Layout))
	call = macro.Stop()
	at = op.Offset(image.Pt(left, (size.Y-dims.Size.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	at.Pop()

	defer clip.Rect(r).Push(gtx.Ops).Pop()
	pointer.CursorPointer.Add(gtx.Ops)
	b.click.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}
