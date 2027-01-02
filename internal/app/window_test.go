package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"cbzread/internal/comic"
	"cbzread/internal/config"
	"cbzread/internal/progress"
)

// These tests use the real program, in windows of a desktop that nobody sees. They need
// sway and wtype, which types what the user would. Without those they are skipped, unless
// CBZREAD_TEST_WINDOWS is set, as it is where the tests have to run before a merge.
//
// With CBZREAD_TEST_COVER, the program writes there which code ran; see scripts/coverage.sh. That
// only works without the sandbox.

type desktop struct {
	*testing.T
	exe   string
	env   []string
	cover string
}

func newDesktop(t *testing.T) *desktop {
	t.Helper()
	for _, name := range []string{"sway", "swaymsg", "wtype"} {
		if _, err := exec.LookPath(name); err != nil {
			if os.Getenv("CBZREAD_TEST_WINDOWS") != "" {
				t.Fatal(err)
			}
			t.Skip(err)
		}
	}
	d := &desktop{T: t, cover: os.Getenv("CBZREAD_TEST_COVER")}
	// The path of a socket has to be short.
	dir, err := os.MkdirTemp("", "w")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	d.exe = filepath.Join(dir, "cbzread")
	build := []string{"build", "-o", d.exe}
	if d.cover != "" {
		build = append(build, "-cover", "-coverpkg=cbzread/...")
	}
	if out, err := exec.Command("go", append(build, "../..")...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	settings := filepath.Join(dir, "sway")
	os.WriteFile(settings, []byte("output HEADLESS-1 resolution 1280x900\nfocus_on_window_activation focus\n"), 0o600)
	d.env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains([]string{"WAYLAND_DISPLAY", "DISPLAY", "SWAYSOCK", "XDG_RUNTIME_DIR", "GOCOVERDIR"}, name) || strings.HasSuffix(strings.ToUpper(name), "_PROXY")
	})
	d.env = append(d.env, "XDG_RUNTIME_DIR="+dir, "SWAYSOCK="+filepath.Join(dir, "ipc"), "LIBGL_ALWAYS_SOFTWARE=1", "GOCOVERDIR="+d.cover)
	log, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	sway := exec.Command("sway", "-c", settings)
	sway.Env = append(slices.Clone(d.env), "WLR_BACKENDS=headless", "WLR_LIBINPUT_NO_DEVICES=1", "WLR_RENDERER=pixman")
	sway.Stdout, sway.Stderr = log, log
	if err := sway.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sway.Process.Signal(syscall.SIGTERM)
		sway.Wait()
		if data, _ := os.ReadFile(log.Name()); t.Failed() {
			t.Logf("sway: %s", data)
		}
	})
	var found []string
	d.until("sway runs", func() bool {
		found, _ = filepath.Glob(filepath.Join(dir, "wayland-?"))
		return len(found) == 1 && exec.Command("test", "-S", filepath.Join(dir, "ipc")).Run() == nil
	})
	d.env = append(d.env, "WAYLAND_DISPLAY="+filepath.Base(found[0]))
	return d
}

// until waits for something to happen.
func (d *desktop) until(what string, ok func() bool) {
	d.Helper()
	for start := time.Now(); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			d.shot("failed-" + filepath.Base(d.Name()))
			d.Fatalf("waited too long until %s; the windows are %+v", what, d.windows())
		}
	}
}

func (d *desktop) command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Env = d.env
	return cmd
}

// shot saves a picture of the screen, if somebody wants to see it.
func (d *desktop) shot(name string) {
	if dir := os.Getenv("CBZREAD_SHOTS"); dir != "" {
		d.command("grim", filepath.Join(dir, "window-"+name+".png")).Run()
	}
}

type window struct {
	Name       string
	Focused    bool
	Fullscreen int `json:"fullscreen_mode"`
	PID        int
	Nodes      []window
	Floating   []window `json:"floating_nodes"`
}

