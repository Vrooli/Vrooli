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
	"github.com/google/uuid"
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
	OwnerID string
	RouteID string
	scope   *sharedcapacity.Scope
	Claims  []sharedcapacity.ClaimRef
	Verdict sharedcapacity.Verdict
}

// Admit acquires shared capacity for one route job.
func Admit(ctx context.Context, admitter Admitter, route routes.Route, jobID string) (*Claim, error) {
	return admit(ctx, ctx, admitter, route, jobID)
}

// AdmitWorker bounds admission by the request but renews the claim until the
// persistent process exits. Its owner must release the claim after Wait.
func AdmitWorker(ctx context.Context, admitter Admitter, route routes.Route, jobID string) (*Claim, error) {
	return admit(ctx, context.WithoutCancel(ctx), admitter, route, jobID)
}

func (c *Claim) Context() context.Context { return c.scope.Context() }

func (c *Claim) GPUUUID() string {
	if gpu, ok := c.scope.Lease().(sharedcapacity.GPULease); ok {
		return gpu.Identity().UUID
	}
	return ""
}

func admit(ctx, lifetime context.Context, admitter Admitter, route routes.Route, jobID string) (*Claim, error) {
	return admitWork(ctx, lifetime, admitter, route.ID(), WorkFor(route, jobID), nil)
}

// RunOnce owns the broker connection for a bounded standalone dispatch.
func RunOnce(ctx context.Context, provider string, demand sharedcapacity.Demand, fn func(context.Context) error) (err error) {
	broker := new(sharedcapacity.HostBroker)
	defer func() {
		if closeErr := broker.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	return runInteractive(ctx, broker, provider, demand, StandardInference, fn)
}

// InferencePhase sets the willingness to wait for the same CPU grant.
// A speculative preview may use spare capacity. A final has no newer
// recording coming to replace it.
type InferencePhase uint8

const (
	StandardInference InferencePhase = iota
	PreviewInference
	FinalInference
)

// Only recheck CPU admission, never replay a dispatch. Final dictation
// can wait up to 3.1s between checks, plus the broker calls themselves.
func (phase InferencePhase) waits(demand sharedcapacity.Demand) []time.Duration {
	if phase == PreviewInference || demand.CPUMilli <= 0 || demand.VRAMBytes != 0 || demand.RAMBytes != 0 {
		return nil
	}
	const slow = 900 * time.Millisecond
	delays := []time.Duration{100 * time.Millisecond, 300 * time.Millisecond, slow, slow, slow}
	if phase == FinalInference {
		return delays
	}
	return delays[:3]
}

// RunInference reserves execution capacity for an already hosted model.
// The service owns resident memory, including any accelerator placement.
func RunInference(ctx context.Context, admitter Admitter, provider string, phase InferencePhase, fn func(context.Context) error) (err error) {
	return runInteractive(ctx, admitter, provider, sharedcapacity.Demand{CPUMilli: routes.LocalCPUMilli}, phase, fn)
}

func runInteractive(ctx context.Context, admitter Admitter, provider string, demand sharedcapacity.Demand, phase InferencePhase, fn func(context.Context) error) (err error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return err
	}
	work := sharedcapacity.Work{OwnerID: OwnerID(provider, id.String()), Tier: "interactive", Demand: demand, NoReclaim: phase == PreviewInference}
	claim, err := admitWork(ctx, ctx, admitter, provider, work, phase.waits(demand))
	if err != nil {
		return err
	}
	defer func() {
		releaseErr := claim.Release(ctx)
		if releaseErr != nil {
			releaseErr = claim.Release(ctx)
		}
		if cleanup := errors.Join(claim.scope.Lost(), releaseErr); cleanup != nil {
			err = errors.Join(err, cleanup)
		}
	}()
	return fn(claim.Context())
}

