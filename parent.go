package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"cbzread/internal/config"
	"cbzread/internal/progress"
	"cbzread/internal/sandbox"
	"cbzread/internal/theme"
	"cbzread/internal/ui"
)

// parent is the process that the user starts. It reads the settings, runs the
// reader and helps it. It must never open a comic or connect to a server itself.
type parent struct {
	exe, config, added string
	args               []string
	confined           bool
	tinty              theme.Tinty
	schemes            chan theme.Palette // those that tinty applies

	mu   sync.Mutex // guards the following
	from string     // where the picker starts
	tab  string     // to show after starting again
}

// session is one run of the reader, with the settings that it has. Those do not
// change meanwhile.
type session struct {
	*parent
	settings config.Config // with what the user added in the program
	setup    setup
	again    atomic.Bool // start another reader when this one ends

	// The parent's mu guards these as well. folders are those of the library, also
	// the ones that were removed or added since the reader started. It cannot open the
	// latter itself; granted has them by their index.
	folders  []string
	granted  map[int]*os.Root
	onceFrom string // where the picker for a single download starts, if not at the usual folder

	saving       sync.Mutex        // guards the following
	downloads    map[int]*download // nil once the reader has ended
	lastDownload int
	once         []string // the folders picked for some downloads only
	made         []string // the folders that were made for downloads
}

// runParent starts the reader, and again if that asks for it. It returns the exit
// code.
func runParent(cfgPath string, args []string, confined bool) int {
	exe, err := os.Executable()
	if err != nil {
		log.Print(err)
		return 1
	}
	if confined && sandbox.Version() == 0 {
		log.Print("running without a sandbox: ", sandbox.ErrUnsupported)
		confined = false
	}
	if confined && !sandbox.Complete() {
		log.Print("the sandbox is not complete, because this version of Linux cannot restrict the use of other programs' sockets")
	}
	p := &parent{
		exe: exe, config: cfgPath, added: config.AddedPath(cfgPath), args: slices.Clone(args), confined: confined,
		tinty: theme.FindTinty(), schemes: make(chan theme.Palette),
	}
	for i, r := range p.args {
		if abs, err := filepath.Abs(r); err == nil {
			p.args[i] = abs
		}
	}
	s := p.load()
	go follow(p.tinty, s.setup.Tinty, p.schemes)
	for {
		if code := s.run(); code != 0 || !s.again.Load() {
			return code
		}
		s = p.load()
	}
}

func (p *parent) setTab(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tab = name
}

func (p *parent) setFrom(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.from = path
}

// load reads the settings. If there is a mistake in them, the reader says so.
func (p *parent) load() *session {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := setup{Restore: len(p.args) == 0, ConfigPath: p.config, Tab: p.tab}
	p.tab = ""
	cfg, wrong, err := config.Load(p.config)
	if err != nil {
		log.Printf("%s: %v", p.config, err)
		s.Wrong = err.Error()
	}
	s.Problems = append(s.Problems, wrong...)
	if d := cfg.Downloads; d != "" && !slices.ContainsFunc(cfg.Folders, func(f string) bool { return inside(f, d) }) {
		cfg.Folders = append(cfg.Folders, d)
	}
	s.FixedFolders = len(cfg.Folders)
	for _, srv := range cfg.Servers {
		s.Servers = append(s.Servers, serverName{srv.Name, srv.AllowHTTP, true})
	}
	added, wrong, err := config.LoadAdded(p.added)
	if err != nil {
		s.Problems = append(s.Problems, fmt.Sprintf("Cannot use %s: %v", p.added, err))
	}
	s.Problems = append(s.Problems, wrong...)
	for _, f := range added.Folders {
		if !slices.Contains(cfg.Folders, f) {
			cfg.Folders = append(cfg.Folders, f)
		}
	}
	for _, srv := range added.Servers {
		if slices.ContainsFunc(cfg.Servers, func(o config.Server) bool { return o.Name == srv.Name }) {
			s.Problems = append(s.Problems, fmt.Sprintf("There are two servers called %q. The one in config.json is used.", srv.Name))
			continue
		}
		cfg.Servers = append(cfg.Servers, srv)
		s.Servers = append(s.Servers, serverName{srv.Name, srv.AllowHTTP, false})
	}
	s.Settings, s.Folders, s.Roots = cfg.Settings, cfg.Folders, cfg.Folders
	s.Downloads, s.FixedDownloads = downloadFolder(cfg.Downloads, added.Downloads, cfg.Folders), cfg.Downloads != ""
	if len(p.args) > 0 {
		s.Roots = p.args
	}
	if len(p.args) == 1 {
		if info, err := os.Stat(p.args[0]); err == nil && info.IsDir() {
			s.Keep = !slices.Contains(cfg.Folders, p.args[0])
		} else if err == nil {
			s.Beside = beside(p.args[0])
		}
	}
	if path, err := progress.DefaultPath(); err != nil {
		s.Problems = append(s.Problems, "Your reading progress will not be saved: "+err.Error())
	} else if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		s.Problems = append(s.Problems, "Your reading progress will not be saved: "+err.Error())
	} else {
		s.Progress = path
	}
	s.Schemes = len(p.tinty.Names()) > 0
	loadThemes(&s, p.tinty)
	if p.from == "" {
		p.from, _ = os.UserHomeDir()
		if len(cfg.Folders) > 0 {
			p.from = cfg.Folders[0]
		}
	}
	return &session{parent: p, settings: cfg, setup: s, folders: slices.Clone(cfg.Folders), granted: map[int]*os.Root{}, downloads: map[int]*download{}}
}

