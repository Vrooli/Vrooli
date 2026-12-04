package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ResidencyLease is the resource owner's attestation of an active local model
// residency lease. Model identity and VRAM are returned by owner policy, never
// accepted from a Gateway caller.
type ResidencyLease struct {
	Status                string `json:"status"`
	Reason                string `json:"reason"`
	LeaseID               string `json:"lease_id"`
	ResourceRole          string `json:"resource_role"`
	Model                 string `json:"model"`
	Digest                string `json:"digest"`
	ExpiresAtUnixMS       int64  `json:"expires_at_unix_ms"`
	DeclaredVRAMBytes     int64  `json:"declared_vram_bytes"`
	ResidentBeforeAcquire bool   `json:"resident_before_acquire"`
	MemoryObserved        bool   `json:"memory_observed"`
	EnsureResidentMS      int64  `json:"ensure_resident_ms"`
	ObservedVRAMBytes     int64  `json:"observed_vram_bytes"`
}

type residencyLeaseCommandRequest struct {
	Owner          string `json:"owner"`
	ResourceRole   string `json:"resource_role,omitempty"`
	LeaseID        string `json:"lease_id,omitempty"`
	MaxDwellMS     int64  `json:"max_dwell_ms,omitempty"`
	QueueTimeoutMS int64  `json:"queue_timeout_ms,omitempty"`
}

func (a Adapter) AcquireResidencyLease(ctx context.Context, owner, resourceRole string, maxDwell, queueTimeout time.Duration) (ResidencyLease, error) {
	request := residencyLeaseCommandRequest{Owner: owner, ResourceRole: resourceRole, MaxDwellMS: maxDwell.Milliseconds(), QueueTimeoutMS: queueTimeout.Milliseconds()}
	return a.callResidencyLease(ctx, "lease-acquire", request, maxDwell+queueTimeout+30*time.Second)
}

func (a Adapter) RenewResidencyLease(ctx context.Context, owner, leaseID string, maxDwell time.Duration) (ResidencyLease, error) {
	request := residencyLeaseCommandRequest{Owner: owner, LeaseID: leaseID, MaxDwellMS: maxDwell.Milliseconds()}
	return a.callResidencyLease(ctx, "lease-renew", request, 30*time.Second)
}

func (a Adapter) ReleaseResidencyLease(ctx context.Context, owner, leaseID string) error {
	request := residencyLeaseCommandRequest{Owner: owner, LeaseID: leaseID}
	response, err := a.callResidencyLease(ctx, "lease-release", request, 30*time.Second)
	if err != nil {
		return err
	}
	if response.Status != "released" {
		return fmt.Errorf("resource refused lease release: %s", response.Reason)
	}
	return nil
}

func (a Adapter) callResidencyLease(ctx context.Context, operation string, payload residencyLeaseCommandRequest, timeout time.Duration) (ResidencyLease, error) {
	if a.HTTP != nil || a.Door != nil || a.Provider != ProviderOllaya {
		return ResidencyLease{}, fmt.Errorf("provider %s does not own local residency leases", a.Provider)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ResidencyLease{}, err
	}
	result, err := a.runner().Run(ctx, Command{Name: a.CommandName, Args: []string{"gateway", operation, "--input-stdin", "--json"}, Stdin: string(raw), Timeout: timeout})
	if err != nil {
		return ResidencyLease{}, mapCommandError(a.Provider, err)
	}
	var response ResidencyLease
	if err := json.Unmarshal([]byte(result.Stdout), &response); err != nil {
		return ResidencyLease{}, fmt.Errorf("decode %s lease response: %w", operation, err)
	}
	if response.Status == "refused" {
		return response, fmt.Errorf("resource refused residency lease: %s", response.Reason)
	}
	if operation != "lease-release" && response.Status != "acquired" {
		return response, fmt.Errorf("resource returned invalid residency lease status %q", response.Status)
	}
	if operation == "lease-release" && response.Status != "released" {
		return response, fmt.Errorf("resource returned invalid release status %q", response.Status)
	}
	return response, nil
}

func normalizeResidencyOwner(owner string) string { return strings.TrimSpace(owner) }
