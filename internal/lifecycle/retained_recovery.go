package lifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/lifecycle/retainedruntime"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/tuning"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// A completed stop step carries the pre-cutover observation. It is evidence,
// never authority to signal, bypass a fence or replace another generation.
const retainedCutoverEvidence = "retained_cutover_v1"

type retainedCutover struct {
	Prior       retainedruntime.Selection `json:"prior"`
	CandidateID string                    `json:"candidate_id"`
	InstanceID  string                    `json:"instance_id"`
	Generation  int64                     `json:"generation"`
	StartID     string                    `json:"start_id"`
	Fence       *retainedFenceProof       `json:"fence,omitempty"`
}

type retainedFenceProof struct {
	ProviderID  string                             `json:"provider_id"`
	Revision    int64                              `json:"revision"`
	Persistence commonv1.LifecycleFencePersistence `json:"persistence"`
	Interlock   string                             `json:"interlock"`
	TokenDigest string                             `json:"token_digest"`
}

func fenceTokenDigest(token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
}

func supportsRetainedRecovery(opts StartOptions) bool {
	return !opts.ForceLifecycle && !opts.ForceSetup && !opts.DemandManaged && !opts.AcceptCredentialLoss &&
		opts.InstanceStorageRoot == "" && len(opts.VariantDependencies) == 0
}

func interruptedRetainedCutover(op *scenarioruntime.StartOperation, opts StartOptions) bool {
	if opts.stopFirst || opts.RetainedReleaseID != "" || opts.ExpectedRetainedReleaseID != "" || op == nil ||
		op.Status != scenarioruntime.StartOperationStatusAbandoned || op.Operation != lifecycleOperationRestart {
		return false
	}
	for _, step := range op.Steps() {
		if step.Name == startStepStop && step.Evidence[retainedCutoverEvidence] != "" {
			return true
		}
	}
	return false
}

func (r *Runner) observeRetainedCutover(name string, opts StartOptions, change retainedruntime.SelectionChange) (*retainedCutover, error) {
	if !change.RetainedReplacement() || !opts.stopFirst || !supportsRetainedRecovery(opts) || isExecutionOwner(name) {
		return nil, nil
	}
	ctx := ctxOrBackground(opts.Context)
	item, err := r.loadScenarioVariant(name, opts.CustomPath, opts.Variant)
	if err != nil {
		return nil, err
	}
	prior := change.Previous()
	release, err := r.verifyRuntimeSelection(ctx, item, prior)
	if err != nil {
		return nil, err
	}
	item, err = r.bindRetainedRuntime(item, release)
	if err != nil {
		return nil, err
	}
	item.RetainedSelectionOperationID = prior.OperationID
	view, err := r.lookupRegistryRuntime(ctx, item)
	if err != nil {
		return nil, err
	}
	in := view.Instance
	if !view.Authoritative || in.Status != scenarioruntime.StatusRunning || in.Generation < 1 || in.InstanceID == "" ||
		in.StartOperationID == "" || in.RuntimeReleaseID != prior.ReleaseID || in.RuntimeReleaseOperationID != prior.OperationID ||
		in.SupervisionPolicy != scenarioruntime.SupervisionPolicyManaged || filepath.Clean(in.WorkingDir) != filepath.Clean(release.RuntimeDir) ||
		!validRetainedReleaseIdentity(prior.ReleaseID, in.BuildIdentity) || !r.registryRuntimeServingHealthy(ctx, item, view, true) {
		return nil, fmt.Errorf("prior runtime lacks exact healthy serving identity")
	}
	return &retainedCutover{Prior: prior, CandidateID: opts.RetainedReleaseID, InstanceID: in.InstanceID, Generation: in.Generation, StartID: in.StartOperationID}, nil
}

