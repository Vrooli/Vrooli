// Package credentialescrow owns the control-plane provider for encrypted

// credential-store escrow and recovery. Consumers use the generic
// operatorcapability contract; they do not import this package to render an
// action.
package credentialescrow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/credentialinventory"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/securestore"
	kopiaregistry "github.com/vrooli/vrooli/packages/kopiaregistry-go"
)

const (
	providerReady         = "ready"
	escrowFreshnessWindow = 30 * 24 * time.Hour
)

const (
	CapabilityID      = "credential-escrow"
	StoreCapabilityID = "credential-store-access"
	ProviderID        = "vrooli.control-plane.credential-escrow"
	Owner             = "vrooli.control-plane"
)

type Provider struct {
	root string
	home string
	now  func() time.Time

	discoverStorage  func(hostinventory.StoragePolicy) ([]hostinventory.StorageCandidate, error)
	describeStore    func() (securestore.StoreStatus, error)
	readCopyConfig   func(string) (securestore.CopyConfig, error)
	readReceipt      func(string) (credentialauthority.RecoveryReceipt, bool, error)
	loadRepositories func() ([]kopiaregistry.Entry, error)
}

func NewProvider(root, home string) *Provider {
	return &Provider{
		root:            strings.TrimSpace(root),
		home:            strings.TrimSpace(home),
		now:             time.Now,
		discoverStorage: hostinventory.DiscoverStorageCandidates,
		describeStore:   securestore.DescribeStore,
		readCopyConfig:  securestore.ReadCopyConfig,
		readReceipt:     credentialauthority.ReadRecoveryReceipt,
		loadRepositories: func() ([]kopiaregistry.Entry, error) {
			return kopiaregistry.New(kopiaregistry.RegistryPath()).Load()
		},
	}
}

// NewProviders returns store access and escrow as separate capabilities. Store
// access may be resolved before an escrow sink exists; separate descriptors
// keep each action's typed input contract valid for its current state.
func NewProviders(root, home string) []operatorcapability.Provider {
	provider := NewProvider(root, home)
	return []operatorcapability.Provider{newStoreProvider(provider), startOverProvider{parent: provider}, provider}
}

func (p *Provider) Descriptor() operatorcapability.Descriptor {
	return operatorcapability.Descriptor{
		Version: operatorcapability.ContractVersion, ID: CapabilityID, Owner: Owner,
		Scope: "host credential protection", Purpose: "protect operator credentials with a verified recovery copy",
		Sensitivity: operatorcapability.SensitivitySecret, Disposition: operatorcapability.DispositionConfigurable,
		Provenance:  operatorcapability.PermissionProvenance{Requester: "onboarding operator", Scope: "this host and the selected escrow destination", GrantSource: "reviewed capability apply with explicit confirmation", RevocationLimit: "revocation stops future escrow work; existing artifacts remain until the credential owner removes them"},
		Lifecycle:   operatorcapability.Lifecycle{Preview: true, Apply: true, Verify: true, Revoke: true, Recover: true, Recovery: "retry after correcting the destination or credential-store condition"},
		Title:       "Protect credentials with verified escrow",
		Description: "Select an approved escrow sink, create a verified encrypted root copy and recovery bundle, and keep their evidence fresh.",
		Risk:        "A destination is never adopted automatically; an unverified or same-device destination is not reported as protection.",
		Inputs: []operatorcapability.InputDescriptor{
			{ID: "sink", Kind: operatorcapability.KindPath, Label: "Escrow destination", Description: "Choose a validated local, removable, or object-store destination. The provider revalidates it immediately before any write.", Required: true, Validation: "approved candidate identity or absolute path"},
			{ID: "recovery_passphrase", Kind: operatorcapability.KindSecret, Label: "Recovery-bundle passphrase", Description: "Enter the passphrase that will protect the recovery bundle. It is used in memory only and is never returned or persisted.", Required: true, Validation: "non-empty; keep separately from the bundle"},
			{ID: "object_store_credential_identity", Kind: operatorcapability.KindPath, Label: "Object-store credential identity", Description: "Reference the existing credential identity holding the object-store access material; enter an identity, never a secret value.", Required: false},
			{ID: "object_store_region", Kind: operatorcapability.KindPath, Label: "Object-store region", Description: "Region used to sign the S3-compatible request.", Required: false},
			{ID: "object_store_endpoint", Kind: operatorcapability.KindPath, Label: "Object-store endpoint", Description: "Optional S3-compatible endpoint URL.", Required: false},
			{ID: "object_store_access_key_field", Kind: operatorcapability.KindPath, Label: "Object-store access-key field", Description: "Credential field containing the access key.", Required: false, Default: "s3-access-key-id"},
			{ID: "object_store_secret_key_field", Kind: operatorcapability.KindPath, Label: "Object-store secret-key field", Description: "Credential field containing the secret key.", Required: false, Default: "s3-secret-access-key"},
			{ID: "object_store_session_field", Kind: operatorcapability.KindPath, Label: "Object-store session-token field", Description: "Optional credential field containing a session token.", Required: false, Default: "s3-session-token"},
			{ID: "confirm", Kind: operatorcapability.KindConfirmation, Label: "Confirm escrow mutations", Description: "Confirm the reviewed root-copy, recovery-bundle, receipt, and schedule mutations.", Required: true},
		},
		Policy: operatorcapability.Policy{
			RequiresConfirmation: true,
			Idempotent:           true,
			Retryable:            true,
			Remediation:          "Select a policy-approved destination, review the preview, and retry a failed verification after correcting the reported condition.",
		},
		Evidence: operatorcapability.EvidenceContract{
			Kinds:          []string{"encrypted-root-copy", "recovery-bundle", "schedule"},
			Stages:         []operatorcapability.VerificationStage{operatorcapability.VerificationStorage, operatorcapability.VerificationOperation, operatorcapability.VerificationRecovery},
			RequiredFields: []string{"artifact_identity", "source_generation", "checksum", "coverage", "observed_at", "verified"},
			SecretFree:     true,
			Freshness:      "receipt age and source generation must be current",
		},
		Remediation: "Choose an approved sink and provide the recovery passphrase in onboarding; no secret is stored in setup state.",
	}
}

