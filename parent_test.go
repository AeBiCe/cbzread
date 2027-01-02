package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cbzread/internal/theme"
	"cbzread/internal/ui"
)

// These tell the processes that stand in for the windows what the user does there. They
// only arrive without the sandbox, which does not pass on such variables.
const (
	pickMark   = "CBZREAD_TEST_PICK"   // the path that the user picks
	fillMark   = "CBZREAD_TEST_FILL"   // what they fill in for a server, as JSON
	answerMark = "CBZREAD_TEST_ANSWER" // the file for what the form gets back
	openedMark = "CBZREAD_TEST_OPENED" // the file for the arguments of a new window
)

// pickFor is a picker without a window.
func pickFor() int {
	conn := os.NewFile(3, "parent")
	var s setup
	if json.NewDecoder(conn).Decode(&s) != nil {
		return 101
	}
	switch path := os.Getenv(pickMark); path {
	case "fail":
		return 3
	case "": // The user changed their mind.
	case "start":
		json.NewEncoder(conn).Encode(picked{s.Start})
	default:
		json.NewEncoder(conn).Encode(picked{path})
	}
	return 0
}

// fillIn is a form without a window.
func fillIn() int {
	conn := os.NewFile(3, "parent")
	dec := json.NewDecoder(conn)
	var s setup
	if dec.Decode(&s) != nil {
		return 101
	}
	if os.Getenv(fillMark) == "fail" {
		return 3
	}
	var drafts []ui.ServerDraft
	if json.Unmarshal([]byte(os.Getenv(fillMark)), &drafts) != nil {
		return 102
	}
	answers := []any{s.Form}
	for _, d := range drafts {
		var a ui.ServerResult
		if json.NewEncoder(conn).Encode(d) != nil || dec.Decode(&a) != nil {
			return 103
		}
		answers = append(answers, a)
	}
	data, _ := json.Marshal(answers)
	os.WriteFile(os.Getenv(answerMark), data, 0o600)
	return 0
}

// openSession is a session whose windows are the ones above.
func openSession(t *testing.T) *session {
	t.Helper()
	s := testSession(t)
	s.exe, _ = os.Executable()
	return s
}

const nord = `system: "base16"
name: "Nord"
palette:
`

func putScheme(path string) {
	text := nord
	for i := range 16 {
		text += fmt.Sprintf("  base%02X: \"#%02x4060\"\n", i, i)
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte(text), 0o600)
}

