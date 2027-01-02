package resources

import (
	"fmt"
	"path/filepath"
	"time"

	platform "github.com/vrooli/platform-go"
)

type ManagedUpdateEvent string

const (
	UpdateLaunchCandidate       ManagedUpdateEvent = "launch_candidate"
	UpdateLaunchRollbackProbe   ManagedUpdateEvent = "launch_rollback_probe"
	UpdateRollbackProbeStarted  ManagedUpdateEvent = "rollback_probe_started"
	UpdateRollbackProbeVerified ManagedUpdateEvent = "rollback_probe_verified"
	UpdateCandidateStarted      ManagedUpdateEvent = "candidate_started"
	UpdateCandidateVerified     ManagedUpdateEvent = "candidate_verified"
	UpdateStopPrimary           ManagedUpdateEvent = "stop_primary"
	UpdatePrimaryStopped        ManagedUpdateEvent = "primary_stopped"
	UpdatePrimaryStarted        ManagedUpdateEvent = "primary_started"
	UpdatePrimaryVerified       ManagedUpdateEvent = "primary_verified"
	UpdateFinishSuccess         ManagedUpdateEvent = "finish_success"
	UpdateFailure               ManagedUpdateEvent = "failure"
	UpdateOriginalVerified      ManagedUpdateEvent = "original_verified"
	UpdateFinishPreserved       ManagedUpdateEvent = "finish_preserved"
	UpdateRestoreRequired       ManagedUpdateEvent = "restore_required"
	UpdateLaunchRestore         ManagedUpdateEvent = "launch_restore"
	UpdateRestoreStarted        ManagedUpdateEvent = "restore_started"
	UpdateRestoreVerified       ManagedUpdateEvent = "restore_verified"
	UpdateFinishRestored        ManagedUpdateEvent = "finish_restored"
	UpdateRecoveryFailed        ManagedUpdateEvent = "recovery_failed"
	UpdateRetryRecovery         ManagedUpdateEvent = "retry_recovery"
	UpdateRetireRestore         ManagedUpdateEvent = "retire_restore"
	UpdateBeginAbort            ManagedUpdateEvent = "begin_abort"
	UpdateFinishDisabled        ManagedUpdateEvent = "finish_disabled"
)

func beforeUpdatePromotion(p ManagedUpdatePhase) bool {
	switch p {
	case UpdatePrepared, UpdateRollbackProbeStarting, UpdateRollbackProbeVerifying, UpdateCandidateStarting, UpdateCandidateVerifying, UpdateCandidateReady:
		return true
	}
	return false
}

func duringUpdatePromotion(p ManagedUpdatePhase) bool {
	switch p {
	case UpdatePrimaryStopping, UpdatePrimaryStarting, UpdatePrimaryVerifying, UpdateCommitting:
		return true
	}
	return false
}

// transitionManagedUpdate is pure. The state owner must perform compare-and-swap
// and preserve contracts/intent identity when committing its observations.
// updateTransitionResult is one transition rule's outcome. An empty phase means
// the event was not admissible; retiredRestore marks the one admissible
// transition that deliberately keeps the current phase.
type updateTransitionResult struct {
	phase          ManagedUpdatePhase
	retiredRestore bool
}

type updateTransition func(*ManagedServiceUpdate, time.Time) updateTransitionResult

func transitionManagedUpdate(u ManagedServiceUpdate, event ManagedUpdateEvent, at time.Time) (ManagedServiceUpdate, error) {
	if err := u.Validate(); err != nil {
		return ManagedServiceUpdate{}, err
	}
	if u.Phase.Terminal() || at.Before(u.UpdatedAt) || u.Revision == ^uint64(0) {
		return ManagedServiceUpdate{}, fmt.Errorf("terminal, stale or exhausted update checkpoint")
	}
	transition, ok := managedUpdateTransitions[event]
	if !ok {
		return ManagedServiceUpdate{}, fmt.Errorf("update event %q is not admissible in phase %q or lacks required evidence", event, u.Phase)
	}
	result := transition(&u, at)
	if result.phase == u.Phase && !result.retiredRestore {
		return ManagedServiceUpdate{}, fmt.Errorf("update event %q is not admissible in phase %q or lacks required evidence", event, u.Phase)
	}
	u.Phase = result.phase
	u.Revision++
	u.UpdatedAt = at
	if err := u.Validate(); err != nil {
		return ManagedServiceUpdate{}, err
	}
	return u, nil
}

