package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/unit"

	"cbzread/internal/config"
	"cbzread/internal/opds"
	"cbzread/internal/progress"
	"cbzread/internal/sandbox"
	"cbzread/internal/ui"
)

// The address of a server is a secret, and the command that prints one runs
// outside any sandbox. So the reader, which a comic or a server might take over,
// has no part in adding a server. The user fills in a form that is a process of
// its own, and the parent saves it. Before that it tries the address, which is
// again left to another process, because the answer may be hostile.

// askServer lets the user fill in the form for a server, or change the given one.
// It reports whether anything was saved.
func (p *session) askServer(old *config.Server) (changed bool, err error) {
	draft := ui.ServerDraft{}
	if old != nil {
		draft = ui.ServerDraft{Name: old.Name, Command: joinCommand(old.URLCommand), AllowHTTP: old.AllowHTTP, Known: old.URL != ""}
	}
	conn, wait, err := p.dialog(asForm, rules(p.exe, setup{}, nil), setup{Form: draft})
	if err != nil {
		return false, err
	}
	defer conn.Close()
	limited := &io.LimitedReader{R: conn}
	dec := json.NewDecoder(limited)
	for {
		limited.N = 64 << 10
		var in ui.ServerDraft
		if dec.Decode(&in) != nil {
			break // The window is closed.
		}
		srv, found, err := p.saveServer(old, in)
		a := ui.ServerResult{Found: found}
		if err != nil {
			a.Err = err.Error()
			a.Unreachable = errors.As(err, new(*unreachable))
		} else {
			old, changed = &srv, true
			p.setTab(srv.Name)
		}
		if json.NewEncoder(conn).Encode(a) != nil {
			break
		}
	}
	if err := wait(); err != nil {
		return changed, fmt.Errorf("the form failed: %w", err)
	}
	return changed, nil
}

// unreachable means that the server may be right, but did not answer properly.
type unreachable struct{ error }

// saveServer checks what the user filled in, tries it, and saves it. It returns
// what was found on the server.
func (p *session) saveServer(old *config.Server, in ui.ServerDraft) (config.Server, string, error) {
	srv, err := serverFrom(old, in)
	if err != nil {
		return srv, "", err
	}
	for i, o := range p.settings.Servers {
		if o.Name == srv.Name && p.setup.Servers[i].Fixed {
			return srv, "", fmt.Errorf("there is already a server called %q in config.json", srv.Name)
		}
	}
	found := ""
	if !in.Anyway {
		address, err := srv.Address()
		if err == nil {
			found, err = p.probe(address, srv.AllowHTTP)
		}
		if err != nil {
			return srv, "", &unreachable{err}
		}
	}
	name := ""
	if old != nil {
		name = old.Name
	}
	return srv, found, p.change(func(a *config.Added) error { return a.PutServer(name, srv) })
}

// serverFrom turns the form into settings. Without an address, the one that is
// known stays.
func serverFrom(old *config.Server, in ui.ServerDraft) (config.Server, error) {
	srv := config.Server{Name: strings.TrimSpace(in.Name), URL: strings.TrimSpace(in.Address), AllowHTTP: in.AllowHTTP}
	command, err := splitCommand(in.Command)
	if err != nil {
		return srv, err
	}
	srv.URLCommand = command
	if srv.URL == "" && len(command) == 0 && old != nil {
		srv.URL = old.URL
	}
	if srv.URL != "" && len(command) > 0 {
		return srv, errors.New("either an address or a command is needed, not both")
	}
	if srv.URL == "" && len(command) == 0 {
		return srv, errors.New("the address is missing")
	}
	if srv.URL != "" {
		u, err := url.Parse(srv.URL)
		switch {
		case err != nil || u.Host == "" || !slices.Contains([]string{"http", "https"}, u.Scheme):
			// The error of url.Parse contains the address.
			return srv, errors.New("the address is not complete; it starts with https://")
		case u.Scheme == "http" && !srv.AllowHTTP:
			return srv, errors.New("the address starts with http://, so anyone on the network can read it and your key; use https:// or allow this below")
		case srv.Name == "":
			srv.Name = u.Hostname()
		}
	}
	if len([]rune(srv.Name)) > 60 || strings.ContainsFunc(srv.Name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return srv, errors.New("the name is too long, or has characters that cannot be shown")
	}
	return srv, srv.Check()
}

// splitCommand takes a command apart as a shell would, but without doing anything
// else that a shell does.
func splitCommand(s string) ([]string, error) {
	var all []string
	var word strings.Builder
	quote, in, escaped := rune(0), false, false
	for _, r := range s {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, in = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, in = r, true
		case unicode.IsSpace(r):
			if in {
				all = append(all, word.String())
				word.Reset()
			}
			in = false
		default:
			word.WriteRune(r)
			in = true
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("a quote in the command is not closed")
	}
	if in {
		all = append(all, word.String())
	}
	return all, nil
}

