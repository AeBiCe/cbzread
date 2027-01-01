package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"cbzread/internal/config"
	"cbzread/internal/theme"
)

func TestLink(t *testing.T) {
	parent, reader := net.Pipe()
	release := make(chan bool)
	chosen := make(chan bool, 4)
	tinty := make(chan theme.Palette)
	go serve(parent, setup{Roots: []string{"/a"}, Progress: "/p"}, func(i int) (string, error) {
		if i != 1 {
			return "", errors.New("there is no such server")
		}
		return "https://x", nil
	}, func() error {
		chosen <- true
		<-release
		return errors.New("no picker")
	}, tinty)
	applied := make(chan string, 1)
	l, s, err := newLink(reader, func(p theme.Palette) { applied <- p.Name })
	if err != nil || s.Progress != "/p" || !slices.Equal(s.Roots, []string{"/a"}) {
		t.Fatalf("%+v, %v", s, err)
	}
	first := make(chan error)
	go func() { _, err := l.ask(request{}); first <- err }()
	<-chosen
	// Nothing else has to wait for the picker, and there is only one.
	tinty <- theme.Palette{Name: "Nord"}
	if name := <-applied; name != "Nord" {
		t.Error(name)
	}
	if a, err := l.ask(request{Address: true, Server: 1}); a != "https://x" || err != nil {
		t.Errorf("%q, %v", a, err)
	}
	if a, err := l.ask(request{Address: true, Server: 7}); a != "" || err == nil {
		t.Errorf("%q, %v", a, err)
	}
	if _, err := l.ask(request{}); err != nil || len(chosen) != 0 {
		t.Errorf("a second picker: %v", err)
	}
	release <- true
	if err := <-first; err == nil || err.Error() != "no picker" {
		t.Error(err)
	}
	go func() { _, err := l.ask(request{}); first <- err }()
	<-chosen
	parent.Close()
	if err := <-first; err != errNoParent {
		t.Errorf("after the parent ended: %v", err)
	}
	if _, err := l.ask(request{}); err != errNoParent {
		t.Error(err)
	}
	release <- true
}

// TestFlood is what a reader that was taken over could do.
func TestFlood(t *testing.T) {
	parent, reader := net.Pipe()
	defer reader.Close()
	var running, most atomic.Int32
	ended := make(chan error, 1)
	go func() {
		ended <- serve(parent, setup{}, func(int) (string, error) {
			most.Store(max(most.Load(), running.Add(1)))
			select {} // Never done.
		}, nil, nil)
	}()
	json.NewDecoder(reader).Decode(&setup{})
	reader.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	for range 1000 {
		if _, err := reader.Write([]byte(`{"ID": 1, "Address": true}` + "\n")); err != nil {
			break
		}
	}
	if n := running.Load(); n == 0 || n > mostRequests {
		t.Errorf("%d requests at once", n)
	}

	// One that never ends.
	parent, reader = net.Pipe()
	defer reader.Close()
	go func() { ended <- serve(parent, setup{}, nil, nil, nil) }()
	json.NewDecoder(reader).Decode(&setup{})
	go func() {
		for {
			if _, err := reader.Write(bytes.Repeat([]byte(" "), 512)); err != nil {
				return
			}
		}
	}()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("no error")
		}
	case <-time.After(5 * time.Second):
		t.Error("it is still reading")
	}
}

func TestEnvironment(t *testing.T) {
	all := []string{"HOME=/h", "WAYLAND_DISPLAY=w", "LC_TIME=C", "MESA_X=1", "https_proxy=p", "AWS_SECRET_ACCESS_KEY=s", "PASS=LC_ALL", "HOMEX=1"}
	if got := environment(all, true); !slices.Equal(got, all[:5]) {
		t.Errorf("reader: %v", got)
	}
	if got := environment(all, false); !slices.Equal(got, all[:4]) {
		t.Errorf("picker: %v", got)
	}
}

func TestRules(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(name, "")
	}
	exe, _ := os.Executable()
	r := rules(exe, setup{Roots: []string{"/comics"}, Progress: "/state/cbzread/progress.json"}, nil)
	if len(r.Ports) != 0 || r.AnyPort || !slices.Contains(r.Read, "/comics") || !slices.Equal(r.Write, []string{"/state/cbzread"}) {
		t.Errorf("without servers: %+v", r)
	}
	r = rules(exe, setup{}, []config.Server{{URL: "https://a/opds"}, {URL: "http://a:5000/x"}})
	if !slices.Equal(r.Ports, []int{53, 443, 5000}) || r.AnyPort || r.Write != nil {
		t.Errorf("with servers: %+v", r)
	}
	if r = rules(exe, setup{}, []config.Server{{URLCommand: []string{"x"}}}); !r.AnyPort {
		t.Errorf("with a command: %+v", r)
	}
}
