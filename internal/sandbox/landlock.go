// Package sandbox starts a program that can reach only the files and network
// ports it needs. It uses Landlock, which is part of Linux, and needs neither
// special rights nor other programs.
package sandbox

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

// Rules lists what the program may use. Everything else is denied. Paths that
// do not exist are ignored, and a folder includes all it contains.
type Rules struct {
	List   []string // folders of which only the names in them can be seen
	Read   []string
	Write  []string // also reading, and adding and removing files
	Exec   []string // also reading
	Device []string // reading, writing and control
	Socket []string // Unix sockets to connect to
	Ports  []int    // TCP ports to connect to
	// AnyPort allows connections to every port. Without this or Ports, there is
	// no network at all.
	AnyPort bool
}

// These come from linux/landlock.h.
const (
	sysCreateRuleset = 444 // the same number on every architecture
	sysAddRule       = 445
	sysRestrictSelf  = 446

	createVersion = 1
	rulePath      = 1
	rulePort      = 2

	fsExecute    = 1 << 0
	fsWriteFile  = 1 << 1
	fsReadFile   = 1 << 2
	fsReadDir    = 1 << 3
	fsRemoveFile = 1 << 5
	fsMakeFile   = 1 << 8
	fsTruncate   = 1 << 14
	fsIoctl      = 1 << 15
	fsConnect    = 1 << 16
	// fsForFiles are the rights that a rule for a single file can have.
	fsForFiles = fsExecute | fsWriteFile | fsReadFile | fsTruncate | fsIoctl | fsConnect

	netBindTCP    = 1 << 0
	netConnectTCP = 1 << 1
	netBindUDP    = 1 << 2
	netConnectUDP = 1 << 3

	scopeAbstractSockets = 1 << 0
	scopeSignals         = 1 << 1

	oPath              = 0x200000
	prSetNoNewPrivs    = 38
	versionTCP         = 4
	versionScope       = 6
	versionUnixSockets = 9
	versionUDP         = 10
)

// ErrUnsupported means that the kernel has no Landlock, or has it turned off.
var ErrUnsupported = errors.New("this kernel does not support Landlock")

// Version returns the version of Landlock that the kernel has, or 0.
func Version() int {
	v, _, errno := syscall.Syscall(sysCreateRuleset, 0, 0, createVersion)
	if errno != 0 {
		return 0
	}
	return int(v)
}

// Complete reports whether the kernel can enforce every rule. Older versions of
// Landlock do not control which sockets of other programs can be used.
func Complete() bool { return Version() >= versionUnixSockets }

// handled returns the file rights that a version of Landlock knows about.
func handled(version int) uint64 {
	bits := 13
	switch {
	case version >= versionUnixSockets:
		bits = 17
	case version >= 5:
		bits = 16
	case version >= 3:
		bits = 15
	case version >= 2:
		bits = 14
	}
	return 1<<bits - 1
}

// Start starts cmd under the rules. The returned function waits for it to end.
// The program is ended if this one goes away first.
func Start(cmd *exec.Cmd, r Rules) (wait func() error, err error) {
	started, ended := make(chan error), make(chan error, 1)
	go func() {
		// The rules apply to this thread and the programs it starts. The
		// goroutine never unlocks the thread, so nothing else will run on it.
		// It also has to stay as long as the program, because Pdeathsig is
		// about the thread that started it.
		runtime.LockOSThread()
		err := r.apply()
		if err == nil {
			if cmd.SysProcAttr == nil {
				cmd.SysProcAttr = &syscall.SysProcAttr{}
			}
			cmd.SysProcAttr.Pdeathsig = syscall.SIGTERM
			err = cmd.Start()
		}
		started <- err
		if err == nil {
			ended <- cmd.Wait()
		}

	}()
	if err := <-started; err != nil {
		return nil, err
	}
	return func() error { return <-ended }, nil
}

// apply restricts the current thread for good.
func (r Rules) apply() error {
	version := Version()
	if version == 0 {
		return ErrUnsupported
	}
	fs := handled(version)
	attr := [3]uint64{fs}
	size := uintptr(8)
	offline := !r.AnyPort && len(r.Ports) == 0
	if version >= versionTCP {
		size = 16
		attr[1] = netBindTCP
		if !r.AnyPort {
			attr[1] |= netConnectTCP
		}
		if version >= versionUDP && offline { // Else it is needed for DNS.
			attr[1] |= netBindUDP | netConnectUDP
		}
	}
	if version >= versionScope {
		size = 24
		attr[2] = scopeAbstractSockets | scopeSignals
	}
	fd, _, errno := syscall.Syscall(sysCreateRuleset, uintptr(unsafe.Pointer(&attr)), size, 0)
	if errno != 0 {
		return fmt.Errorf("could not create the sandbox: %w", errno)
	}
	defer syscall.Close(int(fd))

	read := uint64(fsReadFile | fsReadDir)
	for _, group := range []struct {
		paths  []string
		access uint64
	}{
		{r.List, fsReadDir},
		{r.Read, read},
		{r.Write, read | fsWriteFile | fsTruncate | fsMakeFile | fsRemoveFile},
		{r.Exec, read | fsExecute},
		{r.Device, read | fsWriteFile | fsIoctl},
		{r.Socket, fsConnect},
	} {
		for _, p := range group.paths {
			if err := allowPath(fd, p, group.access&fs); err != nil {
				return fmt.Errorf("could not allow %s in the sandbox: %w", p, err)
			}
		}
	}
	if attr[1]&netConnectTCP != 0 {
		for _, p := range r.Ports {
			rule := [2]uint64{netConnectTCP, uint64(p)}
			if _, _, errno := syscall.Syscall6(sysAddRule, fd, rulePort, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
				return fmt.Errorf("could not allow port %d in the sandbox: %w", p, errno)
			}
		}
	}

	if _, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); errno != 0 {
		return fmt.Errorf("could not give up rights: %w", errno)
	}
	if _, _, errno := syscall.Syscall(sysRestrictSelf, fd, 0, 0); errno != 0 {
		return fmt.Errorf("could not enter the sandbox: %w", errno)
	}
	return limitSockets()
}

func allowPath(ruleset uintptr, path string, access uint64) error {
	fd, err := syscall.Open(path, oPath|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) || err == syscall.ENOTDIR {
			return nil // The program could not have used it either.
		}
		return err
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		access &= fsForFiles
	}
	if access == 0 {
		return nil
	}
	// The kernel's struct is packed.
	var rule [12]byte
	binary.NativeEndian.PutUint64(rule[:], access)
	binary.NativeEndian.PutUint32(rule[8:], uint32(fd))
	if _, _, errno := syscall.Syscall6(sysAddRule, ruleset, rulePath, uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return errno
	}
	return nil
}
