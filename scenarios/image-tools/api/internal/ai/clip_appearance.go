package ai

import (
	"context"
	"errors"
	"fmt"

	"image-tools/internal/jobs"
	"image-tools/internal/models"
)

func (e *Engine) planClipVACE(ctx context.Context, job jobs.Job, m models.Model) (models.Model, bool, error) {
	if m.Backend != models.BackendDiffusers || m.Runtime.Family != "wan-vace" || !m.ServesOperation(job.Operation) || modelVRAMClaimBytes(m) <= 0 {
		return models.Model{}, false, fmt.Errorf("Wan VACE model %q must be a registered Wan VACE video model", m.ID)
	}
	if err := e.checkClipHost(ctx, m, true); err != nil {
		return models.Model{}, false, err
	}
	autoAcquire := e.deps.AutoAcquirable != nil && e.deps.AutoAcquirable(ctx, m) == nil
	return m, autoAcquire, nil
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
