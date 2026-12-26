package localmodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	llamaServerResource = "llama-cpp-server"
	llamaServerCommit   = "590edd47dfdcbc4e1e3a0bfcfcc36ca32e653d19"
	llamaModelSHA256    = "5528b06c41a92d0a2413e827ab08531be56b10f881606c6659361b5da507eeed"
)

type llamaModelResolution struct {
	Role               string `json:"role"`
	Model              string `json:"model"`
	Endpoint           string `json:"endpoint"`
	ArtifactSHA256     string `json:"artifact_sha256"`
	ArtifactBytes      int64  `json:"artifact_bytes"`
	RuntimeCommit      string `json:"runtime_commit"`
	RuntimeVersion     string `json:"runtime_version"`
	RuntimeSHA256      string `json:"runtime_sha256"`
	LicenseAffectsRank bool   `json:"license_affects_ranking"`
	Slots              int    `json:"slots"`
	ContextTokens      int    `json:"context_tokens"`
}

type llamaReservation struct {
	ID        string    `json:"id"`
	Role      string    `json:"role"`
	Model     string    `json:"model"`
	Requested int64     `json:"requested_bytes"`
	ExpiresAt time.Time `json:"expires_at"`
}

type llamaLease struct {
	ReservationID string    `json:"reservation_id"`
	ClaimID       string    `json:"claim_id"`
	Requested     int64     `json:"requested_bytes"`
	Admitted      int64     `json:"admitted_bytes"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type llamaIdentityReply struct {
	RuntimeIdentity RuntimeIdentity `json:"runtime_identity"`
}

func prepareLlamaCPP(ctx context.Context, role string, hooks Hooks) (receipt Receipt, returnErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	role = strings.TrimSpace(role)
	receipt = Receipt{Status: "preparing", Role: role, Runtime: "llama-cpp"}
	if role == "" {
		return failed(receipt, "validate", errors.New("--role is required"))
	}
	if hooks.CommitLlamaSelection == nil {
		return failed(receipt, "select", errors.New("OpenCode llama.cpp provider projection is unavailable"))
	}
	if hooks.Runner == nil {
		hooks.Runner = execRunner{}
	}
	if hooks.Progress == nil {
		hooks.Progress = ioDiscard{}
	}
	run := func(stage, name string, args ...string) ([]byte, error) {
		receipt.Stage = stage
		fmt.Fprintf(hooks.Progress, "[%s] running %s\n", stage, name)
		return hooks.Runner.Run(ctx, name, args, nil)
	}
	resolvedBytes, err := run("resolve", "resource-llama-cpp-server", "models", "resolve", "--role", role, "--json")
	if err != nil {
		return failed(receipt, "resolve", err)
	}
	var resolved llamaModelResolution
	if err := json.Unmarshal(resolvedBytes, &resolved); err != nil {
		return failed(receipt, "resolve", fmt.Errorf("decode managed llama.cpp model resolution: %w", err))
	}
	if resolved.Role != role || resolved.Model == "" || resolved.Endpoint == "" || resolved.ArtifactSHA256 != llamaModelSHA256 || resolved.ArtifactBytes <= 0 || resolved.RuntimeCommit != llamaServerCommit || resolved.RuntimeVersion == "" || len(resolved.RuntimeSHA256) != 64 || resolved.Slots != 1 || resolved.ContextTokens != 4096 || resolved.LicenseAffectsRank {
		return failed(receipt, "resolve", errors.New("managed llama.cpp returned incomplete, mismatched or license-ranked model identity"))
	}
	receipt.Model = resolved.Model
	reservationBytes, err := run("capacity-reserve", "resource-llama-cpp-server", "capacity", "reserve-model", "--role", role, "--ttl-seconds", strconv.Itoa(reservationTTLSeconds(ctx)), "--json")
	if err != nil {
		return failed(receipt, "capacity-reserve", err)
	}
	var reservation llamaReservation
	if err := json.Unmarshal(reservationBytes, &reservation); err != nil {
		return failed(receipt, "capacity-reserve", fmt.Errorf("decode llama.cpp model reservation: %w", err))
	}
	receipt.ReservationID, receipt.ReservationExpiresAt, receipt.RequestedBytes = reservation.ID, reservation.ExpiresAt.UTC().Format(time.RFC3339Nano), reservation.Requested
	reservationSettled := false
	defer func() {
		if reservationSettled {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_, cleanupErr := hooks.Runner.Run(cleanupCtx, "resource-llama-cpp-server", []string{"capacity", "release-model-reservation", "--id", reservation.ID, "--json"}, nil)
		if cleanupErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("release llama.cpp model reservation %s: %w", reservation.ID, cleanupErr))
			receipt.Status, receipt.Error = "failed", returnErr.Error()
		}
	}()
	if reservation.ID == "" || reservation.Role != role || reservation.Model != resolved.Model || reservation.Requested < resolved.ArtifactBytes || !leaseIsFresh(reservation.ExpiresAt.UTC().Format(time.RFC3339Nano), time.Now(), deadline(ctx).Add(30*time.Second)) {
		return failed(receipt, "capacity-reserve", errors.New("llama.cpp returned an incomplete or stale model capacity reservation"))
	}
	leaseBytes, err := run("capacity-admission", "resource-llama-cpp-server", "capacity", "confirm-model-reservation", "--id", reservation.ID, "--json")
	if err != nil {
		return failed(receipt, "capacity-admission", err)
	}
	var lease llamaLease
	if err := json.Unmarshal(leaseBytes, &lease); err != nil {
		return failed(receipt, "capacity-admission", fmt.Errorf("decode confirmed llama.cpp capacity lease: %w", err))
	}
	receipt.CapacityClaimID, receipt.CapacityLeaseExpiresAt, receipt.AdmissionBytes = lease.ClaimID, lease.ExpiresAt.UTC().Format(time.RFC3339Nano), lease.Admitted
	if lease.ReservationID != reservation.ID || lease.ClaimID == "" || lease.Requested < resolved.ArtifactBytes || lease.Admitted < lease.Requested || !lease.ExpiresAt.After(time.Now()) {
		return failed(receipt, "capacity-admission", errors.New("llama.cpp capacity lease is incomplete, insufficient or expired"))
	}
	if _, err := run("runtime-start", "vrooli", "resource", "start", llamaServerResource, "--no-reclaim", "--capacity-claim-id", lease.ClaimID, "--capacity-claim-min-bytes", strconv.FormatInt(lease.Admitted, 10)); err != nil {
		return failed(receipt, "runtime-start", fmt.Errorf("start managed llama.cpp under its admitted model-sized capacity claim: %w", err))
	}
	identityBytes, err := run("readiness-identity", "resource-llama-cpp-server", "runtime", "identity", "--json")
	if err != nil {
		return failed(receipt, "readiness-identity", err)
	}
	var identityReply llamaIdentityReply
	if err := json.Unmarshal(identityBytes, &identityReply); err != nil {
		return failed(receipt, "readiness-identity", fmt.Errorf("decode llama.cpp runtime identity: %w", err))
	}
	identity := identityReply.RuntimeIdentity
	want := RuntimeIdentityExpectation{RuntimeID: llamaServerResource, RuntimeCommit: resolved.RuntimeCommit, RuntimeSHA256: resolved.RuntimeSHA256, Model: resolved.Model, ArtifactSHA256: resolved.ArtifactSHA256, CapacityClaimID: lease.ClaimID, Endpoint: resolved.Endpoint, Slots: resolved.Slots, ContextTokens: resolved.ContextTokens}
	if err := identity.Validate(want); err != nil {
		return failed(receipt, "readiness-identity", err)
	}
	receipt.Identity = &identity
	probe, err := (LlamaProbe{Endpoint: identity.Endpoint, Model: identity.Model}).ProbeOpenAICompatibleLlama(ctx)
	if err != nil {
		return failed(receipt, "tool-probe", err)
	}
	if probe.ToolName == "" || probe.FollowupText == "" {
		return failed(receipt, "tool-probe", errors.New("llama.cpp structured tool probe returned incomplete evidence"))
	}
	toolReadiness, err := newToolReadinessReceipt("llama-cpp", probe.Model, receipt.Identity, []string{probe.ToolName}, probe.ToolArguments, true, "runtime-ready")
	if err != nil {
		return failed(receipt, "tool-probe", err)
	}
	identityBytes, err = run("readiness-identity-recheck", "resource-llama-cpp-server", "runtime", "identity", "--json")
	if err != nil {
		return failed(receipt, "readiness-identity-recheck", err)
	}
	if err := json.Unmarshal(identityBytes, &identityReply); err != nil {
		return failed(receipt, "readiness-identity-recheck", fmt.Errorf("decode llama.cpp runtime identity after tool probe: %w", err))
	}
	latest := identityReply.RuntimeIdentity
	if err := latest.Validate(want); err != nil {
		return failed(receipt, "readiness-identity-recheck", err)
	}
	same, compareErr := sameRuntimeIdentity(receipt.Identity, latest)
	if compareErr != nil || !same {
		if compareErr == nil {
			compareErr = errors.New("llama.cpp runtime identity changed during the tool-readiness probe")
		}
		return failed(receipt, "readiness-identity-recheck", compareErr)
	}
	receipt.Identity = &latest
	receipt.ToolReadiness = &toolReadiness
	if _, err := run("capacity-handoff", "resource-llama-cpp-server", "capacity", "release-model-reservation", "--id", reservation.ID, "--json"); err != nil {
		return failed(receipt, "capacity-handoff", err)
	}
	reservationSettled = true
	receipt.Stage = "select"
	fmt.Fprintln(hooks.Progress, "[select] projecting and selecting the prepared managed llama.cpp model")
	if err := hooks.CommitLlamaSelection(ctx, resolved.Model, strings.TrimRight(identity.Endpoint, "/")+"/v1", resolved.ContextTokens); err != nil {
		return failed(receipt, "select", err)
	}
	receipt.Status, receipt.Stage, receipt.SelectedModel = "ready", "ready", "llama-cpp/"+resolved.Model
	return receipt, nil
}

// ioDiscard keeps the runtime progress contract non-nil without leaking model
// output through the managed selection receipt.
type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }
