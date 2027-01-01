package main

import (
	"encoding/json"
	"errors"
	"io"
	"sync"

	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

// setup is the first thing that the parent sends to the reader, and to the
// picker.
type setup struct {
	Roots    []string // folders and files to show
	Empty    string   // shown if there are no comics in them
	Servers  []serverName
	Restore  bool // show the tab last used
	Progress string
	Settings settings.Settings // from the config file
	Tinty    *theme.Palette    // what tinty has applied, if anything
	Scheme   *theme.Palette    // the one named in the config file, if any
	Problems []string
	Start    string // the folder that the picker shows first
}

type serverName struct {
	Name      string
	AllowHTTP bool
}

// request is what the reader can ask of the parent. The parent must not trust
// it: comics and servers might have taken over the reader.
type request struct {
	ID int
	// Address asks for the address of a server from the settings, by its index.
	// Otherwise the user gets to pick a comic or a folder, which opens in a
	// window of its own. The reader does not learn which one it was.
	Address bool
	Server  int
}

// reply answers the request with the same ID. With ID 0, it is instead the news
// that tinty has applied another scheme.
type reply struct {
	ID      int
	Address string         `json:",omitempty"`
	Err     string         `json:",omitempty"`
	Tinty   *theme.Palette `json:",omitempty"`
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
			if err == nil && r.Tinty != nil {
				tinty(*r.Tinty)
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
func (l *link) ask(r request) (string, error) {
	c := make(chan reply, 1)
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return "", errNoParent
	}
	l.last++
	r.ID = l.last
	l.waiting[r.ID] = c
	err := l.enc.Encode(r)
	l.mu.Unlock()
	if err != nil {
		return "", errNoParent
	}
	a, ok := <-c
	switch {
	case !ok:
		return "", errNoParent
	case a.Err != "":
		return "", errors.New(a.Err)
	}
	return a.Address, nil
}

// A reader that was taken over could otherwise use up the parent's memory. A real
// one only asks for the address of a server or for a picker now and then.
const (
	mostRequests = 16
	longRequest  = 4096 // bytes
)

// serve answers the reader's requests until it ends, and passes on tinty's
// schemes.
func serve(rw io.ReadWriter, s setup, address func(int) (string, error), choose func() error, tinty <-chan theme.Palette) error {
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
	go func() {
		for p := range tinty {
			send(reply{Tinty: &p})
		}
	}()
	choosing := make(chan struct{}, 1)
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
			a := reply{ID: r.ID}
			var err error
			if r.Address {
				a.Address, err = address(r.Server)
			} else {
				select {
				case choosing <- struct{}{}: // One picker at a time.
					err = choose()
					<-choosing
				default:
				}
			}
			if err != nil {
				a.Err = err.Error()
			}
			send(a)
		}()
	}
}