type storeProvider struct{ parent *Provider }

func newStoreProvider(parent *Provider) operatorcapability.Provider {
	return &storeProvider{parent: parent}
}

func (p *storeProvider) Descriptor() operatorcapability.Descriptor {
	return operatorcapability.Descriptor{
		Version: operatorcapability.ContractVersion, ID: StoreCapabilityID, Owner: Owner,
		Scope: "host credential store", Purpose: "make the credential store available to the control plane",
		Sensitivity: operatorcapability.SensitivitySecret, Disposition: operatorcapability.DispositionConfigurable,
		Provenance:  operatorcapability.PermissionProvenance{Requester: "onboarding operator", Scope: "this host credential store", GrantSource: "reviewed capability apply with explicit confirmation", RevocationLimit: "locking or rotating the store passphrase is owned by the credential authority"},
		Lifecycle:   operatorcapability.Lifecycle{Preview: true, Apply: true, Verify: true, Revoke: true, Recover: true, Recovery: "retry after correcting the passphrase or backend session"},
		Title:       "Make the credential store available",
		Description: "Initialize or unlock the selected credential backend using an operator-supplied passphrase.",
		Inputs: []operatorcapability.InputDescriptor{
			// Typing it is the yes: nothing else is asked.
			{ID: "passphrase", Kind: operatorcapability.KindSecret, Label: "Open your saved keys", Description: "Enter the passphrase you chose for this computer's keys. It is used once and never shown or saved.", Required: true, Validation: "non-empty"},
		},
		Policy:      operatorcapability.Policy{Idempotent: true, Retryable: true, Remediation: "Correct the passphrase or backend session and retry."},
		Evidence:    operatorcapability.EvidenceContract{Kinds: []string{"credential-store-access"}, Stages: []operatorcapability.VerificationStage{operatorcapability.VerificationStorage}, RequiredFields: []string{"artifact_identity", "target_id", "operation", "status", "stage", "observed_at", "expires_at", "verified"}, SecretFree: true, Freshness: "credential-store availability must be current"},
		Remediation: "Type the passphrase you chose for this computer's keys.",
	}
}

func (p *storeProvider) Discover(ctx context.Context) (operatorcapability.Status, error) {
	_ = ctx
	status := operatorcapability.Status{Descriptor: p.Descriptor(), State: operatorcapability.StateDiscovered, UpdatedAt: p.parent.now().UTC()}
	description, err := p.parent.describeStore()
	if err != nil {
		status.State = operatorcapability.StateDegraded
		status.Remediation = fmt.Sprintf("credential store diagnosis is unavailable: %v", err)
		return status, nil
	}
	if description.OutOfReach {
		status.State = operatorcapability.StateDegraded
		status.Remediation = outOfReachWords
		return status, nil
	}
	if !description.Initialized || !description.Unlocked {
		status.State = operatorcapability.StateNeedsInput
		status.MissingInputs = []string{"passphrase"}
		status.Remediation = status.Descriptor.Remediation
		return status, nil
	}
	status.State = operatorcapability.StateReady
	status.Remediation = "credential store is available to the control plane"
	return status, nil
}

func (p *storeProvider) Preview(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Preview, error) {
	_ = ctx
	if _, ok := inputs.Text("passphrase"); !ok {
		return operatorcapability.Preview{}, fmt.Errorf("credential-store passphrase is required")
	}
	return operatorcapability.Preview{
		CapabilityID: StoreCapabilityID,
		PlanID:       StoreCapabilityID,
		State:        operatorcapability.StateReadyToPreview,
		Mutations:    []operatorcapability.Mutation{{ID: "credential-store-access", Summary: "initialize or unlock the credential store", Reversible: true}},
		Remediation:  "Review and confirm the credential-store access operation.",
	}, nil
}

// unlockStore and keepOpen are variables for tests.
var (
	unlockStore = securestore.UnlockStore
	keepOpen    = securestore.KeepOpen
	hasOwnKey   = securestore.HasOwnKey
)