func admitWork(ctx, lifetime context.Context, admitter Admitter, id string, work sharedcapacity.Work, waits []time.Duration) (*Claim, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if admitter == nil {
		return nil, errors.New("routejobs: shared capacity admitter is required")
	}

	if work.Demand.RAMBytes == 0 && work.Demand.VRAMBytes == 0 && work.Demand.CPUMilli == 0 {
		return nil, fmt.Errorf("%w: %s declares no local capacity demand", ErrRouteNotAdmissible, id)
	}
	lease, verdict, err := admitter.Admit(ctx, work)
	for _, delay := range waits {
		busy := verdict.Kind == "queue" || (verdict.Kind == "deny" && verdict.Refusal == "insufficient")
		if err != nil || lease != nil || !busy {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		lease, verdict, err = admitter.Admit(ctx, work)
	}
	if err == nil && lease == nil && verdict.Refused() {
		return nil, fmt.Errorf("%w: %s: %s", ErrCapacityRefused, id, verdict.Reason)
	}
	if err != nil || lease == nil || !verdict.Granted() {
		if err == nil {
			err = fmt.Errorf("invalid capacity response for %s: verdict %q, lease=%t", id, verdict.Kind, lease != nil)
		}
		if lease != nil {
			err = errors.Join(err, lease.Release(context.WithoutCancel(ctx)))
		}
		return nil, err
	}
	claim := &Claim{OwnerID: work.OwnerID, RouteID: id, scope: sharedcapacity.Maintain(lifetime, lease), Verdict: verdict}
	if claimed, ok := lease.(sharedcapacity.ClaimedLease); ok {
		claim.Claims = claimed.Claims()
	}
	return claim, nil
}

// Release gives capacity back exactly once. It is safe to call from cleanup
// after the requesting context was cancelled.
func (c *Claim) Release(ctx context.Context) error {
	if c == nil || c.scope == nil {
		return nil
	}
	return c.scope.Release(context.WithoutCancel(ctx))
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
func Run(ctx context.Context, admitter Admitter, route routes.Route, jobID string, opts Options) (receipt JobReceipt, runErr error) {
	root := opts.ScratchRoot
	if root == "" {
		root = os.TempDir()
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return receipt, err
	}
	receipt = JobReceipt{JobID: jobID, RouteID: route.ID(), OwnerID: OwnerID(route.ID(), jobID)}
	claim, err := Admit(ctx, admitter, route, jobID)
	if err != nil {
		receipt.Refused = errors.Is(err, ErrCapacityRefused)
		receipt.Reason = err.Error()
		receipt.Err = err.Error()
		receipt.Canceled = ctx.Err() != nil
		return receipt, err
	}
	receipt.Granted = true
	for _, c := range claim.Claims {
		receipt.ClaimIDs = append(receipt.ClaimIDs, c.ID)
	}
	defer func() {
		if dir := receipt.TemporaryDir; dir != "" {
			runErr = errors.Join(runErr, os.RemoveAll(dir))
			receipt.TemporaryRemoved = dirGone(dir)
			receipt.TempPathRemoved = receipt.TemporaryRemoved
			if !receipt.TemporaryRemoved {
				runErr = errors.Join(runErr, errors.New("job directory remains"))
			}
		}
		releaseErr := claim.Release(ctx)
		if releaseErr != nil {
			releaseErr = claim.Release(ctx)
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		remaining, readErr := admitter.ActiveClaims(cleanup, receipt.OwnerID)
		receipt.ClaimsRemaining = len(remaining)
		receipt.ClaimsReleased = readErr == nil && releaseErr == nil && len(remaining) == 0
		if len(remaining) > 0 {
			readErr = errors.Join(readErr, fmt.Errorf("%d active job claims remain", len(remaining)))
		}
		runErr = errors.Join(runErr, releaseErr, readErr, claim.scope.Lost())
		receipt.Canceled = ctx.Err() != nil || errors.Is(runErr, context.Canceled)
		if runErr != nil {
			receipt.Err = runErr.Error()
		}
	}()
	dir, err := os.MkdirTemp(root, "audio-tools-job-"+safeJob(jobID)+"-")
	if err != nil {
		return receipt, err
	}
	receipt.TemporaryDir = dir
	if err := os.WriteFile(filepath.Join(dir, "owner.pid"), []byte(fmt.Sprintln(os.Getpid())), 0600); err != nil {
		return receipt, err
	}
	receipt.TemporaryFiles = 1
	workCtx := claim.Context()
	if opts.Work != nil {
		if err := opts.Work(workCtx, dir); err != nil {
			return receipt, fmt.Errorf("job work: %w", err)
		}
	}
	receipt.WorkCompleted = workCtx.Err() == nil
	return receipt, workCtx.Err()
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
