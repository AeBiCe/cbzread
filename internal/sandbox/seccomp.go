package sandbox

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// Landlock has gaps, which a filter for system calls closes:
//   - Its rules for TCP do not cover other ways to reach the same servers, such
//     as Multipath TCP. Only the kinds of sockets that the rules are about are
//     left, and io_uring is not, because it makes sockets without the socket
//     system call.
//   - It does not control who may use a file or when that was changed, for any
//     file of the user.
//   - It does not control the limits and priorities of the user's other programs, nor
//     the memory, queues and keys that programs share by other means than files.

// calls are the numbers of system calls on an architecture.
type calls struct {
	arch                      uint32 // from linux/audit.h
	sendto, sendmsg, sendmmsg uint32
	ioctl                     uint32
	metadata                  []uint32 // those that change a file's mode, owner, times or attributes
	// processes has those that change something about the process in their first argument,
	// which is 0 for the one that calls.
	processes []uint32
	shared    []uint32 // setpriority, and what programs share
}

var architectures = map[string]calls{
	"amd64": {0xC000003E, 44, 46, 307, 16, []uint32{
		90, 91, 268, // chmod, fchmod, fchmodat
		92, 93, 94, 260, // chown, fchown, lchown, fchownat
		132, 235, 261, 280, // utime, utimes, futimesat, utimensat
		188, 189, 190, 197, 198, 199, // setxattr and removexattr, with l and f
	}, []uint32{
		302,                // prlimit64
		142, 144, 203, 314, // sched_setparam, sched_setscheduler, sched_setaffinity, sched_setattr
	}, []uint32{
		141, 251, // setpriority, ioprio_set
		29, 30, 31, // shmget, shmat, shmctl
		64, 65, 66, 220, // semget, semop, semctl, semtimedop
		68, 69, 70, 71, // msgget, msgsnd, msgrcv, msgctl
		240, 241, // mq_open, mq_unlink
		248, 249, 250, // add_key, request_key, keyctl
	}},
	"arm64": {0xC00000B7, 206, 211, 269, 29, []uint32{
		52, 53, // fchmod, fchmodat
		54, 55, // fchownat, fchown
		88,                  // utimensat
		5, 6, 7, 14, 15, 16, // setxattr and removexattr, with l and f
	}, []uint32{
		261,                // prlimit64
		118, 119, 122, 274, // sched_setparam, sched_setscheduler, sched_setaffinity, sched_setattr
	}, []uint32{
		140, 30, // setpriority, ioprio_set
		194, 195, 196, // shmget, shmctl, shmat
		190, 191, 192, 193, // semget, semctl, semtimedop, semop
		186, 187, 188, 189, // msgget, msgctl, msgrcv, msgsnd
		180, 181, // mq_open, mq_unlink
		217, 218, 219, // add_key, request_key, keyctl
	}},
}

// These have the same number on both.
var (
	ioUring     = []uint32{425, 426, 427}      // setup, enter, register
	newMetadata = []uint32{452, 463, 466, 469} // fchmodat2, setxattrat, removexattrat, file_setattr
)

const (
	prSetSeccomp = 22
	modeFilter   = 2

	retAllow = 0x7fff0000
	retError = 0x00050000 // plus the error number
	retKill  = 0x80000000

	load = syscall.BPF_LD | syscall.BPF_W | syscall.BPF_ABS
	jeq  = syscall.BPF_JMP | syscall.BPF_JEQ | syscall.BPF_K
	jge  = syscall.BPF_JMP | syscall.BPF_JGE | syscall.BPF_K
	jset = syscall.BPF_JMP | syscall.BPF_JSET | syscall.BPF_K
	and  = syscall.BPF_ALU | syscall.BPF_AND | syscall.BPF_K
	ret  = syscall.BPF_RET | syscall.BPF_K

	// Offsets in struct seccomp_data, for little-endian machines.
	atCall, atArch         = 0, 4
	atArg0, atArg1, atArg2 = 16, 24, 32
	atArg3                 = 40

	fastOpen      = 0x20000000 // MSG_FASTOPEN, which connects without connect
	setFlags      = 0x40086602 // FS_IOC_SETFLAGS
	setXattrFlags = 0x401c5820 // FS_IOC_FSSETXATTR
)

