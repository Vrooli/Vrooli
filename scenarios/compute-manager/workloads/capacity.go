package workloads

import (
	"strconv"
	"strings"
	"time"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"google.golang.org/protobuf/proto"
)

// CapacityReview is the private, read-only Scenario to Cloud decision used
// by the operator, the release reviewer and the running worker. A positive
// decision is a precondition for a signed release, never an order or grant.
type CapacityReview struct {
	Workload          *shared.Workload  `json:"workload"`
	State             string            `json:"state"`
	NextAction        string            `json:"next_action"`
	LeaseEndsAt       time.Time         `json:"lease_ends_at,omitzero"`
	AdmitBefore       time.Time         `json:"admit_before,omitzero"`
	ReviewedAt        time.Time         `json:"reviewed_at,omitzero"`
	TargetSHA256      string            `json:"target_sha256,omitempty"`
	BindingSHA256     string            `json:"binding_sha256,omitempty"`
	WorkerEnvironment map[string]string `json:"worker_environment,omitempty"`
}

const (
	Eligible = "eligible_for_deployment_review"
	// The live decision must be renewed at least as often as deployment
	// health. The final valid observation can cover a bounded drain.
	CapacityFreshness = 120 * time.Second
)

func ReviewedCapacity(target, binding string, reviewed, expires time.Time) CapacityReview {
	w := Verification()
	cutoff := expires.UTC().Add(-verification.WorkerDrainWindow)
	return CapacityReview{
		Workload: w, State: Eligible,
		NextAction:   "Review the enrolled target with Deployment Manager. Confirm the deployed Chromium worker and service terms before admitting jobs.",
		TargetSHA256: target, BindingSHA256: binding,
		ReviewedAt: reviewed.UTC(), LeaseEndsAt: expires.UTC(), AdmitBefore: cutoff,
		WorkerEnvironment: map[string]string{
			verification.WorkerSlotsEnv:   strconv.Itoa(verification.LeasedWorkerSlots),
			verification.WorkerDrainAtEnv: cutoff.Format(time.RFC3339Nano),
		},
	}
}

func (r CapacityReview) valid() bool {
	pin := func(s string) bool { return verification.ValidOwner(s) && s != strings.Repeat("0", 64) }
	return r.State == Eligible && proto.Equal(r.Workload, Verification()) &&
		pin(r.TargetSHA256) && pin(r.BindingSHA256) &&
		!r.ReviewedAt.IsZero() && r.ReviewedAt.Location() == time.UTC && r.AdmitBefore.Location() == time.UTC && r.LeaseEndsAt.Location() == time.UTC &&
		r.AdmitBefore.After(r.ReviewedAt) && r.LeaseEndsAt.Sub(r.AdmitBefore) == verification.WorkerDrainWindow &&
		r.LeaseEndsAt.Sub(r.ReviewedAt) <= verification.MaxWorkerLease &&
		len(r.WorkerEnvironment) == 2 && r.WorkerEnvironment[verification.WorkerSlotsEnv] == strconv.Itoa(verification.LeasedWorkerSlots) &&
		r.WorkerEnvironment[verification.WorkerDrainAtEnv] == r.AdmitBefore.Format(time.RFC3339Nano)
}

// CanStart applies to the immutable approval. A launch also requires a
// matching live review from the authenticated operator channel.
func (r CapacityReview) CanStart(now time.Time) bool {
	return r.valid() && !now.Before(r.ReviewedAt) && now.Before(r.AdmitBefore)
}

// LiveUntil rejects reassignment, re-enrollment, a changed receipt, clock
// rollback and extensions. An existing worker can finish work after cutoff.
// The active admission policy independently rejects new jobs while draining.
func (r CapacityReview) LiveUntil(current CapacityReview, now time.Time) time.Time {
	until := current.ReviewedAt.Add(CapacityFreshness)
	if until.After(r.LeaseEndsAt) {
		until = r.LeaseEndsAt
	}
	if !r.valid() || !current.valid() || r.TargetSHA256 != current.TargetSHA256 || r.BindingSHA256 != current.BindingSHA256 ||
		!r.LeaseEndsAt.Equal(current.LeaseEndsAt) || current.ReviewedAt.Before(r.ReviewedAt) || now.Before(current.ReviewedAt) || !now.Before(until) {
		return time.Time{}
	}
	return until
}