//nolint:gocyclo // escrow application coordinates provider, schedule, copy, and evidence state transitions.
func (p *storeProvider) Apply(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Result, error) {
	_ = ctx
	passphrase, ok := inputs.Text("passphrase")
	if !ok || strings.TrimSpace(passphrase) == "" {
		return operatorcapability.Result{CapabilityID: StoreCapabilityID, State: operatorcapability.StateNeedsInput, Outcome: "missing_passphrase", Retryable: true, ErrorCode: "missing_passphrase", Remediation: "provide the credential-store passphrase"}, nil
	}
	description, err := p.parent.describeStore()
	if err != nil {
		return operatorcapability.Result{CapabilityID: StoreCapabilityID, State: operatorcapability.StateRetryableFailure, Outcome: "diagnosis_failed", Retryable: true, ErrorCode: "diagnosis_failed", Remediation: err.Error()}, nil
	}
	if description.Initialized {
		_, err = unlockStore(passphrase)
	} else {
		_, err = securestore.InitializeStore(passphrase)
	}
	if errors.Is(err, securestore.ErrWrongPassphrase) {
		return operatorcapability.Result{CapabilityID: StoreCapabilityID, State: operatorcapability.StateNeedsInput, Outcome: "wrong_passphrase", Retryable: true, ErrorCode: "wrong_passphrase", Remediation: "That didn't open your saved keys."}, nil
	}
	if err != nil {
		return operatorcapability.Result{CapabilityID: StoreCapabilityID, State: operatorcapability.StateRetryableFailure, Outcome: "store_access_failed", Retryable: true, ErrorCode: "store_access_failed", Remediation: "Your saved keys can't be reached right now. Try again in a while."}, nil
	}

	// Whether this passphrase is ever asked for again is decided here, where the
	// store is open and the passphrase at hand.
	kept, err := keepOpen(passphrase)
	if err != nil || kept == securestore.KeptForThisProgram {
		return operatorcapability.Result{CapabilityID: StoreCapabilityID, State: operatorcapability.StateRetryableFailure, Outcome: "store_not_kept_open", Retryable: true, ErrorCode: "store_not_kept_open", Remediation: "Your passphrase is right, but this computer can't keep your saved keys open. Your apps still can't use them."}, nil
	}
	outcome, remediation := "credential_store_ready", "Your saved keys are open. After a restart this computer asks for your passphrase again."
	if kept == securestore.KeptByThisComputer {
		outcome = "credential_store_ready_unattended"
		remediation = "This computer now opens your saved keys by itself, also after a restart. Your passphrase still works."
		if own, err := hasOwnKey(); err == nil && own {
			remediation += " Whoever has this computer's whole disk could open them too. To undo this, run: vrooli credentials store passphrase-only"
		}
	}
	return operatorcapability.Result{
		CapabilityID: StoreCapabilityID, State: operatorcapability.StateReady, Outcome: outcome, Retryable: true,
		Remediation: remediation,
		Evidence:    []operatorcapability.EvidenceReference{{Stage: operatorcapability.VerificationStorage, Kind: "credential-store-access", ArtifactIdentity: "encrypted-credential-store", ObservedAt: time.Now().UTC(), Verified: true}},
	}, nil
}

// Verify performs a fresh owner-side availability check. A configured store
// is not treated as exercised until the authority reports that it is both
// initialized and unlocked for the requested target context.
func (p *storeProvider) Verify(ctx context.Context, request operatorcapability.VerificationRequest) ([]operatorcapability.EvidenceReference, error) {
	_ = ctx
	description, err := p.parent.describeStore()
	if err != nil {
		return nil, &operatorcapability.VerificationError{Code: "credential_store_unavailable", Retryable: true, NextAction: "retry-credential-store-verification", Cause: err}
	}
	if !description.Initialized || !description.Unlocked {
		return nil, &operatorcapability.VerificationError{Code: "credential_store_locked", Retryable: false, NextAction: "unlock-credential-store", Cause: errors.New("credential store is not initialized and unlocked")}
	}
	now := p.parent.now().UTC()
	receipt := operatorcapability.EvidenceReference{
		SchemaVersion:    operatorcapability.EvidenceSchemaVersion,
		CapabilityID:     request.CapabilityID,
		Stage:            operatorcapability.VerificationStorage,
		Kind:             "credential-store-access",
		ArtifactIdentity: "encrypted-credential-store",
		TargetID:         request.TargetID,
		Environment:      request.Environment,
		AccountIdentity:  request.AccountIdentity,
		Operation:        request.Operation,
		Status:           "available",
		ObservedAt:       now,
		ExpiresAt:        now.Add(5 * time.Minute),
		EffectClass:      operatorcapability.EvidenceEffectReadOnly,
		Verified:         true,
	}
	if request.CredentialRef != nil {
		ref := *request.CredentialRef
		receipt.CredentialRef = &ref
	}
	return []operatorcapability.EvidenceReference{receipt}, nil
}

