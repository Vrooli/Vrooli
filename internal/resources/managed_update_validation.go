package resources

import (
	"fmt"
	"strings"
	"time"
)

// Validate checks the checkpoint's invariants. Each check owns one kind of
// evidence, so a failure names the invariant that broke instead of a position
// in a 200-line sequence.
func (u ManagedServiceUpdate) Validate() error {
	for _, check := range []func() error{
		u.validateIdentity,
		u.validateContracts,
		u.validateOriginalOwnership,
		u.validateUpdatePolicy,
		u.validateRoleEvidence,
		u.validateQuiescenceOwnership,
		u.validateRetiredRestorations,
		u.validateRoleIdentityUniqueness,
		u.validateRollbackQualification,
		u.validatePhase,
		u.validateTerminalPhase,
	} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (u ManagedServiceUpdate) validateIdentity() error {
	if err := validateOpenRGBUpdateSnapshot(u); err != nil {
		return err
	}
	if u.RollbackOf != "" && (!managedUpdateKey.MatchString(u.RollbackOf) || u.RollbackOf == u.RequestID) {
		return fmt.Errorf("invalid retained rollback request identity")
	}
	if !validUpdateCheckpoint(u) {
		return fmt.Errorf("invalid update checkpoint identity, version or timestamps")
	}
	if u.Capacity != nil {
		if err := u.Capacity.validate(u); err != nil {
			return err
		}
	}
	return nil
}

func validUpdateCheckpoint(u ManagedServiceUpdate) bool {
	return u.SchemaVersion == managedUpdateSchemaVersion &&
		managedUpdateKey.MatchString(u.ID) &&
		managedUpdateKey.MatchString(u.RequestID) &&
		managedUpdateResource.MatchString(u.Resource) &&
		u.Revision != 0 &&
		!u.CreatedAt.IsZero() &&
		!u.UpdatedAt.Before(u.CreatedAt) &&
		updateDigest(u.SourceRevision)
}

func (u ManagedServiceUpdate) validateContracts() error {
	for _, c := range []ManagedUpdateContract{u.Target, u.Rollback} {
		if err := c.validate(); err != nil {
			return err
		}
		if c.Manifest.Name != u.Resource {
			return fmt.Errorf("update contract names a different resource")
		}
	}
	if u.Credentials != nil {
		if err := u.Credentials.validate(u); err != nil {
			return err
		}
	}
	return nil
}

func (u ManagedServiceUpdate) validateOriginalOwnership() error {
	if !validOriginalUpdateState(u.Original, u.Rollback) {
		return fmt.Errorf("update requires the exact retained primary identity")
	}
	if err := u.validateOriginalScope(); err != nil {
		return err
	}
	if err := u.validateOriginalLaunch(); err != nil {
		return err
	}
	return u.validateOriginalInitialLaunch()
}

func (u ManagedServiceUpdate) validateOriginalScope() error {
	if u.OriginalScope == nil {
		return nil
	}
	ref := u.OriginalScope
	_, ticks, found := strings.Cut(u.Original.Incarnation, ":")
	if ref.ValidateIdentity() != nil || ref.RootPID != u.Original.PID || !found || ref.RootStartTime != ticks || ref.Scope.Name != resourceServiceScopeName(u.Resource, "service") {
		return fmt.Errorf("original native service scope differs from the retained primary")
	}
	return nil
}

func (u ManagedServiceUpdate) validateOriginalLaunch() error {
	if u.Original.UpdateLaunch == nil {
		return nil
	}
	if u.OriginalScope != nil || validateManagedUpdateServing(u.Original) != nil || u.Original.UpdateLaunch.Contract.Artifact.SHA256 != u.Rollback.Artifact.SHA256 {
		return fmt.Errorf("original recorded native launch differs from rollback or has two owners")
	}
	return nil
}

func (u ManagedServiceUpdate) validateOriginalInitialLaunch() error {
	if u.Original.InitialLaunch == nil {
		return nil
	}
	if u.Resource != openRGBResourceName || u.OriginalScope != nil || u.Original.UpdateLaunch != nil || validateManagedInitialServing(u.Original) != nil {
		return fmt.Errorf("original initial native launch differs from its exact retained owner")
	}
	return nil
}

func (u ManagedServiceUpdate) validateUpdatePolicy() error {
	if u.Target.Manifest.ManagedService.UpdatePolicy == nil {
		return fmt.Errorf("update target has no explicit policy")
	}
	return u.Target.Manifest.ManagedService.ValidateUpdatePolicy()
}

func (u ManagedServiceUpdate) validateRoleEvidence() error {
	if exclusiveStopStart(u) && (u.Candidate.Intent != nil || u.RollbackProbe.Intent != nil) {
		return fmt.Errorf("exclusive update cannot contain parallel candidate or rollback-probe roles")
	}
	for _, p := range []struct {
		process  ManagedUpdateProcess
		contract ManagedUpdateContract
	}{{u.RollbackProbe, u.Rollback}, {u.Candidate, u.Target}, {u.Primary, u.Target}, {u.Restored, u.Rollback}} {
		if err := u.validateRoleEvidenceFor(p.process, p.contract); err != nil {
			return err
		}
	}
	if u.OriginalProof != nil && (!matchingUpdateProof(u.OriginalProof, u.Original) || !managedUpdateMetricsQualified(u.OriginalProof, u.Rollback)) {
		return fmt.Errorf("original proof differs from retained identity")
	}
	return nil
}

func (u ManagedServiceUpdate) validateRoleEvidenceFor(process ManagedUpdateProcess, contract ManagedUpdateContract) error {
	switch {
	case invalidUpdateIntent(process, contract):
		return fmt.Errorf("invalid update launch intent")
	case u.roleMemoryCeilingDiffers(process):
		return fmt.Errorf("update role memory ceiling exceeds or differs from its reserved budget")
	case invalidUpdateProcessState(process, contract):
		return fmt.Errorf("update process differs from its launch intent")
	case nativeReceiptWithoutObservation(process):
		return fmt.Errorf("native service receipt has no process observation")
	case invalidRoleProof(process, contract):
		return fmt.Errorf("update proof differs from its process")
	}
	return nil
}

func invalidUpdateIntent(process ManagedUpdateProcess, contract ManagedUpdateContract) bool {
	return process.Intent != nil && !validUpdateIntent(process.Intent, contract)
}

func (u ManagedServiceUpdate) roleMemoryCeilingDiffers(process ManagedUpdateProcess) bool {
	return u.Capacity != nil &&
		process.Intent != nil &&
		process.Intent.Runtime.Limits.MemoryMaxBytes != managedUpdateRoleMemory
}

func invalidUpdateProcessState(process ManagedUpdateProcess, contract ManagedUpdateContract) bool {
	return process.State != nil && !validUpdateProcess(process, contract)
}

func nativeReceiptWithoutObservation(process ManagedUpdateProcess) bool {
	return process.NativeRef != nil && process.State == nil
}

func invalidRoleProof(process ManagedUpdateProcess, contract ManagedUpdateContract) bool {
	return process.Proof != nil &&
		(process.State == nil ||
			!matchingUpdateProof(process.Proof, *process.State) ||
			!managedUpdateMetricsQualified(process.Proof, contract))
}

func (u ManagedServiceUpdate) validateQuiescenceOwnership() error {
	if u.Candidate.Quiescence != nil || u.Primary.Quiescence != nil || u.RollbackProbe.Quiescence != nil {
		return fmt.Errorf("restoration retirement evidence is attached to a different role")
	}
	if !validRestoredQuiescence(u) {
		return fmt.Errorf("restoration retirement lacks exact ownership evidence")
	}
	return nil
}

func validRestoredQuiescence(u ManagedServiceUpdate) bool {
	if u.Restored.Quiescence == nil {
		return true
	}
	if !matchingUpdateQuiescence(u.Restored) {
		return false
	}
	if u.Phase == UpdateRestoring || u.Phase == UpdateResourceDisabled {
		return true
	}
	return u.PrimaryStopVerified && u.PrimaryQuiescent && u.CandidateQuiescent
}

func (u ManagedServiceUpdate) validateRetiredRestorations() error {
	if len(u.RetiredRestores) >= managedUpdateRestoreAttempts {
		return fmt.Errorf("restoration attempt history exceeds its bound")
	}
	previousRetirement := u.CreatedAt
	for _, retired := range u.RetiredRestores {
		if invalidRetiredRestoration(u, retired, previousRetirement) {
			return fmt.Errorf("invalid retired restoration identity or quiescence")
		}
		if retired.Process.Proof != nil && (retired.Process.State == nil || !matchingUpdateProof(retired.Process.Proof, *retired.Process.State)) {
			return fmt.Errorf("retired restoration proof differs from its process")
		}
		previousRetirement = retired.RetiredAt
	}
	return nil
}

func invalidRetiredRestoration(u ManagedServiceUpdate, retired ManagedUpdateRetiredRestore, previousRetirement time.Time) bool {
	return retired.RetiredAt.Before(previousRetirement) ||
		retired.RetiredAt.After(u.UpdatedAt) ||
		!validUpdateIntent(retired.Process.Intent, u.Rollback) ||
		retired.Process.State != nil && !validUpdateProcess(retired.Process, u.Rollback) ||
		!freshUpdateQuiescence(retired.Process, retired.RetiredAt)
}

// validateRoleIdentityUniqueness keeps one role from accidentally stopping
// another: a reused process or ownership token would make that possible.
func (u ManagedServiceUpdate) validateRoleIdentityUniqueness() error {
	instances := map[string]bool{u.Original.InstanceID: true}
	tokens := map[string]bool{u.Original.OwnershipTokenHash: true}
	roles := []ManagedUpdateProcess{u.RollbackProbe, u.Candidate, u.Primary, u.Restored}
	for _, retired := range u.RetiredRestores {
		roles = append(roles, retired.Process)
	}
	for _, p := range roles {
		if p.Intent == nil {
			continue
		}
		if instances[p.Intent.InstanceID] || tokens[p.Intent.OwnershipTokenHash] {
			return fmt.Errorf("update process roles reuse an ownership identity")
		}
		instances[p.Intent.InstanceID], tokens[p.Intent.OwnershipTokenHash] = true, true
	}
	return nil
}

func (u ManagedServiceUpdate) validateRollbackQualification() error {
	if !u.RollbackQualificationRequired && (u.RollbackProbe.Intent != nil || u.RollbackQualifiedAt != nil || u.RollbackProbeQuiescent) {
		return fmt.Errorf("unexpected rollback qualification state")
	}
	if u.RollbackQualifiedAt != nil && !u.validRollbackQualification() {
		return fmt.Errorf("rollback qualification lacks its historical exact readiness proof")
	}
	if u.RollbackQualificationRequired && u.Candidate.Intent != nil && u.RollbackQualifiedAt == nil {
		return fmt.Errorf("target candidate precedes required rollback qualification")
	}
	return nil
}

func (u ManagedServiceUpdate) validRollbackQualification() bool {
	qualified := freshUpdateProof(u.RollbackProbe, u.Rollback, *u.RollbackQualifiedAt)
	if exclusiveStopStart(u) {
		qualified = freshStateUpdateProof(u.OriginalProof, u.Original, *u.RollbackQualifiedAt)
	}
	return !u.RollbackQualifiedAt.Before(u.CreatedAt) &&
		!u.RollbackQualifiedAt.After(u.UpdatedAt) &&
		qualified
}

func (u ManagedServiceUpdate) validatePhase() error {
	if validate, ok := managedUpdatePhaseValidators[u.Phase]; ok {
		return validate(u)
	}
	if terminalOnlyPhase(u.Phase) {
		return nil
	}
	return fmt.Errorf("unknown update phase %q", u.Phase)
}

func terminalOnlyPhase(phase ManagedUpdatePhase) bool {
	switch phase {
	case UpdateFailedPreserved, UpdateFailedRestored, UpdateAborted, UpdateResourceDisabled:
		return true
	}
	return false
}

var managedUpdatePhaseValidators = map[ManagedUpdatePhase]func(ManagedServiceUpdate) error{
	UpdateRollbackProbeStarting:  validateRollbackProbeStarting,
	UpdateRollbackProbeVerifying: validateRollbackProbeVerifying,
	UpdatePrepared:               validatePreparedPhase,
	UpdateCandidateStarting:      validateCandidateStarting,
	UpdateCandidateVerifying:     validateCandidateIdentity,
	UpdateCandidateReady:         validateCandidateIdentity,
	UpdatePrimaryStopping:        validatePromotionPhase,
	UpdatePrimaryStarting:        validatePromotionPhase,
	UpdatePrimaryVerifying:       validatePromotionPhase,
	UpdateCommitting:             validatePromotionPhase,
	UpdateSucceeded:              validatePromotionPhase,
	UpdatePreserving:             validateRecoveryCause,
	UpdatePreserveCommitting:     validateRecoveryCause,
	UpdateRestoring:              validateRecoveryCause,
	UpdateRestoreStarting:        validateRestorePhase,
	UpdateRestoreVerifying:       validateRestorePhase,
	UpdateRestoreCommitting:      validateRestorePhase,
	UpdateRecoveryNeeded:         validateRecoveryNeededPhase,
}

func validatePreparedPhase(ManagedServiceUpdate) error { return nil }

func validateCandidateStarting(u ManagedServiceUpdate) error {
	if u.Candidate.Intent == nil {
		return fmt.Errorf("candidate launch has no durable intent")
	}
	return nil
}

func validateCandidateIdentity(u ManagedServiceUpdate) error {
	if !validUpdateProcess(u.Candidate, u.Target) {
		return fmt.Errorf("candidate identity is absent")
	}
	return nil
}

func validateRollbackProbeStarting(u ManagedServiceUpdate) error {
	if !u.RollbackQualificationRequired || u.RollbackQualifiedAt != nil || !validUpdateIntent(u.RollbackProbe.Intent, u.Rollback) {
		return fmt.Errorf("rollback qualification launch lacks intent")
	}
	return nil
}

func validateRollbackProbeVerifying(u ManagedServiceUpdate) error {
	if !u.RollbackQualificationRequired || u.RollbackQualifiedAt != nil || !validUpdateProcess(u.RollbackProbe, u.Rollback) {
		return fmt.Errorf("rollback qualification lacks native process")
	}
	return nil
}

func validatePromotionPhase(u ManagedServiceUpdate) error {
	if u.Primary.Intent == nil {
		return fmt.Errorf("promotion lacks primary launch intent")
	}
	if err := validatePromotionCandidate(u); err != nil {
		return err
	}
	if u.Phase != UpdatePrimaryStopping && !u.PrimaryStopVerified {
		return fmt.Errorf("promotion lacks original stop evidence")
	}
	if u.Phase == UpdatePrimaryVerifying || u.Phase == UpdateCommitting || u.Phase == UpdateSucceeded {
		if !validUpdateProcess(u.Primary, u.Target) {
			return fmt.Errorf("promoted primary identity is absent")
		}
	}
	return nil
}

func validatePromotionCandidate(u ManagedServiceUpdate) error {
	if !exclusiveStopStart(u) {
		if !validUpdateProcess(u.Candidate, u.Target) {
			return fmt.Errorf("rolling promotion lacks its isolated candidate")
		}
		return nil
	}
	if u.Candidate.Intent != nil || u.RollbackProbe.Intent != nil || u.RollbackQualifiedAt == nil || !freshStateUpdateProof(u.OriginalProof, u.Original, *u.RollbackQualifiedAt) {
		return fmt.Errorf("exclusive promotion requires in-place rollback qualification and no shadow roles")
	}
	return nil
}

func validateRecoveryCause(u ManagedServiceUpdate) error {
	if u.Error == "" {
		return fmt.Errorf("recovery lacks a recorded cause")
	}
	return nil
}

func validateRestorePhase(u ManagedServiceUpdate) error {
	if !u.PrimaryStopVerified || !u.PrimaryQuiescent || u.Restored.Intent == nil || u.Error == "" {
		return fmt.Errorf("restoration lacks prior quiescence and durable intent")
	}
	if u.Phase != UpdateRestoreStarting && !validUpdateProcess(u.Restored, u.Rollback) {
		return fmt.Errorf("restoration process identity is absent")
	}
	return nil
}

func validateRecoveryNeededPhase(u ManagedServiceUpdate) error {
	if u.Error == "" || (u.RecoveryFrom != UpdatePreserving && u.RecoveryFrom != UpdateRestoring) {
		return fmt.Errorf("unresolved recovery has no continuation")
	}
	return nil
}

func (u ManagedServiceUpdate) validateTerminalPhase() error {
	// Terminal evidence is checked at its own commit time, not wall-clock now:
	// an old receipt remains readable without becoming a current-health claim.
	if !u.Phase.Terminal() {
		return nil
	}
	if u.RollbackProbe.Intent != nil && !u.RollbackProbeQuiescent {
		return fmt.Errorf("terminal update still has rollback qualification effects")
	}
	if !u.CandidateQuiescent {
		return fmt.Errorf("terminal update still has candidate effects")
	}
	if validate, ok := managedUpdateTerminalValidators[u.Phase]; ok {
		return validate(u)
	}
	return nil
}

var managedUpdateTerminalValidators = map[ManagedUpdatePhase]func(ManagedServiceUpdate) error{
	UpdateSucceeded:        validateSucceededTerminal,
	UpdateFailedPreserved:  validatePreservedFailure,
	UpdateFailedRestored:   validateRestoredFailure,
	UpdateAborted:          validateAbortedTerminal,
	UpdateResourceDisabled: validateDisabledTerminal,
}

func validateSucceededTerminal(u ManagedServiceUpdate) error {
	if u.AbortRequested || !freshUpdateProof(u.Primary, u.Target, u.UpdatedAt) {
		return fmt.Errorf("success lacks verified new primary")
	}
	return nil
}

func validatePreservedFailure(u ManagedServiceUpdate) error {
	if u.Error == "" || u.PrimaryStopVerified || !freshStateUpdateProof(u.OriginalProof, u.Original, u.UpdatedAt) {
		return fmt.Errorf("preserved failure lacks serving original")
	}
	return nil
}

func validateRestoredFailure(u ManagedServiceUpdate) error {
	if u.Error == "" || !u.PrimaryStopVerified || !u.PrimaryQuiescent || !freshUpdateProof(u.Restored, u.Rollback, u.UpdatedAt) {
		return fmt.Errorf("restored failure lacks serving rollback")
	}
	return nil
}

func validateAbortedTerminal(u ManagedServiceUpdate) error {
	if !u.AbortRequested || u.Error == "" {
		return fmt.Errorf("abort lacks operator intent")
	}
	if u.PrimaryStopVerified {
		if !u.PrimaryQuiescent || !freshUpdateProof(u.Restored, u.Rollback, u.UpdatedAt) {
			return fmt.Errorf("abort lacks restored service")
		}
		return nil
	}
	if !freshStateUpdateProof(u.OriginalProof, u.Original, u.UpdatedAt) {
		return fmt.Errorf("abort lacks preserved service")
	}
	return nil
}

func validateDisabledTerminal(u ManagedServiceUpdate) error {
	if u.Resource != openRGBResourceName || !u.AbortRequested || u.Error == "" || !u.PrimaryStopVerified || !u.PrimaryQuiescent || u.Restored.Intent != nil && !freshUpdateQuiescence(u.Restored, u.UpdatedAt) {
		return fmt.Errorf("disabled update lacks exact original and role quiescence")
	}
	return nil
}