// mostBeside is the most comics in a folder for which the reader gets to know the
// others when it opens one of them.
const mostBeside = 500

// beside returns the comics in the folder of the given one. Only their names are
// looked at.
func beside(path string) []string {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil
	}
	var all []string
	for _, e := range entries {
		if e.Type().IsRegular() && isComic(e.Name()) {
			all = append(all, filepath.Join(filepath.Dir(path), e.Name()))
		}
	}
	if len(all) > mostBeside || !slices.Contains(all, path) {
		return nil
	}
	return all
}

// run runs a reader until that ends, and returns its exit code.
func (p *session) run() int {
	conn, wait, err := start(p.exe, asReader, rules(p.exe, p.setup, p.settings.Servers), p.confined)
	if err != nil {
		log.Print("could not start: ", err)
		return 1
	}
	served := make(chan struct{})
	go func() {
		serve(conn, p.setup, p.do, p.schemes)
		close(served)
	}()
	err = wait()
	// A window of the picker that is still open can no longer change anything.
	conn.Close()
	<-served
	p.dropDownloads()
	p.mu.Lock()
	for _, root := range p.granted {
		root.Close()
	}
	p.mu.Unlock()
	if err != nil {
		if e := (*exec.ExitError)(nil); errors.As(err, &e) && e.ExitCode() > 0 {
			return e.ExitCode()
		}
		log.Print(err)
		return 1
	}
	return 0
}

