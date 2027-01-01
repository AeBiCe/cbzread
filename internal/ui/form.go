package ui

import (
	"image"
	"image/color"
	"strings"
	"sync"

	"gioui.org/font/gofont"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"cbzread/internal/keys"
	"cbzread/internal/progress"
	"cbzread/internal/settings"
)

// ServerDraft is what the user filled in for a server.
type ServerDraft struct {
	Name      string
	Address   string
	Command   string // prints the address, if that is not given
	AllowHTTP bool
	Known     bool // there is an address already, which is used if none is given
	Anyway    bool // save it even if it does not answer
}

// ServerResult is what became of it.
type ServerResult struct {
	Found       string // what is on the server, if it was saved
	Err         string
	Unreachable bool // it can be saved anyway
}

// ServerForm lets the user add or change a server. It is the whole content of a
// window, and must be used from one goroutine.
type ServerForm struct {
	th         *material.Theme
	invalidate func()
	save       func(ServerDraft) ServerResult
	close      func()
	scale      float32

	draft                  ServerDraft
	name, address, command widget.Editor
	byAddress, byCommand   button
	http                   button
	ok, anyway, cancel     button
	useCommand             bool
	started                bool
	busy                   bool
	result                 ServerResult

	mu    sync.Mutex // guards inbox
	inbox []func()
}

// NewServerForm starts with what is known already. To save, it calls save in the
// background, and close when the user is done.
func NewServerForm(d ServerDraft, invalidate func(), save func(ServerDraft) ServerResult, close func()) *ServerForm {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	f := &ServerForm{
		th: th, invalidate: invalidate, save: save, close: close, scale: 1, draft: d, useCommand: d.Command != "",
		byAddress: button{label: "The address"}, byCommand: button{label: "A command that prints it"}, http: button{},
		ok: button{primary: true, small: true}, anyway: button{label: "Save anyway"}, cancel: button{label: "Cancel"},
	}
	for _, e := range []*widget.Editor{&f.name, &f.address, &f.command} {
		e.SingleLine, e.Submit, e.MaxLen = true, true, 4000
	}
	f.name.SetText(d.Name)
	f.command.SetText(d.Command)
	darkColors.use(th)
	return f
}

// Configure sets the theme. It must be called before Layout.
func (f *ServerForm) Configure(config settings.Settings, stored progress.View, schemes Schemes) {
	s := config.Over(stored.Settings)
	schemes.Chosen, schemes.name, f.scale = stored.Scheme, config.Theme, textScale(s.TextSize)
	schemes.colors(s.Theme).use(f.th)
	useCorners(s.RoundedCorners)
	tipKeys = keys.NewMap()
}

// unsafeHTTP reports whether the server needs the user's permission to be used
// without encryption.
func (f *ServerForm) unsafeHTTP() bool {
	return f.useCommand || f.draft.AllowHTTP || strings.HasPrefix(strings.ToLower(strings.TrimSpace(f.address.Text())), "http://")
}

func (f *ServerForm) submit(anyway bool) {
	if f.busy || f.result.Found != "" {
		return
	}
	d := ServerDraft{Name: f.name.Text(), AllowHTTP: f.draft.AllowHTTP, Anyway: anyway}
	if f.useCommand {
		d.Command = f.command.Text()
	} else {
		d.Address = f.address.Text()
	}
	f.busy, f.result = true, ServerResult{}
	go func() {
		r := f.save(d)
		f.mu.Lock()
		f.inbox = append(f.inbox, func() {
			f.busy, f.result = false, r
			if r.Err == "" && r.Found == "" {
				f.close() // Saved without having tried it.
			}
		})
		f.mu.Unlock()
		f.invalidate()
	}()
}

