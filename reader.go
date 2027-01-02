package main

import (
	"fmt"
	"log"
	"os"
	"slices"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"

	"cbzread/internal/comic"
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
		s.Problems = append(s.Problems, fmt.Sprintf("Your reading progress will not be saved, because %s is damaged: %v", s.Progress, err))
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
		all = append(all, ui.Source{Name: s.Name, Fixed: s.Fixed, Open: func() (*opds.Client, error) {
			a, err := l.ask(request{Do: doAddress, Index: i})
			if err != nil {
				return nil, err
			}
			return opds.New(a.Address, s.AllowHTTP)
		}})
	}
	return all
}

func show(l *link, s setup, store *progress.Store, schemes <-chan theme.Palette) error {
	w := new(app.Window)
	w.Option(app.Title("cbzread"), app.Size(1100, 800), app.MinSize(360, 320))
	mode := app.Windowed
	// change asks for something that may need another reader, and says if so.
	change := func(do string) func(int) (bool, error) {
		return func(i int) (bool, error) {
			a, err := l.ask(request{Do: do, Index: i})
			return a.Changed, err
		}
	}
	others := &outside{l: l, index: map[string]int{}}
	comic.SetOutside(others)
	// add asks for a folder. It was not there when the sandbox was made.
	add := func(do string) func() (ui.Added, error) {
		return func() (ui.Added, error) {
			a, err := l.ask(request{Do: do})
			if a.Folder != "" && !slices.Contains(s.Roots, a.Folder) {
				others.add(a.Folder, a.Index)
			}
			return ui.Added{Folder: a.Folder, Index: a.Index}, err
		}
	}
	u := ui.New(s.Roots, store, ui.Host{
		Invalidate: w.Invalidate,
		SetTitle:   func(s string) { w.Option(app.Title(s)) },
		ToggleFullscreen: func() {
			if mode == app.Fullscreen {
				w.Option(app.Windowed.Option())
			} else {
				w.Option(app.Fullscreen.Option())
			}
		},
		Quit:   func() { w.Perform(system.ActionClose) },
		Choose: add(doOpen), AddFolder: add(doAddFolder), ForgetFolder: change(doForgetFolder), KeepFolder: change(doKeepFolder),
		AddServer: change(doAddServer), EditServer: change(doEditServer), ForgetServer: change(doForgetServer), KeepServer: change(doKeepServer),
		PickDownloads: func() (ui.Added, error) {
			a, err := l.ask(request{Do: doDownloads})
			if a.Folder != "" && a.Index >= 0 && !slices.Contains(s.Roots, a.Folder) {
				others.add(a.Folder, a.Index)
			}
			return ui.Added{Folder: a.Folder, Index: a.Index}, err
		},
		PickOnce: func() (ui.Added, error) {
			a, err := l.ask(request{Do: doDownloadOnce})
			return ui.Added{Folder: a.Folder, Index: a.Index}, err
		},
		NewDownload: l.newDownload,
		KeepShown:   change(doKeepShown), Restart: change(doRestart),
		Schemes: func() ([]string, error) {
			a, err := l.ask(request{Do: doSchemes})
			return a.Names, err
		},
		Scheme: func(name string) (*theme.Palette, error) {
			a, err := l.ask(request{Do: doScheme, Name: name})
			return a.Scheme, err
		},
		SchemeFile: func() (*theme.Palette, error) {
			a, err := l.ask(request{Do: doSchemeFile})
			return a.Scheme, err
		},
	})
	defer u.Close()
	u.Configure(s.Settings, ui.Schemes{Tinty: s.Tinty, Config: s.Scheme}, s.Problems)
	u.SetSources(sources(l, s.Servers), s.Restore, len(s.Roots) > 0)
	u.SetLibrary(ui.Library{
		Folders: s.Folders, Fixed: s.FixedFolders, Schemes: s.Schemes, ConfigPath: s.ConfigPath,
		Downloads: s.Downloads, FixedDownloads: s.FixedDownloads,
		Wrong: s.Wrong, Keep: s.Keep, Beside: s.Beside, Tab: s.Tab, Named: !s.Restore,
	})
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