// joinCommand is the reverse of splitCommand.
func joinCommand(all []string) string {
	var out []string
	for _, s := range all {
		if s == "" || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`"'\`, r) }) {
			s = "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// probed is what the process that tries an address sends back.
type probed struct{ Found, Err string }

// trial is what it gets.
type trial struct {
	Address   string
	AllowHTTP bool
}

// probeTimeout is how long a server has to answer.
const probeTimeout = 30 * time.Second

// probe tries a server's address and says what is there.
func (p *parent) probe(address string, allowHTTP bool) (string, error) {
	conn, wait, err := start(p.exe, asProbe, probeRules(p.exe, address), p.confined)
	if err != nil {
		return "", fmt.Errorf("could not try the address: %w", err)
	}
	defer conn.Close()
	go json.NewEncoder(conn).Encode(trial{address, allowHTTP})
	var r probed
	decoded := json.NewDecoder(io.LimitReader(conn, 64<<10)).Decode(&r)
	if err := wait(); err != nil || decoded != nil {
		return "", errors.New("could not try the address")
	}
	if r.Err != "" {
		return "", errors.New(r.Err)
	}
	return r.Found, nil
}

// probeRules allow connections to the server and nothing else: no window, and none
// of the user's files.
func probeRules(exe, address string) sandbox.Rules {
	r := rules(exe, setup{}, []config.Server{{URL: address}})
	r.Socket = slices.DeleteFunc(r.Socket, func(s string) bool { return s == waylandSocket() })
	r.Device = []string{"/dev/null"}
	return r
}

// runProbe is the process that tries an address.
func runProbe() {
	time.AfterFunc(probeTimeout+5*time.Second, func() { os.Exit(1) })
	parent := os.NewFile(3, "parent")
	var t trial
	if err := json.NewDecoder(parent).Decode(&t); err != nil {
		log.Fatal("cbzread did not start properly: ", err)
	}
	found, err := tryServer(t)
	r := probed{Found: found}
	if err != nil {
		r.Err = err.Error()
	}
	json.NewEncoder(parent).Encode(r)
}

func tryServer(t trial) (string, error) {
	c, err := opds.New(t.Address, t.AllowHTTP)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	feed, err := c.Feed(ctx, c.Root())
	if err != nil {
		return "", err
	}
	title := feed.Title
	if r := []rune(title); len(r) > 60 {
		title = string(r[:60])
	}
	var names []string
	for _, e := range feed.Entries {
		if len(names) < 4 && e.Info.Title != "" {
			names = append(names, e.Info.Title)
		}
	}
	switch {
	case len(feed.Entries) == 0:
		return "", errors.New("the server answered, but has nothing to show at this address")
	case title == "":
		title = "a catalog"
	}
	text := "Found " + title
	if len(names) > 0 {
		text += " with " + strings.Join(names, ", ")
		if len(feed.Entries) > len(names) {
			text += " and more"
		}
	}
	return text, nil
}

// runForm shows the form for a server.
func runForm() {
	parent := os.NewFile(3, "parent")
	dec := json.NewDecoder(parent)
	var s setup
	if err := dec.Decode(&s); err != nil {
		log.Fatal("cbzread did not start properly: ", err)
	}
	store, _ := progress.Open(s.Progress) // Only for the settings.
	app.ID = "cbzread"
	go func() {
		w := new(app.Window)
		size := func(m unit.Metric, c *app.Config) { // Of a fixed size, like the picker.
			app.Size(600, 560)(m, c)
			app.MinSize(600, 560)(m, c)
			app.MaxSize(600, 560)(m, c)
		}
		title := "Add a server"
		if s.Form.Name != "" {
			title = "Change a server"
		}
		w.Option(app.Title(title), size)
		f := ui.NewServerForm(s.Form, w.Invalidate, func(d ui.ServerDraft) ui.ServerResult {
			var r ui.ServerResult
			if err := errors.Join(json.NewEncoder(parent).Encode(d), dec.Decode(&r)); err != nil {
				return ui.ServerResult{Err: errNoParent.Error()}
			}
			return r
		}, func() { w.Perform(system.ActionClose) })
		f.Configure(s.Settings, store.View(), ui.Schemes{Tinty: s.Tinty, Config: s.Scheme})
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
				f.Layout(gtx)
				e.Frame(gtx.Ops)
			}
		}
	}()
	app.Main()
}