var managedUpdateTransitions = map[ManagedUpdateEvent]updateTransition{
	UpdateFinishDisabled:        transitionFinishDisabled,
	UpdateLaunchRollbackProbe:   transitionLaunchRollbackProbe,
	UpdateRollbackProbeStarted:  transitionRollbackProbeStarted,
	UpdateRollbackProbeVerified: transitionRollbackProbeVerified,
	UpdateLaunchCandidate:       transitionLaunchCandidate,
	UpdateCandidateStarted:      transitionCandidateStarted,
	UpdateCandidateVerified:     transitionCandidateVerified,
	UpdateStopPrimary:           transitionStopPrimary,
	UpdatePrimaryStopped:        transitionPrimaryStopped,
	UpdatePrimaryStarted:        transitionPrimaryStarted,
	UpdatePrimaryVerified:       transitionPrimaryVerified,
	UpdateFinishSuccess:         transitionFinishSuccess,
	UpdateFailure:               transitionFailure,
	UpdateBeginAbort:            transitionBeginAbort,
	UpdateOriginalVerified:      transitionOriginalVerified,
	UpdateFinishPreserved:       transitionFinishPreserved,
	UpdateRestoreRequired:       transitionRestoreRequired,
	UpdateLaunchRestore:         transitionLaunchRestore,
	UpdateRestoreStarted:        transitionRestoreStarted,
	UpdateRestoreVerified:       transitionRestoreVerified,
	UpdateFinishRestored:        transitionFinishRestored,
	UpdateRecoveryFailed:        transitionRecoveryFailed,
	UpdateRetryRecovery:         transitionRetryRecovery,
	UpdateRetireRestore:         transitionRetireRestore,
}

func transitionFinishDisabled(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Resource == openRGBResourceName && u.PrimaryStopVerified && u.PrimaryQuiescent && u.CandidateQuiescent && (u.RollbackProbe.Intent == nil || u.RollbackProbeQuiescent) && (u.Restored.Intent == nil || freshUpdateQuiescence(u.Restored, at)) {
		u.AbortRequested = true
		u.Error = "resource disabled after exact native original and role retirement"
		return updateTransitionResult{phase: UpdateResourceDisabled}
	}
	return updateTransitionResult{}
}

func transitionLaunchRollbackProbe(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePrepared && u.RollbackQualificationRequired && u.RollbackQualifiedAt == nil && validUpdateIntent(u.RollbackProbe.Intent, u.Rollback) {
		return updateTransitionResult{phase: UpdateRollbackProbeStarting}
	}
	return updateTransitionResult{}
}

func transitionRollbackProbeStarted(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdateRollbackProbeStarting && validUpdateProcess(u.RollbackProbe, u.Rollback) {
		return updateTransitionResult{phase: UpdateRollbackProbeVerifying}
	}
	return updateTransitionResult{}
}

func transitionRollbackProbeVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateRollbackProbeVerifying && freshUpdateProof(u.RollbackProbe, u.Rollback, at) {
		u.RollbackQualifiedAt = &at
		return updateTransitionResult{phase: UpdatePrepared}
	}
	return updateTransitionResult{}
}

func transitionLaunchCandidate(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePrepared && (!u.RollbackQualificationRequired || u.RollbackQualifiedAt != nil) && validUpdateIntent(u.Candidate.Intent, u.Target) {
		return updateTransitionResult{phase: UpdateCandidateStarting}
	}
	return updateTransitionResult{}
}

func transitionCandidateStarted(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdateCandidateStarting && validUpdateProcess(u.Candidate, u.Target) {
		return updateTransitionResult{phase: UpdateCandidateVerifying}
	}
	return updateTransitionResult{}
}

func transitionCandidateVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateCandidateVerifying && freshUpdateProof(u.Candidate, u.Target, at) {
		return updateTransitionResult{phase: UpdateCandidateReady}
	}
	return updateTransitionResult{}
}

func transitionStopPrimary(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateCandidateReady && validUpdateIntent(u.Primary.Intent, u.Target) && freshUpdateProof(u.Candidate, u.Target, at) {
		return updateTransitionResult{phase: UpdatePrimaryStopping}
	}
	if u.Phase == UpdatePrepared && exclusiveStopStart(*u) && validUpdateIntent(u.Primary.Intent, u.Target) && freshStateUpdateProof(u.OriginalProof, u.Original, at) {
		u.RollbackQualifiedAt = &at
		u.CandidateQuiescent = true
		return updateTransitionResult{phase: UpdatePrimaryStopping}
	}
	return updateTransitionResult{}
}

