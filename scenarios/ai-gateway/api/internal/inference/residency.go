package inference

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ai-gateway/internal/providers"
	"ai-gateway/internal/rolecatalog"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
)

type gatewayResidencyLease struct {
	Owner, ResourceRole, Model, Digest string
	ExpiresAt                          time.Time
	Adapter                            providers.Adapter
	DeclaredVRAMBytes                  int64
	ResidentBeforeAcquire              bool
	MemoryObserved                     bool
	EnsureResidentMS                   int64
	ObservedVRAMBytes                  int64
	Released                           bool
}

// AcquireResidencyLease resolves a declared local decision candidate and asks
// its owner to acquire the lease. The owner validates digest and VRAM against
// its live policy before any model load.
func (r *ResourceRepository) AcquireResidencyLease(ctx context.Context, owner, resourceRole string, maxDwell, queueTimeout time.Duration) *inferencev1.AcquireLeaseResponse {
	response := &inferencev1.AcquireLeaseResponse{ResourceRole: strings.TrimSpace(resourceRole), Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_REFUSED}
	owner, resourceRole = strings.TrimSpace(owner), strings.TrimSpace(resourceRole)
	if r == nil || owner == "" || resourceRole == "" || maxDwell <= 0 || queueTimeout <= 0 {
		response.Reason = "invalid_request"
		return response
	}
	var selected *rolecatalog.Candidate
	for _, role := range r.catalog.Roles {
		if !role.IsDecision() {
			continue
		}
		for index := range role.Candidates {
			candidate := &role.Candidates[index]
			if candidate.ResourceRole == resourceRole && strings.EqualFold(candidate.Provider, providers.ProviderOllaya) {
				selected = candidate
				break
			}
		}
		if selected != nil {
			break
		}
	}
	if selected == nil {
		response.Reason = "role_not_declared_as_local_decision_candidate"
		return response
	}
	adapter, ok := r.adapters[strings.ToLower(strings.TrimSpace(selected.Provider))]
	if !ok {
		response.Reason = "local_decision_owner_unavailable"
		return response
	}
	resolved, err := adapter.ResolveRole(ctx, resourceRole)
	if err != nil {
		response.Reason = "role_resolution_failed: " + err.Error()
		return response
	}
	if resolved.Locality != "local" || resolved.Placement == nil || resolved.Placement.VRAMBytes <= 0 || resolved.RuntimeIdentity == nil || strings.TrimSpace(resolved.RuntimeIdentity.Digest) == "" {
		response.Reason = "owner_policy_lacks_local_digest_or_vram_declaration"
		return response
	}
	lease, err := adapter.AcquireResidencyLease(ctx, owner, resourceRole, maxDwell, queueTimeout)
	if err != nil {
		response.Reason = lease.Reason
		if response.Reason == "" {
			response.Reason = err.Error()
		}
		return response
	}
	if lease.ResourceRole != resourceRole || lease.Model != resolved.Model || !strings.EqualFold(lease.Digest, resolved.RuntimeIdentity.Digest) || lease.DeclaredVRAMBytes != resolved.Placement.VRAMBytes {
		_ = adapter.ReleaseResidencyLease(ctx, owner, lease.LeaseID)
		response.Reason = "owner_lease_identity_does_not_match_resolved_policy"
		return response
	}
	if strings.TrimSpace(lease.LeaseID) == "" || lease.ExpiresAtUnixMS <= time.Now().UnixMilli() {
		response.Reason = "owner_returned_invalid_lease"
		return response
	}
	record := gatewayResidencyLease{Owner: owner, ResourceRole: resourceRole, Model: lease.Model, Digest: lease.Digest, ExpiresAt: time.UnixMilli(lease.ExpiresAtUnixMS), Adapter: adapter, DeclaredVRAMBytes: lease.DeclaredVRAMBytes, ResidentBeforeAcquire: lease.ResidentBeforeAcquire, MemoryObserved: lease.MemoryObserved, EnsureResidentMS: lease.EnsureResidentMS, ObservedVRAMBytes: lease.ObservedVRAMBytes}
	r.leaseMu.Lock()
	r.leases[lease.LeaseID] = record
	r.leaseMu.Unlock()
	response.Status = inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED
	response.LeaseId, response.Model, response.Digest = lease.LeaseID, lease.Model, lease.Digest
	response.ExpiresAtUnixMs, response.DeclaredVramBytes = lease.ExpiresAtUnixMS, lease.DeclaredVRAMBytes
	response.ResidentBeforeAcquire = lease.ResidentBeforeAcquire
	response.ResidencyMemoryObserved = lease.MemoryObserved
	response.EnsureResidentMs = lease.EnsureResidentMS
	response.ObservedVramBytes = lease.ObservedVRAMBytes
	return response
}

