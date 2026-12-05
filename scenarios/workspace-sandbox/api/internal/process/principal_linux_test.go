//go:build linux

package process

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
)

func TestResolveSandboxPrincipalUsesNearestLiveTrackedAncestor(t *testing.T) {
	tracker := NewTracker(schedule.System())
	outerSandbox, innerSandbox := uuid.New(), uuid.New()
	if _, err := tracker.Track(outerSandbox, os.Getpid(), "test-owner", ""); err != nil {
		t.Fatal(err)
	}

	child := exec.Command("sleep", "10")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_, _ = child.Process.Wait()
	})
	if _, err := tracker.Track(innerSandbox, child.Process.Pid, "nested-owner", ""); err != nil {
		t.Fatal(err)
	}

	got, err := tracker.ResolveSandboxPrincipal(child.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if got.SandboxID != innerSandbox || got.OwnerPID != child.Process.Pid {
		t.Fatalf("nested peer principal = %+v; want nearest sandbox %s", got, innerSandbox)
	}

	untracked := exec.Command("sleep", "10")
	if err := untracked.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = untracked.Process.Kill()
		_, _ = untracked.Process.Wait()
	})
	got, err = tracker.ResolveSandboxPrincipal(untracked.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if got.SandboxID != outerSandbox || got.OwnerPID != os.Getpid() {
		t.Fatalf("descendant peer principal = %+v; want outer sandbox %s", got, outerSandbox)
	}
}

func TestResolveSandboxPrincipalRejectsUntrackedOrStalePID(t *testing.T) {
	tracker := NewTracker(schedule.System())
	if _, err := tracker.ResolveSandboxPrincipal(os.Getpid()); err == nil {
		t.Fatal("untracked PID resolved to a sandbox principal")
	}

	sandboxID := uuid.New()
	proc, err := tracker.Track(sandboxID, os.Getpid(), "exited", "")
	if err != nil {
		t.Fatal(err)
	}
	tracker.RecordExit(sandboxID, proc.PID, ExitInfo{ExitCode: 0})
	if _, err := tracker.ResolveSandboxPrincipal(os.Getpid()); err == nil {
		t.Fatal("stale tracked PID resolved to a sandbox principal")
	}
}

func TestSandboxPrincipalContextCarriesOnlyResolvedIdentity(t *testing.T) {
	principal := SandboxPrincipal{SandboxID: uuid.New(), PeerPID: 120, OwnerPID: 88}
	ctx := WithSandboxPrincipal(context.Background(), principal)
	if got, ok := SandboxPrincipalFromContext(ctx); !ok || got != principal {
		t.Fatalf("context principal = %+v, %v; want %+v", got, ok, principal)
	}
	if _, ok := SandboxPrincipalFromContext(context.Background()); ok {
		t.Fatal("context without a server-resolved principal authenticated")
	}
	if _, ok := SandboxPrincipalFromContext(WithSandboxPrincipal(context.Background(), SandboxPrincipal{PeerPID: 120, OwnerPID: 88})); ok {
		t.Fatal("principal without server-derived sandbox ID authenticated")
	}
}

func TestResolveSandboxPrincipalForPeerCombinesKernelPIDAndTrackerOwnership(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "wsb-peer-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	listener, err := net.Listen("unix", filepath.Join(dir, "principal.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	client, err := net.Dial("unix", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	tracker := NewTracker(schedule.System())
	sandboxID := uuid.New()
	if _, err := tracker.Track(sandboxID, os.Getpid(), "test-owner", ""); err != nil {
		t.Fatal(err)
	}
	principal, err := tracker.ResolveSandboxPrincipalForPeer(server)
	if err != nil {
		t.Fatal(err)
	}
	if principal.SandboxID != sandboxID || principal.PeerPID != os.Getpid() || principal.OwnerPID != os.Getpid() {
		t.Fatalf("peer principal = %+v", principal)
	}

}
