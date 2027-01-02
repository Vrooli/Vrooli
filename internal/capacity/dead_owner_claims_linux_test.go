//go:build linux

package capacity

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// exitedProcess starts a child, records its identity, and returns it after it
// has exited and been reaped.
func exitedProcess(t *testing.T) (pid int, start string) {
	t.Helper()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid = cmd.Process.Pid
	start, err := processStartIdentity(pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return pid, start
}

func TestExpireStaleClaimsReleasesClaimsOfProvenGoneHoldersOnly(t *testing.T) {
	ctx := context.Background()
	store, err := NewSQLiteStore(ctx, Config{DBPath: t.TempDir() + "/capacity.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	live := CurrentHolder()
	if live.IsZero() || live.PID != os.Getpid() || live.Namespace == "" {
		t.Fatalf("CurrentHolder() = %+v, want this process with its PID namespace", live)
	}
	deadPID, deadStart := exitedProcess(t)
	dead := Holder{Namespace: live.Namespace, PID: deadPID, Start: deadStart}
	claim := func(ownerKind, owner string, holder Holder) CapacityClaim {
		c, err := store.CreateClaim(ctx, CapacityClaim{OwnerKind: ownerKind, OwnerID: owner, ResourceKind: ResourceKindRAM, AmountBytes: 1 << 20, PreferredBytes: 1 << 20, FloorBytes: 1 << 20, Status: StatusGranted, Holder: holder}, 15*time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	cases := map[string]struct {
		ownerKind   string
		holder      Holder
		wantExpired bool
	}{
		"exited holder":                      {OwnerKindOp, dead, true},
		"exited holder of a resource claim":  {OwnerKindResource, dead, true},
		"live holder":                        {OwnerKindOp, live, false},
		"reused pid is a different process":  {OwnerKindOp, Holder{Namespace: live.Namespace, PID: live.PID, Start: "1"}, true},
		"exited holder in another namespace": {OwnerKindOp, Holder{Namespace: "pid:[1]", PID: deadPID, Start: deadStart}, false},
		"holder without a start token":       {OwnerKindOp, Holder{Namespace: live.Namespace, PID: deadPID}, false},
		"no holder":                          {OwnerKindOp, Holder{}, false},
	}
	claims := map[string]CapacityClaim{}
	for name, tc := range cases {
		claims[name] = claim(tc.ownerKind, "test:"+name, tc.holder)
	}
	expired, err := store.ExpireStaleClaims(ctx, time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, c := range expired {
		got[c.ClaimID] = true
	}
	for name, tc := range cases {
		stored, err := store.GetClaim(ctx, claims[name].ClaimID)
		if err != nil {
			t.Fatal(err)
		}
		if got[claims[name].ClaimID] != tc.wantExpired || (stored.Status == StatusExpired) != tc.wantExpired {
			t.Errorf("%s: reported expired=%t, stored status=%s, want expired=%t", name, got[claims[name].ClaimID], stored.Status, tc.wantExpired)
		}
		if stored.Holder != tc.holder {
			t.Errorf("%s: stored holder = %+v, want %+v", name, stored.Holder, tc.holder)
		}
	}
}

func TestHolderForRefusesAProcessItCannotRead(t *testing.T) {
	deadPID, _ := exitedProcess(t)
	if _, err := HolderFor(deadPID); err == nil {
		t.Fatalf("HolderFor(exited pid %d) succeeded, want an error", deadPID)
	}
	if _, err := HolderFor(0); err == nil {
		t.Fatal("HolderFor(0) succeeded, want an error")
	}
	holder, err := HolderFor(os.Getpid())
	if err != nil || holder != CurrentHolder() {
		t.Fatalf("HolderFor(self) = %+v, %v; want %+v", holder, err, CurrentHolder())
	}
}

// The host lineage walks the real parent chain with start tokens.
func TestHostLineageWalksTheParentChain(t *testing.T) {
	if namespace, _ := ownNamespace(); namespace != initPIDNamespace {
		t.Skipf("host lineage reads only the initial PID namespace; this test runs in %q", namespace)
	}
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	chain := hostLineage{}.Ancestors(context.Background(), cmd.Process.Pid)
	if len(chain) < 2 || chain[0].PID != cmd.Process.Pid || chain[1] != CurrentHolder() {
		t.Fatalf("lineage of child %d = %+v, want the child then this process %+v", cmd.Process.Pid, chain, CurrentHolder())
	}
}
