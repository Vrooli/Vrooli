// Package workloads describes the same bounded pilot for a Compute Manager
// sizing review and for Scenario to Cloud's private deployment preflight.
// No profile can grant a purchase, deployment or job.
package workloads

import (
	"fmt"
	"time"

	setup "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func Verification() *setup.Workload {
	// These are conservative staging targets, independent of the live runner.
	// Leave a full delivery window before lease end.
	w := &setup.Workload{Scenario: "device-control", OfferId: "website-verification", BrowserSlots: verification.LeasedWorkerSlots, ExecutionSeconds: uint32(verification.MaxExecution / time.Second), DrainSeconds: uint32(verification.WorkerDrainWindow / time.Second), LeaseSeconds: uint32(verification.MaxWorkerLease / time.Second), CpuMillis: 2000, MemoryMib: 3072, Image: "ubuntu-24.04", PreflightPath: "/api/v1/preflight/capacity"}
	w.ComputeManagerReviewPath = fmt.Sprintf("/request#job?cpuMillis=%d&memoryMib=%d&minutes=%d", w.CpuMillis, w.MemoryMib, w.LeaseSeconds/60)
	return w
}

func EligibleOffer(provider, size string) bool { return provider == "hetzner" && size == "cx23" }
