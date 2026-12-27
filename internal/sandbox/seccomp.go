package sandbox

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// Landlock's rules for TCP do not cover other ways to reach the same servers,
// such as Multipath TCP. A small filter for the socket system call leaves only
// the kinds of sockets that the rules are about.

// architectures has the names that the kernel uses for them, from linux/audit.h.
var architectures = map[string]uint32{"amd64": 0xC000003E, "arm64": 0xC00000B7}

const (
	prSetSeccomp = 22
	modeFilter   = 2

	retAllow = 0x7fff0000
	retError = 0x00050000 // plus the error number
	retKill  = 0x80000000

	load = syscall.BPF_LD | syscall.BPF_W | syscall.BPF_ABS
	jeq  = syscall.BPF_JMP | syscall.BPF_JEQ | syscall.BPF_K
	jge  = syscall.BPF_JMP | syscall.BPF_JGE | syscall.BPF_K
	and  = syscall.BPF_ALU | syscall.BPF_AND | syscall.BPF_K
	ret  = syscall.BPF_RET | syscall.BPF_K

	// Offsets in struct seccomp_data, for little-endian machines.
	atCall, atArch, atFamily, atType, atProtocol = 0, 4, 16, 24, 32
)

// socketFilter allows Unix, netlink, TCP and UDP sockets, and all other system
// calls.
func socketFilter(arch uint32) []syscall.SockFilter {
	stmt := func(code int, k uint32) syscall.SockFilter { return syscall.SockFilter{Code: uint16(code), K: k} }
	// jump skips yes or no instructions.
	jump := func(code int, k uint32, yes, no uint8) syscall.SockFilter {
		return syscall.SockFilter{Code: uint16(code), Jt: yes, Jf: no, K: k}
	}
	return []syscall.SockFilter{
		// The same call has other numbers in programs for other architectures.
		stmt(load, atArch),
		jump(jeq, arch, 1, 0),
		stmt(ret, retKill),
		stmt(load, atCall),
		jump(jge, 0x40000000, 0, 1), // the x32 variant
		stmt(ret, retError|uint32(syscall.ENOSYS)),
		jump(jeq, syscall.SYS_SOCKET, 1, 0),
		stmt(ret, retAllow),

		stmt(load, atFamily),
		jump(jeq, syscall.AF_UNIX, 12, 0),
		jump(jeq, syscall.AF_NETLINK, 11, 0),
		jump(jeq, syscall.AF_INET, 2, 0),
		jump(jeq, syscall.AF_INET6, 1, 0),
		stmt(ret, retError|uint32(syscall.EAFNOSUPPORT)),

		stmt(load, atType),
		stmt(and, 0xf), // without flags
		jump(jeq, syscall.SOCK_STREAM, 1, 0),
		jump(jeq, syscall.SOCK_DGRAM, 0, 5),
		stmt(load, atProtocol),
		jump(jeq, 0, 2, 0),
		jump(jeq, syscall.IPPROTO_TCP, 1, 0),
		jump(jeq, syscall.IPPROTO_UDP, 0, 1),
		stmt(ret, retAllow),
		stmt(ret, retError|uint32(syscall.EPROTONOSUPPORT)),
	}
}

// limitSockets filters the sockets of the current thread for good. The thread
// must have given up getting new rights.
func limitSockets() error {
	arch, ok := architectures[runtime.GOARCH]
	if !ok {
		return nil
	}
	f := socketFilter(arch)
	prog := syscall.SockFprog{Len: uint16(len(f)), Filter: &f[0]}
	if _, _, errno := syscall.Syscall(syscall.SYS_PRCTL, prSetSeccomp, modeFilter, uintptr(unsafe.Pointer(&prog))); errno != 0 {
		return fmt.Errorf("could not limit the sockets: %w", errno)
	}
	runtime.KeepAlive(f)
	return nil
}
