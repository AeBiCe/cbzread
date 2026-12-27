// Command cbzread is a small comic book reader.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"

	"cbzread/internal/config"
	"cbzread/internal/opds"
	"cbzread/internal/progress"
	"cbzread/internal/theme"
	"cbzread/internal/ui"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("cbzread: ")
	cfgPath, err := config.Path()
	if err != nil {
		log.Fatal(err)
	}
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), `Usage: cbzread [file.cbz or folder]...

Without arguments, cbzread shows the folders and servers listed in
%s, for example:

  {
    "folders": ["~/Comics"],
    "servers": [{"name": "Kavita", "url": "https://..."}]
  }
`, cfgPath)
	}
	flag.Parse()
	roots := flag.Args()
	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	if len(roots) == 0 {
		roots = cfg.Folders
	}
	empty := "No CBZ files found."
	if len(roots) == 0 {
		empty = "No comic folders yet.\n\nStart cbzread with a file or folder, or list your folders in\n" +
			cfgPath + "\n\n" + `{"folders": ["~/Comics"]}`
	}
	store := openProgress()
	app.ID = "cbzread"
	go func() {
		if err := run(roots, empty, cfg, store); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	app.Main()
}

func sources(cfg config.Config) []ui.Source {
	var all []ui.Source
	for _, s := range cfg.Servers {
		all = append(all, ui.Source{Name: s.Name, Open: func() (*opds.Client, error) {
			address, err := s.Address()
			if err != nil {
				return nil, err
			}
			return opds.New(address, s.AllowHTTP)
		}})
	}
	return all
}

// themes reads tinty's scheme and the one in the settings, if there are any.
func themes(name string) (s ui.Schemes, wrong []string) {
	tinty := theme.FindTinty()
	p, err := tinty.Current()
	if err == nil {
		s.Tinty = &p
	}
	switch {
	case name == "" || name == "default" || name == "light":
		return s, nil
	case name == "tinty":
	case theme.IsScheme(name):
		p, err = tinty.Scheme(name)
		s.Config = &p
	default:
		p, err = theme.Load(name)
		s.Config = &p
	}
	if err != nil {
		s.Config = nil
		wrong = append(wrong, "Cannot use the theme in config.json: "+err.Error())
	}
	return s, wrong
}

func openProgress() *progress.Store {
	path, err := progress.DefaultPath()
	if err != nil {
		log.Print("progress will not be saved: ", err)
	}
	store, err := progress.Open(path)
	if err != nil {
		log.Printf("progress will not be saved: %s: %v", path, err)
	}
	return store
}

func run(roots []string, empty string, cfg config.Config, store *progress.Store) error {
	w := new(app.Window)
	w.Option(app.Title("cbzread"), app.Size(1100, 800))
	mode := app.Windowed
	u := ui.New(roots, empty, store, ui.Host{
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
	})
	defer u.Close()
	schemes, wrong := themes(cfg.Theme)
	u.Configure(cfg.Settings, schemes, wrong)
	u.SetSources(sources(cfg), flag.NArg() == 0, len(roots) > 0)
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.ConfigEvent:
			mode = e.Config.Mode
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			u.Layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}
