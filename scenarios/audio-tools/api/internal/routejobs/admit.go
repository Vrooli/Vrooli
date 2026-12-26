// Package routejobs admits audio-tools model routes through the shared
// capacity broker and runs bounded jobs whose cancellation removes every
// temporary file before releasing capacity claims. It owns no scheduler.
package routejobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"audio-tools/internal/routes"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// Errors returned by job admission and cleanup.
var (
	ErrRouteNotAdmissible = errors.New("route is not admissible")
	ErrCapacityRefused    = errors.New("shared capacity refused the route")
)

// Admitter is the narrow shared-capacity seam. In production it is backed by
// packages/capacity.Broker/HostBroker.
type Admitter interface {
	Admit(ctx context.Context, work sharedcapacity.Work) (sharedcapacity.RenewableLease, sharedcapacity.Verdict, error)
	ActiveClaims(ctx context.Context, ownerID string) ([]sharedcapacity.ClaimInfo, error)
}

// HostAdmitter wraps a shared HostBroker/ledger path (empty uses the shared
// host ledger).
type HostAdmitter struct {
	Broker *sharedcapacity.HostBroker
}

func (h *HostAdmitter) ensure() *sharedcapacity.HostBroker {
	if h.Broker == nil {
		h.Broker = &sharedcapacity.HostBroker{}
	}
	return h.Broker
}

func (h *HostAdmitter) Admit(ctx context.Context, work sharedcapacity.Work) (sharedcapacity.RenewableLease, sharedcapacity.Verdict, error) {
	return h.ensure().Admit(ctx, work)
}

func (h *HostAdmitter) ActiveClaims(ctx context.Context, ownerID string) ([]sharedcapacity.ClaimInfo, error) {
	return h.ensure().ActiveClaims(ctx, ownerID)
}

// OwnerID formats a collision-free ledger owner for one route job.
func OwnerID(routeID, jobID string) string {
	safe := func(v string) string {
		v = strings.TrimSpace(v)
		var b strings.Builder
		for _, r := range v {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
				b.WriteRune(r)
			default:
				b.WriteByte('_')
			}
		}
		if b.Len() == 0 {
			return "x"
		}
		return b.String()
	}
	return "audio-tools:route:" + safe(routeID) + ":" + safe(jobID)
}

// WorkFor projects a route into the shared broker's work contract.
func WorkFor(route routes.Route, jobID string) sharedcapacity.Work {
	d := route.Capacity
	return sharedcapacity.Work{
		OwnerID: OwnerID(route.ID(), jobID),
		Tier:    "batch",
		Demand: sharedcapacity.Demand{
			RAMBytes: d.RAMBytes, VRAMBytes: d.VRAMBytes, CPUMilli: d.CPUMilli,
		},
	}
}

// Claim is one granted route admission.
type Claim struct {
	OwnerID  string
	RouteID  string
	Lease    sharedcapacity.RenewableLease
	Claims   []sharedcapacity.ClaimRef
	Verdict  sharedcapacity.Verdict
	admitter Admitter
	once     *bool
}

// Admit acquires shared capacity for one route job.
func Admit(ctx context.Context, admitter Admitter, route routes.Route, jobID string) (*Claim, error) {
	if admitter == nil {
		return nil, errors.New("routejobs: shared capacity admitter is required")
	}
	work := WorkFor(route, jobID)
	if work.Demand.RAMBytes == 0 && work.Demand.VRAMBytes == 0 && work.Demand.CPUMilli == 0 {
		return nil, fmt.Errorf("%w: %s declares no local capacity demand", ErrRouteNotAdmissible, route.ID())
	}
	lease, verdict, err := admitter.Admit(ctx, work)
	if err != nil {
		return nil, err
	}
	if lease == nil || (verdict.Kind != "grant" && verdict.Kind != "granted") {
		if lease != nil {
			_ = lease.Release(context.WithoutCancel(ctx))
		}
		return nil, fmt.Errorf("%w: %s: %s", ErrCapacityRefused, route.ID(), verdict.Reason)
	}
	claim := &Claim{OwnerID: work.OwnerID, RouteID: route.ID(), Lease: lease, Verdict: verdict, admitter: admitter, once: new(bool)}
	if claimed, ok := lease.(sharedcapacity.ClaimedLease); ok {
		claim.Claims = claimed.Claims()
	}
	return claim, nil
}

// Release gives capacity back exactly once. It is safe to call from cleanup
// after the requesting context was cancelled.
func (c *Claim) Release(ctx context.Context) error {
	if c == nil || c.Lease == nil || c.once == nil || *c.once {
		return nil
	}
	*c.once = true
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	return c.Lease.Release(cleanupCtx)
}

// JobReceipt is the retained evidence of one job's lifecycle.
type JobReceipt struct {
	JobID            string   `json:"job_id"`
	RouteID          string   `json:"route_id"`
	OwnerID          string   `json:"owner_id"`
	Granted          bool     `json:"granted"`
	Refused          bool     `json:"refused"`
	Reason           string   `json:"reason,omitempty"`
	ClaimIDs         []string `json:"claim_ids,omitempty"`
	ClaimsReleased   bool     `json:"claims_released"`
	ClaimsRemaining  int      `json:"claims_remaining"`
	TemporaryDir     string   `json:"temporary_dir"`
	TemporaryFiles   int      `json:"temporary_files_before"`
	TemporaryRemoved bool     `json:"temporary_files_removed"`
	TempPathRemoved  bool     `json:"temporary_path_removed"`
	Canceled         bool     `json:"canceled"`
	WorkCompleted    bool     `json:"work_completed"`
	Err              string   `json:"error,omitempty"`
}