// do does what the reader asks for. It checks everything, since the reader may no
// longer be what it was.
func (p *session) do(r request) (reply, error) {
	switch r.Do {
	case doAddress:
		if r.Index < 0 || r.Index >= len(p.settings.Servers) {
			return reply{}, errors.New("there is no such server")
		}
		address, err := p.settings.Servers[r.Index].Address()
		return reply{Address: address}, err
	case doRestart:
		p.again.Store(true)
		return reply{}, nil
	case doOpen:
		path, err := p.pick(ui.PickAny, "", "")
		if err != nil || path == "" {
			return reply{}, err
		}
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return reply{}, openWindow(p.exe, path, p.confined)
		}
		return p.addFolder(path)
	case doAddFolder:
		path, err := p.pick(ui.PickFolder, "", "")
		if err != nil || path == "" {
			return reply{}, err
		}
		return p.addFolder(path)
	case doKeepShown:
		if !p.setup.Keep {
			return reply{}, errors.New("there is no folder to add")
		}
		return reply{}, p.keepFolder(p.setup.Roots[0])
	case doForgetFolder, doKeepFolder:
		p.mu.Lock()
		folders := p.folders
		p.mu.Unlock()
		if r.Index < p.setup.FixedFolders || r.Index >= len(folders) {
			return reply{}, errors.New("there is no such folder")
		}
		folder := folders[r.Index]
		return reply{}, p.change(func(a *config.Added) error {
			if r.Do == doKeepFolder {
				a.AddFolder(folder)
			} else {
				a.Folders = slices.DeleteFunc(a.Folders, func(f string) bool { return f == folder })
			}
			return nil
		})
	case doForgetServer, doKeepServer, doEditServer:
		if r.Index < 0 || r.Index >= len(p.settings.Servers) || p.setup.Servers[r.Index].Fixed {
			return reply{}, errors.New("there is no such server")
		}
		srv := p.settings.Servers[r.Index]
		switch r.Do {
		case doEditServer:
			changed, err := p.askServer(&srv)
			return reply{Changed: changed}, err
		case doKeepServer:
			return reply{}, p.change(func(a *config.Added) error { return a.PutServer(srv.Name, srv) })
		}
		return reply{}, p.change(func(a *config.Added) error {
			a.Servers = slices.DeleteFunc(a.Servers, func(o config.Server) bool { return o.Name == srv.Name })
			return nil
		})
	case doFiles:
		all, err := p.files(r.Index)
		return reply{Files: all}, err
	case doFile:
		f, err := p.file(r.Index, string(r.File))
		return reply{file: f}, err
	case doDownloads:
		return p.pickDownloads()
	case doDownloadOnce:
		return p.pickOnce()
	case doNewDownload:
		return p.newDownload(r.Index, r.Series, r.Name)
	case doKeepDownload, doDropDownload:
		return p.endDownload(r.Index, r.Do == doKeepDownload)
	case doAddServer:
		changed, err := p.askServer(nil)
		return reply{Changed: changed}, err
	case doSchemes:
		return reply{Names: p.tinty.Names()}, nil
	case doScheme:
		c, err := p.tinty.Scheme(r.Name)
		return schemeReply(c, err)
	case doSchemeFile:
		path, err := p.pick(ui.PickScheme, "", "")
		if err != nil || path == "" {
			return reply{}, err
		}
		c, err := theme.Load(path)
		return schemeReply(c, err)
	}
	return reply{}, errors.New("unknown request")
}

