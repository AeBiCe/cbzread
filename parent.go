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
	"syscall"

	"cbzread/internal/config"
	"cbzread/internal/progress"
	"cbzread/internal/sandbox"
	"cbzread/internal/theme"
)

// runParent starts the reader and helps it until it ends. It returns the exit
// code. It must never open a comic or connect to a server itself.
func runParent(cfg config.Config, cfgPath string, args []string, confined bool) int {
	s := setup{Roots: args, Restore: len(args) == 0, Settings: cfg.Settings}
	if len(args) == 0 {
		s.Roots = cfg.Folders
	}
	for i, r := range s.Roots {
		if abs, err := filepath.Abs(r); err == nil {
			s.Roots[i] = abs
		}
	}
	s.Empty = "No CBZ files found."
	if len(s.Roots) == 0 {
		s.Empty = "No comic folders yet.\n\nPress o to open a comic or a folder, or list your folders in\n" +
			cfgPath + "\n\n" + `{"folders": ["~/Comics"]}`
	}
	for _, srv := range cfg.Servers {
		s.Servers = append(s.Servers, serverName{srv.Name, srv.AllowHTTP})
	}
	if path, err := progress.DefaultPath(); err != nil {
		log.Print("progress will not be saved: ", err)
	} else if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Print("progress will not be saved: ", err)
	} else {
		s.Progress = path
	}
	tinty := theme.FindTinty()
	loadThemes(&s, tinty)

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
	conn, wait, err := start(exe, asReader, rules(exe, s, cfg.Servers), confined)
	if err != nil {
		log.Print("could not start: ", err)
		return 1
	}

	from, _ := os.UserHomeDir()
	if len(cfg.Folders) > 0 {
		from = cfg.Folders[0]
	}
	choose := func() error {
		path, err := pick(exe, s, cfg.Folders, from, confined)
		if err != nil || path == "" {
			return err
		}
		if from = path; isComic(path) {
			from = filepath.Dir(path)
		}
		return openWindow(exe, path, confined)
	}
	go serve(conn, s, func(i int) (string, error) {
		if i < 0 || i >= len(cfg.Servers) {
			return "", errors.New("there is no such server")
		}
		return cfg.Servers[i].Address()
	}, choose, follow(tinty, s.Tinty))
	if err := wait(); err != nil {
		if e := (*exec.ExitError)(nil); errors.As(err, &e) && e.ExitCode() > 0 {
			return e.ExitCode()
		}
		log.Print(err)
		return 1
	}
	return 0
}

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
func follow(tinty theme.Tinty, now *theme.Palette) <-chan theme.Palette {
	c := make(chan theme.Palette)
	go func() {
		err := theme.Watch(func() {
			if p, err := tinty.Current(); err == nil && (now == nil || p != *now) {
				now = &p
				c <- p
			}
		}, string(tinty), filepath.Join(string(tinty), "artifacts"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Print("changes by tinty will not be noticed: ", err)
		}
	}()
	return c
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
		cmd.Env = append(environment(os.Environ(), role == asReader), roleMark+"="+role)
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

// pick lets the user choose a comic or a folder, and returns its path. That is
// empty if the user changed their mind.
func pick(exe string, s setup, places []string, from string, confined bool) (string, error) {
	r := rules(exe, setup{}, nil)
	r.List = []string{"/"} // It can see all names, but not what is in the files.
	if s.Progress != "" {
		r.Read = append(r.Read, filepath.Dir(s.Progress)) // For the theme and keys.
	}
	conn, wait, err := start(exe, asPicker, r, confined)
	if err != nil {
		return "", fmt.Errorf("could not show the file picker: %w", err)
	}
	defer conn.Close()
	s.Roots, s.Servers, s.Start = places, nil, from
	go json.NewEncoder(conn).Encode(s)
	var p picked
	decoded := json.NewDecoder(io.LimitReader(conn, 64<<10)).Decode(&p)
	if err := wait(); err != nil {
		return "", fmt.Errorf("the file picker failed: %w", err)
	}
	if decoded != nil || p.Path == "" {
		return "", nil
	}
	info, err := os.Stat(p.Path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(p.Path) || !(info.IsDir() || (info.Mode().IsRegular() && isComic(p.Path))) {
		return "", errors.New("only folders and CBZ files can be opened")
	}
	return p.Path, nil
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
		}, s.Roots),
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
