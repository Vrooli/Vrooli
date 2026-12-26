package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	driverexec "workspace-sandbox/internal/driver/exec"
	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/types"
)

type DisposableScenarioManager struct {
	store        disposableScenarioStore
	starter      process.Starter
	inspectChild func(types.DisposableScenarioChild) process.ChildGroupState
}

func NewDisposableScenarioManager(store disposableScenarioStore, starter process.Starter) *DisposableScenarioManager {
	return NewDisposableScenarioManagerWithChildInspector(store, starter, process.InspectDisposableChild)
}

func NewDisposableScenarioManagerWithChildInspector(store disposableScenarioStore, starter process.Starter, inspect func(types.DisposableScenarioChild) process.ChildGroupState) *DisposableScenarioManager {
	if inspect == nil {
		inspect = func(types.DisposableScenarioChild) process.ChildGroupState { return process.ChildGroupUnknown }
	}
	return &DisposableScenarioManager{store: store, starter: starter, inspectChild: inspect}
}

// ReconcileAfterRestart applies the new API process boundary. The process
// tracker is intentionally volatile and has no owned handles from the prior
// server incarnation, so live or ambiguous children stay indeterminate. A
// durable identity may prove that its complete process group is absent.
func (m *DisposableScenarioManager) ReconcileAfterRestart(ctx context.Context) (int64, error) {
	if m == nil || m.store == nil {
		return 0, fmt.Errorf("disposable scenario store is unavailable")
	}
	candidates, err := m.store.ListRestartCandidates(ctx)
	if err != nil {
		return 0, err
	}
	var changed int64
	for _, instance := range candidates {
		status := types.DisposableScenarioIndeterminate
		if instance.Child.Valid() && m.inspectChild(*instance.Child) == process.ChildGroupAbsent {
			// The exact recorded group has no members. This proves the child is
			// stopped, not that setup succeeded; Apply/readiness still owns that
			// separate decision.
			status = types.DisposableScenarioStopped
		}
		var applied bool
		if status == types.DisposableScenarioStopped {
			applied, err = m.store.SetConfirmedChildStopped(ctx, instance)
		} else {
			applied, err = m.store.SetRestartStatus(ctx, instance, status)
		}
		if err != nil {
			return changed, fmt.Errorf("reconcile disposable scenario %s after restart: %w", instance.Scenario, err)
		}
		if applied {
			changed++
		}
	}
	return changed, nil
}

// RecordStartedChild captures durable process-group identity before the
// lifecycle owner reports a launch as running. A caller must already have
// persisted the starting state; unsupported hosts fail without accepting an
// unidentifiable child.
func (m *DisposableScenarioManager) RecordStartedChild(ctx context.Context, sandboxID uuid.UUID, scenario string, pid int) error {
	if m == nil || m.store == nil {
		return fmt.Errorf("disposable scenario store is unavailable")
	}
	child, err := process.CaptureDisposableChild(pid)
	if err != nil {
		return fmt.Errorf("capture disposable scenario child identity: %w", err)
	}
	if err := m.store.RecordChild(ctx, sandboxID, scenario, child); err != nil {
		return err
	}
	return nil
}

