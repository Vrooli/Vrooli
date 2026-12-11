// Package capacity adapts the shared host capacity broker to music jobs. A job
// asks for the VRAM it needs in one in-process admission that takes only
// capacity that is already free and never evicts a co-resident tenant.
package capacity

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

const (
	// Tier keeps music jobs behind interactive and service work.
	Tier = "batch"
	// AdmittedRung is the rung every admission records: the job is admitted for
	// the full amount it asked for, and an admission has no smaller form.
	AdmittedRung = "full"
	// ownerPrefix names music jobs in the capacity ledger.
	ownerPrefix = "music-tools:"
	// releaseTimeout bounds cleanup so a stuck ledger cannot pin the GPU worker
	// or prevent server shutdown.
	releaseTimeout = 5 * time.Second
)

// Broker is the part of the shared capacity broker that music admission uses.
// Production uses sharedcapacity.HostBroker; tests inject a fake. A nil Broker is the explicit
// test and development posture: no arbitration is performed.
type Broker interface {
	Admit(context.Context, sharedcapacity.Work) (sharedcapacity.RenewableLease, sharedcapacity.Verdict, error)
}

// Admit acquires a job-scoped VRAM claim and returns a release callback plus
// facts that must remain attached to the job and its takes. Renewal runs until
// release is called; losing it cancels the job through cancel. A refusal wraps
// *sharedcapacity.UnavailableError, distinct from a ledger failure.
func Admit(ctx context.Context, cancel context.CancelCauseFunc, broker Broker, jobID string, vramBytes int64) (func(), map[string]string, error) {
	return admit(ctx, cancel, broker, jobID, vramBytes, 0)
}

// admit is Admit with an explicit renewal cadence; zero uses the shared one.
func admit(ctx context.Context, cancel context.CancelCauseFunc, broker Broker, jobID string, vramBytes int64, interval time.Duration) (func(), map[string]string, error) {
	if broker == nil {
		return nil, nil, nil
	}
	lease, verdict, err := broker.Admit(ctx, sharedcapacity.Work{
		OwnerID:   ownerPrefix + jobID,
		Tier:      Tier,
		NoReclaim: true,
		Demand:    sharedcapacity.Demand{VRAMBytes: vramBytes},
	})
	if err != nil {
		return nil, nil, fmt.Errorf("capacity claim: %w", err)
	}
	if lease == nil {
		return nil, nil, fmt.Errorf("capacity claim denied: %w", &sharedcapacity.UnavailableError{Verdict: verdict})
	}
	ref, err := vramClaim(lease)
	if err != nil {
		releaseLease(lease)
		return nil, nil, err
	}
	// A claim can commit just as the job is canceled. Do not hand that lease to a
	// runner with an already-canceled context; release it before returning the
	// cancellation to the job manager.
	if err := ctx.Err(); err != nil {
		releaseLease(lease)
		return nil, nil, fmt.Errorf("capacity claim canceled after admission: %w", err)
	}
	release := maintain(ctx, cancel, lease, ref, interval)
	meta := map[string]string{
		"capacity_claim_id":         ref.ID,
		"capacity_claim_generation": strconv.FormatInt(ref.Generation, 10),
		"capacity_admitted_rung":    AdmittedRung,
	}
	return release, meta, nil
}

// vramClaim reads the one VRAM claim a grant holds. A grant that does not name
// its claim exactly cannot be owned, renewed or released.
func vramClaim(lease sharedcapacity.RenewableLease) (sharedcapacity.ClaimRef, error) {
	claimed, ok := lease.(sharedcapacity.ClaimedLease)
	if !ok {
		return sharedcapacity.ClaimRef{}, errors.New("capacity admission omitted claim identity")
	}
	refs := claimed.Claims()
	if len(refs) != 1 || refs[0].ResourceKind != "vram" || strings.TrimSpace(refs[0].ID) == "" {
		return sharedcapacity.ClaimRef{}, errors.New("capacity admission omitted claim identity")
	}
	if refs[0].Generation <= 0 {
		return sharedcapacity.ClaimRef{}, errors.New("capacity admission omitted valid claim generation")
	}
	return refs[0], nil
}

func releaseLease(lease sharedcapacity.RenewableLease) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseTimeout)
	defer cancel()
	if err := lease.Release(ctx); err != nil {
		log.Printf("music capacity release failed: %v", err)
	}
}

// maintain renews the lease while the job runs. Losing renewal cancels the job.
// The returned release stops renewal and frees the claim once.
func maintain(ctx context.Context, cancel context.CancelCauseFunc, lease sharedcapacity.RenewableLease, ref sharedcapacity.ClaimRef, interval time.Duration) func() {
	var scope *sharedcapacity.Scope
	if interval > 0 {
		scope = sharedcapacity.MaintainWithInterval(ctx, lease, interval)
	} else {
		scope = sharedcapacity.Maintain(ctx, lease)
	}
	stop := context.AfterFunc(scope.Context(), func() {
		if ctx.Err() == nil {
			cancel(fmt.Errorf("capacity lease renewal failed: %w", context.Cause(scope.Context())))
		}
	})
	return func() {
		// Cleanup runs after normal completion and cancellation, so it cannot
		// inherit the job context.
		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), releaseTimeout)
		defer releaseCancel()
		if err := scope.Release(releaseCtx); err != nil {
			log.Printf("music capacity release %s generation %d failed: %v", ref.ID, ref.Generation, err)
			cancel(fmt.Errorf("capacity lease cleanup failed: %w", err))
		}
		stop()
	}
}
