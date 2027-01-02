package sandbox

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// TestMain also is the program that runs in the sandbox. It tries everything it
// is told to and prints what works.
func TestMain(m *testing.M) {
	if os.Getenv("SANDBOX_TRY") == "" {
		os.Exit(m.Run())
	}
	for _, arg := range os.Args[1:] {
		what, target, _ := strings.Cut(arg, "=")
		var err error
		switch what {
		case "read":
			_, err = os.ReadFile(target)
		case "list":
			_, err = os.ReadDir(target)
		case "write":
			err = os.WriteFile(target, []byte("x"), 0o600)
		case "rename":
			err = os.Rename(target, target+"2")
		case "exec":
			err = exec.Command(target).Run()
			if e := (*exec.ExitError)(nil); errors.As(err, &e) {
				err = nil
			}
		case "tcp", "unix", "udp":
			var c net.Conn
			if c, err = net.Dial(what, target); err == nil {
				c.Close()
			}
		case "listen":
			var l net.Listener
			if l, err = net.Listen("tcp", target); err == nil {
				l.Close()
			}
		case "socket":
			var family, kind, protocol, fd int
			fmt.Sscan(target, &family, &kind, &protocol)
			if fd, err = syscall.Socket(family, kind, protocol); err == nil {
				syscall.Close(fd)
			}
		case "call": // number and arguments; it works unless the filter stops it
			var n, a, b uintptr
			fmt.Sscan(target, &n, &a, &b)
			if _, _, errno := syscall.Syscall(n, a, b, 0); errno == syscall.ENOSYS || errno == syscall.EPERM {
				err = errno
			}
		case "limit": // of a process, where 0 is this one
			var pid uintptr
			fmt.Sscan(target, &pid)
			limit := syscall.Rlimit{Cur: 1 << 30, Max: 1 << 30}
			if _, _, errno := syscall.Syscall6(syscall.SYS_PRLIMIT64, pid, syscall.RLIMIT_FSIZE, uintptr(unsafe.Pointer(&limit)), 0, 0, 0); errno != 0 {
				err = errno
			}
		case "priority":
			var pid int
			fmt.Sscan(target, &pid)
			err = syscall.Setpriority(syscall.PRIO_PROCESS, pid, 19)
		case "affinity":
			var pid uintptr
			fmt.Sscan(target, &pid)
			var cpus [128]byte
			if _, _, errno := syscall.RawSyscall(syscall.SYS_SCHED_GETAFFINITY, 0, uintptr(len(cpus)), uintptr(unsafe.Pointer(&cpus))); errno != 0 {
				err = errno
			} else if _, _, errno := syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, pid, uintptr(len(cpus)), uintptr(unsafe.Pointer(&cpus))); errno != 0 {
				err = errno
			}
		case "chmod":
			err = os.Chmod(target, 0o644)
		case "chown":
			err = os.Lchown(target, os.Getuid(), os.Getgid())
		case "touch":
			err = os.Chtimes(target, time.Unix(1, 0), time.Unix(1, 0))
		case "xattr":
			err = syscall.Setxattr(target, "user.test", []byte("x"), 0)
		case "unxattr":
			if err = syscall.Removexattr(target, "user.test"); err == syscall.ENODATA {
				err = nil
			}
		case "fastopen":
			a, _ := net.ResolveTCPAddr("tcp", target)
			var fd int
			if fd, err = syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0); err == nil {
				err = syscall.Sendto(fd, []byte("x"), fastOpen, &syscall.SockaddrInet4{Port: a.Port, Addr: [4]byte(a.IP.To4())})
			}
		case "kill":
			err = syscall.Kill(os.Getppid(), 0)
		}
		fmt.Printf("%s %v\n", what+"="+filepath.Base(target), err == nil)
	}
}