//nolint:gocyclo // escrow discovery reports provider, schedule, storage, and evidence capability states.
func (p *Provider) Discover(ctx context.Context) (operatorcapability.Status, error) {
	_ = ctx
	if p == nil {
		return operatorcapability.Status{}, fmt.Errorf("credential escrow provider is nil")
	}
	descriptor := p.Descriptor()
	protectedRoots := []string{p.home}
	store, storeErr := p.describeStore()
	if storeErr == nil && strings.TrimSpace(store.Path) != "" {
		protectedRoots = append(protectedRoots, filepath.Dir(store.Path))
	}
	repositoryRoots, repositoriesErr := p.repositoryRoots()
	if repositoriesErr != nil {
		return operatorcapability.Status{}, repositoriesErr
	}
	candidates, err := p.discoverStorage(hostinventory.StoragePolicy{
		ProtectedRoots:            protectedRoots,
		RepositoryRoots:           repositoryRoots,
		RequirePhysicalSeparation: true,
	})
	if err != nil {
		return operatorcapability.Status{}, err
	}
	capabilityCandidates := make([]operatorcapability.Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		metadata := map[string]string{}
		if candidate.Filesystem != "" {
			metadata["filesystem"] = candidate.Filesystem
		}
		capabilityCandidates = append(capabilityCandidates, operatorcapability.Candidate{
			ID: candidate.ID, Kind: candidate.Kind, Label: candidate.Location, Location: candidate.Location,
			StableIdentity: candidate.StableIdentity, DeviceIdentity: candidate.DeviceIdentity,
			Writable: candidate.Writable, PhysicallyIndependent: candidate.PhysicalIndependence,
			Status: candidate.Status, Risk: candidate.Risk, Remediation: candidate.Remediation, Metadata: metadata,
		})
	}
	sort.Slice(capabilityCandidates, func(i, j int) bool { return capabilityCandidates[i].Location < capabilityCandidates[j].Location })
	descriptor.Inputs[0].Candidates = append([]operatorcapability.Candidate(nil), capabilityCandidates...)

	status := operatorcapability.Status{Descriptor: descriptor, Candidates: capabilityCandidates, State: operatorcapability.StateDiscovered, UpdatedAt: p.now().UTC()}
	if storeErr != nil {
		status.State = operatorcapability.StateDegraded
		status.Remediation = fmt.Sprintf("credential store diagnosis is unavailable: %v", storeErr)
		return status, nil
	}
	if !store.Initialized {
		status.State = operatorcapability.StateDegraded
		status.Remediation = "initialize or unlock the encrypted credential store before exporting escrow artifacts"
		return status, nil
	}
	configPath := filepath.Join(p.home, "config", "credential-store-copy.json")
	copyConfig, configErr := p.readCopyConfig(configPath)
	if configErr != nil {
		status.State = operatorcapability.StateDegraded
		status.Remediation = fmt.Sprintf("read escrow configuration: %v", configErr)
		return status, nil
	}
	missing := []string{}
	if !copyConfig.Enabled || strings.TrimSpace(copyConfig.Sink) == "" {
		missing = append(missing, "sink")
	}
	receipt, found, receiptErr := p.readReceipt(filepath.Join(p.home, "state"))
	if receiptErr != nil {
		status.State = operatorcapability.StateDegraded
		status.Remediation = fmt.Sprintf("read recovery evidence: %v", receiptErr)
		return status, nil
	}
	if !found || len(receipt.Entries) == 0 {
		missing = append(missing, "recovery_passphrase")
	} else {
		inventory, inventoryErr := credentialinventory.Collect(p.root)
		if inventoryErr != nil {
			status.State = operatorcapability.StateDegraded
			status.Remediation = "credential coverage could not be revalidated; correct the authority or manifest discovery condition"
			return status, nil
		}
		if len(inventory.RequiredAbsent) > 0 {
			status.State = operatorcapability.StateDegraded
			status.Remediation = fmt.Sprintf("%d required credential value(s) are absent; provision them before claiming complete recovery coverage", len(inventory.RequiredAbsent))
			return status, nil
		}
		if !coversAll(receipt.Entries, inventory.Entries) {
			missing = append(missing, "recovery_passphrase")
		}
	}
	status.MissingInputs = missing
	if len(missing) > 0 {
		status.State = operatorcapability.StateNeedsInput
		status.Remediation = descriptor.Remediation
		return status, nil
	}
	ready, evidence, remediation := p.verifyEvidence(store, receipt, copyConfig)
	status.Evidence = evidence
	if !ready {
		status.State = operatorcapability.StateDegraded
		status.Remediation = remediation
		return status, nil
	}
	status.State = operatorcapability.StateReady
	status.Remediation = "verified escrow evidence exists; re-preview before a refresh or explicit retry"
	return status, nil
}

func (p *Provider) verifyEvidence(store securestore.StoreStatus, receipt credentialauthority.RecoveryReceipt, copyConfig securestore.CopyConfig) (bool, []operatorcapability.EvidenceReference, string) {
	copyStatus, copyFound := readCopyStatus(filepath.Join(p.home, "state", "credential-store-copy.json"))
	if !copyFound || copyStatus.Verification != securestore.CopyVerificationReadback || copyStatus.Generation == "" || copyStatus.Checksum == "" || copyStatus.VerifiedAt.IsZero() {
		return false, nil, "encrypted root-copy evidence is absent or was not verified by read-back"
	}
	now := time.Now().UTC()
	if p != nil && p.now != nil {
		now = p.now().UTC()
	}
	if !freshEvidence(copyStatus.VerifiedAt, now) || !freshEvidence(receipt.VerifiedAt, now) {
		return false, nil, fmt.Sprintf("recovery evidence is older than %s; refresh the escrow artifacts", escrowFreshnessWindow)
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(copyStatus.Path)), "s3://") {
		if _, err := os.Stat(copyStatus.Path); err != nil {
			return false, nil, "encrypted root-copy artifact is missing from its receipt location"
		}
	}
	if receipt.ArtifactIdentity == "" || receipt.SourceGeneration == "" || receipt.Checksum == "" || receipt.VerifiedAt.IsZero() || receipt.Verification != "decrypt-readback" {
		return false, nil, "recovery-bundle evidence is absent or was not decrypted and read back"
	}
	if store.Path != "" && receipt.SourceGeneration != "" {
		generation, err := securestore.StoreGeneration(store.Path)
		if err != nil || generation != receipt.SourceGeneration {
			return false, nil, "recovery evidence is stale for the current credential-store generation"
		}
	}
	inventory, err := credentialinventory.Collect(p.root)
	if err != nil {
		return false, nil, "credential coverage could not be revalidated"
	}
	if len(inventory.RequiredAbsent) > 0 || !coversAll(receipt.Entries, inventory.Entries) {
		return false, nil, "recovery evidence does not cover every configured credential"
	}
	if copyConfig.Enabled && copyStatus.ScheduleState != securestore.CopyScheduleReady {
		return false, escrowEvidence(copyStatus, receipt, false, copyStatus.Remediation), "artifacts are verified but the native refresh schedule is degraded"
	}
	return true, escrowEvidence(copyStatus, receipt, true, ""), ""
}

func escrowEvidence(copyStatus securestore.CopyStatus, receipt credentialauthority.RecoveryReceipt, scheduleVerified bool, scheduleRemediation string) []operatorcapability.EvidenceReference {
	coverage := recoveryCoverage(receipt.Entries)
	return []operatorcapability.EvidenceReference{
		{Stage: operatorcapability.VerificationStorage, Kind: "encrypted-root-copy", ArtifactIdentity: artifactIdentity(copyStatus.Path), SourceGeneration: copyStatus.Generation, Checksum: copyStatus.Checksum, Coverage: []string{"credential-store-root-copy"}, ObservedAt: copyStatus.VerifiedAt, Verified: true},
		{Stage: operatorcapability.VerificationRecovery, Kind: "recovery-bundle", ArtifactIdentity: receipt.ArtifactIdentity, SourceGeneration: receipt.SourceGeneration, Checksum: receipt.Checksum, Coverage: coverage, ObservedAt: receipt.VerifiedAt, Verified: true},
		{Stage: operatorcapability.VerificationOperation, Kind: "schedule", ArtifactIdentity: "native-schedule", SourceGeneration: copyStatus.Generation, Checksum: copyStatus.Checksum, Coverage: []string{"credential-store-refresh-schedule"}, ObservedAt: receipt.VerifiedAt, Verified: scheduleVerified, Remediation: scheduleRemediation},
	}
}

