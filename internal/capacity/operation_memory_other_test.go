//go:build !linux

package capacity

import (
	"context"
	"os"
	"testing"
	"time"
)

// Operation memory is read only on Linux. Elsewhere nothing is measured and
// operation RAM claims keep counting in full.
func TestHostProcessMemoryMeasuresNothingOffLinux(t *testing.T) {
	if _, ok := loadProcessTable(time.Now()); ok {
		t.Fatal("a process table was read off Linux")
	}
	if _, ok := processResidentBytes(os.Getpid()); ok {
		t.Fatal("resident memory was read off Linux")
	}
	if procs, ok := processMemoryFor(fakeAttributor{}).Descendants(context.Background(), CurrentHolder()); ok || len(procs) != 0 {
		t.Fatalf("descendants = %+v, %t; want nothing measured", procs, ok)
	}
}
