package main

import (
	"encoding/json"
	"log"
	"os"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/unit"

	"cbzread/internal/progress"
	"cbzread/internal/ui"
)

// runPicker lets the user pick a comic or a folder. Its sandbox allows it to see
// all names, which is why this is not a part of the reader, but not to read any
// comic or to use the network.
func runPicker() {
	parent := os.NewFile(3, "parent")
	var s setup
	if err := json.NewDecoder(parent).Decode(&s); err != nil {
		log.Fatal("cbzread did not start properly: ", err)
	}
	store, _ := progress.Open(s.Progress) // Only for the settings.
	app.ID = "cbzread"
	go func() {
		w := new(app.Window)
		// Many window managers let a window of a fixed size float.
		size := func(m unit.Metric, c *app.Config) {
			app.Size(760, 600)(m, c)
			app.MinSize(760, 600)(m, c)
			app.MaxSize(760, 600)(m, c)
		}
		w.Option(app.Title(s.Pick.Title()), size)
		p := ui.NewPicker(s.Pick, s.Start, s.Roots, w.Invalidate, func(path string) {
			if path != "" {
				json.NewEncoder(parent).Encode(picked{path})
			}
			w.Perform(system.ActionClose)
		})
		p.SetUsual(s.Downloads)
		p.Configure(s.Settings, store.View(), ui.Schemes{Tinty: s.Tinty, Config: s.Scheme})
		var ops op.Ops
		for {
			switch e := w.Event().(type) {
			case app.DestroyEvent:
				if e.Err != nil {
					log.Fatal(e.Err)
				}
				os.Exit(0)
			case app.FrameEvent:
				gtx := app.NewContext(&ops, e)
				p.Layout(gtx)
				e.Frame(gtx.Ops)
			}
		}
	}()
	app.Main()
}
