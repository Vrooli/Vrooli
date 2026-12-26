// Package workloads describes the same bounded pilot for a Compute Manager
// sizing review and for Scenario to Cloud's private deployment preflight.
// No profile can grant a purchase, deployment or job.
package workloads

import (
	"fmt"
	"time"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func Verification() *shared.Workload {
	// These are conservative staging targets, independent of the live runner.
	// Leave a full delivery window before lease end.
	w := &shared.Workload{Scenario: "device-control", OfferId: "website-verification", BrowserSlots: verification.LeasedWorkerSlots, ExecutionSeconds: uint32(verification.MaxExecution / time.Second), DrainSeconds: uint32(verification.WorkerDrainWindow / time.Second), LeaseSeconds: uint32(verification.MaxWorkerLease / time.Second), CpuMillis: 2000, MemoryMib: 3072, Image: "ubuntu-24.04", PreflightPath: "/api/v1/preflight/capacity"}
	w.ComputeManagerReviewPath = fmt.Sprintf("/get-more?cores=%d&memory=%d&hours=%d", (w.CpuMillis+999)/1000, (w.MemoryMib+1023)/1024, (w.LeaseSeconds+3599)/3600)
	return w
}

// Fits says whether a computer has what the workload needs. Which provider it
// comes from makes no difference.
func Fits(w *shared.Workload, cores float64, memoryBytes int64, image string) bool {
	return cores*1000 >= float64(w.GetCpuMillis()) && memoryBytes >= int64(w.GetMemoryMib())<<20 && image == w.GetImage()
}
