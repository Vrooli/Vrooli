package modelstorage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/jobs"
	"image-tools/internal/models"
)

// AutoAcquirable reports nil when m may be acquired automatically now, or an
// ErrAutoAcquireUnavailable-wrapped reason naming the explicit recovery.
func (s *Service) AutoAcquirable(ctx context.Context, m models.Model) error {
	return s.eligible(ctx, m, true)
}

// Revalidatable reports nil when an installed m whose runtime lifecycle is
// not ready may be revalidated automatically. Revalidation reuses the weights
// on disk, so the governed-source gates do not apply; the switch, enabled
// state, rights, smoke contract and backend readiness still do.
func (s *Service) Revalidatable(ctx context.Context, m models.Model, reason string) error {
	if !RevalidatableRuntimeReason(reason) {
		return fmt.Errorf("%w: %q is not runtime-ready (%s), which revalidation cannot resolve — run `image-tools models doctor` and resolve the reported issue", ErrAutoAcquireUnavailable, m.ID, reason)
	}
	return s.eligible(ctx, m, false)
}

func (s *Service) eligible(ctx context.Context, m models.Model, download bool) error {
	refuse := func(reason string) error {
		return fmt.Errorf("%w: %q %s — run `image-tools models install %s`", ErrAutoAcquireUnavailable, m.ID, reason, m.ID)
	}
	if !s.cfg.AutoAcquire {
		if download {
			return refuse("is not installed and automatic acquisition is switched off (IMAGE_TOOLS_MODEL_AUTO_ACQUIRE)")
		}
		return refuse("is not runtime-ready and automatic revalidation is switched off (IMAGE_TOOLS_MODEL_AUTO_ACQUIRE)")
	}
	resolved, seed := s.deps.Seed(m.ID)
	if seed {
		m = resolved
	} else if custom, ok := s.customModel(ctx, m.ID); ok && !download {
		m = custom
	} else if download {
		return refuse("is a custom or imported entry; only governed catalog sources are acquired automatically")
	} else {
		return fmt.Errorf("%w: %q is not in the catalog", ErrAutoAcquireUnavailable, m.ID)
	}
	if !m.RequiresWeights() {
		return nil
	}
	if download && (m.Source.Manual || strings.TrimSpace(m.Source.LocalPath) != "" || !m.HasFetchStrategy()) {
		return fmt.Errorf("%w: %q has a manual source and must be installed per its docs_url (%s)", ErrAutoAcquireUnavailable, m.ID, m.Source.DocsURL)
	}
	if models.NeedsLoadSmokeContract(m) && !models.HasLoadSmokeContract(m) {
		// The install would end smoke_unsupported and the job would fail after
		// the download; refuse before spending bandwidth and disk.
		return fmt.Errorf("%w: %q has no load-smoke contract for its %s artifacts, so its weights could never become runtime-ready — see `image-tools models doctor`", ErrAutoAcquireUnavailable, m.ID, m.Backend)
	}
	if s.deps.Enabled != nil {
		enabled, err := s.deps.Enabled(ctx, m)
		if err != nil {
			return fmt.Errorf("modelstorage: read enabled state for %q: %w", m.ID, err)
		}
		if !enabled {
			return fmt.Errorf("%w: %q is disabled — enable it with `image-tools models enable %s`", ErrAutoAcquireUnavailable, m.ID, m.ID)
		}
	}
	if err := models.RequireLocalUsePermitted(ctx, s.deps.Rights, m); err != nil {
		return fmt.Errorf("%w: %w", ErrAutoAcquireUnavailable, err)
	}
	if s.deps.BackendReady != nil {
		if err := s.deps.BackendReady(ctx, m); err != nil {
			return fmt.Errorf("%w: %q would install without a runnable backend (%v) — see `image-tools backends doctor`", ErrAutoAcquireUnavailable, m.ID, err)
		}
	}
	return nil
}

func (s *Service) customModel(ctx context.Context, id string) (models.Model, bool) {
	if s.deps.Custom == nil {
		return models.Model{}, false
	}
	customs, err := s.deps.Custom(ctx)
	if err != nil {
		return models.Model{}, false
	}
	for _, m := range customs {
		if m.ID == id {
			return m, true
		}
	}
	return models.Model{}, false
}

