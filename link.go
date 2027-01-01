package main

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sync"

	"cbzread/internal/settings"
	"cbzread/internal/theme"
	"cbzread/internal/ui"
)

// setup is the first thing that the parent sends to each of its children.
type setup struct {
	Roots    []string // folders and files to show
	Servers  []serverName
	Restore  bool // show the tab last used
	Progress string
	Settings settings.Settings // from the config file
	Tinty    *theme.Palette    // what tinty has applied, if anything
	Scheme   *theme.Palette    // the one named in the config file, if any
	Schemes  bool              // whether tinty has others to choose from
	Problems []string

	ConfigPath string
	Wrong      string // why the config file cannot be used, if so
	// Folders are those of the library, with what is in the config file first.
	// Only the others can be removed in the program.
	Folders      []string
	FixedFolders int
	Tab          string   // the tab to show, if it is not the one last used
	New          string   // the folder that was just added
	Keep         bool     // whether the user can add what is shown to the library
	Beside       []string // the other comics in the folder of the one in Roots

	// For the picker:
	Start string // the folder that it shows first
	Pick  ui.PickKind
	// For the form to add a server, with what is known about it:
	Form ui.ServerDraft
}

type serverName struct {
	Name      string
	AllowHTTP bool
	Fixed     bool // it is in the config file
}

// These are the things that the reader can ask of the parent.
const (
	doAddress      = "address"       // of a server
	doOpen         = "open"          // let the user pick a comic for another window, or a folder for the library
	doRestart      = "restart"       // start again when this reader has ended
	doAddFolder    = "add folder"    // let the user pick one for the library
	doForgetFolder = "forget folder" // remove one that the user added
	doKeepFolder   = "keep folder"   // and put it back
	doAddServer    = "add server"    // let the user fill in the form for one
	doEditServer   = "edit server"
	doForgetServer = "forget server"
	doKeepServer   = "keep server"
	doKeepShown    = "keep shown" // add the folder that this window shows
	doSchemes      = "schemes"    // the names of those that tinty has
	doScheme       = "scheme"     // the colors of one
	doSchemeFile   = "scheme file"
)

// request is what the reader can ask of the parent. The parent must not trust
// it: comics and servers might have taken over the reader. So it cannot name a
// folder, a server's address or a command. Those only come from the picker and
// the form, which have never seen a comic or a server.
type request struct {
	ID    int
	Do    string
	Index int    // of a folder or server in the setup
	Name  string // of a scheme
}

// reply answers the request with the same ID. With ID 0, it is instead the news
// that tinty has applied another scheme.
type reply struct {
	ID      int
	Address string         `json:",omitempty"`
	Err     string         `json:",omitempty"`
	Changed bool           `json:",omitempty"` // the reader has to start again for it
	Names   []string       `json:",omitempty"`
	Scheme  *theme.Palette `json:",omitempty"`
}

// picked is what the picker sends. The path is empty if the user changed their
// mind.
type picked struct{ Path string }

// link is the reader's end of the connection.
type link struct {
	mu      sync.Mutex
	enc     *json.Encoder
	last    int
	waiting map[int]chan reply
	closed  bool
}

var errNoParent = errors.New("cbzread's main process is gone")

// newLink reads the setup. After that, tinty is called for every new scheme.
func newLink(rw io.ReadWriter, tinty func(theme.Palette)) (*link, setup, error) {
	l := &link{enc: json.NewEncoder(rw), waiting: map[int]chan reply{}}
	dec := json.NewDecoder(rw)
	var s setup
	if err := dec.Decode(&s); err != nil {
		return nil, s, err
	}
	go func() {
		for {
			var r reply
			err := dec.Decode(&r)
			if err == nil && r.ID == 0 && r.Scheme != nil {
				tinty(*r.Scheme)
				continue
			}
			l.mu.Lock()
			if err != nil {
				l.closed = true
				for id, c := range l.waiting {
					delete(l.waiting, id)
					close(c)
				}
				l.mu.Unlock()
				return
			}
			c := l.waiting[r.ID]
			delete(l.waiting, r.ID)
			l.mu.Unlock()
			if c != nil {
				c <- r
			}
		}
	}()
	return l, s, nil
}

// ask sends a request and waits for the reply, which may take as long as the
// user does.
func (l *link) ask(r request) (reply, error) {
	c := make(chan reply, 1)
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return reply{}, errNoParent
	}
	l.last++
	r.ID = l.last
	l.waiting[r.ID] = c
	err := l.enc.Encode(r)
	l.mu.Unlock()
	if err != nil {
		return reply{}, errNoParent
	}
	a, ok := <-c
	switch {
	case !ok:
		return reply{}, errNoParent
	case a.Err != "":
		return reply{}, errors.New(a.Err)
	}
	return a, nil
}

// A reader that was taken over could otherwise use up the parent's memory. A real
// one only asks for the address of a server or for a picker now and then.
const (
	mostRequests = 16
	longRequest  = 4096 // bytes
)

// ownWindow reports whether something shows a window, of which there can be only
// one at a time.
func ownWindow(do string) bool {
	return slices.Contains([]string{doOpen, doAddFolder, doAddServer, doEditServer, doSchemeFile}, do)
}

// serve answers the reader's requests with do until it ends, and passes on
// tinty's schemes.
func serve(rw io.ReadWriter, s setup, do func(request) (reply, error), tinty <-chan theme.Palette) error {
	limited := &io.LimitedReader{R: rw}
	enc, dec := json.NewEncoder(rw), json.NewDecoder(limited)
	if err := enc.Encode(s); err != nil {
		return err
	}
	var mu sync.Mutex // guards enc
	send := func(r reply) {
		mu.Lock()
		defer mu.Unlock()
		enc.Encode(r)
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case p := <-tinty:
				send(reply{Scheme: &p})
			case <-done:
				return
			}
		}
	}()
	window := make(chan struct{}, 1)
	running := make(chan struct{}, mostRequests)
	for {
		running <- struct{}{}
		var r request
		limited.N = longRequest
		if err := dec.Decode(&r); err != nil {
			return err
		}
		go func() {
			defer func() { <-running }()
			if ownWindow(r.Do) {
				select {
				case window <- struct{}{}:
				default:
					send(reply{ID: r.ID})
					return
				}
			}
			a, err := do(r)
			if ownWindow(r.Do) {
				<-window
			}
			if a.ID = r.ID; err != nil {
				a.Err = err.Error()
			}
			send(a)
		}()
	}
}