func transitionPrimaryStopped(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePrimaryStopping && u.PrimaryStopVerified {
		return updateTransitionResult{phase: UpdatePrimaryStarting}
	}
	return updateTransitionResult{}
}

func transitionPrimaryStarted(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePrimaryStarting && validUpdateProcess(u.Primary, u.Target) {
		return updateTransitionResult{phase: UpdatePrimaryVerifying}
	}
	return updateTransitionResult{}
}

func transitionPrimaryVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdatePrimaryVerifying && freshUpdateProof(u.Primary, u.Target, at) {
		return updateTransitionResult{phase: UpdateCommitting}
	}
	return updateTransitionResult{}
}

func transitionFinishSuccess(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateCommitting && u.CandidateQuiescent && freshUpdateProof(u.Primary, u.Target, at) {
		return updateTransitionResult{phase: UpdateSucceeded}
	}
	return updateTransitionResult{}
}

func transitionBeginAbort(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	u.AbortRequested = true
	u.Error = "operator requested abort"
	return transitionFailure(u, at)
}

func transitionFailure(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Error == "" {
		return updateTransitionResult{}
	}
	if beforeUpdatePromotion(u.Phase) {
		return updateTransitionResult{phase: UpdatePreserving}
	}
	if duringUpdatePromotion(u.Phase) {
		return updateTransitionResult{phase: UpdateRestoring}
	}
	return updateTransitionResult{}
}

func transitionOriginalVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdatePreserving && !u.PrimaryStopVerified && freshStateUpdateProof(u.OriginalProof, u.Original, at) {
		return updateTransitionResult{phase: UpdatePreserveCommitting}
	}
	return updateTransitionResult{}
}

func transitionFinishPreserved(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase != UpdatePreserveCommitting || u.PrimaryStopVerified || !u.CandidateQuiescent || !freshStateUpdateProof(u.OriginalProof, u.Original, at) {
		return updateTransitionResult{}
	}
	next := UpdateFailedPreserved
	if u.AbortRequested {
		next = UpdateAborted
	}
	return updateTransitionResult{phase: next}
}

func transitionRestoreRequired(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePreserving || u.Phase == UpdatePreserveCommitting {
		return updateTransitionResult{phase: UpdateRestoring}
	}
	return updateTransitionResult{}
}

func transitionLaunchRestore(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdateRestoring && u.PrimaryStopVerified && u.PrimaryQuiescent && validUpdateIntent(u.Restored.Intent, u.Rollback) {
		return updateTransitionResult{phase: UpdateRestoreStarting}
	}
	return updateTransitionResult{}
}

func transitionRestoreStarted(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdateRestoreStarting && validUpdateProcess(u.Restored, u.Rollback) {
		return updateTransitionResult{phase: UpdateRestoreVerifying}
	}
	return updateTransitionResult{}
}

func transitionRestoreVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateRestoreVerifying && freshUpdateProof(u.Restored, u.Rollback, at) {
		return updateTransitionResult{phase: UpdateRestoreCommitting}
	}
	return updateTransitionResult{}
}

func transitionFinishRestored(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase != UpdateRestoreCommitting || !u.CandidateQuiescent || !freshUpdateProof(u.Restored, u.Rollback, at) {
		return updateTransitionResult{}
	}
	next := UpdateFailedRestored
	if u.AbortRequested {
		next = UpdateAborted
	}
	return updateTransitionResult{phase: next}
}

func transitionRecoveryFailed(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	switch u.Phase {
	case UpdatePreserving, UpdatePreserveCommitting:
		u.RecoveryFrom = UpdatePreserving
		return updateTransitionResult{phase: UpdateRecoveryNeeded}
	case UpdateRestoring, UpdateRestoreStarting, UpdateRestoreVerifying, UpdateRestoreCommitting:
		u.RecoveryFrom = UpdateRestoring
		return updateTransitionResult{phase: UpdateRecoveryNeeded}
	}
	return updateTransitionResult{}
}

func transitionRetryRecovery(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase != UpdateRecoveryNeeded {
		return updateTransitionResult{}
	}
	next := u.RecoveryFrom
	u.RecoveryFrom = ""
	return updateTransitionResult{phase: next}
}

