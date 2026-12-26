package ai

import (
	"context"
	"errors"
	"fmt"

	"image-tools/internal/jobs"
	"image-tools/internal/models"
)

func (e *Engine) prepareClipVACE(ctx context.Context, job jobs.Job, id, use string) (models.Model, error) {
	model, ok := e.effectiveRegistry(ctx).ByID(id)
	if !ok || model.Backend != models.BackendDiffusers || model.Runtime.Family != "wan-vace" ||
		!model.ServesOperation(job.Operation) || modelVRAMClaimBytes(model) <= 0 {
		return models.Model{}, fmt.Errorf("Wan VACE model %q must be a registered Wan VACE video model", id)
	}
	host, err := e.deps.Probe.Inventory(ctx)
	if err != nil {
		return models.Model{}, err
	}
	if !model.SupportsHost(host) {
		return models.Model{}, ErrModelUnsupportedHost
	}
	if total, known := host.MaxVRAMBytes(); !known || total < uint64(modelVRAMClaimBytes(model)) {
		return models.Model{}, errors.New("Wan VACE requires a supported GPU with at least its model's VRAM budget")
	}
	var overrides map[string]bool
	if e.deps.Enabled != nil {
		var err error
		overrides, err = e.deps.Enabled(ctx)
		if err != nil {
			return models.Model{}, err
		}
	}
	if !models.EffectiveEnabled(model, overrides) {
		return models.Model{}, fmt.Errorf("Wan VACE model %q is disabled", id)
	}
	if err := e.requireClipRights(ctx, model, use); err != nil {
		return models.Model{}, err
	}
	autoAcquire := e.deps.AutoAcquirable != nil && e.deps.AutoAcquirable(ctx, model) == nil
	if err := e.ensureRuntimeModel(ctx, model, job.ID, autoAcquire); err != nil {
		return models.Model{}, err
	}
	if e.deps.ModelRuntimeReadiness != nil {
		if ready, state := e.deps.ModelRuntimeReadiness(ctx, model.ID); !ready {
			return models.Model{}, fmt.Errorf("%w: %q (%s)", ErrModelNotRuntimeReady, model.ID, state)
		}
	}
	return model, nil
}

func (e *Engine) admitClipVACEGPU(group *leaseGroup, job jobs.Job, model models.Model, meta map[string]string) error {
	if e.deps.Capacity == nil {
		return errors.New("Wan VACE requires GPU admission")
	}
	ctx := group.ctx
	for _, provider := range e.deps.Backends.All() {
		if provider.Name() != model.Backend {
			continue
		}
		exec, ok := provider.(*execProvider)
		if !ok || !exec.Available(ctx) || !exec.GPUCapable() {
			break
		}
		host, err := e.deps.Probe.Inventory(ctx)
		if err != nil {
			return err
		}
		if !model.SupportsHost(host) {
			return ErrModelUnsupportedHost
		}
		granted, err := e.admitClipCUDA(group, job, host, modelVRAMClaimBytes(model), meta)
		if err != nil {
			return err
		}
		if !granted {
			if meta["capacity_fallback"] == "gpu_device_unavailable" {
				return errors.New("Wan VACE requires a supported CUDA device with the model's VRAM budget")
			}
			return fmt.Errorf("%w: Wan VACE is waiting for GPU capacity", jobs.ErrCapacityBusy)
		}
		return nil
	}
	return errors.New("Wan VACE requires the installed Diffusers CUDA runtime")
}
