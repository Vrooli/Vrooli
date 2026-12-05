package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/policy"
	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/residency"
	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/upstream"
)

const (
	maxResidencyLeaseDwell = 5 * time.Minute
	maxResidencyQueueWait  = 10 * time.Second
)

type residencyLeaseCommandRequest struct {
	Owner          string `json:"owner"`
	ResourceRole   string `json:"resource_role"`
	LeaseID        string `json:"lease_id,omitempty"`
	MaxDwellMS     int64  `json:"max_dwell_ms"`
	QueueTimeoutMS int64  `json:"queue_timeout_ms,omitempty"`
}

type residencyLeaseCommandResponse struct {
	Status                string `json:"status"`
	Reason                string `json:"reason,omitempty"`
	LeaseID               string `json:"lease_id,omitempty"`
	ResourceRole          string `json:"resource_role,omitempty"`
	Model                 string `json:"model,omitempty"`
	Digest                string `json:"digest,omitempty"`
	ExpiresAtUnixMS       int64  `json:"expires_at_unix_ms,omitempty"`
	DeclaredVRAMBytes     int64  `json:"declared_vram_bytes,omitempty"`
	ResidentBeforeAcquire bool   `json:"resident_before_acquire"`
	MemoryObserved        bool   `json:"memory_observed"`
	EnsureResidentMS      int64  `json:"ensure_resident_ms,omitempty"`
	ObservedVRAMBytes     int64  `json:"observed_vram_bytes,omitempty"`
}

func (h *Handlers) readLeaseRequest() (residencyLeaseCommandRequest, error) {
	raw, err := readDecisionInput(h.Stdin, 16<<10)
	if err != nil {
		return residencyLeaseCommandRequest{}, err
	}
	var request residencyLeaseCommandRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return request, fmt.Errorf("decode residency lease request: %w", err)
	}
	request.Owner = strings.TrimSpace(request.Owner)
	request.ResourceRole = strings.TrimSpace(request.ResourceRole)
	request.LeaseID = strings.TrimSpace(request.LeaseID)
	if request.Owner == "" {
		return request, errors.New("residency lease request requires an authenticated owner")
	}
	return request, nil
}

