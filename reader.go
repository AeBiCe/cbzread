package main

import (
	"log"
	"os"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"

	"cbzread/internal/opds"
	"cbzread/internal/progress"
	"cbzread/internal/theme"
	"cbzread/internal/ui"
)

// runReader shows the window. This is the process in the sandbox.
func runReader() {
	parent := os.NewFile(3, "parent")
	schemes := make(chan theme.Palette, 1)
	l, s, err := newLink(parent, func(p theme.Palette) { schemes <- p })
	if err != nil {
		log.Fatal("cbzread did not start properly: ", err)
	}
	store, err := progress.Open(s.Progress)
	if err != nil {
		log.Printf("progress will not be saved: %s: %v", s.Progress, err)
	}
	app.ID = "cbzread"
	go func() {
		if err := show(l, s, store, schemes); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	app.Main()
}

func sources(l *link, servers []serverName) []ui.Source {
	var all []ui.Source
	for i, s := range servers {
		all = append(all, ui.Source{Name: s.Name, Open: func() (*opds.Client, error) {
			address, err := l.ask(request{Address: true, Server: i})
			if err != nil {
				return nil, err
			}
			return opds.New(address, s.AllowHTTP)
		}})
	}
	return all
}

func show(l *link, s setup, store *progress.Store, schemes <-chan theme.Palette) error {
	w := new(app.Window)
	w.Option(app.Title("cbzread"), app.Size(1100, 800))
	mode := app.Windowed
	u := ui.New(s.Roots, s.Empty, store, ui.Host{
		Invalidate: w.Invalidate,
		SetTitle:   func(s string) { w.Option(app.Title(s)) },
		ToggleFullscreen: func() {
			if mode == app.Fullscreen {
				w.Option(app.Windowed.Option())
			} else {
				w.Option(app.Fullscreen.Option())
			}
		},
		Quit: func() { w.Perform(system.ActionClose) },
		Choose: func() error {
			_, err := l.ask(request{})
			return err
		},
	})
	defer u.Close()
	u.Configure(s.Settings, ui.Schemes{Tinty: s.Tinty, Config: s.Scheme}, s.Problems)
	u.SetSources(sources(l, s.Servers), s.Restore, len(s.Roots) > 0)
	go func() {
		for p := range schemes {
			u.SetTinty(p)
		}
	}()
	focused := false
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.ConfigEvent:
			mode = e.Config.Mode
			if e.Config.Focused && !focused {
				u.Focused()
			}
			focused = e.Config.Focused
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			u.Layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}