func (d *desktop) windows() (all []window) {
	out, err := d.command("swaymsg", "-r", "-t", "get_tree").Output()
	if err != nil {
		return nil
	}
	var root window
	json.Unmarshal(out, &root)
	var walk func(w window)
	walk = func(w window) {
		if w.PID != 0 {
			all = append(all, w)
		}
		for _, n := range slices.Concat(w.Nodes, w.Floating) {
			walk(n)
		}
	}
	walk(root)
	return all
}

// focused returns the window that gets the keys.
func (d *desktop) focused() window {
	for _, w := range d.windows() {
		if w.Focused {
			return w
		}
	}
	return window{}
}

// at waits for a window to come to the front. Those for picking something ignore the keys
// at first, as they can appear while the user types.
func (d *desktop) at(title string) {
	d.Helper()
	d.until(title+" is open", func() bool { return d.focused().Name == title })
	time.Sleep(900 * time.Millisecond)
}

// press presses keys, which have the names that X uses, such as Return, or "ctrl+q".
func (d *desktop) press(keys ...string) {
	d.Helper()
	for _, k := range keys {
		var args []string
		mod, name, held := strings.Cut(k, "+")
		if !held {
			name = k
		} else {
			args = append(args, "-M", mod)
		}
		args = append(args, "-s", "60", "-k", name, "-s", "60")
		if held {
			args = append(args, "-m", mod)
		}
		d.wtype(args...)
	}
}

func (d *desktop) write(text string) { d.Helper(); d.wtype("-d", "12", "-s", "60", text, "-s", "60") }

func (d *desktop) wtype(args ...string) {
	d.Helper()
	if out, err := d.command("wtype", args...).CombinedOutput(); err != nil {
		d.Fatalf("wtype: %v: %s", err, out)
	}
	time.Sleep(100 * time.Millisecond)
}

// user is a user with settings of their own.
type user struct {
	*desktop
	home string
	tab  int // the page of the settings that opens
	out  bytes.Buffer
	done chan error
}

func (d *desktop) user(t *testing.T, settings string) *user {
	t.Helper()
	inner := *d
	inner.T = t
	u := &user{desktop: &inner, home: t.TempDir()}
	u.env = append(slices.Clone(d.env), "HOME="+u.home, "XDG_CONFIG_HOME="+u.path("config"), "XDG_STATE_HOME="+u.path("state"),
		"XDG_DATA_HOME="+u.path("data"), "XDG_CACHE_HOME="+u.path("cache"))
	os.MkdirAll(u.path("config/cbzread"), 0o700)
	if settings != "" {
		os.WriteFile(u.path("config/cbzread/config.json"), []byte(settings), 0o600)
	}
	return u
}

func (u *user) path(name string) string { return filepath.Join(u.home, name) }

func (u *user) start(args ...string) {
	u.Helper()
	if u.cover != "" {
		args = append([]string{"-no-sandbox"}, args...)
	}
	u.out.Reset()
	cmd := u.command(u.exe, args...)
	cmd.Stdout, cmd.Stderr = &u.out, &u.out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		u.Fatal(err)
	}
	u.done = make(chan error, 1)
	go func() { u.done <- cmd.Wait() }()
	u.Cleanup(func() {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if u.Failed() {
			u.Logf("cbzread: %s\nfiles: %q", u.out.String(), under(u.home))
		}
	})
}

// ends waits for the program to end by itself.
func (u *user) ends(code int) {
	u.Helper()
	select {
	case err := <-u.done:
		got := 0
		if e := (*exec.ExitError)(nil); errors.As(err, &e) {
			got = e.ExitCode()
		}
		if got != code {
			u.Errorf("exit code %d, want %d", got, code)
		}
	case <-time.After(20 * time.Second):
		u.shot("running")
		u.Fatalf("it still runs; the windows are %+v", u.windows())
	}
}

// The pages of the settings.
const (
	look = iota
	_
	library
	downloads
	pages = 5
)