func (r *ResourceRepository) RenewResidencyLease(ctx context.Context, owner, leaseID string, maxDwell time.Duration) *inferencev1.RenewLeaseResponse {
	response := &inferencev1.RenewLeaseResponse{LeaseId: leaseID, Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_REFUSED}
	lease, ok := r.leaseOwnedBy(leaseID, owner)
	if !ok || lease.Released || !time.Now().Before(lease.ExpiresAt) {
		response.Reason = "lease_not_owned_or_expired"
		return response
	}
	renewed, err := lease.Adapter.RenewResidencyLease(ctx, owner, leaseID, maxDwell)
	if err != nil {
		response.Reason = renewed.Reason
		if response.Reason == "" {
			response.Reason = err.Error()
		}
		return response
	}
	if renewed.ResourceRole != lease.ResourceRole || renewed.Model != lease.Model || !strings.EqualFold(renewed.Digest, lease.Digest) || renewed.ExpiresAtUnixMS <= time.Now().UnixMilli() {
		response.Reason = "owner_renewal_identity_mismatch"
		return response
	}
	lease.ExpiresAt = time.UnixMilli(renewed.ExpiresAtUnixMS)
	r.leaseMu.Lock()
	r.leases[leaseID] = lease
	r.leaseMu.Unlock()
	response.Status, response.ResourceRole, response.ExpiresAtUnixMs = inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED, lease.ResourceRole, renewed.ExpiresAtUnixMS
	return response
}

func (r *ResourceRepository) ReleaseResidencyLease(ctx context.Context, owner, leaseID string) *inferencev1.ReleaseLeaseResponse {
	lease, ok := r.leaseOwnedBy(leaseID, owner)
	if !ok {
		return &inferencev1.ReleaseLeaseResponse{Released: false}
	}
	if err := lease.Adapter.ReleaseResidencyLease(ctx, owner, leaseID); err != nil {
		return &inferencev1.ReleaseLeaseResponse{Released: false}
	}
	r.leaseMu.Lock()
	lease.Released = true
	r.leases[leaseID] = lease
	r.leaseMu.Unlock()
	return &inferencev1.ReleaseLeaseResponse{Released: true}
}

func (r *ResourceRepository) leaseOwnedBy(id, owner string) (gatewayResidencyLease, bool) {
	if r == nil {
		return gatewayResidencyLease{}, false
	}
	r.leaseMu.Lock()
	defer r.leaseMu.Unlock()
	lease, ok := r.leases[strings.TrimSpace(id)]
	return lease, ok && lease.Owner == strings.TrimSpace(owner)
}

func (r *ResourceRepository) validateDecisionLease(owner string, request DecisionRequest, resourceRole, model, digest string) error {
	id := strings.TrimSpace(request.ResidencyLeaseID)
	if id == "" {
		return nil
	}
	lease, ok := r.leaseOwnedBy(id, owner)
	if !ok || lease.Released || !time.Now().Before(lease.ExpiresAt) {
		return fmt.Errorf("residency lease is not active for this caller")
	}
	if strings.TrimSpace(request.PinResourceRole) == "" || lease.ResourceRole != strings.TrimSpace(request.PinResourceRole) || lease.ResourceRole != strings.TrimSpace(resourceRole) || lease.Model != strings.TrimSpace(model) || !strings.EqualFold(lease.Digest, strings.TrimSpace(digest)) {
		return fmt.Errorf("residency lease does not match the pinned local candidate")
	}
	return nil
}