func (rec *startOperationRecorder) recordRetainedStop(c *retainedCutover, fence *providerFence) error {
	if c == nil {
		return nil
	}
	if rec == nil || rec.store == nil {
		return errors.New("retained stop requires a durable operation record")
	}
	if fence != nil {
		c.Fence = &retainedFenceProof{ProviderID: fence.providerInstanceID, Revision: fence.revision, Persistence: fence.persistence, Interlock: fence.interlock, TokenDigest: fenceTokenDigest(fence.token)}
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	for i := range rec.steps {
		step := &rec.steps[i]
		if step.Name == startStepStop && step.Status == scenarioruntime.StartStepDone {
			if step.Evidence == nil {
				step.Evidence = map[string]string{}
			}
			step.Evidence[retainedCutoverEvidence] = string(data)
			rec.flush()
			if rec.store == nil {
				return errors.New("could not persist retained stop evidence")
			}
			return nil
		}
	}
	return errors.New("retained stop has no completed operation step")
}

// A fresh controller may resume on new start demand only. A prior operation
// alone cannot trigger a launch. Require the latest operation and the actual
// runtime generations to agree, independently of the saved stop observation.
func (r *Runner) retainedRecoveryOptions(ctx context.Context, op scenarioruntime.StartOperation, opts StartOptions) (StartOptions, error) {
	var c retainedCutover
	for _, step := range op.Steps() {
		if step.Name == startStepStop && step.Status == scenarioruntime.StartStepDone && step.Evidence[retainedCutoverEvidence] != "" {
			if err := json.Unmarshal([]byte(step.Evidence[retainedCutoverEvidence]), &c); err != nil {
				return opts, err
			}
		}
	}
	if c.Prior.Scenario != op.Scenario || c.Prior.Variant != op.Variant || c.Prior.OperationID == "" || c.Generation <= 0 || c.StartID == "" ||
		c.CandidateID == "" || c.CandidateID == c.Prior.ReleaseID || (c.Fence != nil) != (op.FenceOperationID != "") || op.Operation != lifecycleOperationRestart {
		return opts, errors.New("retained recovery lacks an exact completed stop checkpoint")
	}
	if f := c.Fence; f != nil && (f.ProviderID == "" || len(f.TokenDigest) != sha256.Size*2 || f.Revision <= 0) {
		return opts, errors.New("incomplete retained provider proof")
	}
	if err := r.verifyRecoveryVacancy(ctx, op, c); err != nil {
		return opts, err
	}
	selection, err := r.runtimeReleaseStore().ReadSelection(op.Scenario, op.Variant)
	if err != nil {
		return opts, err
	}
	if selection != c.Prior {
		if op.Status != scenarioruntime.StartOperationStatusAbandoned {
			return opts, retainedruntime.ErrSelectionConflict
		}
		change, err := r.runtimeReleaseStore().ResumeChange(ctx, c.Prior, c.CandidateID, op.OperationID)
		if err != nil {
			return opts, err
		}
		if _, err = r.restoreRuntimeSelection(ctx, change, opts.CustomPath); err != nil {
			return opts, err
		}
	}
	recovery := StartOptions{
		Context: ctx, Variant: op.Variant, CustomPath: opts.CustomPath,
		recoveryOf: op.OperationID, recoverySelection: c.Prior, priorStartOperation: &op,
		providerFenceOperationID: op.FenceOperationID,
		restartAfterStop:         true, reuseDependencyStateAfterStop: true,
	}
	// A fresh caller may have advertised its exact start ID under the lock.
	// A same-controller failure must always obtain a distinct operation ID.
	if op.Status == scenarioruntime.StartOperationStatusAbandoned {
		recovery.lifecycleOperationID = opts.lifecycleOperationID
	}
	if f := c.Fence; f != nil {
		recovery.providerFence = &providerFence{
			scenario: op.Scenario, operationID: op.FenceOperationID, providerInstanceID: f.ProviderID,
			revision: f.Revision, interlock: f.Interlock, persistence: f.Persistence,
			active: true, recoveryTokenDigest: f.TokenDigest,
		}
	}
	return recovery, nil
}

func (r *Runner) verifyRecoveryVacancy(ctx context.Context, op scenarioruntime.StartOperation, c retainedCutover) error {
	deps := r.runtimeDeps()
	store, err := deps.runtimeRegistry(ctx, r.Home)
	if err != nil {
		return err
	}
	defer store.Close()
	latest, err := store.GetLatestStartOperation(ctx, op.Scenario, op.Variant)
	if err != nil {
		return err
	}
	if latest.OperationID != op.OperationID || latest.FenceOperationID != op.FenceOperationID || latest.StepsJSON != op.StepsJSON ||
		latest.Operation != op.Operation || latest.Scenario != op.Scenario || latest.Variant != op.Variant ||
		EvaluateStartOperation(latest, deps.isPIDRunning, deps.now(), nil).Status != op.Status ||
		(op.Status != scenarioruntime.StartOperationStatusFailed && op.Status != scenarioruntime.StartOperationStatusAbandoned) {
		return errors.New("retained recovery superseded or controller still active")
	}
	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{Scenario: op.Scenario, Variant: op.Variant})
	if err != nil {
		return err
	}
	found := false
	for _, in := range instances {
		if scenarioruntime.IsActiveInstanceStatus(in.Status) {
			return errors.New("retained recovery blocked by active owner")
		}
		if in.Generation < c.Generation {
			continue
		}
		if in.Generation == c.Generation {
			if in.InstanceID != c.InstanceID || in.Status != scenarioruntime.StatusStopped || in.StartOperationID != c.StartID ||
				in.RuntimeReleaseID != c.Prior.ReleaseID || in.RuntimeReleaseOperationID != c.Prior.OperationID {
				return errors.New("prior stopped generation mismatch")
			}
			found = true
		} else if in.Generation != c.Generation+1 || in.Status != scenarioruntime.StatusFailed || in.RuntimeReleaseID != c.CandidateID ||
			in.RuntimeReleaseOperationID != op.OperationID || in.StartOperationID != op.OperationID {
			return errors.New("retained recovery conflicts with a newer generation")
		}
		refs, err := store.ListProcessRefs(ctx, in.InstanceID)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			if ref.PID == nil || *ref.PID <= 0 || deps.isPIDRunning(*ref.PID) {
				return errors.New("retained recovery cannot prove process exit")
			}
		}
		claims, err := store.ListPortClaims(ctx, scenarioruntime.PortClaimFilter{InstanceID: in.InstanceID})
		if err != nil {
			return err
		}
		for _, claim := range claims {
			if scenarioruntime.IsActivePortClaimStatus(claim.Status) {
				return errors.New("retained recovery conflicts with active port claims")
			}
		}
	}
	if !found {
		return errors.New("prior stopped generation is missing")
	}
	records, err := deps.readScenarioRecords(r.Home, (scenarioruntime.InstanceKey{Scenario: op.Scenario, Variant: op.Variant}).Slug())
	if err != nil {
		return err
	}
	if len(records) > 0 {
		return errors.New("retained recovery found unresolved process records")
	}
	return ctx.Err()
}

// One separately admitted attempt under the same lock. The original failed
// record is already immutable. Recovery never selects a new candidate.
func (r *Runner) relaunchRetained(op scenarioruntime.StartOperation, opts StartOptions) (Result, error) {
	ctx, cancel := context.WithTimeout(ctxOrBackground(opts.Context), tuning.LifecycleOperationTimeout())
	defer cancel()
	recovery, err := r.retainedRecoveryOptions(ctx, op, opts)
	if err != nil {
		return Result{}, err
	}
	recovery.lifecycleLogRunID = lifecycleRunID(r.runtimeDeps().now().UTC())
	return r.startAttemptLocked(op.Scenario, recovery, newStartSession(ctx))
}