// addFolder adds a folder that the user picked to the library. The reader can show
// it at once; see files.
func (p *session) addFolder(path string) (reply, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return reply{}, err
	}
	p.mu.Lock()
	// A window for something that the user named shows that, and not the library.
	missing := !p.setup.Restore && !slices.Contains(p.args, path)
	p.mu.Unlock()
	err = p.keepFolder(path)
	if errors.As(err, new(alreadyKept)) && missing {
		err = nil // It is in the library, but that is not what this window shows.
	}
	if err != nil {
		root.Close()
		return reply{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if missing {
		p.args = append(slices.Clone(p.args), path)
	}
	i := slices.Index(p.folders, path)
	if i < 0 {
		i = len(p.folders)
		p.folders = append(p.folders, path)
	}
	if p.granted[i] != nil || slices.Contains(p.setup.Roots, path) {
		root.Close() // The reader has it already.
	} else {
		p.granted[i] = root
	}
	return reply{Folder: path, Index: i}, nil
}

// alreadyKept is a folder that cannot be added because it is there already.
type alreadyKept string

func (a alreadyKept) Error() string { return string(a) + " is in the library already" }

// keepFolder adds a folder to the library.
func (p *session) keepFolder(path string) error {
	// The reader can read all that is in the library's folders. Nothing there may
	// tell it the addresses of the servers.
	for _, name := range []string{p.config, p.added} {
		real, err := filepath.EvalSymlinks(name) // It may be a link to a file elsewhere.
		if inside(path, name) || (err == nil && inside(path, real)) {
			return fmt.Errorf("%s is too much, because cbzread's own settings are in it; choose the folder with your comics", path)
		}
	}
	return p.change(func(a *config.Added) error {
		if slices.Contains(a.Folders, path) || slices.Contains(p.settings.Folders[:p.setup.FixedFolders], path) {
			return alreadyKept(path)
		}
		a.AddFolder(path)
		return nil
	})
}

// inside reports whether a file is somewhere in a folder, also by way of links.
func inside(folder, file string) bool {
	real := func(path string) string {
		if p, err := filepath.EvalSymlinks(path); err == nil {
			return p
		}
		return path
	}
	rel, err := filepath.Rel(real(folder), filepath.Join(real(filepath.Dir(file)), filepath.Base(file)))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

func schemeReply(c theme.Palette, err error) (reply, error) {
	if err != nil {
		return reply{}, err
	}
	return reply{Scheme: &c}, nil
}

func (p *parent) change(f func(*config.Added) error) error { return config.ChangeAdded(p.added, f) }

// loadThemes reads tinty's scheme and the one in the settings, if there are any.
func loadThemes(s *setup, tinty theme.Tinty) {
	p, err := tinty.Current()
	if err == nil {
		s.Tinty = &p
	}
	switch name := s.Settings.Theme; {
	case name == "" || name == "default" || name == "light":
		return
	case name == "tinty":
	case theme.IsScheme(name):
		if p, err = tinty.Scheme(name); err == nil {
			s.Scheme = &p
		}
	default:
		if p, err = theme.Load(name); err == nil {
			s.Scheme = &p
		}
	}
	if err != nil {
		s.Problems = append(s.Problems, "Cannot use the theme in config.json: "+err.Error())
	}
}

// follow passes on every scheme that tinty applies from now on.
func follow(tinty theme.Tinty, now *theme.Palette, c chan<- theme.Palette) {
	err := theme.Watch(func() {
		if p, err := tinty.Current(); err == nil && (now == nil || p != *now) {
			now = &p
			c <- p
		}
	}, string(tinty), filepath.Join(string(tinty), "artifacts"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Print("changes by tinty will not be noticed: ", err)
	}
}

// start runs this program in another role, connected to the returned file.
func start(exe, role string, r sandbox.Rules, confined bool) (conn *os.File, wait func() error, err error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	conn = os.NewFile(uintptr(fds[0]), "child")
	theirs := os.NewFile(uintptr(fds[1]), "parent")
	defer theirs.Close()
	cmd := exec.Command(exe)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{theirs}
	cmd.Env = append(os.Environ(), roleMark+"="+role)
	wait = cmd.Wait
	if confined {
		cmd.Env = append(environment(os.Environ(), role == asReader || role == asProbe), roleMark+"="+role)
		// The graphics driver may not write there anyway.
		cmd.Env = append(cmd.Env, "MESA_SHADER_CACHE_DISABLE=true")
		wait, err = sandbox.Start(cmd, r)
	} else {
		err = cmd.Start()
	}
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	return conn, wait, nil
}

// environment leaves out the variables that the window and the network do not
// need, because some people keep secrets there.
func environment(all []string, network bool) []string {
	names := []string{
		"HOME", "LANG", "LANGUAGE", "LOCALE_ARCHIVE", "TZ", "TZDIR", "WAYLAND_DISPLAY", "WAYLAND_DEBUG",
		"XDG_RUNTIME_DIR", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_DATA_DIRS", "XDG_CONFIG_HOME", "XDG_CACHE_HOME",
		"XDG_CURRENT_DESKTOP", "XDG_SESSION_TYPE", "LD_LIBRARY_PATH", "DRI_PRIME", "GODEBUG", "GOMAXPROCS", "GOMEMLIMIT", "GOTRACEBACK",
	}
	// Locale, mouse pointer, keyboard, and graphics drivers.
	prefixes := []string{"LC_", "XCURSOR_", "XKB_", "MESA_", "LIBGL_", "EGL_", "__EGL_", "__GL_", "__GLX_", "__NV_", "GBM_", "GALLIUM_"}
	if network {
		names = append(names, "HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy",
			"SSL_CERT_FILE", "SSL_CERT_DIR", "NIX_SSL_CERT_FILE", "RES_OPTIONS", "LOCALDOMAIN")
	}
	var some []string
	for _, v := range all {
		name, _, _ := strings.Cut(v, "=")
		if slices.Contains(names, name) || slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
			some = append(some, v)
		}
	}
	return some
}

// dialog starts a child that shows a window of its own. It can neither read any
// comic nor use the network.
func (p *session) dialog(role string, r sandbox.Rules, s setup) (*os.File, func() error, error) {
	if p.setup.Progress != "" {
		r.Read = append(r.Read, filepath.Dir(p.setup.Progress)) // For the theme and keys.
	}
	conn, wait, err := start(p.exe, role, r, p.confined)
	if err != nil {
		return nil, nil, fmt.Errorf("could not show the window: %w", err)
	}
	s.Progress, s.Settings, s.Tinty, s.Scheme = p.setup.Progress, p.setup.Settings, p.setup.Tinty, p.setup.Scheme
	go json.NewEncoder(conn).Encode(s)
	return conn, wait, nil
}

// pick lets the user choose a file or a folder, and returns its path. That is
// empty if the user changed their mind. It starts in the folder start, or else where the
// user was the last time. usual is a folder to offer with a button of its own, if any.
func (p *session) pick(kind ui.PickKind, start, usual string) (string, error) {
	r := rules(p.exe, setup{}, nil)
	r.List = []string{"/"} // It can see all names, but not what is in the files.
	p.mu.Lock()
	from := p.from
	p.mu.Unlock()
	if start != "" {
		from = start
	}
	conn, wait, err := p.dialog(asPicker, r, setup{Roots: p.settings.Folders, Start: from, Pick: kind, Downloads: usual})
	if err != nil {
		return "", err
	}
	defer conn.Close()
	var c picked
	decoded := json.NewDecoder(io.LimitReader(conn, 64<<10)).Decode(&c)
	if err := wait(); err != nil {
		return "", fmt.Errorf("the file picker failed: %w", err)
	}
	if decoded != nil || c.Path == "" {
		return "", nil
	}
	info, err := os.Stat(c.Path)
	if err != nil {
		return "", err
	}
	file := info.Mode().IsRegular() && kind.Takes(c.Path)
	if !filepath.IsAbs(c.Path) || !(file || (info.IsDir() && kind != ui.PickScheme)) {
		return "", errors.New("this cannot be opened")
	}
	if kind == ui.PickDownloads {
		return c.Path, nil // The comics that the user looks for next are not there.
	}
	if p.setFrom(c.Path); file {
		p.setFrom(filepath.Dir(c.Path))
	}
	return c.Path, nil
}

func isComic(path string) bool { return strings.EqualFold(filepath.Ext(path), ".cbz") }

// openWindow starts another cbzread, which goes on when this one ends.
func openWindow(exe, path string, confined bool) error {
	cmd := exec.Command(exe, path)
	if !confined {
		cmd.Args = []string{exe, "-no-sandbox", path}
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// rules says what the reader may use.
func rules(exe string, s setup, servers []config.Server) sandbox.Rules {
	home, _ := os.UserHomeDir()
	r := sandbox.Rules{
		Exec: []string{exe},
		Read: slices.Concat([]string{
			// Libraries, graphics drivers, certificates and mouse pointers.
			"/nix/store", "/usr", "/lib", "/lib64", "/etc", "/opt", "/run/opengl-driver", "/run/opengl-driver-32",
			"/run/systemd/resolve", filepath.Join(home, ".icons"), filepath.Join(home, ".local/share/icons"),
			"/sys", "/proc", "/dev/urandom", "/dev/random",
		}, s.Roots, s.Beside),
		Device: []string{"/dev/dri", "/dev/null", "/dev/zero", "/dev/udmabuf"},
		Socket: []string{waylandSocket()},
	}
	if loader, err := sandbox.Loader(exe); err == nil && loader != "" {
		r.Exec = append(r.Exec, loader)
	}
	if nvidia, _ := filepath.Glob("/dev/nvidia*"); nvidia != nil {
		r.Device = append(r.Device, nvidia...)
	}
	if s.Progress != "" {
		r.Write = []string{filepath.Dir(s.Progress)}
	}
	if len(servers) == 0 {
		return r
	}
	// To look up names.
	r.Socket = append(r.Socket, "/run/nscd/socket", "/var/run/nscd/socket", "/run/systemd/resolve", "/run/avahi-daemon/socket")
	r.Ports = []int{53}
	for _, srv := range servers {
		port := portOf(srv.URL)
		if port == 0 {
			r.AnyPort = true // Its address is not known yet.
		}
		r.Ports = append(r.Ports, port)
	}
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		r.AnyPort = r.AnyPort || os.Getenv(name) != ""
	}
	return r
}

// portOf returns the port of a server's address, or 0 if there is no address.
func portOf(address string) int {
	u, err := url.Parse(address)
	if err != nil {
		return 0
	}
	if port, err := strconv.Atoi(u.Port()); err == nil {
		return port
	}
	return map[string]int{"http": 80, "https": 443}[u.Scheme]
}

func waylandSocket() string {
	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		name = "wayland-0"
	}
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), name)
}