func TestPick(t *testing.T) {
	s := openSession(t)
	dir := t.TempDir()
	comics, file, text := filepath.Join(dir, "comics"), filepath.Join(dir, "a.cbz"), filepath.Join(dir, "a.txt")
	scheme := filepath.Join(dir, "nord.yaml")
	os.Mkdir(comics, 0o700)
	write(file)
	os.WriteFile(text, nil, 0o600)
	putScheme(scheme)
	opened := filepath.Join(dir, "opened")
	t.Setenv(openedMark, opened)

	all := []string{doOpen, doAddFolder, doSchemeFile, doDownloads, doDownloadOnce}
	try := func(ok bool, pick string, do ...string) (a reply) {
		t.Helper()
		t.Setenv(pickMark, pick)
		for _, d := range do {
			var err error
			if a, err = s.do(request{Do: d}); (err == nil) != ok {
				t.Errorf("%s with %q: %+v, %v", d, pick, a, err)
			}
			if !ok && (a.Folder != "" || a.Scheme != nil) {
				t.Errorf("%s with %q: an error, and %+v", d, pick, a)
			}
		}
		return a
	}
	if a := try(true, "", all...); a.Folder != "" {
		t.Errorf("picked nothing and got %+v", a)
	}
	try(false, "fail", all...)
	try(false, filepath.Join(dir, "none"), all...)
	try(false, text, all...)
	try(false, file, doAddFolder, doSchemeFile, doDownloads, doDownloadOnce)
	try(false, comics, doSchemeFile)
	try(false, filepath.Dir(s.config), doOpen, doAddFolder) // The addresses of the servers are there.

	try(true, file, doOpen)
	for range 500 {
		if _, err := os.Stat(opened); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if data, _ := os.ReadFile(opened); string(data) != "-no-sandbox\n"+file {
		t.Errorf("the new window got %q", data)
	}
	if s.from != dir {
		t.Errorf("the next one would start in %s", s.from)
	}
	if a := try(true, scheme, doSchemeFile); a.Scheme == nil || a.Scheme.Name != "Nord" {
		t.Errorf("%+v", a.Scheme)
	}
	if a := try(true, comics, doOpen); a.Folder != comics || a.Index != 2 {
		t.Errorf("%+v", a)
	}
	other := filepath.Join(dir, "other")
	os.Mkdir(other, 0o700)
	if a := try(true, other, doAddFolder); a.Folder != other || a.Index != 3 {
		t.Errorf("%+v", a)
	}

	// Each picker starts where the user was, and those for downloads on their own.
	if a := try(true, comics, doDownloads); a.Folder != comics || s.from != other {
		t.Errorf("%+v, from %s", a, s.from)
	}
	if a := try(true, "start", doDownloadOnce); a.Folder != comics || a.Index != 0 {
		t.Errorf("the usual folder: %+v", a)
	}
	if a := try(true, other, doDownloadOnce); a.Folder != other || a.Index != 1 {
		t.Errorf("%+v", a)
	}
	if a := try(true, "start", doDownloadOnce); a.Folder != other || a.Index != 1 {
		t.Errorf("the last one: %+v", a)
	}

	s.exe = filepath.Join(dir, "none")
	try(false, comics, all...)
	try(false, comics, doAddServer)
	if openWindow(s.exe, file, true) == nil {
		t.Error("a window of nothing")
	}
}

func TestFillIn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/KEY" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintf(w, `<feed xmlns="http://www.w3.org/2005/Atom"><title>%s</title>%s</feed>`, strings.Repeat("x", 90),
			strings.Repeat(`<entry><title>A</title><link type="application/atom+xml" href="/1"/></entry>`, 9))
	}))
	defer srv.Close()
	s := openSession(t)
	file := filepath.Join(t.TempDir(), "answers")
	t.Setenv(answerMark, file)
	fill := func(do string, drafts ...ui.ServerDraft) (answers []ui.ServerResult, a reply, err error) {
		t.Helper()
		os.Remove(file)
		data, _ := json.Marshal(drafts)
		t.Setenv(fillMark, string(data))
		a, err = s.do(request{Do: do, Index: 1})
		data, _ = os.ReadFile(file)
		json.Unmarshal(data, &answers)
		if len(answers) != len(drafts)+1 {
			t.Fatalf("%d answers", len(answers))
		}
		return answers[1:], a, err
	}
	if _, a, err := fill(doAddServer); a.Changed || err != nil {
		t.Errorf("closed: %+v, %v", a, err)
	}
	good := ui.ServerDraft{Name: "New", Address: srv.URL + "/KEY", AllowHTTP: true}
	wrong := ui.ServerDraft{Name: "New", Address: srv.URL + "/none", AllowHTTP: true}
	answers, a, err := fill(doAddServer, ui.ServerDraft{Name: "New"}, wrong, good)
	if !a.Changed || err != nil || answers[0].Err == "" || answers[0].Unreachable || !answers[1].Unreachable ||
		answers[2].Found != "Found "+strings.Repeat("x", 60)+" with A, A, A, A and more" {
		t.Errorf("%+v, %+v, %v", answers, a, err)
	}
	if got := s.load().setup; got.Tab != "New" || len(got.Servers) != 3 {
		t.Errorf("after starting again: %+v", got)
	}
	// The form gets to know all but the address.
	good.Name = "Newer"
	if _, a, err := fill(doEditServer, good); !a.Changed || err != nil {
		t.Errorf("%+v, %v", a, err)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"Name":"B"`) || strings.Contains(string(data), "KEY") {
		t.Errorf("%s", data)
	}
	t.Setenv(fillMark, "fail")
	if _, err := s.do(request{Do: doAddServer}); err == nil {
		t.Error("the form failed, but there is no error")
	}
	if _, err := tryServer(trial{"ftp://x", false}); err == nil {
		t.Error("tried an address that is none")
	}
	s.exe = "/none"
	if _, err := s.probe(srv.URL, true); err == nil {
		t.Error("tried it with nothing")
	}
	if silent, err := exec.LookPath("true"); err == nil {
		s.exe = silent
		if _, err := s.probe(srv.URL, true); err == nil {
			t.Error("no answer, but no error")
		}
	}
	if _, err := serverFrom(nil, ui.ServerDraft{Name: "x", Address: "https://x/", Command: "pass x"}); err == nil {
		t.Error("both an address and a command")
	}
}

func TestTryServer(t *testing.T) {
	entry := `<entry><title>A</title><link type="application/atom+xml" href="/1"/></entry>`
	answer := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, answer) }))
	defer srv.Close()
	for _, c := range []struct{ answer, want string }{
		{`<feed xmlns="http://www.w3.org/2005/Atom"><title>` + strings.Repeat("ü", 90) + "</title>" + strings.Repeat(entry, 5) + "</feed>", "Found " + strings.Repeat("ü", 60) + " with A, A, A, A and more"},
		{`<feed xmlns="http://www.w3.org/2005/Atom">` + entry + "</feed>", "Found a catalog with A"},
		{`<feed xmlns="http://www.w3.org/2005/Atom"><title>Shelf</title></feed>`, ""},
		{"<html></html>", ""},
	} {
		answer = c.answer
		if got, err := tryServer(trial{srv.URL, true}); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%q, %v, want %q", got, err, c.want)
		}
	}
}

func TestSetupProblems(t *testing.T) {
	s := testSession(t)
	dir := t.TempDir()
	problem := func(what string) {
		t.Helper()
		got := s.load().setup
		if !slices.ContainsFunc(got.Problems, func(p string) bool { return strings.Contains(p, what) }) {
			t.Errorf("no problem with %q: %q", what, got.Problems)
		}
	}
	os.WriteFile(s.added, []byte(`{"folders": ["/fixed"], "servers": [{"name": "A", "url": "https://other/"}]}`), 0o600)
	problem("two servers")
	if got := s.load(); len(got.settings.Servers) != 1 || got.settings.Servers[0].URL != "https://a/KEY" || len(got.setup.Folders) != 1 {
		t.Errorf("%+v", got.settings)
	}
	os.WriteFile(s.added, []byte("damaged"), 0o600)
	problem("Cannot use " + s.added)
	if got := s.downloadsTo(); got != "" {
		t.Errorf("downloads to %q", got)
	}
	if _, err := s.setDownloads(dir); err == nil {
		t.Error("changed a damaged file")
	}
	os.Remove(s.added)

	// A folder for downloads that is in the library already is not added to it.
	for folders, want := range map[string]int{`"/"`: 1, `"/other"`: 2} {
		os.WriteFile(s.config, []byte(`{"folders": [`+folders+`], "downloads": "`+dir+`"}`), 0o600)
		if got := s.load().setup; len(got.Folders) != want || got.Downloads != dir {
			t.Errorf("with %s: %+v", folders, got)
		}
	}

	// Themes.
	for name, ok := range map[string]bool{"tinty": false, "base16-nord": false, filepath.Join(dir, "nord.yaml"): false, "light": true} {
		os.WriteFile(s.config, []byte(`{"theme": "`+name+`"}`), 0o600)
		if got := s.load().setup; (len(got.Problems) == 0) != ok {
			t.Errorf("%s: %q", name, got.Problems)
		}
	}
	putScheme(filepath.Join(dir, "nord.yaml"))
	putScheme(filepath.Join(string(s.tinty), "repos/schemes/base16/nord.yaml"))
	os.WriteFile(filepath.Join(string(s.tinty), "current_scheme"), []byte("base16-nord\n"), 0o600)
	for _, name := range []string{"tinty", "base16-nord", filepath.Join(dir, "nord.yaml")} {
		os.WriteFile(s.config, []byte(`{"theme": "`+name+`"}`), 0o600)
		if got := s.load().setup; len(got.Problems) != 0 || got.Tinty == nil || !got.Schemes || (got.Scheme == nil) != (name == "tinty") {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if a, err := s.do(request{Do: doSchemes}); err != nil || !slices.Equal(a.Names, []string{"base16-nord"}) {
		t.Errorf("%+v, %v", a, err)
	}
	if a, err := s.do(request{Do: doScheme, Name: "base16-nord"}); err != nil || a.Scheme == nil {
		t.Errorf("%+v, %v", a, err)
	}
	if a, err := s.do(request{Do: doScheme, Name: "../../x"}); err == nil || a.Scheme != nil {
		t.Errorf("%+v, %v", a, err)
	}

	// A window for one comic knows those beside it.
	write(filepath.Join(dir, "a.cbz"))
	write(filepath.Join(dir, "b.cbz"))
	s.args = []string{filepath.Join(dir, "a.cbz")}
	if got := s.load().setup; len(got.Beside) != 2 || got.Keep || got.Restore {
		t.Errorf("%+v", got)
	}
	if beside(filepath.Join(dir, "c.cbz")) != nil || beside(filepath.Join(dir, "none/c.cbz")) != nil {
		t.Error("there is something beside nothing")
	}

	// There is no place for the progress.
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "a.cbz"))
	problem("will not be saved")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "")
	problem("will not be saved")
}

func TestAddressForReader(t *testing.T) {
	s := testSession(t)
	if a, err := s.do(request{Do: doAddress, Index: 1}); err != nil || a.Address != "https://b/KEY" {
		t.Errorf("%+v, %v", a, err)
	}
	for address, want := range map[string]int{"https://a": 443, "http://a:81/x": 81, "": 0, "https://%zz": 0} {
		if got := portOf(address); got != want {
			t.Errorf("%q has port %d", address, got)
		}
	}
	t.Setenv("XDG_RUNTIME_DIR", "/run/me")
	for name, want := range map[string]string{"": "/run/me/wayland-0", "w": "/run/me/w", "/a/w": "/a/w"} {
		t.Setenv("WAYLAND_DISPLAY", name)
		if got := waylandSocket(); got != want {
			t.Errorf("%q is %s", name, got)
		}
	}
}

func TestReaderEnds(t *testing.T) {
	s := openSession(t)
	s.setup.Wrong = "die"
	if code := s.run(); code != 1 {
		t.Errorf("killed: exit code %d", code)
	}
	for _, confined := range []bool{false, true} {
		s = openSession(t)
		s.exe, s.confined = "/none", confined
		if code := s.run(); code != 1 {
			t.Errorf("without a program: exit code %d", code)
		}
	}
}

// What tinty applies while the window is open arrives there.
func TestFollow(t *testing.T) {
	tinty := theme.Tinty(t.TempDir())
	putScheme(filepath.Join(string(tinty), "repos/schemes/base16/nord.yaml"))
	schemes := make(chan theme.Palette, 9)
	go follow(tinty, nil, schemes)
	for range 50 { // It may not watch yet.
		os.WriteFile(filepath.Join(string(tinty), "current_scheme"), []byte("base16-nord"), 0o600)
		select {
		case p := <-schemes:
			if p.Name != "Nord" {
				t.Errorf("%+v", p)
			}
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
	t.Error("it did not notice")
}

func TestSaveFails(t *testing.T) {
	s := testSession(t)
	if _, err := s.addFolder("/none"); err == nil {
		t.Error("added nothing")
	}
	if _, err := s.allowOnce("/none", ""); err == nil {
		t.Error("allowed nothing")
	}
	dir := t.TempDir()
	if _, err := s.setDownloads(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := s.endDownload(7, true); err == nil {
		t.Error("ended one that never was")
	}
	// The file is gone when it should get its name.
	r, err := s.newDownload(0, "S", "a")
	if err != nil {
		t.Fatal(err)
	}
	r.file.Close()
	os.Remove(filepath.Join(dir, s.downloads[r.Index].part))
	if _, err := s.endDownload(r.Index, true); err == nil || len(under(dir)) != 0 {
		t.Errorf("%v, left %q", err, under(dir))
	}
	// Or its whole folder.
	if r, err = s.newDownload(0, "S", "a"); err != nil {
		t.Fatal(err)
	}
	r.file.Close()
	os.RemoveAll(filepath.Join(dir, "S"))
	if _, err := s.endDownload(r.Index, true); err == nil {
		t.Error("no error")
	}
	// The name of the series is that of a file.
	os.WriteFile(filepath.Join(dir, "T"), nil, 0o600)
	if _, err := s.newDownload(0, "T", "a"); err == nil {
		t.Error("made a file in a file")
	}
	for i := range 1000 {
		name := "a.cbz"
		if i > 0 {
			name = fmt.Sprintf("a (%d).cbz", i+1)
		}
		os.WriteFile(filepath.Join(dir, name), nil, 0o600)
	}
	if r, err = s.newDownload(0, "", "a"); err != nil {
		t.Fatal(err)
	}
	r.file.Close()
	if _, err := s.endDownload(r.Index, true); err == nil {
		t.Error("it found a name")
	}
	if os.Getuid() == 0 {
		return
	}
	closed := t.TempDir()
	os.Chmod(closed, 0o500)
	if _, err := s.allowOnce(closed, dir); err == nil || strings.Contains(err.Error(), "cbzread-") {
		t.Errorf("read-only: %v", err)
	}
	os.Chmod(dir, 0o500)
	if _, err := s.newDownload(0, "New", "a"); err == nil {
		t.Error("made a folder in one that is read-only")
	}
	os.Chmod(dir, 0o700)
	os.RemoveAll(dir)
	if _, err := s.newDownload(0, "", "a"); err == nil {
		t.Error("saved it nowhere")
	}
	if no := errors.New("no"); reason(no) != no {
		t.Error("another reason")
	}
}

// The reader's side, when the parent does not do what it should.
func TestReaderAlone(t *testing.T) {
	parent, reader := pair(t)
	defer parent.Close()
	dropped := make(chan bool, 1)
	go serve(parent, setup{}, func(r request) (reply, error) {
		if r.Do == doDropDownload {
			dropped <- true
		}
		if len(r.Name) > 200 {
			return reply{}, errors.New("the name is too long")
		}
		return reply{Index: 1}, nil // Without a file.
	}, nil)
	l, _, err := newLink(reader, func(theme.Palette) {})
	if err != nil {
		t.Fatal(err)
	}
	if f, err := l.newDownload(0, strings.Repeat("s", 9000), strings.Repeat("n", 9000)); f != nil || err == nil || !strings.Contains(err.Error(), "opened") {
		t.Errorf("%v, %v", f, err)
	}
	<-dropped
	o := &outside{l: l, index: map[string]int{}}
	o.add("/added", 1)
	if f, ok, err := o.Open("/added/a.cbz"); f != nil || !ok || err == nil {
		t.Errorf("%v, %v, %v", f, ok, err)
	}
	if _, ok, _ := o.Open("/other/a.cbz"); ok {
		t.Error("opened one elsewhere")
	}
	if _, err := l.ask(request{Do: doFile, File: make([]byte, longRequest)}); err == nil {
		t.Error("a path without end")
	}
	// A file that nobody waits for is closed, and does not get to somebody else.
	f, _ := os.Open(os.DevNull)
	sendFile(parent, []byte(`{"ID": 99, "HasFile": true}`+"\n"), f)
	f.Close()
	if a, err := l.ask(request{Do: doNewDownload}); err != nil || a.file != nil {
		t.Errorf("%+v, %v", a, err)
	}
	if sendFile(new(strings.Builder), nil, f) == nil || sendFile(parent, nil, f) == nil {
		t.Error("sent a file that is closed, or without a socket")
	}
	gone, _ := pair(t)
	gone.Close()
	if sendFile(gone, nil, f) == nil || serve(gone, setup{}, nil, nil) == nil {
		t.Error("used a connection that is closed")
	}
	if _, _, err := newLink(gone, nil); err == nil {
		t.Error("a link without a connection")
	}
	reader.Close()
	if _, err := l.ask(request{Do: doOpen}); err != errNoParent {
		t.Errorf("%v", err)
	}
}

// A comic that a folder lost in the meantime.
func TestFilesGone(t *testing.T) {
	s := testSession(t)
	dir := t.TempDir()
	write(filepath.Join(dir, "a.cbz"))
	r, err := s.addFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.file(99, "a.cbz"); err == nil {
		t.Error("a file of no folder")
	}
	os.Mkdir(filepath.Join(dir, "S"), 0)
	if os.Getuid() != 0 {
		if all, err := s.files(r.Index); len(all) != 1 || err != nil {
			t.Errorf("with a folder that is closed: %d, %v", len(all), err)
		}
		os.Chmod(dir, 0)
		if _, err := s.files(r.Index); err == nil {
			t.Error("listed a folder that is closed")
		}
		os.Chmod(dir, 0o700)
	}
	if err := s.keepFolder(dir); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("added twice: %v", err)
	}
}