// AcquireResidencyLease derives the exact model identity and VRAM declaration
// from Ollaya policy. The gateway supplies only its observed owner, role and
// bounded durations; model name, digest and VRAM are never caller assertions.
func (h *Handlers) AcquireResidencyLease(args []string) error {
	if err := requireLeaseJSONFlags(args); err != nil {
		return err
	}
	request, err := h.readLeaseRequest()
	if err != nil {
		return err
	}
	if request.ResourceRole == "" {
		return errors.New("residency lease request requires resource_role")
	}
	dwell, queueWait := time.Duration(request.MaxDwellMS)*time.Millisecond, time.Duration(request.QueueTimeoutMS)*time.Millisecond
	if dwell <= 0 || dwell > maxResidencyLeaseDwell {
		return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: "max_dwell_exceeds_owner_limit"})
	}
	if queueWait <= 0 || queueWait > maxResidencyQueueWait {
		return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: "queue_timeout_exceeds_owner_limit"})
	}
	p, err := h.policy()
	if err != nil {
		return err
	}
	resolution, err := p.Resolve(request.ResourceRole, h.GetEnv)
	if err != nil {
		return err
	}
	if resolution.Locality != policy.LocalityLocal {
		return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: "role_not_local"})
	}
	model, exists := p.Models[resolution.Model]
	if !exists || strings.TrimSpace(model.Digest) == "" {
		return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: "model_identity_unconfigured"})
	}
	placement := p.EffectivePlacement(resolution.Model)
	var declaredVRAM int64
	if placement != nil {
		if placement.Device != policy.PlacementDeviceGPU {
			return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: "model_not_gpu_resident"})
		}
		declaredVRAM = placement.VRAMBytes
	}
	if declaredVRAM <= 0 {
		return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: "model_vram_declaration_missing"})
	}
	ctx, cancel := context.WithTimeout(context.Background(), dwell+30*time.Second)
	defer cancel()
	registry := &residency.LeaseRegistry{
		Path: residency.StorePath(h.GetEnv), Now: h.Now, LoadSlot: h.acquireLoadSlot,
		Hooks: residency.LeaseHooks{
			Identity: func(ctx context.Context, modelName string) (string, error) {
				installed, err := h.client().LocalModels(ctx)
				if err != nil {
					return "", err
				}
				return installed[upstream.InstalledName(modelName)], nil
			},
			Admit: func(ctx context.Context, _ int64) (bool, string, error) {
				if err := h.leasePlacementAdmission(ctx, p, resolution); err != nil {
					return false, err.Error(), nil
				}
				return true, "", nil
			},
			EnsureResident: func(ctx context.Context, modelName string, _ int64) error {
				return h.client().EnsureLoaded(ctx, modelName, model.Digest, dwell)
			},
			InspectResident: func(ctx context.Context, modelName, digest string) (bool, int64, error) {
				residents, err := h.residents(ctx)
				if err != nil {
					return false, 0, err
				}
				targets := []residentTarget{{name: modelName, digest: digest}}
				for _, resident := range residents {
					if residentIsTarget(resident.Name, targets) {
						if placement.Device == policy.PlacementDeviceGPU && !isAcceleratorDevice(resident.Device) {
							return false, 0, errors.New("exact model is resident on a non-GPU device")
						}
						return true, resident.SizeVRAM, nil
					}
				}
				return false, 0, nil
			},
			VerifyResident: func(ctx context.Context, modelName, digest string) error {
				residents, err := h.residents(ctx)
				if err != nil {
					return err
				}
				targets := []residentTarget{{name: modelName, digest: digest}}
				for _, resident := range residents {
					if residentIsTarget(resident.Name, targets) {
						if placement.Device == policy.PlacementDeviceGPU && !isAcceleratorDevice(resident.Device) {
							return errors.New("model became resident on a non-GPU device")
						}
						return nil
					}
				}
				return errors.New("daemon did not report the exact model manifest as resident")
			},
		},
	}
	lease, err := registry.Acquire(ctx, residency.LeaseRequest{
		Owner: request.Owner, Role: request.ResourceRole, Model: resolution.Model, Digest: model.Digest,
		MaxDwell: dwell, QueueTimeout: queueWait, DeclaredVRAMBytes: declaredVRAM,
	})
	if err != nil {
		reason := "acquire_refused"
		if strings.Contains(err.Error(), "queue") || errors.Is(err, context.DeadlineExceeded) {
			reason = "queue_timeout"
		}
		if strings.Contains(err.Error(), "digest mismatch") {
			reason = "digest_mismatch"
		}
		if strings.Contains(err.Error(), "capacity refused") {
			reason = "broker_refused"
		}
		return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: reason})
	}
	return h.writeLeaseResult(leaseCommandResult(lease))
}

func (h *Handlers) RenewResidencyLease(args []string) error {
	if err := requireLeaseJSONFlags(args); err != nil {
		return err
	}
	request, err := h.readLeaseRequest()
	if err != nil {
		return err
	}
	dwell := time.Duration(request.MaxDwellMS) * time.Millisecond
	if dwell <= 0 || dwell > maxResidencyLeaseDwell {
		return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: "max_dwell_exceeds_owner_limit"})
	}
	ctx, cancel := context.WithTimeout(context.Background(), maxResidencyQueueWait)
	defer cancel()
	registry := &residency.LeaseRegistry{Path: residency.StorePath(h.GetEnv), Now: h.Now, LoadSlot: h.acquireLoadSlot}
	registry.Hooks.Refresh = func(ctx context.Context, lease residency.Lease, dwell time.Duration) error {
		p, err := h.policy()
		if err != nil {
			return err
		}
		resolution, err := p.Resolve(lease.Role, h.GetEnv)
		if err != nil {
			return err
		}
		model, exists := p.Models[resolution.Model]
		if !exists || !strings.EqualFold(model.Digest, lease.Digest) || resolution.Model != lease.Model {
			return errors.New("lease model identity no longer matches current policy")
		}
		installed, err := h.client().LocalModels(ctx)
		if err != nil {
			return err
		}
		if !strings.EqualFold(installed[upstream.InstalledName(lease.Model)], lease.Digest) {
			return errors.New("lease model manifest digest has changed")
		}
		if err := h.leasePlacementAdmission(ctx, p, resolution); err != nil {
			return err
		}
		return h.client().EnsureLoaded(ctx, lease.Model, lease.Digest, dwell)
	}
	lease, err := registry.RenewContext(ctx, request.LeaseID, request.Owner, dwell)
	if err != nil {
		return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "refused", Reason: "lease_not_owned_or_expired"})
	}
	return h.writeLeaseResult(leaseCommandResult(lease))
}