// Verify refreshes escrow evidence through the control-plane owner and binds
// it to the requested target, operation, and credential authority version.
func (p *Provider) Verify(ctx context.Context, request operatorcapability.VerificationRequest) ([]operatorcapability.EvidenceReference, error) {
	status, err := p.Discover(ctx)
	if err != nil {
		return nil, &operatorcapability.VerificationError{Code: "credential_escrow_unavailable", Retryable: true, NextAction: "retry-credential-escrow-verification", Cause: err}
	}
	if status.State != operatorcapability.StateReady {
		code := "credential_escrow_evidence_incomplete"
		nextAction := "complete-credential-escrow-evidence"
		retryable := false
		if strings.Contains(status.Remediation, "unavailable") || strings.Contains(status.Remediation, "could not be revalidated") {
			code = "credential_escrow_unavailable"
			nextAction = "retry-credential-escrow-verification"
			retryable = true
		}
		return nil, &operatorcapability.VerificationError{Code: code, Retryable: retryable, NextAction: nextAction, Cause: fmt.Errorf("credential escrow evidence is not ready: %s", status.Remediation)}
	}
	now := p.now().UTC()
	receipts := append([]operatorcapability.EvidenceReference(nil), status.Evidence...)
	for index := range receipts {
		receipt := &receipts[index]
		receipt.Stage = escrowEvidenceStage(receipt.Kind)
		receipt.SchemaVersion = operatorcapability.EvidenceSchemaVersion
		receipt.CapabilityID = request.CapabilityID
		receipt.TargetID = request.TargetID
		receipt.Environment = request.Environment
		receipt.AccountIdentity = request.AccountIdentity
		receipt.Operation = request.Operation
		receipt.Status = "exercised"
		receipt.EffectClass = operatorcapability.EvidenceEffectReadOnly
		receipt.ExpiresAt = receipt.ObservedAt.Add(escrowFreshnessWindow)
		if request.CredentialRef != nil {
			ref := *request.CredentialRef
			receipt.CredentialRef = &ref
		}
		if !receipt.FreshAt(now) {
			return nil, &operatorcapability.VerificationError{Code: "credential_escrow_evidence_stale", Retryable: false, NextAction: "refresh-credential-escrow-evidence", Cause: fmt.Errorf("credential escrow evidence receipt %q is not fresh", receipt.Kind)}
		}
	}
	return receipts, nil
}

func escrowEvidenceStage(kind string) operatorcapability.VerificationStage {
	switch kind {
	case "recovery-bundle":
		return operatorcapability.VerificationRecovery
	case "schedule":
		return operatorcapability.VerificationOperation
	default:
		return operatorcapability.VerificationStorage
	}
}

func freshEvidence(observedAt, now time.Time) bool {
	if observedAt.IsZero() || observedAt.After(now) {
		return false
	}
	return now.Sub(observedAt) <= escrowFreshnessWindow
}

func readCopyStatus(path string) (securestore.CopyStatus, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return securestore.CopyStatus{}, false
	}
	var status securestore.CopyStatus
	if err := json.Unmarshal(data, &status); err != nil {
		return securestore.CopyStatus{}, false
	}
	return status, true
}

func (p *Provider) Preview(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Preview, error) {
	_ = ctx
	sink, ok := inputs.Text("sink")
	if !ok || strings.TrimSpace(sink) == "" {
		return operatorcapability.Preview{}, fmt.Errorf("escrow destination is required")
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(sink)), "s3://") {
		return operatorcapability.Preview{
			CapabilityID: CapabilityID,
			PlanID:       operatorcapability.StableIdempotencyKey(CapabilityID, map[string]json.RawMessage{"sink": json.RawMessage(fmt.Sprintf("%q", sink))}),
			State:        operatorcapability.StateReadyToPreview,
			Candidates:   []operatorcapability.Candidate{{ID: sink, Kind: "s3-compatible", Label: sink, Location: sink, Status: "pending-validation", Risk: "object-store authority and repository containment are revalidated during apply"}},
			Mutations:    []operatorcapability.Mutation{{ID: "encrypted-root-copy", Summary: "write and read back the encrypted credential-store root object", Reversible: true}, {ID: "recovery-bundle", Summary: "write and verify the encrypted recovery bundle object", Reversible: true}, {ID: "evidence-and-schedule", Summary: "record metadata-only evidence and install the native refresh schedule", Reversible: true}},
			Remediation:  "Review the object-store reference, endpoint, and exact mutations before applying.",
			ExpiresAt:    p.now().UTC().Add(tuning.CredentialEscrowRetention()),
		}, nil
	}
	status, err := p.Discover(context.Background())
	if err != nil {
		return operatorcapability.Preview{}, err
	}
	selected := findCandidate(status.Candidates, sink)
	if selected == nil {
		return operatorcapability.Preview{}, fmt.Errorf("escrow destination %q is not a discovered candidate", sink)
	}
	if selected.Status != operatorcapability.CandidateStatusReady {
		return operatorcapability.Preview{}, fmt.Errorf("escrow destination is not ready: %s", selected.Remediation)
	}
	return operatorcapability.Preview{
		CapabilityID: CapabilityID,
		PlanID:       operatorcapability.StableIdempotencyKey(CapabilityID, map[string]json.RawMessage{"sink": json.RawMessage(fmt.Sprintf("%q", sink))}),
		State:        operatorcapability.StateReadyToPreview,
		Candidates:   []operatorcapability.Candidate{*selected},
		Mutations: []operatorcapability.Mutation{
			{ID: "encrypted-root-copy", Summary: "write and read back the encrypted credential-store root copy", Reversible: true},
			{ID: "recovery-bundle", Summary: "write and verify an encrypted recovery bundle", Reversible: true},
			{ID: "evidence-and-schedule", Summary: "record metadata-only evidence and install the native refresh schedule", Reversible: true},
		},
		Remediation: "Review the selected sink and confirm the exact mutations before applying.",
		ExpiresAt:   p.now().UTC().Add(tuning.CredentialEscrowRetention()),
	}, nil
}