// Layout handles input and draws one frame.
func (f *ServerForm) Layout(gtx layout.Context) {
	f.mu.Lock()
	inbox := f.inbox
	f.inbox = nil
	f.mu.Unlock()
	for _, do := range inbox {
		do()
	}
	gtx.Metric.PxPerSp *= f.scale
	if !f.started {
		f.started = true
		gtx.Execute(key.FocusCmd{Tag: &f.name})
	}
	done := f.result.Found != ""
	for {
		name, _, ok := pressed(gtx, key.Filter{Name: key.NameEscape}, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
		if !ok {
			break
		}
		if done || name == key.NameEscape {
			f.close()
			return
		}
		f.submit(false)
	}
	for _, e := range []*widget.Editor{&f.name, &f.address, &f.command} {
		for {
			ev, ok := e.Update(gtx)
			if !ok {
				break
			}
			switch ev.(type) {
			case widget.SubmitEvent:
				if done {
					f.close()
					return
				}
				f.submit(false)
			case widget.ChangeEvent:
				f.result = ServerResult{} // It was about something else.
			}
		}
	}
	paint.Fill(gtx.Ops, colBg)
	f.byAddress.active, f.byCommand.active = !f.useCommand, f.useCommand
	label := func(s string, size unit.Sp, c color.NRGBA, top unit.Dp) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if s == "" {
				return layout.Dimensions{}
			}
			l := material.Label(f.th, size, s)
			l.Color = c
			return layout.Inset{Top: top, Bottom: 6}.Layout(gtx, l.Layout)
		})
	}
	field := func(e *widget.Editor, hint string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return searchBar(gtx, f.th, e, hint, gtx.Focused(e)) })
	}
	row := func(buttons ...*button) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			var all []layout.FlexChild
			for _, b := range buttons {
				all = append(all, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return b.layout(gtx, f.th) })
				}))
			}
			return layout.Flex{}.Layout(gtx, all...)
		}
	}
	fields := []layout.FlexChild{
		label("Name", 14, colText, 0), field(&f.name, "Kavita"),
		label("How to reach it", 14, colText, 18), layout.Rigid(row(&f.byAddress, &f.byCommand)),
		layout.Rigid(layout.Spacer{Height: 8}.Layout),
	}
	if f.useCommand {
		fields = append(fields, field(&f.command, "pass show kavita"),
			label("For a password manager. The command runs each time you open the server, and prints the OPDS address.", 12, colDim, 6))
	} else {
		hint, note := "https://…/api/opds/…", "In Kavita, it is under your account's settings, as the OPDS URL. It works like a password: cbzread keeps it in a file that only you can read."
		if f.draft.Known {
			hint, note = "The same as now", "Leave this empty to keep the address that you gave before."
		}
		fields = append(fields, field(&f.address, hint), label(note, 12, colDim, 6))
	}
	if f.unsafeHTTP() {
		f.http.label, f.http.active = "Allow http://: off", f.draft.AllowHTTP
		if f.draft.AllowHTTP {
			f.http.label = "Allow http://: on"
		}
		fields = append(fields, label("", 12, colDim, 0), layout.Rigid(layout.Spacer{Height: 8}.Layout), layout.Rigid(row(&f.http)),
			label("Without https://, anyone on the network between you and the server can read your key. Only do this at home.", 12, colDim, 6))
	}
	switch {
	case f.busy:
		fields = append(fields, label("Connecting…", 14, colText, 14))
	case f.result.Err != "":
		fields = append(fields, label(sentence(f.result.Err), 14, colAccent, 14))
	case done:
		fields = append(fields, label(f.result.Found+".", 14, colText, 14), label("The server is in your library now.", 14, colText, 0))
	}
	f.ok.label = "Connect and save"
	if done {
		f.ok.label = "Done"
	}
	buttons := []*button{&f.cancel, &f.ok}
	if done {
		buttons = buttons[1:]
	} else if f.result.Unreachable && !f.busy {
		buttons = []*button{&f.cancel, &f.anyway, &f.ok}
	}
	f.cancel.clicked, f.ok.clicked, f.anyway.clicked, f.http.clicked, f.byAddress.clicked, f.byCommand.clicked = false, false, false, false, false, false
	layout.UniformInset(20).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				size := gtx.Constraints.Max
				gtx.Constraints.Min = image.Pt(size.X, 0)
				layout.Flex{Axis: layout.Vertical}.Layout(gtx, fields...)
				return layout.Dimensions{Size: size}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.E.Layout(gtx, row(buttons...)) }),
		)
	})
	switch {
	case f.cancel.clicked, done && f.ok.clicked:
		f.close()
	case f.ok.clicked:
		f.submit(false)
	case f.anyway.clicked:
		f.submit(true)
	case f.http.clicked:
		f.draft.AllowHTTP, f.result = !f.draft.AllowHTTP, ServerResult{}
		f.invalidate()
	case f.byAddress.clicked || f.byCommand.clicked:
		f.useCommand, f.result = f.byCommand.clicked, ServerResult{}
		f.invalidate()
	}
}