func transitionRetireRestore(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase != UpdateRestoring || len(u.RetiredRestores) >= managedUpdateRestoreAttempts-1 || !freshUpdateQuiescence(u.Restored, at) || u.Restored.Quiescence.ObservedAt.Before(u.UpdatedAt) {
		return updateTransitionResult{}
	}
	u.RetiredRestores = append(u.RetiredRestores, ManagedUpdateRetiredRestore{Process: u.Restored, RetiredAt: at})
	u.Restored = ManagedUpdateProcess{}
	return updateTransitionResult{phase: u.Phase, retiredRestore: true}
}

func validUpdateIntent(i *ManagedUpdateLaunchIntent, c ManagedUpdateContract) bool {
	return i != nil && managedUpdateKey.MatchString(i.InstanceID) && updateDigest(i.OwnershipTokenHash) && i.ContractDigest == c.Digest && i.NativeIntent.ValidateIdentity() == nil && i.NativeIntent.Owner == "resource-update" && i.NativeIntent.AttemptID == i.InstanceID && i.Runtime.validate() == nil
}

// The retained copy can have a different path from the running executable.
// Its bytes and version must still match the original witnessed launch.
func validOriginalUpdateState(s ManagedServiceState, c ManagedUpdateContract) bool {
	if !filepath.IsAbs(s.ArtifactPath) || filepath.Clean(s.ArtifactPath) != s.ArtifactPath {
		return false
	}
	c.Artifact.Path = s.ArtifactPath
	return validRetainedUpdateState(s, c)
}

func validRetainedUpdateState(s ManagedServiceState, c ManagedUpdateContract) bool {
	return s.PID > 0 && s.Incarnation != "" && managedUpdateKey.MatchString(s.InstanceID) && updateDigest(s.OwnershipTokenHash) && s.ArtifactSHA256 == c.Artifact.SHA256 && s.ArtifactVersion == c.Artifact.Version && s.ArtifactPath == c.Artifact.Path && !s.StartedAt.IsZero() && s.StoppedAt == nil
}

func validUpdateProcess(p ManagedUpdateProcess, c ManagedUpdateContract) bool {
	if !validUpdateIntent(p.Intent, c) || p.State == nil || !validRetainedUpdateState(*p.State, c) || p.State.InstanceID != p.Intent.InstanceID || p.State.OwnershipTokenHash != p.Intent.OwnershipTokenHash || p.NativeRef == nil || p.NativeRef.ValidateIdentity() != nil {
		return false
	}
	return p.NativeRef.MatchesIncarnation(p.State.Incarnation) && p.NativeRef.Intent == platform.OperationIntent(p.Intent.NativeIntent) && p.NativeRef.RootPID == p.State.PID
}

func matchingUpdateProof(p *ManagedUpdateProof, s ManagedServiceState) bool {
	return p != nil && p.PID == s.PID && p.Incarnation == s.Incarnation && p.InstanceID == s.InstanceID && p.ArtifactSHA256 == s.ArtifactSHA256 && !p.ObservedAt.IsZero()
}

func freshStateUpdateProof(p *ManagedUpdateProof, s ManagedServiceState, at time.Time) bool {
	return matchingUpdateProof(p, s) && p.Ready && p.OwnedListener && !p.ObservedAt.Before(s.StartedAt) && !p.ObservedAt.After(at) && at.Sub(p.ObservedAt) <= managedUpdateProofMaxAge
}

func freshUpdateProof(p ManagedUpdateProcess, c ManagedUpdateContract, at time.Time) bool {
	return validUpdateProcess(p, c) && freshStateUpdateProof(p.Proof, *p.State, at) && managedUpdateMetricsQualified(p.Proof, c)
}

func matchingUpdateQuiescence(p ManagedUpdateProcess) bool {
	q := p.Quiescence
	if p.Intent == nil || q == nil || q.InstanceID != p.Intent.InstanceID || q.OwnershipTokenHash != p.Intent.OwnershipTokenHash || q.ObservedAt.IsZero() {
		return false
	}
	if p.State == nil {
		return q.PID == 0 && q.Incarnation == ""
	}
	return q.PID == p.State.PID && q.Incarnation == p.State.Incarnation && !q.ObservedAt.Before(p.State.StartedAt)
}

func freshUpdateQuiescence(p ManagedUpdateProcess, at time.Time) bool {
	return matchingUpdateQuiescence(p) && p.Quiescence.NativeAbsent && p.Quiescence.ProcessesAbsent && p.Quiescence.ListenerAbsent && !p.Quiescence.ObservedAt.After(at) && at.Sub(p.Quiescence.ObservedAt) <= managedUpdateProofMaxAge
}
