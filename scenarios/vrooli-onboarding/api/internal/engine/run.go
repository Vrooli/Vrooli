// Package engine makes changes. A plan and a yes to exactly that plan become a run, a
// process of its own works through it, and its journal says how far it is. There is
// one engine for all screens and commands.
package engine

import (
	"cmp"

	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
	platform "github.com/vrooli/platform-go"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/checkup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

type applyItem struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Action is what the engine does, and Value is with what. See applyEffects.
	Action       applydomain.Action `json:"action,omitempty"`
	Value        string             `json:"value,omitempty"`
	Dependencies []string           `json:"dependencies,omitempty"`
	Required     bool               `json:"required"`
	Privileged   bool               `json:"privileged,omitempty"`
	// State is what this host was observed to be in when the plan was built:
	// "satisfied", "pending", or "unknown". It is disclosure only. It is
	// deliberately excluded from planDigest, because the digest identifies
	// the selection an operator consented to, and that consent must not be
	// invalidated by the host drifting underneath it.
	State string `json:"state,omitempty"`
}

const (
	applyStateSatisfied = "satisfied"
	applyStatePending   = "pending"
	applyStateUnknown   = "unknown"
	// applyStateNotSet: nobody ever stored how this app runs. That is stored before
	// anything else, so an earlier run that stopped halfway did nothing to it.
	applyStateNotSet = "not_set"
)

type applyItemResult struct {
	applyItem
	// Library is what the library says about this item. Selection runs have none.
	Library *libraryStep     `json:"library,omitempty"`
	Outcome applyItemOutcome `json:"outcome"`
	// Disposition is the stable operator-facing vocabulary. Outcome remains
	// for compatibility with existing clients and carries execution detail.
	Disposition string `json:"disposition,omitempty"`
	Error       string `json:"error,omitempty"`
	Remediation string `json:"remediation,omitempty"`
	BlockedBy   string `json:"blocked_by,omitempty"`
	ErrorCode   string `json:"error_code,omitempty"`
	StartedAt   string `json:"started_at,omitempty"`
	CompletedAt string `json:"completed_at,omitempty"`
}

type applySource string

const (
	applyFromSelection applySource = ""
	applyFromLibrary   applySource = "library"
)

type applyRun struct {
	ID string `json:"run_id"`
	// Source says which planner made the run. A selection run ends as incomplete
	// when something required is missing; a change in the library is done when its
	// steps are.
	Source          applySource       `json:"source,omitempty"`
	Target          string            `json:"target"`
	Status          applyRunStatus    `json:"status"`
	SelectionDigest string            `json:"selection_digest"`
	StartedAt       string            `json:"started_at"`
	CompletedAt     string            `json:"completed_at,omitempty"`
	Error           string            `json:"error,omitempty"`
	Items           []applyItemResult `json:"items"`
	// Blockers name why the configuration-complete marker was withheld. An
	// empty list on a run whose status is applied means it was written.
	Blockers []readinessdomain.CompletionBlocker `json:"blockers,omitempty"`
	Degraded []readinessdomain.CompletionBlocker `json:"degraded,omitempty"`

	// RunnerPID and Heartbeat identify the process executing this run and
	// prove it is still alive.
	//
	// The run outlives the API: applying starts scenarios, and a started
	// scenario can restart this API, which used to take the in-process worker
	// with it. Ownership therefore has to be recorded rather than implied by
	// "the server that accepted the request is still up". A reader combines
	// these two fields to distinguish a run that is still working from one
	// whose executor died -- neither of which is visible from status alone,
	// because a killed executor leaves "applying" behind forever.
	RunnerPID int    `json:"runner_pid,omitempty"`
	Heartbeat string `json:"heartbeat,omitempty"`
	// CancelRequested is an asynchronous control request, not another lifecycle
	// state: the detached runner commits cancellation only between host mutations.
	CancelRequested bool `json:"cancel_requested,omitempty"`
}

// applyHeartbeatInterval is how often an executing runner restamps its
// liveness, and staleApplyHeartbeat is how long a reader waits before it stops
// believing a run is still working. The gap between them absorbs a slow item
// and a slow filesystem without declaring a healthy run dead.
const (
	applyHeartbeatInterval = 5 * time.Second
	staleApplyHeartbeat    = 90 * time.Second
)