func TestSandbox(t *testing.T) {
	if Version() == 0 {
		t.Skip(ErrUnsupported)
	}
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	for _, d := range []string{"comics", "secret", "state"} {
		os.Mkdir(path(d), 0o700)
		os.WriteFile(path(d+"/file"), []byte("x"), 0o600)
	}
	os.Symlink(path("secret/file"), path("comics/link"))
	os.WriteFile(path("single"), nil, 0o600)
	listen := func(network, address string) net.Listener {
		l, err := net.Listen(network, address)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	yes, no := listen("tcp", "127.0.0.1:0"), listen("tcp", "127.0.0.1:0")
	t.Chdir(dir) // The address of a socket has to be short.
	listen("unix", "allowed.sock")
	listen("unix", "bus.sock")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rules := Rules{
		Exec:  append([]string{exe}, loaders(t, exe)...),
		Read:  []string{"/nix/store", "/usr", "/lib", "/lib64", "/proc", "/sys", "/dev/null", path("comics"), path("single"), path("missing")},
		Write: []string{path("state")}, Socket: []string{path("allowed.sock")}, Ports: []int{yes.Addr().(*net.TCPAddr).Port},
	}
	run := func(rules Rules, args ...string) string {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), "SANDBOX_TRY=1")
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = &out, os.Stderr
		wait, err := Start(cmd, rules)
		if err != nil {
			t.Fatal(err)
		}
		if err := wait(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	allowed := run(rules, "list="+path("comics"), "read="+path("comics/file"), "read="+path("single"),
		"write="+path("state/new"), "rename="+path("state/new"), "tcp="+yes.Addr().String(), "unix="+path("allowed.sock"),
		"socket=1 1 0", "socket=16 3 0", "socket=2 1 0", "socket=2 526337 6", "socket=10 2 17",
		"limit=0", "affinity=0")
	if strings.Contains(allowed, "false") {
		t.Errorf("denied too much:\n%s", allowed)
	}
	tries := []string{"list=" + dir, "read=" + path("secret/file"), "read=" + path("comics/link"), "write=" + path("comics/file"),
		"write=" + path("comics/new"), "rename=" + path("comics/file"), "exec=/bin/sh",
		"socket=2 1 262", "socket=10 1 262", "socket=2 5 0", "socket=2 1 132", "socket=17 3 0", "socket=40 1 0",
		"call=425 1 0", "call=426 0 0", "call=427 0 0", // io_uring
		"call=452 0 0", "call=463 0 0", "call=466 0 0", "call=469 0 0",
		"fastopen=" + yes.Addr().String()}
	for _, what := range []string{"chmod=", "chown=", "touch=", "xattr=", "unxattr="} {
		tries = append(tries, what+path("secret/file"), what+path("comics/file"), what+path("state/file"))
	}
	// Other programs of the user.
	other := exec.Command("sleep", "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	for _, what := range []string{"limit", "priority", "affinity"} {
		tries = append(tries, fmt.Sprintf("%s=%d", what, other.Process.Pid))
	}
	for _, n := range architectures[runtime.GOARCH].shared {
		tries = append(tries, fmt.Sprintf("call=%d 0 0", n))
	}
	if Version() >= versionTCP {
		tries = append(tries, "tcp="+no.Addr().String(), "listen=127.0.0.1:0")
	}
	if Version() >= versionScope {
		tries = append(tries, "kill")
	}
	if Complete() {
		tries = append(tries, "unix="+path("bus.sock"))
	}
	if out := run(rules, tries...); strings.Contains(out, "true") {
		t.Errorf("allowed too much:\n%s", out)
	}
	// Seeing names does not mean reading.
	names := rules
	names.List = []string{"/"}
	if out := run(names, "list="+path("secret")); !strings.Contains(out, "true") {
		t.Errorf("cannot list:\n%s", out)
	}
	if out := run(names, "read="+path("secret/file"), "write="+path("secret/new"), "exec=/bin/sh"); strings.Contains(out, "true") {
		t.Errorf("listing allows more:\n%s", out)
	}
	if Version() >= versionUDP {
		rules.Ports = nil
		if out := run(rules, "tcp="+yes.Addr().String(), "udp=127.0.0.1:53"); strings.Contains(out, "true") {
			t.Errorf("there is a network:\n%s", out)
		}
	}
	if info, err := os.Stat(path("secret/file")); err != nil || info.Mode().Perm() != 0o600 || info.ModTime().Year() < 2000 {
		t.Errorf("a file was changed: %v, %v", info, err)
	}
	// None of this may have an effect on the test itself.
	if _, err := os.ReadFile(path("secret/file")); err != nil {
		t.Error(err)
	}
}

func loaders(t *testing.T, exe string) []string {
	l, err := Loader(exe)
	if err != nil {
		t.Fatal(err)
	}
	return []string{l}
}