// filter allows Unix, netlink, TCP and UDP sockets, and all system calls but those
// named above.
func filter(c calls) []syscall.SockFilter {
	stmt := func(code int, k uint32) syscall.SockFilter { return syscall.SockFilter{Code: uint16(code), K: k} }
	// jump skips yes or no instructions.
	jump := func(code int, k uint32, yes, no uint8) syscall.SockFilter {
		return syscall.SockFilter{Code: uint16(code), Jt: yes, Jf: no, K: k}
	}
	f := []syscall.SockFilter{
		// The same call has other numbers in programs for other architectures.
		stmt(load, atArch),
		jump(jeq, c.arch, 1, 0),
		stmt(ret, retKill),
		stmt(load, atCall),
		jump(jge, 0x40000000, 0, 1), // the x32 variant
		stmt(ret, retError|uint32(syscall.ENOSYS)),
	}
	deny := func(numbers []uint32, errno syscall.Errno) {
		for _, n := range numbers {
			f = append(f, jump(jeq, n, 0, 1), stmt(ret, retError|uint32(errno)))
		}
	}
	deny(ioUring, syscall.ENOSYS) // As if the kernel did not have it.
	deny(c.metadata, syscall.EPERM)
	deny(newMetadata, syscall.EPERM)
	deny(c.shared, syscall.EPERM)
	for _, n := range c.processes {
		f = append(f,
			jump(jeq, n, 0, 4),
			stmt(load, atArg0),
			jump(jeq, 0, 0, 1),
			stmt(ret, retAllow),
			stmt(ret, retError|uint32(syscall.EPERM)),
		)
	}
	for _, send := range []struct{ call, flags uint32 }{{c.sendto, atArg3}, {c.sendmsg, atArg2}, {c.sendmmsg, atArg3}} {
		f = append(f,
			jump(jeq, send.call, 0, 4),
			stmt(load, send.flags),
			jump(jset, fastOpen, 0, 1),
			stmt(ret, retError|uint32(syscall.EOPNOTSUPP)),
			stmt(ret, retAllow),
		)
	}
	return append(f,
		jump(jeq, c.ioctl, 0, 5),
		stmt(load, atArg1),
		jump(jeq, setFlags, 1, 0),
		jump(jeq, setXattrFlags, 0, 1),
		stmt(ret, retError|uint32(syscall.EPERM)),
		stmt(ret, retAllow),

		jump(jeq, syscall.SYS_SOCKET, 1, 0),
		stmt(ret, retAllow),

		stmt(load, atArg0),
		jump(jeq, syscall.AF_UNIX, 12, 0),
		jump(jeq, syscall.AF_NETLINK, 11, 0),
		jump(jeq, syscall.AF_INET, 2, 0),
		jump(jeq, syscall.AF_INET6, 1, 0),
		stmt(ret, retError|uint32(syscall.EAFNOSUPPORT)),

		stmt(load, atArg1),
		stmt(and, 0xf), // without flags
		jump(jeq, syscall.SOCK_STREAM, 1, 0),
		jump(jeq, syscall.SOCK_DGRAM, 0, 5),
		stmt(load, atArg2),
		jump(jeq, 0, 2, 0),
		jump(jeq, syscall.IPPROTO_TCP, 1, 0),
		jump(jeq, syscall.IPPROTO_UDP, 0, 1),
		stmt(ret, retAllow),
		stmt(ret, retError|uint32(syscall.EPROTONOSUPPORT)),
	)
}

// limitCalls filters the system calls of the current thread for good. The thread
// must have given up getting new rights.
func limitCalls() error {
	c, ok := architectures[runtime.GOARCH]
	if !ok {
		return nil
	}
	f := filter(c)
	prog := syscall.SockFprog{Len: uint16(len(f)), Filter: &f[0]}
	if _, _, errno := syscall.Syscall(syscall.SYS_PRCTL, prSetSeccomp, modeFilter, uintptr(unsafe.Pointer(&prog))); errno != 0 {
		return fmt.Errorf("could not limit the system calls: %w", errno)
	}
	runtime.KeepAlive(f)
	return nil
}