var applyRuns = struct {
	sync.RWMutex
	items map[string]applyRun
}{items: map[string]applyRun{}}

// persistApplyRunUpdate is the durable write seam for run progress. The normal
// owner is the atomic JSON writer; recovery tests can inject storage loss at
// the exact pre-effect boundary through this seam.
var persistApplyRunUpdate = persistApplyRun

var privilegedApplyAuditMu sync.Mutex

type privilegedApplyAudit struct {
	Executable string
	Args       []string
	Outcome    string
}

func (a privilegedApplyAudit) write() error {
	path, err := installation.SettingsPath()
	if err != nil {
		return err
	}
	path = filepath.Join(filepath.Dir(path), "audit", "onboarding-privileged.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	privilegedApplyAuditMu.Lock()
	defer privilegedApplyAuditMu.Unlock()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	return json.NewEncoder(file).Encode(struct {
		Executable string   `json:"executable"`
		Args       []string `json:"args"`
		Outcome    string   `json:"outcome"`
	}{a.Executable, a.Args, a.Outcome})
}

func applyRunPath(id string) (string, error) {
	if !validApplyRunID(id) {
		return "", fmt.Errorf("invalid apply run id %q", id)
	}
	statePath, err := installation.SettingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(statePath), "apply-runs", id+".json"), nil
}

