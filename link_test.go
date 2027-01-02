package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"cbzread/internal/comic"
	"cbzread/internal/config"
	"cbzread/internal/sandbox"
	"cbzread/internal/theme"
	"cbzread/internal/ui"
)

func TestLink(t *testing.T) {
	parent, reader := net.Pipe()
	release := make(chan bool)
	chosen := make(chan bool, 4)
	tinty := make(chan theme.Palette)
	go serve(parent, setup{Roots: []string{"/a"}, Progress: "/p"}, func(r request) (reply, error) {
		if r.Do == doOpen {
			chosen <- true
			<-release
			return reply{}, errors.New("no picker")
		}
		if r.Index != 1 {
			return reply{}, errors.New("there is no such server")
		}
		return reply{Address: "https://x"}, nil
	}, tinty)
	applied := make(chan string, 1)
	l, s, err := newLink(reader, func(p theme.Palette) { applied <- p.Name })
	if err != nil || s.Progress != "/p" || !slices.Equal(s.Roots, []string{"/a"}) {
		t.Fatalf("%+v, %v", s, err)
	}
	first := make(chan error)
	go func() { _, err := l.ask(request{Do: doOpen}); first <- err }()
	<-chosen
	// Nothing else has to wait for the picker, and there is only one.
	tinty <- theme.Palette{Name: "Nord"}
	if name := <-applied; name != "Nord" {
		t.Error(name)
	}
	if a, err := l.ask(request{Do: doAddress, Index: 1}); a.Address != "https://x" || err != nil {
		t.Errorf("%+v, %v", a, err)
	}
	if a, err := l.ask(request{Do: doAddress, Index: 7}); a.Address != "" || err == nil {
		t.Errorf("%+v, %v", a, err)
	}
	if _, err := l.ask(request{Do: doOpen}); err != nil || len(chosen) != 0 {
		t.Errorf("a second picker: %v", err)
	}
	release <- true
	if err := <-first; err == nil || err.Error() != "no picker" {
		t.Error(err)
	}
	go func() { _, err := l.ask(request{Do: doOpen}); first <- err }()
	<-chosen
	parent.Close()
	if err := <-first; err != errNoParent {
		t.Errorf("after the parent ended: %v", err)
	}
	if _, err := l.ask(request{Do: doOpen}); err != errNoParent {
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
		ended <- serve(parent, setup{}, func(request) (reply, error) {
			most.Store(max(most.Load(), running.Add(1)))
			select {} // Never done.
		}, nil)
	}()
	json.NewDecoder(reader).Decode(&setup{})
	reader.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	for range 1000 {
		if _, err := reader.Write([]byte(`{"ID": 1, "Do": "address"}` + "\n")); err != nil {
			break
		}
	}
	if n := running.Load(); n == 0 || n > mostRequests {
		t.Errorf("%d requests at once", n)
	}

	// One that never ends.
	parent, reader = net.Pipe()
	defer reader.Close()
	go func() { ended <- serve(parent, setup{}, nil, nil) }()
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

// testSession has one folder and one server in the config file, and one of each
// that the user added.
func testSession(t *testing.T) *session {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	p := &parent{config: filepath.Join(dir, "cbzread", "config.json"), tinty: theme.FindTinty()}
	p.added = config.AddedPath(p.config)
	os.MkdirAll(filepath.Dir(p.config), 0o700)
	os.WriteFile(p.config, []byte(`{"folders": ["/fixed"], "servers": [{"name": "A", "url": "https://a/KEY"}]}`), 0o600)
	os.WriteFile(p.added, []byte(`{"folders": ["/added"], "servers": [{"name": "B", "url": "https://b/KEY"}]}`), 0o600)
	return p.load()
}

func TestLibraryChanges(t *testing.T) {
	s := testSession(t)
	if got := s.setup; got.FixedFolders != 1 || !slices.Equal(got.Roots, []string{"/fixed", "/added"}) || len(got.Servers) != 2 || !got.Servers[0].Fixed || got.Servers[1].Fixed {
		t.Fatalf("%+v", got)
	}
	if data, _ := json.Marshal(s.setup); bytes.Contains(data, []byte("KEY")) {
		t.Errorf("the reader gets an address that it did not ask for: %s", data)
	}
	try := func(ok bool, do string, i int) {
		t.Helper()
		if _, err := s.do(request{Do: do, Index: i}); (err == nil) != ok {
			t.Errorf("%s %d: %v", do, i, err)
		}
	}
	// What is in the config file stays, and a reader cannot make things up.
	for _, do := range []string{doForgetFolder, doKeepFolder, doForgetServer, doKeepServer, doEditServer} {
		for _, i := range []int{-1, 0, 2, 1e9} {
			try(false, do, i)
		}
	}
	try(false, doKeepShown, 0)
	try(false, doAddress, 2)
	try(false, "rm", 0)
	try(true, doForgetFolder, 1)
	try(true, doForgetServer, 1)
	if a, _, _ := config.LoadAdded(s.added); len(a.Folders)+len(a.Servers) != 0 {
		t.Errorf("left: %+v", a)
	}
	try(true, doKeepFolder, 1)
	try(true, doKeepServer, 1)
	if a, _, _ := config.LoadAdded(s.added); len(a.Folders) != 1 || len(a.Servers) != 1 || a.Servers[0].URL != "https://b/KEY" {
		t.Errorf("back: %+v", a)
	}
	// The addresses must stay out of the reader's reach.
	link := filepath.Join(t.TempDir(), "link")
	os.Symlink(filepath.Dir(s.config), link)
	for _, path := range []string{"/", filepath.Dir(s.config), filepath.Dir(filepath.Dir(s.config)), link, "/fixed"} {
		if s.keepFolder(path) == nil {
			t.Errorf("added %s", path)
		}
	}
	// Some people keep their settings elsewhere, with only a link in the usual place.
	dots := t.TempDir()
	moved := &session{parent: &parent{config: filepath.Join(t.TempDir(), "config.json"), added: filepath.Join(t.TempDir(), "added.json")}}
	os.WriteFile(filepath.Join(dots, "cbzread.json"), []byte("{}"), 0o600)
	if err := os.Symlink(filepath.Join(dots, "cbzread.json"), moved.config); err != nil {
		t.Fatal(err)
	}
	if moved.keepFolder(dots) == nil {
		t.Error("added the folder that a link to the settings leads to")
	}
	more, newer := t.TempDir(), t.TempDir()
	if got, err := s.addFolder(more); err != nil || got.Folder != more || got.Index != 2 {
		t.Error(got, err)
	}
	if _, err := s.addFolder(more); err == nil {
		t.Error("added one that is there already")
	}
	try(true, doForgetFolder, 2)
	try(true, doKeepFolder, 2)
	if got := s.load().setup; !slices.Equal(got.Folders, []string{"/fixed", "/added", more}) {
		t.Errorf("after starting again: %+v", got)
	}
	// A window for another folder shows the new one as well, also one of the library.
	s.args = []string{"/named"}
	named := s.load()
	for _, path := range []string{more, newer} {
		got, err := named.addFolder(path)
		if err != nil {
			t.Error(err)
		}
		if _, err := named.files(got.Index); err != nil {
			t.Errorf("the reader cannot get at it: %v", err)
		}
	}
	if got := s.load().setup; !slices.Equal(got.Roots, []string{"/named", more, newer}) || len(got.Folders) != 4 {
		t.Errorf("a named folder: %+v", got)
	}
	s.args = nil
	// A mistake in the config file does not keep the rest from working.
	os.WriteFile(s.config, []byte("{\n\"folder\": []}"), 0o600)
	if got := s.load().setup; got.Wrong == "" || got.FixedFolders != 0 || len(got.Roots) != 3 {
		t.Errorf("with a mistake: %+v", got)
	}
}

func TestBeside(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.cbz", "b.CBZ", "c.txt"} {
		os.WriteFile(filepath.Join(dir, name), nil, 0o600)
	}
	os.Symlink("/etc/passwd", filepath.Join(dir, "d.cbz"))
	want := []string{filepath.Join(dir, "a.cbz"), filepath.Join(dir, "b.CBZ")}
	if got := beside(want[0]); !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestServerForm(t *testing.T) {
	old := &config.Server{Name: "K", URL: "https://k/KEY"}
	for _, c := range []struct {
		old  *config.Server
		in   ui.ServerDraft
		want string // the address, or "" if it is wrong
	}{
		{nil, ui.ServerDraft{Address: " https://k.example/KEY "}, "https://k.example/KEY"},
		{old, ui.ServerDraft{Name: "New"}, "https://k/KEY"},
		{old, ui.ServerDraft{Name: "New", Address: "https://other/"}, "https://other/"},
		{nil, ui.ServerDraft{Name: "K", Address: "http://k/", AllowHTTP: true}, "http://k/"},
		{nil, ui.ServerDraft{Name: "K", Address: "http://k/KEY"}, ""},
		{nil, ui.ServerDraft{Name: "K", Address: "k/KEY"}, ""},
		{nil, ui.ServerDraft{Name: "K", Address: "file:///KEY"}, ""},
		{nil, ui.ServerDraft{Name: "K", Address: "https://%zz/KEY"}, ""},
		{nil, ui.ServerDraft{Name: "local", Address: "https://k/"}, ""},
		{nil, ui.ServerDraft{Name: "a\nb", Address: "https://k/"}, ""},
		{nil, ui.ServerDraft{Name: "K"}, ""},
		{nil, ui.ServerDraft{Name: "K", Command: "echo 'x"}, ""},
	} {
		srv, err := serverFrom(c.old, c.in)
		if (err == nil) != (c.want != "") || (err == nil && srv.URL != c.want) {
			t.Errorf("%+v: %+v, %v", c.in, srv, err)
		}
		if err != nil && strings.Contains(err.Error(), "KEY") {
			t.Errorf("the error shows the key: %v", err)
		}
	}
	if srv, err := serverFrom(old, ui.ServerDraft{Name: "K", Command: "pass show k"}); err != nil || srv.URL != "" || len(srv.URLCommand) != 3 {
		t.Errorf("%+v, %v", srv, err)
	}
	for _, words := range [][]string{{"a"}, {"a b", "", `c"d`, "e'f", `g\h`, "$i"}} {
		if got, err := splitCommand(joinCommand(words)); err != nil || !slices.Equal(got, words) {
			t.Errorf("%q became %q, %v", words, got, err)
		}
	}
}

// TestMain lets the tests start this program in its other roles.
func TestMain(m *testing.M) {
	switch os.Getenv(roleMark) {
	case asProbe:
		runProbe()
		os.Exit(0)
	case asReader:
		os.Exit(standIn())
	case asPicker:
		os.Exit(pickFor())
	case asForm:
		os.Exit(fillIn())
	}
	if log := os.Getenv(openedMark); log != "" && len(os.Args) > 1 && !strings.HasPrefix(os.Args[len(os.Args)-1], "-test.") {
		// This is the window that openWindow starts.
		os.WriteFile(log, []byte(strings.Join(os.Args[1:], "\n")), 0o600)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestProbe(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(name, "")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/KEY":
			fmt.Fprint(w, `<feed xmlns="http://www.w3.org/2005/Atom"><title>Shelf</title>
				<entry><title>Comics</title><link type="application/atom+xml;profile=opds-catalog" href="/KEY/1"/></entry>
				<entry><title>Manga</title><link type="application/atom+xml;profile=opds-catalog" href="/KEY/2"/></entry></feed>`)
		case "/KEY/empty":
			fmt.Fprint(w, `<feed xmlns="http://www.w3.org/2005/Atom"><title>Shelf</title></feed>`)
		default:
			http.Error(w, "no", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	exe, _ := os.Executable()
	p := &parent{exe: exe, confined: sandbox.Version() > 0}
	if found, err := p.probe(srv.URL+"/KEY", true); err != nil || found != "Found Shelf with Comics, Manga" {
		t.Errorf("%q, %v", found, err)
	}
	for _, path := range []string{"/KEY/empty", "/KEY/none"} {
		if found, err := p.probe(srv.URL+path, true); err == nil || strings.Contains(err.Error(), "KEY") {
			t.Errorf("%s: %q, %v", path, found, err)
		}
	}

	// The form saves what it found, or anyway if the user wants that.
	s := testSession(t)
	s.exe, s.confined = exe, p.confined
	in := ui.ServerDraft{Name: "New", Address: srv.URL + "/KEY/none", AllowHTTP: true}
	if _, _, err := s.saveServer(nil, in); !errors.As(err, new(*unreachable)) {
		t.Errorf("a wrong address: %v", err)
	}
	if a, _, _ := config.LoadAdded(s.added); len(a.Servers) != 1 {
		t.Errorf("it was saved: %+v", a)
	}
	in.Anyway = true
	saved, _, err := s.saveServer(nil, in)
	if err != nil {
		t.Error(err)
	}
	in = ui.ServerDraft{Name: "Newer", Address: srv.URL + "/KEY", AllowHTTP: true}
	if _, found, err := s.saveServer(&saved, in); err != nil || found == "" {
		t.Errorf("%q, %v", found, err)
	}
	if a, _, _ := config.LoadAdded(s.added); len(a.Servers) != 2 || a.Servers[1].Name != "Newer" {
		t.Errorf("saved %+v", a)
	}
	in.Name = "A"
	if _, _, err := s.saveServer(nil, in); err == nil {
		t.Error("the same name as one in the config file")
	}

	r := probeRules(exe, srv.URL)
	if r.AnyPort || len(r.Ports) != 2 || r.Write != nil || r.List != nil || slices.Contains(r.Socket, waylandSocket()) {
		t.Errorf("it may do too much: %+v", r)
	}
}

// standIn is a reader without a window. It adds the folder that was opened, and asks
// to start again once. Its exit code is how many folders there are then.
func standIn() int {
	l, s, err := newLink(os.NewFile(3, "parent"), func(theme.Palette) {})
	if err != nil {
		return 101
	}
	if s.Wrong == "die" {
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	}
	if dir, ok := strings.CutPrefix(s.Wrong, "files in "); ok {
		if _, err := os.ReadDir(dir); err == nil {
			return 104 // The sandbox should not let it.
		}
		o := &outside{l: l, index: map[string]int{}}
		o.add(dir, 2)
		comic.SetOutside(o)
		found := 0
		comic.Scan(context.Background(), []string{dir}, func(e comic.Entry) {
			if e.Err == nil && e.Pages == 1 {
				found++
			}
		}, func(error) {})
		return 20 + found
	}
	if dir, ok := strings.CutPrefix(s.Wrong, "save in "); ok {
		if os.WriteFile(filepath.Join(dir, "x.cbz"), nil, 0o600) == nil {
			return 104
		}
		for i, keep := range []bool{true, false, true} {
			f, err := l.newDownload(0, "S", "Two")
			if err != nil {
				return 110 + i
			}
			if _, err := f.Write([]byte("comic")); err != nil {
				return 120 + i
			}
			if !keep {
				f.Drop()
			} else if _, err := f.Keep(); err != nil {
				return 130 + i
			}
		}
		if _, err := l.newDownload(0, "S", "unfinished"); err != nil {
			return 113
		}
		return 30
	}
	mark := filepath.Join(filepath.Dir(s.Progress), "mark")
	if _, err := os.Stat(mark); err == nil {
		return 10 + len(s.Folders)
	}
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		return 102
	}
	for _, do := range []string{doKeepShown, doRestart} {
		if _, err := l.ask(request{Do: do}); err != nil {
			return 103
		}
	}
	return 0
}

func TestStartAgain(t *testing.T) {
	s := testSession(t)
	if code := runParent(s.config, []string{t.TempDir()}, sandbox.Version() > 0); code != 13 {
		t.Errorf("exit code %d, want the one of a second reader with 3 folders", code)
	}
}