func (p *Provider) Apply(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Result, error) {
	_ = ctx
	sink, ok := inputs.Text("sink")
	if !ok || strings.TrimSpace(sink) == "" {
		return escrowFailure("missing_sink", "select a validated escrow destination")
	}
	passphrase, ok := inputs.Text("recovery_passphrase")
	if !ok || strings.TrimSpace(passphrase) == "" {
		return escrowFailure("missing_recovery_passphrase", "provide the recovery-bundle passphrase through onboarding")
	}
	destination, failure := p.resolveEscrowDestination(inputs, sink)
	if failure != nil {
		return *failure, nil
	}
	store, err := p.describeStore()
	if err != nil || !store.Initialized {
		return escrowFailure("credential_store_unavailable", "initialize or unlock the credential store before applying escrow")
	}
	entries, err := credentialinventory.Collect(p.root)
	if err != nil {
		return escrowFailure("credential_inventory_unavailable", "credential coverage could not be established")
	}
	if len(entries.RequiredAbsent) > 0 {
		return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateDegraded, Outcome: "required_credentials_absent", Retryable: true, ErrorCode: "required_credentials_absent", Remediation: "provision every required credential before claiming complete recovery coverage"}, nil
	}
	if len(entries.Entries) == 0 {
		return escrowFailure("no_configured_credentials", "configure at least one declared credential before exporting recovery")
	}
	repositoryRoots, err := p.repositoryRoots()
	if err != nil {
		return escrowFailure("repository_inventory_unavailable", "backup repository roots could not be validated")
	}
	copyStatus, copyReceiptPath, failure := p.copyCredentialStore(destination, store, repositoryRoots)
	if failure != nil {
		return *failure, nil
	}

	bundle, bundlePath, failure := p.writeEscrowRecoveryBundle(destination, entries.Entries, passphrase)
	if failure != nil {
		return *failure, nil
	}
	return p.commitEscrowEvidence(inputs, destination, escrowArtifacts{copyStatus: copyStatus, copyReceiptPath: copyReceiptPath, bundle: bundle, bundlePath: bundlePath}, passphrase)
}

type escrowArtifacts struct {
	copyStatus      securestore.CopyStatus
	copyReceiptPath string
	bundle          []byte
	bundlePath      string
}

func (p *Provider) commitEscrowEvidence(inputs operatorcapability.InputSet, destination escrowDestination, artifacts escrowArtifacts, passphrase string) (operatorcapability.Result, error) {
	manifest, err := credentialauthority.InspectRecovery(artifacts.bundle, passphrase)
	if err != nil {
		return escrowFailure("recovery_verification_failed", "recovery bundle read-back verification failed")
	}
	bundleChecksum := sha256.Sum256(artifacts.bundle)
	scheduleConfigPath := filepath.Join(p.home, "config", "credential-store-copy.json")
	copyConfig := securestore.CopyConfig{Enabled: true, Sink: destination.sink, Interval: securestore.DefaultCopyInterval}
	if destination.isS3 {
		copyConfig.Sink = destination.sink
		copyConfig.ObjectStoreCredentialID = inputOrDefault(inputs, "object_store_credential_identity", "")
		copyConfig.ObjectStoreRegion = inputOrDefault(inputs, "object_store_region", "")
		copyConfig.ObjectStoreEndpoint = inputOrDefault(inputs, "object_store_endpoint", "")
		copyConfig.ObjectStoreAccessKeyField = inputOrDefault(inputs, "object_store_access_key_field", "s3-access-key-id")
		copyConfig.ObjectStoreSecretKeyField = inputOrDefault(inputs, "object_store_secret_key_field", "s3-secret-access-key")
		copyConfig.ObjectStoreSessionField = inputOrDefault(inputs, "object_store_session_field", "s3-session-token")
	}
	if err := securestore.WriteCopyConfig(scheduleConfigPath, copyConfig); err != nil {
		return escrowFailure("copy_configuration_failed", "verified artifacts exist but the refresh configuration was not committed")
	}
	executable, err := os.Executable()
	if err != nil {
		return escrowFailure("schedule_executable_failed", "the control-plane executable could not be resolved for scheduling")
	}
	schedule, scheduleErr := securestore.InstallCopySchedule(executable, copyConfig.Interval, true)
	artifacts.copyStatus.ScheduleState = schedule.State
	if schedule.Remediation != "" {
		artifacts.copyStatus.Remediation = schedule.Remediation
	}
	if err := securestore.WriteCopyReceipt(artifacts.copyReceiptPath, artifacts.copyStatus); err != nil {
		return escrowFailure("copy_evidence_failed", "the root copy exists but its metadata receipt could not be updated")
	}
	now := p.now().UTC()
	recoveryReceipt := credentialauthority.RecoveryReceipt{
		ArtifactIdentity: artifactIdentity(artifacts.bundlePath),
		SourceGeneration: artifacts.copyStatus.Generation,
		Checksum:         hex.EncodeToString(bundleChecksum[:]),
		VerifiedAt:       now,
		Verification:     "decrypt-readback",
		SinkIdentity:     artifacts.copyStatus.SinkIdentity,
		ScheduleState:    schedule.State,
		Remediation:      schedule.Remediation,
	}
	if err := credentialauthority.WriteRecoveryReceiptWithMetadata(filepath.Join(p.home, "state"), artifacts.bundlePath, manifest.Entries, recoveryReceipt, now); err != nil {
		return escrowFailure("recovery_evidence_failed", "the recovery bundle exists but its metadata receipt could not be written")
	}
	state := operatorcapability.StateReady
	outcome := "escrow_ready"
	remediation := "root copy and recovery bundle verified"
	if scheduleErr != nil || !schedule.Supported || schedule.State != providerReady {
		state = operatorcapability.StateDegraded
		outcome = "escrow_ready_schedule_degraded"
		remediation = schedule.Remediation
		if remediation == "" {
			remediation = "artifacts are verified; refresh manually until the native schedule is available"
		}
	}
	return operatorcapability.Result{
		CapabilityID: CapabilityID, State: state, Outcome: outcome, Retryable: true, Remediation: remediation,
		Mutations:   []operatorcapability.Mutation{{ID: "encrypted-root-copy", Summary: "verified encrypted credential-store root copy", Reversible: true}, {ID: "recovery-bundle", Summary: fmt.Sprintf("verified recovery bundle covering %d entries", len(manifest.Entries)), Reversible: true}, {ID: "schedule", Summary: "recorded native schedule state", Reversible: true}},
		Evidence:    []operatorcapability.EvidenceReference{{Kind: "encrypted-root-copy", ArtifactIdentity: artifactIdentity(artifacts.copyStatus.Path), SourceGeneration: artifacts.copyStatus.Generation, Checksum: artifacts.copyStatus.Checksum, ObservedAt: artifacts.copyStatus.VerifiedAt, Verified: artifacts.copyStatus.Verification == securestore.CopyVerificationReadback, Remediation: artifacts.copyStatus.Remediation}, {Kind: "recovery-bundle", ArtifactIdentity: artifactIdentity(artifacts.bundlePath), SourceGeneration: artifacts.copyStatus.Generation, Checksum: hex.EncodeToString(bundleChecksum[:]), Coverage: recoveryCoverage(manifest.Entries), ObservedAt: now, Verified: true, Remediation: schedule.Remediation}, {Kind: "schedule", ArtifactIdentity: schedule.Provider, ObservedAt: schedule.UpdatedAt, Verified: schedule.State == providerReady, Remediation: schedule.Remediation}},
		CompletedAt: now,
	}, nil
}

