package verification

import (
	"encoding/binary"
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Further restrict the per-job Linux namespace. Node and Chromium use Unix
// sockets for private IPC. All page I/O is through the bounded stdio broker.
// Bubblewrap installs this seccomp filter before starting the program.
func browserFilter() (*os.File, error) {
	const (
		load  = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
		equal = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		ret   = unix.BPF_RET | unix.BPF_K
		// Offsets in the kernel's struct seccomp_data.
		number        = 0
		architecture  = 4
		firstArgument = 16
	)
	stop := unix.SockFilter{Code: ret, K: unix.SECCOMP_RET_KILL_PROCESS}
	deny := unix.SockFilter{Code: ret, K: unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)}
	rules := []unix.SockFilter{
		{Code: load, K: architecture},
		{Code: equal, K: unix.AUDIT_ARCH_X86_64, Jt: 1},
		stop,
		{Code: load, K: number},
		// x32 shares the architecture identifier but has a different ABI.
		{Code: unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K, K: 0x40000000, Jf: 1},
		stop,
	}
	for _, call := range []uint32{
		unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_REGISTER, unix.SYS_IO_URING_ENTER,
		unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY, unix.SYS_BPF,
		unix.SYS_USERFAULTFD, unix.SYS_PERF_EVENT_OPEN, unix.SYS_PTRACE,
		unix.SYS_PROCESS_VM_WRITEV, unix.SYS_PROCESS_VM_READV, unix.SYS_PIDFD_GETFD,
		unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_PIVOT_ROOT, unix.SYS_OPEN_BY_HANDLE_AT,
		unix.SYS_SETNS, unix.SYS_UNSHARE,
	} {
		rules = append(rules, unix.SockFilter{Code: equal, K: call, Jf: 1}, deny)
	}
	rules = append(rules,
		unix.SockFilter{Code: equal, K: unix.SYS_SOCKET, Jt: 1},
		unix.SockFilter{Code: equal, K: unix.SYS_SOCKETPAIR, Jf: 3},
		unix.SockFilter{Code: load, K: firstArgument},
		unix.SockFilter{Code: equal, K: unix.AF_UNIX, Jt: 1}, deny,
		unix.SockFilter{Code: ret, K: unix.SECCOMP_RET_ALLOW})
	// The short program fits in a pipe. No mutable policy file is mounted.
	in, out, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	if err := errors.Join(binary.Write(out, binary.LittleEndian, rules), out.Close()); err != nil {
		_ = in.Close()
		return nil, err
	}
	return in, nil
}