// settings opens a page of the settings, with its first row selected.
func (u *user) settings(page int) {
	u.Helper()
	u.press("comma")
	for ; u.tab != page; u.tab = (u.tab + 1) % pages {
		u.press("Tab")
	}
	u.press("Up") // The first key may only show what is selected.
}

func (u *user) added() config.Added {
	a, _, _ := config.LoadAdded(u.path("config/cbzread/added.json"))
	return a
}

func (u *user) page(comic string) int {
	s, err := progress.Open(u.path("state/cbzread/progress.json"))
	if err != nil {
		return -1
	}
	n, ok := s.Page(comic)
	if !ok {
		return -1
	}
	return n
}

func picture() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 400, 600))
	for i := range 400 {
		img.Set(i, i, color.White)
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

func TestWindows(t *testing.T) {
	d := newDesktop(t)
	t.Run("library", d.library)
	t.Run("server", d.server)
	t.Run("colors", d.colors)
	t.Run("mistakes", d.mistakes)
}

// library starts with nothing, adds a folder and reads a comic in there.
func (d *desktop) library(t *testing.T) {
	u := d.user(t, "")
	comics := u.path("Comics")
	for _, name := range []string{"A/one.cbz", "B/two.cbz"} {
		makeComic(filepath.Join(comics, name), 4)
	}
	u.start()
	u.at("cbzread")
	u.shot("welcome")
	u.press("o")
	u.at("Open a comic, or add a folder")
	u.press("Escape")
	u.at("cbzread")
	u.press("o")
	u.at("Open a comic, or add a folder")
	u.press("slash")
	u.write(comics)
	u.press("Return")
	u.shot("picker")
	u.press("o")
	u.at("cbzread")
	u.until("the folder is added", func() bool { return slices.Equal(u.added().Folders, []string{comics}) })
	u.shot("library")

	u.press("f")
	u.until("it fills the screen", func() bool { return u.focused().Fullscreen != 0 })
	u.press("f")
	u.until("it no longer does", func() bool { return u.focused().Fullscreen == 0 })

	// A comic opens in a window of its own.
	u.press("o")
	u.at("Open a comic, or add a folder")
	u.press("slash")
	u.write(filepath.Join(comics, "B/two.cbz"))
	u.press("Return")
	u.at("two – cbzread")
	u.press("Right", "Right")
	u.shot("comic")
	u.press("ctrl+q")
	u.at("cbzread")
	id := fingerprint(t, filepath.Join(comics, "B/two.cbz"))
	u.until("the page is saved", func() bool { return u.page(id) == 2 })

	u.press("ctrl+q")
	u.ends(0)
}

// server adds a server, and downloads and reads comics from it.
func (d *desktop) server(t *testing.T) {
	comic := filepath.Join(t.TempDir(), "x.cbz")
	makeComic(comic, 3)
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		feed := func(title, entries string) {
			fmt.Fprintf(w, `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:p="http://vaemendis.net/opds-pse/ns"><title>%s</title>%s</feed>`, title, entries)
		}
		switch r.URL.Path {
		case "/KEY":
			feed("Shelf", `<entry><title>Comics</title><link type="application/atom+xml;profile=opds-catalog" href="/KEY/all"/></entry>`)
		case "/KEY/all":
			all := ""
			for i := range 3 {
				all += fmt.Sprintf(`<entry><title>Issue %d</title><link rel="http://opds-spec.org/acquisition" type="application/vnd.comicbook+zip" href="/KEY/file"/>
					<link rel="http://vaemendis.net/opds-pse/stream" type="image/jpeg" p:count="3" href="/KEY/page?i=%d&amp;n={pageNumber}"/></entry>`, i+1, i)
			}
			feed("Comics", all)
		case "/KEY/file":
			http.ServeFile(w, r, comic)
		case "/KEY/page":
			w.Write(picture())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	wasAsked := func(path string) func() bool {
		return func() bool { mu.Lock(); defer mu.Unlock(); return asked[path] > 0 }
	}

	u := d.user(t, "")
	// This is one of the few folders of the user that the sandbox lets every process read.
	trusted := u.path(".icons/server.pem")
	os.Mkdir(filepath.Dir(trusted), 0o700)
	os.WriteFile(trusted, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600)
	u.env = append(u.env, "SSL_CERT_FILE="+trusted)
	u.start()
	u.at("cbzread")
	first := u.focused().PID
	u.settings(library)
	u.press("Right")
	u.shot("settings-library")
	u.press("Return")
	u.at("Add a server")
	u.write("Home")
	u.press("Tab")
	u.write(srv.URL + "/none")
	u.press("Return")
	u.until("it tries the address", wasAsked("/none"))
	time.Sleep(500 * time.Millisecond)
	u.shot("form-wrong")
	if len(u.added().Servers) != 0 {
		t.Error("saved a wrong address")
	}
	u.press("ctrl+a")
	u.write(srv.URL + "/KEY")
	u.press("Return")
	u.until("the server is saved", func() bool { a := u.added(); return len(a.Servers) == 1 && a.Servers[0].Name == "Home" })
	time.Sleep(500 * time.Millisecond)
	u.shot("form-found")
	u.press("Return")
	// It starts again, as the sandbox did not allow the server before.
	u.until("there is a new window", func() bool { w := u.focused(); return w.Name == "cbzread" && w.PID != first })
	u.tab = look
	time.Sleep(time.Second)
	u.shot("server")
	u.press("Return")
	u.until("the folder is open", wasAsked("/KEY/all"))
	time.Sleep(500 * time.Millisecond)

	// The first download asks where to, and that stays.
	pick := func(folder string) {
		t.Helper()
		os.MkdirAll(u.path(folder), 0o700)
		u.at("Choose a folder for downloads")
		u.press("slash", "ctrl+a")
		u.write(u.path(folder))
		u.press("Return", "o")
		u.at("cbzread")
	}
	want, _ := os.ReadFile(comic)
	arrives := func(name string) {
		t.Helper()
		u.until(name+" is there", func() bool { got, _ := os.ReadFile(u.path(name)); return bytes.Equal(got, want) })
	}
	u.press("Left", "d") // The first key only shows what is selected.
	pick("Comics")
	arrives("Comics/Issue 1.cbz")
	if got := u.added().Downloads; got != u.path("Comics") {
		t.Errorf("downloads go to %q", got)
	}
	u.shot("downloaded")
	u.settings(downloads)
	u.press("Down", "Return")
	u.shot("settings-downloads")
	u.press("Escape", "Right", "d")
	pick("Other")
	arrives("Other/Issue 2.cbz")
	u.settings(downloads)
	u.press("Return")
	pick("Third")
	u.until("there is a new folder", func() bool { return u.added().Downloads == u.path("Third") })
	u.press("Escape")

	u.press("Right", "Return", "Return")
	u.until("a comic is open", func() bool { return u.focused().Name == "Issue 3 – cbzread" })
	u.until("a page is there", wasAsked("/KEY/page"))
	u.shot("streamed")
	u.press("q", "q")
	u.at("cbzread")
	u.settings(library)
	u.press("Down", "Down", "Down")
	u.shot("settings-server")
	u.press("Return")
	u.at("Change a server")
	u.press("Escape")
	u.at("cbzread")
	u.press("ctrl+q")
	u.ends(0)
}

// colors changes the color scheme, in a window for a folder that is not in the library.
func (d *desktop) colors(t *testing.T) {
	u := d.user(t, "")
	makeComic(u.path("Comics/a.cbz"), 1)
	tinty := u.path("data/tinted-theming/tinty")
	putScheme(filepath.Join(tinty, "repos/schemes/base16/nord.yaml"))
	putScheme(filepath.Join(tinty, "repos/schemes/base16/other.yaml"))
	putScheme(u.path("mine.yaml"))
	view := func() progress.View {
		s, _ := progress.Open(u.path("state/cbzread/progress.json"))
		return s.View()
	}
	u.start(u.path("Comics"))
	u.at("a – cbzread")
	u.press("ctrl+z") // A message offers to add the folder.
	u.until("the folder is added", func() bool { return slices.Equal(u.added().Folders, []string{u.path("Comics")}) })
	os.WriteFile(filepath.Join(tinty, "current_scheme"), []byte("base16-nord"), 0o600)
	u.settings(look)
	u.press("Down", "Return")
	time.Sleep(300 * time.Millisecond)
	u.shot("schemes")
	u.press("Down", "Down", "Return")
	u.until("the scheme is saved", func() bool { return view().Theme == "base16-other" })
	u.press("Escape", "Up", "Up", "Up", "Up", "Down", "Right", "Return")
	u.at("Choose a color scheme")
	u.press("slash", "ctrl+a")
	u.write(u.path("mine.yaml"))
	u.press("Return")
	u.at("a – cbzread")
	u.until("the file is used", func() bool { return view().Theme == "file" })
	u.press("Escape", "ctrl+q")
	u.ends(0)
}

// mistakes are those of the user, and what does not work on this computer.
func (d *desktop) mistakes(t *testing.T) {
	u := d.user(t, "{\n\"folders\": 3}")
	os.MkdirAll(u.path("state/cbzread"), 0o700)
	os.WriteFile(u.path("state/cbzread/progress.json"), []byte("damaged"), 0o600)
	u.start()
	u.at("cbzread")
	u.shot("mistake")
	u.command("swaymsg", "[title=\"^cbzread$\"] kill").Run() // As with a mouse.
	u.ends(0)
	if out := u.out.String(); !strings.Contains(out, "line 2") || !strings.Contains(out, "progress will not be saved") {
		t.Errorf("it said %q", out)
	}
	if data, _ := os.ReadFile(u.path("state/cbzread/progress.json")); string(data) != "damaged" {
		t.Error("the damaged file was replaced")
	}

	run := func(code int, want string, env []string, args ...string) {
		t.Helper()
		cmd := u.command(u.exe, args...)
		cmd.Env = append(slices.Clone(u.env), env...)
		out, _ := cmd.CombinedOutput()
		if got := cmd.ProcessState.ExitCode(); got != code || !strings.Contains(string(out), want) {
			t.Errorf("%q, %q: exit code %d, %s", env, args, got, out)
		}
	}
	run(0, "Usage: cbzread", nil, "-h")
	run(1, "HOME", []string{"HOME=", "XDG_CONFIG_HOME="})
	run(1, "", []string{"WAYLAND_DISPLAY=none"}, "-no-sandbox")
	for _, role := range []string{asReader, asPicker, asForm, asProbe} {
		run(1, "did not start properly", []string{roleMark + "=" + role})
	}
	// The same without a screen, when it is not the first window.
	for _, role := range []string{asPicker, asForm} {
		u.env = append(u.env, "WAYLAND_DISPLAY=none")
		mine, theirs := pair(t)
		json.NewEncoder(mine).Encode(setup{})
		cmd := u.command(u.exe)
		cmd.Env = append(cmd.Env, roleMark+"="+role)
		cmd.ExtraFiles = []*os.File{theirs}
		if cmd.Run(); cmd.ProcessState.ExitCode() != 1 {
			t.Errorf("%s: exit code %d", role, cmd.ProcessState.ExitCode())
		}
		mine.Close()
		theirs.Close()
	}
}

func fingerprint(t *testing.T, path string) string {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	id, _, err := comic.Identify(f)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func makeComic(path string, pages int) {
	os.MkdirAll(filepath.Dir(path), 0o700)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := range pages {
		w, _ := z.Create(fmt.Sprintf("%d.jpg", i))
		w.Write(picture())
	}
	z.Close()
	os.WriteFile(path, b.Bytes(), 0o600)
}