// RecordBlockedIntent persists the sandbox-derived instance identity and its
// containment block as one owner operation. Both the public sandbox route and
// the authenticated private lifecycle route use this before returning; neither
// may drift into a launch path that bypasses the same fail-closed record.
func (m *DisposableScenarioManager) RecordBlockedIntent(ctx context.Context, sb *types.Sandbox, scenarioName, stateBase string) (*types.DisposableScenarioInstance, error) {
	if m == nil || m.store == nil {
		return nil, fmt.Errorf("disposable scenario store is unavailable")
	}
	instance, err := types.DeriveDisposableScenarioInstance(sb, scenarioName, stateBase)
	if err != nil {
		return nil, err
	}
	instance.Status = types.DisposableScenarioPending
	existing, err := m.store.Get(ctx, instance.SandboxID, instance.Scenario)
	if err == nil {
		// Preserve historical output identity for records that may have
		// launched. Never migrate a possibly-used source/output path into a
		// new root merely because a retry arrived after restart.
		if existing.BuildOutputRoot != instance.BuildOutputRoot &&
			existing.Status != types.DisposableScenarioPending &&
			existing.Status != types.DisposableScenarioBlocked {
			instance.BuildOutputRoot = existing.BuildOutputRoot
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read disposable scenario identity before retry: %w", err)
	}
	stored, err := m.store.Ensure(ctx, instance)
	if err != nil {
		return nil, err
	}
	switch stored.Status {
	case types.DisposableScenarioBlocked, types.DisposableScenarioIndeterminate, types.DisposableScenarioStopped:
		return stored, nil
	case types.DisposableScenarioPending:
		if err := m.store.SetStatus(ctx, sb.ID, scenarioName, types.DisposableScenarioBlocked); err != nil {
			return nil, fmt.Errorf("persist containment block: %w", err)
		}
		stored.Status = types.DisposableScenarioBlocked
	case types.DisposableScenarioStarting, types.DisposableScenarioRunning, types.DisposableScenarioStopping:
		if err := m.store.SetStatus(ctx, sb.ID, scenarioName, types.DisposableScenarioIndeterminate); err != nil {
			return nil, fmt.Errorf("persist indeterminate disposable scenario state: %w", err)
		}
		stored.Status = types.DisposableScenarioIndeterminate
	default:
		return nil, fmt.Errorf("unsupported disposable scenario status %q; refusing new start intent", stored.Status)
	}
	return stored, nil
}

func (m *DisposableScenarioManager) StopInstance(ctx context.Context, instance types.DisposableScenarioInstance) error {
	if m == nil || m.store == nil {
		return fmt.Errorf("disposable scenario store is unavailable")
	}
	stored, err := m.store.Get(ctx, instance.SandboxID, instance.Scenario)
	if err != nil {
		return fmt.Errorf("read disposable scenario before stop: %w", err)
	}
	if stored.Status == types.DisposableScenarioStopped {
		return nil
	}
	if stored.Status == types.DisposableScenarioPending || stored.Status == types.DisposableScenarioBlocked {
		if stored.Child != nil {
			return fmt.Errorf("never-started disposable scenario has a persisted child identity; refusing teardown")
		}
		// These states establish that no contained scenario child was launched.
		// Teardown must not proxy a host `scenario stop` for an identity that
		// only records a fail-closed start intent.
		if err := m.store.SetStatus(ctx, stored.SandboxID, stored.Scenario, types.DisposableScenarioStopped); err != nil {
			return fmt.Errorf("persist stop for never-started disposable scenario: %w", err)
		}
		return nil
	}
	if stored.Child != nil {
		if stored.Child.Valid() && m.inspectChild(*stored.Child) == process.ChildGroupAbsent {
			applied, err := m.store.SetConfirmedChildStopped(ctx, *stored)
			if err != nil {
				return fmt.Errorf("persist confirmed child absence: %w", err)
			}
			if !applied {
				return fmt.Errorf("disposable scenario identity changed while confirming child absence; retry stop")
			}
			return nil
		}
		return types.NewStateError(&types.InvalidTransitionError{
			Current:   types.Status(stored.Status),
			Attempted: types.Status(types.DisposableScenarioStopped),
			Reason:    "the recorded child is live or its process-group state is ambiguous; this API process cannot adopt its wait handle",
		})
	}
	if stored.Status == types.DisposableScenarioStarting {
		if err := m.store.SetStatus(ctx, stored.SandboxID, stored.Scenario, types.DisposableScenarioIndeterminate); err != nil {
			return fmt.Errorf("persist indeterminate state before refusing stop: %w", err)
		}
		stored.Status = types.DisposableScenarioIndeterminate
	}
	if stored.Status == types.DisposableScenarioIndeterminate {
		return types.NewStateError(&types.InvalidTransitionError{
			Current:   types.Status(types.DisposableScenarioIndeterminate),
			Attempted: types.Status(types.DisposableScenarioStopped),
			Reason:    "the new API process has no child handle from the previous server incarnation; a positive owner readback is required before stop or teardown",
		})
	}
	if stored.Status != types.DisposableScenarioRunning && stored.Status != types.DisposableScenarioStopping {
		return fmt.Errorf("unsupported disposable scenario status %q; refusing host lifecycle stop", stored.Status)
	}
	if m.starter == nil {
		return fmt.Errorf("host lifecycle process starter is unavailable")
	}
	if err := m.store.SetStatus(ctx, stored.SandboxID, stored.Scenario, types.DisposableScenarioStopping); err != nil {
		return fmt.Errorf("persist stop intent: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	args := []string{"scenario", "stop", stored.Scenario, "--instance", stored.Variant, "--path", stored.SourceRoot}
	result, err := process.Run(ctx, m.starter, process.StartOpts{
		Path:        "vrooli",
		Args:        args,
		Dir:         hostLifecycleDir(),
		Env:         hostLifecycleEnv(os.Environ()),
		SysProcAttr: process.NewProcessGroupSysProcAttr(),
	})
	if err != nil {
		return fmt.Errorf("run exact disposable scenario stop: %w", err)
	}
	if result.Exit.ExitCode != 0 {
		return fmt.Errorf("exact disposable scenario stop exited %d: %s", result.Exit.ExitCode, result.Stderr)
	}
	if err := m.store.SetStatus(ctx, stored.SandboxID, stored.Scenario, types.DisposableScenarioStopped); err != nil {
		return fmt.Errorf("persist completed stop: %w", err)
	}
	return nil
}

func (m *DisposableScenarioManager) StopSandbox(ctx context.Context, sandboxID uuid.UUID) error {
	if m == nil || m.store == nil {
		return fmt.Errorf("disposable scenario store is unavailable; refusing sandbox teardown")
	}
	instances, err := m.store.List(ctx, sandboxID)
	if err != nil {
		return fmt.Errorf("list disposable scenarios before sandbox teardown: %w", err)
	}
	for _, instance := range instances {
		if instance.Status == types.DisposableScenarioStopped {
			continue
		}
		if err := m.StopInstance(ctx, instance); err != nil {
			return fmt.Errorf("stop disposable scenario %s before sandbox teardown: %w", instance.Scenario, err)
		}
	}
	return nil
}

// StartDisposableScenario persists the sandbox-derived identity before
// deciding whether launch is supported. Mutable COW source must not reach the
// host lifecycle runner, and this API has no containment-wrapped lifecycle
// backend yet, so it fails closed after recording the retry identity.
func (h *Handlers) StartDisposableScenario(w http.ResponseWriter, r *http.Request) {
	id, scenarioName, ok := h.disposableRouteIdentity(w, r)
	if !ok {
		return
	}
	if h.DisposableScenarioManager == nil {
		h.JSONError(w, "disposable scenario store is unavailable", http.StatusServiceUnavailable)
		return
	}
	sb, release, err := h.Service.BeginProcess(r.Context(), id)
	if h.HandleDomainError(w, err) {
		return
	}
	defer release()
	stored, err := h.DisposableScenarioManager.RecordBlockedIntent(r.Context(), sb, scenarioName, h.Config.Driver.BaseDir)
	if err != nil {
		h.JSONError(w, "could not persist disposable scenario identity: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h.writeDisposableLaunchUnavailable(w, stored, "mutable sandbox source was recorded but not executed")
}

// writeDisposableLaunchUnavailable keeps public and private lifecycle routes
// aligned on the execution owner's current capability contract.
func (h *Handlers) writeDisposableLaunchUnavailable(w http.ResponseWriter, stored *types.DisposableScenarioInstance, detail string) {
	contract := driverexec.CurrentDisposableLaunchContract()
	writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
		"success":      false,
		"error":        "sandbox-contained scenario launch is unavailable; " + detail,
		"error_code":   contract.ErrorCode,
		"capabilities": contract,
		"instance":     stored,
	})
}

// StopDisposableScenario retries cleanup against the persisted identity, not
// request-supplied variant or source fields. A failed acknowledgement leaves
// the row in stopping state so an identical stop can be replayed.
func (h *Handlers) StopDisposableScenario(w http.ResponseWriter, r *http.Request) {
	id, scenarioName, ok := h.disposableRouteIdentity(w, r)
	if !ok {
		return
	}
	if h.DisposableScenarioManager == nil {
		h.JSONError(w, "disposable scenario store is unavailable", http.StatusServiceUnavailable)
		return
	}
	_, release, err := h.Service.BeginProcess(r.Context(), id)
	if err != nil {
		h.HandleDomainError(w, err)
		return
	}
	defer release()
	instance, err := h.DisposableScenarioManager.store.Get(r.Context(), id, scenarioName)
	if err != nil {
		h.JSONError(w, "disposable scenario identity is not registered", http.StatusNotFound)
		return
	}
	if err := h.DisposableScenarioManager.StopInstance(r.Context(), *instance); err != nil {
		var domainErr types.DomainError
		if errors.As(err, &domainErr) {
			h.JSONDomainError(w, domainErr)
			return
		}
		h.JSONError(w, err.Error(), http.StatusBadGateway)
		return
	}
	stopped, err := h.DisposableScenarioManager.store.Get(r.Context(), id, scenarioName)
	if err != nil {
		h.JSONError(w, "disposable scenario stop committed but state readback failed: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	h.JSONSuccess(w, stopped)
}

func (h *Handlers) disposableRouteIdentity(w http.ResponseWriter, r *http.Request) (uuid.UUID, string, bool) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		h.JSONError(w, "invalid sandbox ID", http.StatusBadRequest)
		return uuid.Nil, "", false
	}
	scenarioName := mux.Vars(r)["scenario"]
	if !hostScenarioNamePattern.MatchString(scenarioName) {
		h.JSONError(w, "invalid scenario name", http.StatusBadRequest)
		return uuid.Nil, "", false
	}
	return id, scenarioName, true
}