func (h *Handlers) ReleaseResidencyLease(args []string) error {
	if err := requireLeaseJSONFlags(args); err != nil {
		return err
	}
	request, err := h.readLeaseRequest()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), maxResidencyQueueWait)
	defer cancel()
	registry := &residency.LeaseRegistry{Path: residency.StorePath(h.GetEnv), Now: h.Now, LoadSlot: h.acquireLoadSlot}
	released, err := registry.ReleaseContext(ctx, request.LeaseID, request.Owner)
	if err != nil {
		return err
	}
	return h.writeLeaseResult(residencyLeaseCommandResponse{Status: "released", Reason: fmt.Sprintf("released=%t", released)})
}

// residencyLeaseKeepAlive verifies that the gateway's opaque lease is still
// bound to this owner, resource role and exact checked digest. The returned
// keep_alive is consumed by the activity edge and never supplied to Ollaya by
// an external caller.
func (h *Handlers) residencyLeaseKeepAlive(ctx context.Context, flags decisionFlags, resolution policy.Resolution) (int, error) {
	if flags.residencyLeaseID == "" {
		return 0, nil
	}
	refuse := func(reason string) (int, error) {
		return 0, &upstream.ProviderError{Code: upstream.CodeUnconfigured, Message: reason}
	}
	if flags.residencyLeaseOwner == "" || flags.role == "" {
		return refuse("residency lease requires its gateway-observed owner and resource role")
	}
	registry := &residency.LeaseRegistry{Path: residency.StorePath(h.GetEnv), Now: h.Now}
	lease, ok, err := registry.Get(flags.residencyLeaseID)
	if err != nil || !ok {
		return refuse("residency lease is unavailable")
	}
	if lease.Owner != flags.residencyLeaseOwner || lease.Role != flags.role || lease.Model != resolution.Model || !strings.EqualFold(lease.Digest, flags.expectedDigest) {
		return refuse("residency lease does not match this owner, role, model and rights-admitted digest")
	}
	remaining := lease.ExpiresAt.Sub(h.now())
	if remaining <= 0 {
		return refuse("residency lease has expired")
	}
	seconds := int((remaining + time.Second - 1) / time.Second)
	if seconds > int(maxResidencyLeaseDwell/time.Second) {
		seconds = int(maxResidencyLeaseDwell / time.Second)
	}
	if seconds < 1 {
		seconds = 1
	}
	return seconds, nil
}

func requireLeaseJSONFlags(args []string) error {
	json, stdin := false, false
	for _, arg := range args {
		if arg == "--json" {
			json = true
		}
		if arg == "--input-stdin" {
			stdin = true
		}
	}
	if !json || !stdin {
		return errors.New("residency lease commands require --json and --input-stdin")
	}
	return nil
}

func (h *Handlers) writeLeaseResult(result residencyLeaseCommandResponse) error {
	return writeJSON(h.Stdout, result)
}

func leaseCommandResult(lease residency.Lease) residencyLeaseCommandResponse {
	return residencyLeaseCommandResponse{
		Status: "acquired", LeaseID: lease.ID, ResourceRole: lease.Role, Model: lease.Model,
		Digest: lease.Digest, ExpiresAtUnixMS: lease.ExpiresAt.UnixMilli(), DeclaredVRAMBytes: lease.DeclaredVRAMBytes,
		ResidentBeforeAcquire: lease.ResidentBeforeAcquire, MemoryObserved: lease.MemoryObserved,
		EnsureResidentMS: lease.EnsureResidentMS, ObservedVRAMBytes: lease.ObservedVRAMBytes,
	}
}
