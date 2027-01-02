package binaryfetch

import (
	"errors"
	"fmt"
)

// CompositionCapacity is the conservative staging envelope for a sequence of
// independently materialized URL archive inputs.
type CompositionCapacity struct {
	DownloadBytes int64
	ExpandedBytes int64
	Entries       int64
	PeakBytes     int64
}

// PlanCompositionCapacity accepts only URL archive steps whose compressed,
// expanded and entry limits are explicit. Other step kinds have no enforced
// per-step write ceiling in their current executors and remain unsupported.
func PlanCompositionCapacity(steps []ComposeStep) (CompositionCapacity, error) {
	var plan CompositionCapacity
	if len(steps) == 0 {
		return plan, errors.New("composed capacity requires at least one step")
	}
	for index, step := range steps {
		if err := step.Validate(); err != nil {
			return CompositionCapacity{}, fmt.Errorf("compose step %d (%s): %w", index, step.Role, err)
		}
		var download, expanded, entries int64
		switch step.Kind {
		case "url":
			if step.DownloadBytes <= 0 || step.MaxExpandedBytes <= 0 || step.MaxEntries <= 0 {
				return CompositionCapacity{}, fmt.Errorf("compose step %d (%s) requires positive download_bytes, max_expanded_bytes, and max_entries", index, step.Role)
			}
			download, expanded, entries = step.DownloadBytes, step.MaxExpandedBytes, step.MaxEntries
		case "local":
			if step.MaxExpandedBytes <= 0 || step.MaxEntries != 1 {
				return CompositionCapacity{}, fmt.Errorf("compose step %d (%s) requires bounded single-file local copy", index, step.Role)
			}
			expanded, entries = step.MaxExpandedBytes, 1
		case "python-wheels":
			if len(step.Wheels) == 0 {
				return CompositionCapacity{}, fmt.Errorf("compose step %d (%s) requires exact wheel catalog for capacity admission", index, step.Role)
			}
			if !step.ModuleOnly {
				return CompositionCapacity{}, fmt.Errorf("compose step %d (%s) wheel catalog requires module_only execution contract", index, step.Role)
			}
			for wheelIndex, wheel := range step.Wheels {
				if !isDigest(wheel.SHA256) || wheel.DownloadBytes <= 0 || wheel.MaxExpandedBytes <= 0 || wheel.MaxEntries <= 0 {
					return CompositionCapacity{}, fmt.Errorf("compose step %d (%s) wheel[%d] has no complete enforced bounds", index, step.Role, wheelIndex)
				}
				var err error
				download, err = addCapacity(download, wheel.DownloadBytes)
				if err != nil {
					return CompositionCapacity{}, fmt.Errorf("compose wheel download byte sum: %w", err)
				}
				expanded, err = addCapacity(expanded, wheel.MaxExpandedBytes)
				if err != nil {
					return CompositionCapacity{}, fmt.Errorf("compose wheel expanded byte sum: %w", err)
				}
				entries, err = addCapacity(entries, wheel.MaxEntries)
				if err != nil {
					return CompositionCapacity{}, fmt.Errorf("compose wheel entry sum: %w", err)
				}
			}
		default:
			return CompositionCapacity{}, fmt.Errorf("compose step %d (%s) kind %q has no enforceable capacity bound", index, step.Role, step.Kind)
		}
		var err error
		plan.DownloadBytes, err = addCapacity(plan.DownloadBytes, download)
		if err != nil {
			return CompositionCapacity{}, fmt.Errorf("compose download byte sum: %w", err)
		}
		plan.ExpandedBytes, err = addCapacity(plan.ExpandedBytes, expanded)
		if err != nil {
			return CompositionCapacity{}, fmt.Errorf("compose expanded byte sum: %w", err)
		}
		plan.Entries, err = addCapacity(plan.Entries, entries)
		if err != nil {
			return CompositionCapacity{}, fmt.Errorf("compose entry sum: %w", err)
		}
	}
	// Reserve the same conservative three-copy envelope used for single-source
	// archives, summed over every step, plus one bounded resolver allowance.
	peak, err := PlanManagedRuntimePeak(plan.DownloadBytes, plan.ExpandedBytes)
	if err != nil {
		return CompositionCapacity{}, fmt.Errorf("composed staging peak: %w", err)
	}
	plan.PeakBytes = peak
	return plan, nil
}

// PlanManagedRuntimePeak bounds the managed runtime staging copies and
// allowance for metadata. Callers must validate each input's acquisition bounds.
func PlanManagedRuntimePeak(download, expanded int64) (int64, error) {
	if download < 0 || expanded < 0 || download == 0 && expanded == 0 {
		return 0, errors.New("invalid managed runtime byte bounds")
	}
	total, err := addCapacity(download, expanded)
	if err != nil || total > (maxInt64-(1<<20))/3 {
		return 0, errors.New("managed runtime staging peak overflows int64")
	}
	return 3*total + (1 << 20), nil
}

func addCapacity(left, right int64) (int64, error) {
	if right < 0 || left > maxInt64-right {
		return 0, errors.New("byte sum overflows int64")
	}
	return left + right, nil
}

const maxInt64 = int64(^uint64(0) >> 1)