// EnsureInstalled shares one acquisition across callers. Disk pressure can
// reclaim abandoned staging, but only a confirmed offload may remove weights.
func (s *Service) EnsureInstalled(ctx context.Context, id, jobID string, emit func(progress int, message string)) error {
	if emit == nil {
		emit = func(int, string) {}
	}
	if s.deps.Installer.Installed(ctx, id) && s.revalidationReason(ctx, id) == "" {
		return nil
	}
	release, err := s.lockAcquire(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	installed := s.deps.Installer.Installed(ctx, id)
	reason := ""
	if installed {
		if reason = s.revalidationReason(ctx, id); reason == "" {
			return nil
		}
	}
	m, ok := s.deps.Seed(id)
	if !ok {
		m = models.Model{ID: id}
	}
	if installed {
		if err := s.Revalidatable(ctx, m, reason); err != nil {
			return err
		}
		return s.revalidate(ctx, m, jobID, reason, emit)
	}
	if err := s.AutoAcquirable(ctx, m); err != nil {
		return err
	}
	need := int64(m.SizeMBApprox) << 20 * 2
	if s.deps.AcquireNeedBytes != nil {
		if planned, err := s.deps.AcquireNeedBytes(ctx, m); err == nil && planned > 0 {
			need = planned
		}
	}
	// The acquisition is held to the same host floor its ledger reservation
	// will be, so this check never promises room the ledger then refuses.
	policy, err := s.livePolicy(ctx)
	if err != nil {
		return err
	}
	free, err := s.deps.DiskAvail(s.deps.Root)
	if err != nil {
		return fmt.Errorf("modelstorage: observe free disk before acquiring %q: %w", id, err)
	}
	if free-policy.FloorBytes < policy.ReserveBytes+need && s.cfg.SweepAbandoned {
		// Never count reclaimable space until the disk reports it free.
		if _, err := s.SweepStaging(ctx, TriggerAcquire+":"+id, false); err != nil {
			s.deps.Logger.Printf("modelstorage: pre-acquire staging sweep for %s: %v", id, err)
		}
		if free, err = s.deps.DiskAvail(s.deps.Root); err != nil {
			return fmt.Errorf("modelstorage: observe free disk before acquiring %q: %w", id, err)
		}
	}
	if headroom := free - policy.FloorBytes; headroom < need {
		return fmt.Errorf("%w: %q needs %s above the %s shared disk floor, %s available. No models were removed. Review `image-tools models storage` and choose what to free with `image-tools models offload`",
			ErrAcquireInsufficientDisk, id, humanBytes(need), humanBytes(policy.FloorBytes), humanBytes(max(headroom, 0)))
	}
	started := s.deps.Now()
	emit(0, fmt.Sprintf("acquiring weights for %s (~%d MB)", id, m.SizeMBApprox))
	// Disk receipts are immutable per owner/job key and admission can be
	// retried for the same durable job, so every attempt gets its own key.
	attempt := ownerJobKeyPrefix + ":" + strings.TrimSpace(jobID) + ":" + uuid.NewString()
	_, err = s.deps.Installer.InstallForJob(ctx, id, attempt, func(progress int, message string) {
		emit(progress, fmt.Sprintf("acquiring weights for %s: %s", id, message))
	})
	if errors.Is(err, sharedcapacity.ErrDiskAdmissionDenied) {
		// Raw headroom was checked above, so the denial is other owners'
		// in-flight reservations: wait for them like any capacity claim.
		return fmt.Errorf("%w: %w: waiting to acquire weights for %s: %v", ErrAcquireDiskBusy, jobs.ErrCapacityBusy, id, err)
	}
	if err != nil {
		return fmt.Errorf("modelstorage: automatic acquisition of %q failed: %w", id, err)
	}
	if !s.deps.Installer.Installed(ctx, id) {
		return fmt.Errorf("modelstorage: automatic acquisition of %q finished but the weights are not installed", id)
	}
	s.deps.Logger.Printf("modelstorage: acquired %s for job %s in %s", id, jobID, s.deps.Now().Sub(started).Round(time.Second))
	return nil
}

// RevalidatableRuntimeReason reports whether an installed model's lifecycle
// reason is one the Installer resolves by re-running its install path on the
// weights already on disk: a pending or stale load smoke, a missing local
// build output, or a backend that may have been provisioned since. A failed
// fresh smoke, an unsupported smoke shape or an unprovisioned environment
// would fail the same way again, so those still need the operator.
func RevalidatableRuntimeReason(reason string) bool {
	switch reason {
	case "smoke_pending", "build_not_ready", "needs_backend":
		return true
	}
	return false
}

// revalidationReason returns the lifecycle reason when an installed model is
// not runtime-ready for a reason revalidation can resolve, else "".
func (s *Service) revalidationReason(ctx context.Context, id string) string {
	if s.deps.RuntimeReady == nil {
		return ""
	}
	ready, reason := s.deps.RuntimeReady(ctx, id)
	if ready || !RevalidatableRuntimeReason(reason) {
		return ""
	}
	return reason
}

// revalidate re-runs the Installer on weights already on disk. Valid
// artifacts are not re-downloaded and plan no disk peak; only the smoke,
// build or backend step runs.
func (s *Service) revalidate(ctx context.Context, m models.Model, jobID, reason string, emit func(int, string)) error {
	started := s.deps.Now()
	emit(0, fmt.Sprintf("revalidating %s (%s)", m.ID, reason))
	attempt := ownerJobKeyPrefix + ":" + strings.TrimSpace(jobID) + ":" + uuid.NewString()
	_, err := s.deps.Installer.InstallForJob(ctx, m.ID, attempt, func(progress int, message string) {
		emit(progress, fmt.Sprintf("revalidating %s: %s", m.ID, message))
	})
	if errors.Is(err, sharedcapacity.ErrDiskAdmissionDenied) {
		return fmt.Errorf("%w: %w: waiting to revalidate %s: %v", ErrAcquireDiskBusy, jobs.ErrCapacityBusy, m.ID, err)
	}
	if err != nil {
		return fmt.Errorf("modelstorage: revalidation of %q failed: %w", m.ID, err)
	}
	s.deps.Logger.Printf("modelstorage: revalidated %s (%s) for job %s in %s", m.ID, reason, jobID, s.deps.Now().Sub(started).Round(time.Second))
	return nil
}

func (s *Service) lockAcquire(ctx context.Context, id string) (func(), error) {
	for {
		s.acquireMu.Lock()
		wait, busy := s.acquiring[id]
		if !busy {
			done := make(chan struct{})
			s.acquiring[id] = done
			s.acquireMu.Unlock()
			return func() {
				s.acquireMu.Lock()
				delete(s.acquiring, id)
				s.acquireMu.Unlock()
				close(done)
			}, nil
		}
		s.acquireMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-wait:
		}
	}
}

func humanBytes(n int64) string {
	const gib = 1 << 30
	if n >= gib {
		return fmt.Sprintf("%.1f GiB", float64(n)/gib)
	}
	return fmt.Sprintf("%.0f MiB", float64(n)/(1<<20))
}
