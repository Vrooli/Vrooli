package ai

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/adapters"
	"image-tools/internal/capability"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
)

func hasPosePreprocessor(pl Payload) bool {
	for _, adapter := range pl.Adapters {
		if adapter.Preprocessor == adapters.PreprocessorPose {
			return true
		}
	}
	return false
}

func (a *workAdmission) reserveAdapters() error {
	e, job, meta, group, pl := a.engine, a.job, a.meta, a.group, a.payload
	seenAdapters := map[string]bool{}
	for _, adapter := range pl.Adapters {
		if seenAdapters[adapter.ID] {
			continue
		}
		seenAdapters[adapter.ID] = true
		if adapter.LicenseTermsVersion != "" {
			prefix := "adapter." + adapter.ID + "."
			meta[prefix+"license_terms_version"] = adapter.LicenseTermsVersion
			meta[prefix+"license_terms_accepted"] = strconv.FormatBool(adapter.LicenseTermsAccepted)
		}
		if err := a.holdAdapter(adapter.ID); err != nil {
			return err
		}
	}
	if hasPosePreprocessor(pl) && e.deps.Memory != nil {
		const bytes = int64(1 << 30)
		if _, err := group.claim("pose preprocessor RAM", e.deps.Memory, "image-tools:"+job.ID+":pose-preprocessor-ram", bytes); err != nil {
			return err
		}
		meta["pose_preprocessor_ram_claim_bytes"] = strconv.FormatInt(bytes, 10)
	}
	return nil
}

func (a *workAdmission) holdAdapter(id string) error {
	e := a.engine
	if e.deps.AcquireAdapterUse != nil {
		release, err := e.deps.AcquireAdapterUse(id)
		if errors.Is(err, sharedcapacity.ErrAssetInUse) {
			err = fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
		}
		if err != nil {
			return fmt.Errorf("ai: acquire adapter %q: %w", id, err)
		}
		if release == nil {
			return fmt.Errorf("ai: adapter %q admission returned no release function", id)
		}
		a.group.onRelease(release)
	}
	if e.deps.AdapterInstalled == nil || !e.deps.AdapterInstalled(id) {
		return fmt.Errorf("ai: adapter %q is no longer installed", id)
	}
	return nil
}

// Unknown operations keep mandatory raster review. Declared text, mesh
// and data outputs bypass image-only checkers.
func outputIsRaster(operation string) bool {
	m, ok := capability.Get(operation)
	return !ok || m.IO.Output.Kind == "image" || m.IO.Output.Kind == "mask"
}

func (e *Engine) outputChecks(operation string, requested bool) (required, advisory bool) {
	if !outputIsRaster(operation) {
		return false, false
	}
	return e.deps.ReviewOutput != nil, requested && e.deps.AutoScan != nil
}

func (e *Engine) reviewRequired(operation string) bool {
	required, _ := e.outputChecks(operation, false)
	return required
}

func missingReviewWeights(id string) error {
	return fmt.Errorf("%w: get %q in Toolkit for the required picture check", ErrModelNotInstalled, id)
}

func (e *Engine) checkReviewWeights(op string, nsfw bool) error {
	if !e.reviewRequired(op) {
		return nil
	}
	for _, id := range e.reviewModelIDs(nsfw) {
		if !e.deps.ModelInstalled(id) {
			return missingReviewWeights(id)
		}
	}
	return nil
}

func (e *Engine) acquireReviewModels(ctx context.Context, job jobs.Job, nsfwCapable, installedOnly bool) error {
	if installedOnly {
		return e.checkReviewWeights(job.Operation, nsfwCapable)
	}
	if !e.reviewRequired(job.Operation) || e.deps.AcquireModel == nil || e.deps.ModelInstalled == nil {
		return nil
	}
	report := jobs.AdmissionProgress(ctx)
	for _, id := range e.reviewModelIDs(nsfwCapable) {
		if e.deps.ModelInstalled(id) {
			continue
		}

		err := e.deps.AcquireModel(ctx, id, job.ID, func(progress int, message string) { report(progress, "safety review weights: "+message) })
		switch {
		case err == nil:
		case errors.Is(err, jobs.ErrCapacityBusy):
			return err
		case errors.Is(err, models.ErrModelInUse):
			return fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
		default:
			return fmt.Errorf("%w: %q (needed by the safety review): %w", ErrModelNotInstalled, id, err)
		}
	}
	return nil
}

// holdReviewModels makes the review's model weights present and holds their use
// leases until the returned release runs. A weight that was offloaded since the
// last job is re-acquired here, so a reviewer that is configured can always run.
func (e *Engine) holdReviewModels(ctx context.Context, jobID string, ids []string, emit func(int, string)) (func(), error) {
	return e.holdModels(ctx, jobID, ids, "safety review", ReviewSourceFromContext(ctx).InstalledOnly, emit)
}

// holdModels makes the weights of the named models present and holds their use
// leases until the returned release runs; purpose names what needs them in the
// progress line and in the error.
func (e *Engine) holdModels(ctx context.Context, jobID string, ids []string, purpose string, installedOnly bool, emit func(int, string)) (func(), error) {
	var releases []func()
	release := func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}
	for _, id := range ids {
		if e.deps.ModelInstalled != nil && !e.deps.ModelInstalled(id) {
			if installedOnly || e.deps.AcquireModel == nil {
				release()
				return nil, fmt.Errorf("%w: %q (needed for %s)", ErrModelNotInstalled, id, purpose)
			}
			if err := e.deps.AcquireModel(ctx, id, jobID, func(p int, m string) { emit(p, purpose+" weights: "+m) }); err != nil {
				release()
				return nil, fmt.Errorf("%w: %q (needed for %s): %w", ErrModelNotInstalled, id, purpose, err)
			}
		}
		if err := e.holdUse(id, purpose, func(fn func()) { releases = append(releases, fn) }); err != nil {
			release()
			return nil, err
		}
	}
	return release, nil
}

// An offload can win the race between the install check and use lock.
// Recheck presence once the lease prevents another removal.
func (e *Engine) holdUse(id, purpose string, register func(func())) error {
	if e.deps.AcquireModelUse == nil {
		return nil
	}
	held, err := e.deps.AcquireModelUse(id)
	if err != nil {
		return fmt.Errorf("ai: hold %s model %q: %w", purpose, id, err)
	}
	if held == nil {
		return fmt.Errorf("ai: hold %s model %q: no release function", purpose, id)
	}
	register(held)
	if e.deps.ModelInstalled != nil && !e.deps.ModelInstalled(id) {
		return fmt.Errorf("%w: %q disappeared before its %s use lease", ErrModelNotInstalled, id, purpose)
	}
	return nil
}
