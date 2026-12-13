//go:build linux

package capacity

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// The host reader returns a holder's children with their start time and
// resident memory, and never the holder itself.
func TestHostProcessMemoryReadsTheHoldersChildren(t *testing.T) {
	holder := CurrentHolder()
	if holder.IsZero() {
		t.Skip("this process cannot be a holder here")
	}
	before := time.Now()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	procs, ok := processMemoryFor(fakeAttributor{}).Descendants(context.Background(), holder)
	if !ok {
		t.Fatal("the host process table could not be read")
	}
	var child *ProcessUse
	for i := range procs {
		if procs[i].PID == holder.PID {
			t.Fatalf("descendants include the holder itself: %+v", procs[i])
		}
		if procs[i].PID == cmd.Process.Pid {
			child = &procs[i]
		}
	}
	if child == nil {
		t.Fatalf("descendants %+v lack the child %d", procs, cmd.Process.Pid)
	}
	if child.Branch != child.PID || !child.Known || child.Bytes <= 0 {
		t.Fatalf("child = %+v, want its own branch with readable memory", *child)
	}
	// Start times are placed to the tick (10 ms); allow for that rounding.
	if child.StartedAt.Before(before.Add(-50*time.Millisecond)) || child.StartedAt.After(time.Now()) {
		t.Fatalf("child started at %s, want between %s and now", child.StartedAt, before)
	}
	if _, ok := processMemoryFor(fakeAttributor{}).Descendants(context.Background(), Holder{Namespace: holder.Namespace, PID: holder.PID, Start: "1"}); ok {
		t.Fatal("a holder whose start token does not match was read")
	}
}