type escrowDestination struct {
	sink      string
	isS3      bool
	selected  *operatorcapability.Candidate
	s3Options securestore.S3CopyOptions
}

func (p *Provider) resolveEscrowDestination(inputs operatorcapability.InputSet, sink string) (escrowDestination, *operatorcapability.Result) {
	destination := escrowDestination{sink: sink, isS3: strings.HasPrefix(strings.ToLower(strings.TrimSpace(sink)), "s3://")}
	if destination.isS3 {
		options, err := p.objectStoreOptions(inputs)
		if err != nil {
			failure, _ := escrowFailure("object_store_authority_invalid", "provide a credential identity and region; secret values remain in the credential authority")
			return destination, &failure
		}
		destination.s3Options = options
		return destination, nil
	}
	status, err := p.Discover(context.Background())
	if err != nil {
		failure, _ := escrowFailure("discovery_failed", err.Error())
		return destination, &failure
	}
	destination.selected = findCandidate(status.Candidates, sink)
	if destination.selected == nil || destination.selected.Status != operatorcapability.CandidateStatusReady {
		remediation := "re-discover storage candidates and choose a ready destination"
		if destination.selected != nil && destination.selected.Remediation != "" {
			remediation = destination.selected.Remediation
		}
		failure, _ := escrowFailure("unsafe_sink", remediation)
		return destination, &failure
	}
	return destination, nil
}

func (p *Provider) copyCredentialStore(destination escrowDestination, store securestore.StoreStatus, repositoryRoots []string) (securestore.CopyStatus, string, *operatorcapability.Result) {
	receiptPath := filepath.Join(p.home, "state", "credential-store-copy.json")
	var status securestore.CopyStatus
	var err error
	if destination.isS3 {
		status, err = securestore.CopyStoreS3(store.Path, destination.sink, receiptPath, destination.s3Options)
	} else {
		rootSink := filepath.Join(destination.selected.Location, "vrooli-credential-escrow", "root-copy")
		status, err = securestore.CopyStoreWithPolicy(store.Path, rootSink, receiptPath, securestore.CopyPolicy{RepositoryPaths: repositoryRoots, ProtectedRoots: []string{p.home}, RequireIndependentDevice: true})
	}
	if err != nil {
		failure, _ := escrowFailure("root_copy_failed", "the encrypted root copy was not verified; correct the sink and retry")
		return status, receiptPath, &failure
	}
	return status, receiptPath, nil
}

func (p *Provider) writeEscrowRecoveryBundle(destination escrowDestination, entries []credentialauthority.RecoveryEntry, passphrase string) ([]byte, string, *operatorcapability.Result) {
	if !destination.isS3 {
		path := filepath.Join(destination.selected.Location, "vrooli-credential-escrow", "recovery", "credentials.bundle.json")
		bundle, err := ensureRecoveryBundle(path, entries, passphrase)
		if err == nil {
			return bundle, path, nil
		}
		failure, _ := escrowFailure("recovery_bundle_failed", "the recovery bundle was not readable with the supplied passphrase; preserve any existing bundle and retry")
		return nil, path, &failure
	}
	authority, err := credentialauthority.DefaultAuthority()
	if err != nil {
		failure, _ := escrowFailure("recovery_authority_unavailable", "credential authority is unavailable")
		return nil, "", &failure
	}
	bundle, err := authority.ExportRecovery(entries, passphrase)
	if err == nil {
		_, _, err = securestore.UploadS3Artifact(destination.sink, "recovery/credentials.bundle.json", bundle, destination.s3Options)
	}
	path := strings.TrimRight(destination.sink, "/") + "/recovery/credentials.bundle.json"
	if err != nil {
		failure, _ := escrowFailure("recovery_bundle_failed", "the recovery bundle was not readable with the supplied passphrase; preserve any existing bundle and retry")
		return nil, path, &failure
	}
	return bundle, path, nil
}