// validApplyRunID limits durable journal names to the opaque IDs produced by
// the apply owner. Treat an ID as one filename segment on every platform.
func validApplyRunID(id string) bool {
	if id == "" || strings.TrimSpace(id) != id {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func persistApplyRun(run applyRun) error {
	if !run.Status.Persistable() {
		return fmt.Errorf("refusing to persist invalid apply run status %q", run.Status)
	}
	for index, item := range run.Items {
		if !item.Outcome.Valid() {
			return fmt.Errorf("refusing to persist apply run with invalid item outcome at index %d: %q", index, item.Outcome)
		}
	}
	path, err := applyRunPath(run.ID)
	if err != nil {
		return err
	}
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return storage.WriteFileAtomic(path, append(data, '\n'), storage.SecretFilePerm)
}

// decodeApplyRunJournal is the single validation boundary for durable run
// records. Unknown lifecycle values cannot be treated as resolved work by a
// newer replay decision, so readers reject them instead of guessing.
func decodeApplyRunJournal(expectedID string, data []byte) (applyRun, error) {
	if !validApplyRunID(expectedID) {
		return applyRun{}, fmt.Errorf("invalid apply run id %q", expectedID)
	}
	var run applyRun
	if err := json.Unmarshal(data, &run); err != nil {
		return applyRun{}, fmt.Errorf("decode apply run %s: %w", expectedID, err)
	}
	if run.ID != expectedID {
		return applyRun{}, fmt.Errorf("apply run journal %s contains mismatched id %q", expectedID, run.ID)
	}
	if !run.Status.Valid() {
		return applyRun{}, fmt.Errorf("apply run journal %s contains unknown status %q", expectedID, run.Status)
	}
	for index, item := range run.Items {
		if !item.Outcome.Valid() {
			return applyRun{}, fmt.Errorf("apply run journal %s contains unknown item outcome at index %d: %q", expectedID, index, item.Outcome)
		}
	}
	return run, nil
}

func loadPersistedApplyRun(id string) (applyRun, error) {
	path, err := applyRunPath(id)
	if err != nil {
		return applyRun{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return applyRun{}, err
	}
	return decodeApplyRunJournal(id, data)
}

func updateApplyRun(run applyRun) error {
	for index := range run.Items {
		run.Items[index].Disposition = applyDisposition(run.Items[index].Outcome)
	}
	if err := persistApplyRunProgress(run); err != nil {
		transitionErr := run.TransitionStatus(applyRunIndeterminate)
		run.Error = fmt.Sprintf("durable apply state could not be persisted: %v", err)
		applyRuns.Lock()
		applyRuns.items[run.ID] = run
		applyRuns.Unlock()
		if transitionErr != nil {
			return errors.Join(err, transitionErr)
		}
		return err
	}
	applyRuns.Lock()
	applyRuns.items[run.ID] = run
	applyRuns.Unlock()
	return nil
}

func applyDisposition(outcome applyItemOutcome) string {
	switch outcome {
	case "applied":
		return "applied"
	case "already_satisfied":
		return "already_present"
	case "not_applicable":
		return "not_applicable"
	case "blocked", "failed", "timed_out", "needs_elevation":
		return "blocked"
	case "skipped_self", "pending", "applying":
		return "skipped"
	default:
		return "blocked"
	}
}

// applyRunSnapshot reads a run, preferring the persisted copy.
//
// The order matters and it used to be the other way round. The run is executed
// by a separate process now, so this process's map is not a cache of the run --
// it is a snapshot of the run as it looked when this process last touched it,
// which for an accepted run is the moment before any work happened. Serving
// that would report "pending" for the entire life of a run that was in fact
// progressing on disk the whole time.
func applyRunSnapshot(id string) (applyRun, bool) {
	if persisted, err := loadPersistedApplyRun(id); err == nil {
		return persisted, true
	} else if !os.IsNotExist(err) {
		// An unreadable/corrupt journal is not evidence that the cached copy is
		// current. Returning it could hide an effect committed by the runner.
		return applyRun{}, false
	}
	// A pre-persistence in-memory snapshot is useful only while the journal is
	// absent. Once a file exists, only that durable record can establish state.
	applyRuns.RLock()
	run, ok := applyRuns.items[id]
	applyRuns.RUnlock()
	return run, ok
}

func newApplyRun(source applySource, target, digest string) applyRun {
	now := installation.Now().UTC()
	return applyRun{ID: fmt.Sprintf("apply-%d", now.UnixNano()), Source: source, Target: target, Status: applyRunPending, SelectionDigest: digest, StartedAt: now.Format(time.RFC3339)}
}

func buildApplyRun(ctx context.Context, plan applydomain.Plan) (applyRun, error) {
	now := installation.Now()
	run := newApplyRun(applyFromSelection, plan.Target, plan.Digest)
	for _, planned := range plan.Items {
		item := toApplyItem(planned)
		outcome := applyItemPending
		switch item.State {
		case applyStateSatisfied:
			outcome = applyItemAlreadySatisfied
		case "not_applicable":
			outcome = applyItemNotApplicable
		}
		result := applyItemResult{applyItem: item, Outcome: outcome}
		if outcome == applyItemAlreadySatisfied {
			result.CompletedAt = now.UTC().Format(time.RFC3339)
		}
		run.Items = append(run.Items, result)
		if outcome == applyItemNotApplicable {
			if err := run.Items[len(run.Items)-1].TransitionOutcome(applyItemNotApplicable); err != nil {
				return applyRun{}, fmt.Errorf("mark item %s not applicable: %w", item.ID, err)
			}
		}
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return applyRun{}, err
	}
	if state.Completion != nil && state.Completion.SelectionDigest == run.SelectionDigest {
		if err := run.TransitionStatus(applyRunAlreadySatisfied); err != nil {
			return applyRun{}, fmt.Errorf("mark apply run already satisfied: %w", err)
		}
		run.CompletedAt = installation.Now().UTC().Format(time.RFC3339)
		for i := range run.Items {
			if run.Items[i].Outcome != applyItemNotApplicable {
				if err := run.Items[i].TransitionOutcome(applyItemAlreadySatisfied); err != nil {
					return applyRun{}, fmt.Errorf("mark item %s already satisfied: %w", run.Items[i].ID, err)
				}
				run.Items[i].CompletedAt = run.CompletedAt
			}
		}
	}
	return run, nil
}

func executeApplyRun(ctx context.Context, run applyRun) error {
	if run.Status == applyRunAlreadySatisfied {
		return updateApplyRun(run)
	}
	lockPath, err := applyTargetLockPath(run.Target)
	if err != nil {
		if transitionErr := run.TransitionStatus(applyRunIndeterminate); transitionErr != nil {
			return transitionErr
		}
		run.Error = err.Error()
		return errors.Join(err, updateApplyRun(run))
	}
	release, err := platform.AcquireFileLockContext(ctx, lockPath)
	if err != nil {
		if transitionErr := run.TransitionStatus(applyRunIndeterminate); transitionErr != nil {
			return transitionErr
		}
		run.Error = fmt.Sprintf("acquire target apply ownership: %v", err)
		return errors.Join(err, updateApplyRun(run))
	}
	defer release()
	if err := run.TransitionStatus(applyRunApplying); err != nil {
		return err
	}
	if err := updateApplyRun(run); err != nil {
		return err
	}
	failed := map[string]error{}
	for i := range run.Items {
		if current, ok := applyRunSnapshot(run.ID); ok && current.CancelRequested {
			if err := run.TransitionStatus(applyRunCancelled); err != nil {
				return err
			}
			run.Error = "apply cancellation requested; no further items were started"
			run.CompletedAt = installation.Now().UTC().Format(time.RFC3339)
			return updateApplyRun(run)
		}
		item := run.Items[i].applyItem
		if run.Items[i].Outcome == applyItemNotApplicable || run.Items[i].Outcome == applyItemAlreadySatisfied {
			if err := updateApplyRun(run); err != nil {
				return err
			}
			continue
		}
		for _, dependency := range item.Dependencies {
			if dependencyErr, ok := failed[dependency]; ok {
				if err := run.Items[i].TransitionOutcome(applyItemBlocked); err != nil {
					return err
				}
				run.Items[i].BlockedBy = dependency
				run.Items[i].Error = dependencyErr.Error()
				run.Items[i].Remediation = "resolve the blocking dependency, then re-run setup"
				failed[item.ID] = fmt.Errorf("blocked by %s", dependency)
				if err := updateApplyRun(run); err != nil {
					return err
				}
				continue
			}
		}
		if run.Items[i].Outcome == applyItemBlocked {
			continue
		}
		// Starting this scenario means stopping it first, and this code is
		// running inside it. The apply would kill the process mid-run: the
		// person's screen loses the API it is asking, the run never reaches
		// a terminal state, and the remaining items never execute. Skipping is
		// not a compromise here -- the scenario is demonstrably already running,
		// because it is answering this request.
		if item.Action == applydomain.SetMode && item.Name == installation.ScenarioName {
			if err := run.Items[i].TransitionOutcome(applyItemSkippedSelf); err != nil {
				return err
			}
			run.Items[i].Remediation = "already running; onboarding does not restart itself mid-apply, because that would stop the process serving this run"
			if err := updateApplyRun(run); err != nil {
				return err
			}
			continue
		}
		// Publish the in-flight item before executing it. Until this, the run
		// record only ever carried finished work, so a client polling a long
		// step could not tell "still working" from "wedged": a five-minute
		// scenario start and a hang produced byte-identical output.
		if err := run.Items[i].TransitionOutcome(applyItemApplying); err != nil {
			return err
		}
		run.Items[i].StartedAt = installation.Now().UTC().Format(time.RFC3339)
		if err := updateApplyRun(run); err != nil {
			// Do not begin a host effect until its applying intent is durable.
			return err
		}

		if err := executeApplyItem(ctx, item); err != nil {
			nextOutcome := applyItemFailed
			if errors.Is(err, context.DeadlineExceeded) {
				nextOutcome = applyItemTimedOut
			}
			var elevationErr *needsElevationError
			if errors.As(err, &elevationErr) {
				nextOutcome = applyItemNeedsElevation
				run.Items[i].ErrorCode = "needs_elevation"
				run.Items[i].Remediation = "run `vrooli setup --sudo-mode=ask` to provision the exact grant, then re-run onboarding apply"
			}
			run.Items[i].Error = err.Error()
			run.Items[i].CompletedAt = installation.Now().UTC().Format(time.RFC3339)
			if run.Items[i].Remediation == "" {
				run.Items[i].Remediation = "inspect the control-plane error, correct the host, then re-run setup"
			}
			if err := run.Items[i].TransitionOutcome(nextOutcome); err != nil {
				return err
			}
			failed[item.ID] = err
		} else {
			if err := run.Items[i].TransitionOutcome(applyItemApplied); err != nil {
				return err
			}
			run.Items[i].CompletedAt = installation.Now().UTC().Format(time.RFC3339)
		}
		if err := updateApplyRun(run); err != nil {
			// The persisted applying item is the honest recovery state after an
			// effect with an unknown receipt. Stop before starting another item.
			return err
		}
	}
	if len(failed) > 0 {
		if err := run.TransitionStatus(applyRunPartiallyApplied); err != nil {
			return err
		}
		run.CompletedAt = installation.Now().UTC().Format(time.RFC3339)
		return updateApplyRun(run)
	}
	if run.Source == applyFromSelection {
		return completeSelection(ctx, run)
	}
	if err := run.TransitionStatus(applyRunApplied); err != nil {
		return err
	}
	run.CompletedAt = installation.Now().UTC().Format(time.RFC3339)
	return updateApplyRun(run)
}

// completeSelection ends a selection run whose every item worked. Every item
// working says that the changes were made. It says nothing about a missing key, so
// the run ends as incomplete, with what is missing, until nothing required is.
func completeSelection(ctx context.Context, run applyRun) error {
	end := func(status applyRunStatus, problem error) error {
		if err := run.TransitionStatus(status); err != nil {
			return err
		}
		if problem != nil {
			run.Error = problem.Error()
		}
		run.CompletedAt = installation.Now().UTC().Format(time.RFC3339)
		return updateApplyRun(run)
	}
	readiness, err := checkup.Settled(ctx, run.Target)
	if err != nil {
		run.Blockers = []readinessdomain.CompletionBlocker{{
			Kind:        "readiness",
			Name:        "readiness",
			Reason:      "readiness could not be computed, so completion cannot be claimed",
			Remediation: "Resolve the reported condition, then try again.",
		}}
		return end(applyRunConfigurationIncomplete, err)
	}
	assessment := checkup.Assess(readiness, undone(run)...)
	run.Blockers, run.Degraded = assessment.Blockers, assessment.Degraded
	if len(assessment.Blockers) > 0 {
		return end(applyRunConfigurationIncomplete, nil)
	}
	if err := checkup.MarkSetUp(ctx, run.SelectionDigest); err != nil {
		return end(applyRunPartiallyApplied, err)
	}
	return end(applyRunApplied, nil)
}

func startApply(ctx context.Context, request applydomain.StartRequest) (applydomain.Run, error) {
	run, err := admitApply(ctx, request)
	if err != nil {
		return applydomain.Run{}, err
	}
	run, err = launchApplyRun(ctx, run)
	return toApplyDomainRun(run), err
}

// launchApplyRun hands an admitted run to a process of its own. Executing it here
// would tie it to this API's lifetime, and a change can restart this API. A run
// that already started is returned as it is. Admission has written the run down;
// writing it again here could undo what its own process has written since.
func launchApplyRun(ctx context.Context, run applyRun) (applyRun, error) {
	if run.Status != applyRunPending {
		return run, nil
	}
	err := Spawn(context.WithoutCancel(ctx), run.ID)
	if err == nil {
		return run, nil
	}
	// A retry can fail to start its own process while an earlier handoff
	// already owns this run. Only the unclaimed, still-pending journal is
	// ours to fail. Hold the same lock as Run through that decision.
	release, acquired, claimErr := tryClaimApplyRunner(run.ID)
	if claimErr != nil {
		return run, errors.Join(err, claimErr)
	}
	if acquired {
		defer release()
	}
	latest, readErr := loadPersistedApplyRun(run.ID)
	if readErr != nil {
		return run, errors.Join(err, readErr)
	}
	if !acquired || latest.Status != applyRunPending || latest.RunnerPID != 0 {
		return latest, nil
	}
	run = latest
	if transitionErr := run.TransitionStatus(applyRunFailed); transitionErr != nil {
		return applyRun{}, errors.Join(err, transitionErr)
	}
	remediation := "Start vrooli-onboarding again, then try again."
	if isRunnerDiskFull(err) {
		remediation = "Free up space in this account and try the change again."
	}
	run.Error = err.Error()
	run.CompletedAt = installation.Now().UTC().Format(time.RFC3339)
	run.Blockers = []readinessdomain.CompletionBlocker{{
		Kind:        "apply",
		Name:        "apply-runner",
		Reason:      "the apply run could not be started: " + err.Error(),
		Remediation: remediation,
	}}
	return run, errors.Join(err, updateApplyRun(run))
}

func getApplyRun(_ context.Context, id string) (applydomain.Run, error) {
	run, ok := applyRunSnapshot(strings.TrimSpace(id))
	if !ok {
		return applydomain.Run{}, fmt.Errorf("apply run %s not found", id)
	}
	// A run whose executor died must not keep reporting "applying" to a client
	// that will then poll it forever.
	return toApplyDomainRun(observedRun(run)), nil
}

func cancelApply(_ context.Context, id string) (applydomain.Run, error) {
	id = strings.TrimSpace(id)
	run, err := mutatePersistedApplyRun(id, func(run *applyRun) error {
		if !run.Status.Terminal() {
			run.CancelRequested = true
		}
		return nil
	})
	if err != nil {
		if os.IsNotExist(err) {
			return applydomain.Run{}, fmt.Errorf("apply run %s not found", id)
		}
		return applydomain.Run{}, fmt.Errorf("persist cancellation request: %w", err)
	}
	return toApplyDomainRun(run), nil
}

func toApplyDomainItem(item applyItem) applydomain.Item {
	return applydomain.Item{ID: item.ID, Kind: item.Kind, Name: item.Name, Action: item.Action, Value: item.Value, Dependencies: item.Dependencies, Required: item.Required, Privileged: item.Privileged, ObservedState: item.State}
}

func toApplyItem(item applydomain.Item) applyItem {
	return applyItem{ID: item.ID, Kind: item.Kind, Name: item.Name, Action: item.Action, Value: item.Value, Dependencies: item.Dependencies, Required: item.Required, Privileged: item.Privileged, State: item.ObservedState}
}

func toApplyDomainRun(run applyRun) applydomain.Run {
	result := applydomain.Run{ID: run.ID, Status: string(run.Status), SelectionDigest: run.SelectionDigest, StartedAt: run.StartedAt, CompletedAt: run.CompletedAt, Error: run.Error, RunnerPID: run.RunnerPID, Heartbeat: run.Heartbeat}
	result.Steps = make([]applydomain.Step, 0, len(run.Items))
	for _, item := range run.Items {
		result.Steps = append(result.Steps, applydomain.Step{Item: toApplyDomainItem(item.applyItem), State: string(item.Outcome), LegacyOutcome: string(item.Outcome), Disposition: item.Disposition, Error: item.Error, Remediation: item.Remediation, BlockedBy: item.BlockedBy, ErrorCode: item.ErrorCode, StartedAt: item.StartedAt, CompletedAt: item.CompletedAt})
	}
	result.Blockers = make([]applydomain.Blocker, 0, len(run.Blockers))
	for _, blocker := range run.Blockers {
		result.Blockers = append(result.Blockers, applydomain.Blocker{Kind: blocker.Kind, Name: blocker.Name, Reason: blocker.Reason, Remediation: blocker.Remediation})
	}
	result.Degraded = make([]applydomain.Blocker, 0, len(run.Degraded))
	for _, blocker := range run.Degraded {
		result.Degraded = append(result.Degraded, applydomain.Blocker{Kind: blocker.Kind, Name: blocker.Name, Reason: blocker.Reason, Remediation: blocker.Remediation})
	}
	return result
}

func (r applyRun) MarshalJSON() ([]byte, error) {
	type plain applyRun
	return json.Marshal(plain(r))
}

// undone is what this run was asked for and did not do.
func undone(run applyRun) []readinessdomain.CompletionBlocker {
	var blockers []readinessdomain.CompletionBlocker
	for _, item := range run.Items {
		if item.Outcome == "applied" || item.Outcome == "already_satisfied" || item.Outcome == "not_applicable" {
			continue
		}
		blockers = append(blockers, readinessdomain.CompletionBlocker{
			Kind:        "apply",
			Name:        item.Kind + ":" + item.Name,
			Reason:      "the apply item reported " + string(item.Outcome),
			Remediation: cmp.Or(item.Remediation, "Repair what is named, then try again."),
		})
	}
	return blockers
}

// Selection is the engine as the screens and commands use it that apply all
// saved choices at once.
func Selection() applydomain.Service {
	return applydomain.Service{Start: startApply, Cancel: cancelApply, Review: reviewApply, Get: getApplyRun, Plan: getApplyPlan}
}