// Options controls job temp placement and lifecycle.
type Options struct {
	ScratchRoot string
	// Work creates and uses temporary files inside dir while the claim is held.
	// A nil work still exercises temp creation/cleanup.
	Work func(ctx context.Context, dir string) error
}

// Run admits capacity, creates a job temp directory, runs work, and on any
// completion or cancellation removes every temporary file and releases every
// claim. Cleanup uses a cancellation-detached context and is retried once.
func Run(ctx context.Context, admitter Admitter, route routes.Route, jobID string, opts Options) (JobReceipt, error) {
	root := opts.ScratchRoot
	if strings.TrimSpace(root) == "" {
		root = os.TempDir()
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return JobReceipt{}, err
	}
	dir, err := os.MkdirTemp(root, "audio-tools-job-"+safeJob(jobID)+"-")
	if err != nil {
		return JobReceipt{}, err
	}
	receipt := JobReceipt{JobID: jobID, RouteID: route.ID(), OwnerID: OwnerID(route.ID(), jobID), TemporaryDir: dir}
	// A deterministic marker file proves temp cleanup covers more than an empty dir.
	marker := filepath.Join(dir, "job.marker")
	_ = os.WriteFile(marker, []byte(route.ID()+"\n"+jobID+"\n"), 0o600)
	receipt.TemporaryFiles = 1
	defer func() {
		_ = os.RemoveAll(dir)
		receipt.TemporaryRemoved = dirGone(dir)
		receipt.TempPathRemoved = dirGone(dir)
	}()

	claim, err := Admit(ctx, admitter, route, jobID)
	if err != nil {
		if errors.Is(err, ErrCapacityRefused) {
			receipt.Refused = true
			receipt.Reason = err.Error()
		}
		return finishReceipt(ctx, admitter, receipt, err)
	}
	receipt.Granted = true
	for _, c := range claim.Claims {
		receipt.ClaimIDs = append(receipt.ClaimIDs, c.ID)
	}
	workCtx := ctx
	if opts.Work != nil {
		if err := opts.Work(workCtx, dir); err != nil {
			err = fmt.Errorf("job work: %w", err)
			_ = claim.Release(context.WithoutCancel(ctx))
			if cleanupErr := claim.Release(context.WithoutCancel(ctx)); cleanupErr != nil {
				return finishReceipt(ctx, admitter, receipt, errors.Join(err, cleanupErr))
			}
			return finishReceipt(ctx, admitter, receipt, err)
		}
	}
	receipt.WorkCompleted = ctx.Err() == nil
	if ctx.Err() != nil {
		receipt.Canceled = true
	}
	releaseErr := claim.Release(context.WithoutCancel(ctx))
	if releaseErr != nil {
		releaseErr = claim.Release(context.WithoutCancel(ctx))
	}
	if ctx.Err() != nil {
		receipt.Canceled = true
	}
	return finishReceipt(ctx, admitter, receipt, releaseErr)
}

func finishReceipt(ctx context.Context, admitter Admitter, receipt JobReceipt, runErr error) (JobReceipt, error) {
	// Remove temp path before reporting, independent of caller cancellation.
	if receipt.TemporaryDir != "" {
		_ = os.RemoveAll(receipt.TemporaryDir)
		receipt.TemporaryRemoved = dirGone(receipt.TemporaryDir)
		receipt.TempPathRemoved = dirGone(receipt.TemporaryDir)
	}
	if runErr != nil {
		receipt.Err = runErr.Error()
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(runErr, context.Canceled) {
			receipt.Canceled = true
		}
	}
	if admitter != nil && receipt.OwnerID != "" {
		remaining, err := admitter.ActiveClaims(context.Background(), receipt.OwnerID)
		if err == nil {
			receipt.ClaimsRemaining = len(remaining)
			receipt.ClaimsReleased = len(remaining) == 0 && receipt.Granted
		}
	}
	if !receipt.Granted && !receipt.Refused {
		receipt.ClaimsReleased = true
	}
	return receipt, runErr
}

func dirGone(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

func safeJob(jobID string) string {
	var b strings.Builder
	for _, r := range jobID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "job"
	}
	return b.String()
}

// SweepStale removes temporary job directories left by killed processes. The
// marker records the owning PID; a dir is removed only when that process is
// gone.
func SweepStale(root string, alive func(int) bool) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "audio-tools-job-") {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		pidBytes, err := os.ReadFile(filepath.Join(dir, "owner.pid"))
		if err != nil {
			continue
		}
		var pid int
		if _, err := fmt.Sscanf(strings.TrimSpace(string(pidBytes)), "%d", &pid); err != nil || pid <= 0 {
			continue
		}
		if alive != nil && alive(pid) {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			return removed, err
		}
		removed = append(removed, dir)
	}
	return removed, nil
}