func escrowFailure(code, remediation string) (operatorcapability.Result, error) {
	return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateRetryableFailure, Outcome: code, Retryable: true, ErrorCode: code, Remediation: remediation}, nil
}

func ensureRecoveryBundle(path string, entries []credentialauthority.RecoveryEntry, passphrase string) ([]byte, error) {
	if existing, err := os.ReadFile(path); err == nil {
		manifest, inspectErr := credentialauthority.InspectRecovery(existing, passphrase)
		if inspectErr != nil || !coversAll(manifest.Entries, entries) {
			return nil, fmt.Errorf("existing recovery bundle cannot be adopted")
		}
		return existing, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	bundle, err := credentialauthority.DefaultAuthority()
	if err != nil {
		return nil, err
	}
	data, err := bundle.ExportRecovery(entries, passphrase)
	if err != nil {
		return nil, err
	}
	if err := atomicSecretFile(path, data); err != nil {
		return nil, err
	}
	return data, nil
}

func atomicSecretFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), tuning.PermPrivateDir); err != nil {
		return err
	}
	return config.WriteOwnedFileAtomic(path, data, tuning.PermSecret)
}

func coversAll(have, want []credentialauthority.RecoveryEntry) bool {
	seen := make(map[string]struct{}, len(have))
	for _, entry := range have {
		seen[string(entry.Identity)+":"+entry.Field] = struct{}{}
	}
	for _, entry := range want {
		if _, ok := seen[string(entry.Identity)+":"+entry.Field]; !ok {
			return false
		}
	}
	return true
}

func recoveryCoverage(entries []credentialauthority.RecoveryEntry) []string {
	coverage := make([]string, 0, len(entries))
	for _, entry := range entries {
		coverage = append(coverage, string(entry.Identity)+":"+entry.Field)
	}
	slices.Sort(coverage)
	return coverage
}

func artifactIdentity(path string) string {
	hash := sha256.Sum256([]byte(filepath.Clean(path)))
	return hex.EncodeToString(hash[:])
}

func (p *Provider) repositoryRoots() ([]string, error) {
	entries, err := p.loadRepositories()
	if err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Backend == kopiaregistry.BackendFilesystem && strings.TrimSpace(entry.Path) != "" {
			roots = append(roots, entry.Path)
		}
	}
	slices.Sort(roots)
	return roots, nil
}

func findCandidate(candidates []operatorcapability.Candidate, value string) *operatorcapability.Candidate {
	value = strings.TrimSpace(value)
	for _, candidate := range candidates {
		if candidate.ID == value || candidate.Location == value {
			copy := candidate
			return &copy
		}
	}
	return nil
}

func (p *Provider) objectStoreOptions(inputs operatorcapability.InputSet) (securestore.S3CopyOptions, error) {
	identityRaw, ok := inputs.Text("object_store_credential_identity")
	if !ok || strings.TrimSpace(identityRaw) == "" {
		return securestore.S3CopyOptions{}, fmt.Errorf("object-store credential identity is required")
	}
	identity, err := credentialauthority.ParseIdentity(identityRaw)
	if err != nil {
		return securestore.S3CopyOptions{}, err
	}
	region, ok := inputs.Text("object_store_region")
	if !ok || strings.TrimSpace(region) == "" {
		return securestore.S3CopyOptions{}, fmt.Errorf("object-store region is required")
	}
	accessField := inputOrDefault(inputs, "object_store_access_key_field", "s3-access-key-id")
	secretField := inputOrDefault(inputs, "object_store_secret_key_field", "s3-secret-access-key")
	sessionField := inputOrDefault(inputs, "object_store_session_field", "s3-session-token")
	authority, err := credentialauthority.DefaultAuthority()
	if err != nil {
		return securestore.S3CopyOptions{}, err
	}
	accessKey, err := authority.Resolve(identity, accessField)
	if err != nil {
		return securestore.S3CopyOptions{}, err
	}
	secretKey, err := authority.Resolve(identity, secretField)
	if err != nil {
		return securestore.S3CopyOptions{}, err
	}
	sessionToken, sessionErr := authority.Resolve(identity, sessionField)
	if sessionErr != nil && !errors.Is(sessionErr, credentialauthority.ErrUnconfigured) {
		return securestore.S3CopyOptions{}, sessionErr
	}
	repositories, err := p.loadRepositories()
	if err != nil {
		return securestore.S3CopyOptions{}, err
	}
	repositorySinks := make([]string, 0, len(repositories))
	for _, repository := range repositories {
		if repository.Backend != kopiaregistry.BackendS3 || strings.TrimSpace(repository.Bucket) == "" {
			continue
		}
		sink := "s3://" + strings.TrimSpace(repository.Bucket)
		if strings.TrimSpace(repository.Prefix) != "" {
			sink += "/" + strings.Trim(repository.Prefix, "/")
		}
		repositorySinks = append(repositorySinks, sink)
	}
	return securestore.S3CopyOptions{Region: region, Endpoint: inputOrDefault(inputs, "object_store_endpoint", ""), Credentials: securestore.ObjectStoreCredentials{AccessKey: accessKey, SecretKey: secretKey, SessionToken: sessionToken}, RepositorySinks: repositorySinks}, nil
}

func inputOrDefault(inputs operatorcapability.InputSet, id, fallback string) string {
	if value, ok := inputs.Text(id); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}
