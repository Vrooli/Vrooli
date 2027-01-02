package platform

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
)

func TestProcessGroupChildrenFindsNonLeaderThreadChild(t *testing.T) {
	// Force a worker thread to fork. Linux stores a child only on its
	// forking thread's children list, never on every thread in the parent.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	start := func() error {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if syscall.Gettid() == os.Getpid() {
			return syscall.EINVAL
		}
		return cmd.Start()
	}
	if syscall.Gettid() == os.Getpid() {
		errc := make(chan error, 1)
		go func() { errc <- start() }()
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
	} else if err := start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	children, err := ProcessGroupChildren()
	if err != nil {
		t.Fatal(err)
	}
	members, err := children(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range members {
		if member.PID == cmd.Process.Pid && member.PGID == member.PID {
			return
		}
	}
	t.Fatalf("missing child %d from %v", cmd.Process.Pid, members)
}

func TestProcessFamilyRejectsMalformedParent(t *testing.T) {
	parent, group, state, err := parseProcessFamily([]byte("123 (x ) (test)) R 14 15"))
	if err != nil || parent != 14 || group != 15 || state != 'R' {
		t.Fatalf("parent=%d group=%d state=%q err=%v", parent, group, state, err)
	}
	for _, raw := range []string{"123 (x)", "123 (x) R a 20", "123 (x) R -1 20"} {
		if _, _, _, err := parseProcessFamily([]byte(raw)); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
