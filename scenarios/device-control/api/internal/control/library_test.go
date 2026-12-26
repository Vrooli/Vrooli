package control

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/targetmodel"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestDesktopPromotionKeepsScopeAndOutcomeChecks(t *testing.T) { // [REQ:DEVICECONTROL-EVERYWHERE-FLOW-04] [REQ:DEVICECONTROL-EVERYWHERE-FLOW-05] [REQ:DEVICECONTROL-EVERYWHERE-FLOW-06]
	s, db := testService(t)
	ctx := context.Background()
	scope := internalflows.DesktopRunScope{Actor: "operator", DeviceID: "desktop-device", Surface: targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}, DesktopSessionID: "login", LeaseID: "lease", RunID: "verified"}
	flow := Flow{Transport: "desktop", RequireUnlocked: true, Steps: []Step{{ID: "verify", Kind: "desktop-text-assert", Target: "Entry", Arguments: map[string]any{"window": "Editor", "text": "expected"}}}}
	run := internalflows.DesktopRun{Scope: scope, Digest: strings.Repeat("a", 64), Flow: flow, Disposition: "passed", Confirmed: 1}
	require.NoError(t, s.desktopRuns.Put(ctx, run))
	saved, err := s.desktopRuns.Promote(ctx, scope, "editor:v1", "", 0)
	require.NoError(t, err)
	repeat, err := s.desktopRuns.Promote(ctx, scope, "editor:v1", "", 0)
	require.NoError(t, err)
	require.Equal(t, saved, repeat)
	reopened := internalflows.NewSQLiteDesktopRuns(db)
	restored, err := reopened.GetSaved(ctx, saved.Scope, saved.ID, saved.Version)
	require.NoError(t, err)
	require.Equal(t, saved, restored)
	_, err = reopened.GetSaved(ctx, saved.Scope, saved.ID, 0)
	require.Error(t, err, "execution must select an exact revision")
	other := saved.Scope
	other.Actor = "other"
	_, err = reopened.GetSaved(ctx, other, saved.ID, 1)
	require.Error(t, err)
	other = saved.Scope
	other.ContextKey = "other-context"
	_, err = reopened.GetSaved(ctx, other, saved.ID, 1)
	require.Error(t, err)
	other = saved.Scope
	other.Surface.SurfaceID = "other-desktop"
	_, err = reopened.GetSaved(ctx, other, saved.ID, 1)
	require.Error(t, err)

	for _, kind := range []string{"incomplete", "no-assert", "weaken-check", "unlock-policy"} {
		t.Run(kind, func(t *testing.T) {
			candidate := run
			candidate.Scope.RunID = kind
			candidate.Flow.Steps = append([]Step(nil), flow.Steps...)
			switch kind {
			case "incomplete":
				candidate.Disposition = "incomplete"
				candidate.Confirmed = 0
			case "no-assert":
				candidate.Flow.Steps[0].Kind = "desktop-text"
			case "weaken-check":
				candidate.Flow.Steps[0].Arguments = map[string]any{"window": "Editor", "text": "weaker expectation"}
			case "unlock-policy":
				candidate.Flow.RequireUnlocked = false
			}
			require.NoError(t, reopened.Put(ctx, candidate))
			_, err := reopened.Promote(ctx, candidate.Scope, "editor:v1", saved.ID, 1)
			require.Error(t, err)
		})
	}
	run.Scope.RunID = "repair"
	require.NoError(t, reopened.Put(ctx, run))
	v2, err := reopened.Promote(ctx, run.Scope, "editor:v1", saved.ID, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, v2.Version)
	run.Scope.RunID = "stale-repair"
	require.NoError(t, reopened.Put(ctx, run))
	_, err = reopened.Promote(ctx, run.Scope, "editor:v1", saved.ID, 1)
	require.ErrorContains(t, err, "version conflict")
	old, err := reopened.GetSaved(ctx, saved.Scope, saved.ID, 1)
	require.NoError(t, err)
	require.Equal(t, "verified", old.Source.RunID)
}

func TestExplicitRunRetentionSurvivesServiceReplacement(t *testing.T) {
	s, db := testService(t)
	ctx := context.Background()
	expiry := time.Now().UTC().Add(time.Hour)
	s.runs["run1"] = RunResult{RunID: "run1", Disposition: "failed", Chapters: []Chapter{{ID: "bad", Disposition: "failed", Message: "failed", EvidenceIDs: []string{"evidence1"}}}}
	s.flowRuns["run1"] = Flow{Steps: []Step{{ID: "bad", Kind: "launch"}, {ID: "next", Kind: "wait"}}}
	s.runDevices["run1"] = "tv"
	ids, active := s.LiveRunInventory()
	require.Equal(t, []string{"run1"}, ids)
	require.Zero(t, active)
	require.NoError(t, s.RetainRun(ctx, "run1", expiry))
	require.NoError(t, s.RetainRun(ctx, "run1", expiry))
	restarted, err := NewWithDB(strategyregistry.New(), db)
	require.NoError(t, err)
	ids, active = restarted.LiveRunInventory()
	require.Empty(t, ids)
	require.Zero(t, active)
	retained, err := restarted.RetainedRunIDs(ctx)
	require.NoError(t, err)
	require.Len(t, retained, 1)
	require.Equal(t, "run1", retained[0].RunID)
	require.Equal(t, expiry, *retained[0].ExpiresAt)
	run, err := restarted.RetainedRun(ctx, "run1")
	require.NoError(t, err)
	require.Equal(t, []string{"evidence1"}, run.Result.Chapters[0].EvidenceIDs)
	export, err := restarted.ExportFlow("run1")
	require.NoError(t, err)
	require.Len(t, export.Flow.Steps, 1)
	require.Equal(t, "next", export.Flow.Steps[0].ID)
	require.NoError(t, restarted.DeleteRetainedRun(ctx, "run1"))
	_, err = restarted.RetainedRun(ctx, "run1")
	require.Error(t, err)
	_, err = restarted.ExportFlow("run1")
	require.Error(t, err)
}

func TestRunRetentionIsExplicitAndRefusesClipboard(t *testing.T) {
	s, db := testService(t)
	ctx := context.Background()
	s.runs["private"] = RunResult{RunID: "private", Disposition: "passed"}
	s.flowRuns["private"] = Flow{Steps: []Step{{ID: "clipboard", Kind: "clipboard-write", Arguments: map[string]any{"text": "private-secret"}}}}
	s.runDevices["private"] = "tv"
	require.Error(t, s.RetainRun(ctx, "private", time.Now().Add(time.Hour)))
	restarted, err := NewWithDB(strategyregistry.New(), db)
	require.NoError(t, err)
	ids, err := restarted.RetainedRunIDs(ctx)
	require.NoError(t, err)
	require.Empty(t, ids)
	_, err = restarted.ExportFlow("private")
	require.Error(t, err)
	require.Error(t, s.RetainRun(ctx, "missing", time.Now().Add(time.Hour)))
}

func TestRetainedRunPromotionPreservesDeviceAndCompletionChecks(t *testing.T) {
	s, db := testService(t)
	ctx := context.Background()
	s.flowRuns["pass"] = Flow{Steps: []Step{{ID: "verify", Kind: "semantic-assert", Target: "Ready"}}}
	s.runs["pass"] = RunResult{RunID: "pass", Disposition: "passed", Chapters: []Chapter{{ID: "verify", Disposition: "passed"}}}
	s.runDevices["pass"] = "tv"
	require.NoError(t, s.RetainRun(ctx, "pass", time.Now().Add(time.Hour)))
	restarted, err := NewWithDB(strategyregistry.New(), db)
	require.NoError(t, err)
	_, err = restarted.SaveValidatedFlow(ctx, "pass", "other", "ctx", "", 0)
	require.Error(t, err)
	saved, err := restarted.SaveValidatedFlow(ctx, "pass", "tv", "ctx", "", 0)
	require.NoError(t, err)
	require.Equal(t, "pass", saved.SourceRunID)
}

type failingRetainedRuns struct{}

func (failingRetainedRuns) Put(context.Context, internalflows.RetainedRun) error {
	return errors.New("store failed")
}
func (failingRetainedRuns) Get(context.Context, string) (internalflows.RetainedRun, error) {
	return internalflows.RetainedRun{}, errors.New("store failed")
}
func (failingRetainedRuns) List(context.Context) ([]internalflows.RetainedRunSummary, error) {
	return nil, errors.New("store failed")
}
func (failingRetainedRuns) Delete(context.Context, string) error { return errors.New("store failed") }

func TestRetainedRunStoreFailureIsNotReportedAsMissing(t *testing.T) {
	s, _ := testService(t)
	s.retainedRuns = failingRetainedRuns{}
	_, err := s.ExportFlow("run1")
	require.ErrorContains(t, err, "store failed")
	_, err = s.SaveValidatedFlow(context.Background(), "run1", "tv", "context", "", 0)
	require.ErrorContains(t, err, "store failed")
	_, err = s.RetainedRunIDs(context.Background())
	require.ErrorContains(t, err, "store failed")
}

func TestValidatedFlowPersistsAndRepairPreservesChecks(t *testing.T) { // FLOW-08: demonstration promotion still requires assertions and replay
	s, db := testService(t)
	ctx := context.Background()
	flow := Flow{ID: "candidate", Name: "TV setting", Steps: []Step{{ID: "verify", Kind: "semantic-assert", Target: "Settings"}}}
	s.flowRuns["run1"] = flow
	s.runs["run1"] = RunResult{RunID: "run1", Disposition: "passed", Chapters: []Chapter{{ID: "verify", Disposition: "passed"}}}
	s.runDevices["run1"] = "tv"
	saved, err := s.SaveValidatedFlow(ctx, "run1", "tv", "settings:v1", "", 0)
	require.NoError(t, err)
	idsBeforeMismatch, _ := s.LiveRunInventory()
	restarted := internalflows.NewSQLiteLibrary(db)
	restored, err := restarted.Get(ctx, saved.ID, 1)
	require.NoError(t, err)
	require.Equal(t, flow, restored.Flow)
	require.Equal(t, []string{"verify"}, restored.Receipt.StepIDs)
	retry, err := s.SaveValidatedFlow(ctx, "run1", "tv", "settings:v1", "", 0)
	require.NoError(t, err)
	require.Equal(t, saved.ID, retry.ID)
	_, err = s.SaveValidatedFlow(ctx, "run1", "other", "settings:v1", "", 0)
	require.ErrorContains(t, err, "exact device")
	_, err = s.RunSavedFlow(ctx, saved.ID, 1, "other", "settings:v1", "test")
	require.ErrorContains(t, err, "mismatch")
	idsAfterDeviceMismatch, _ := s.LiveRunInventory()
	require.Equal(t, idsBeforeMismatch, idsAfterDeviceMismatch, "device mismatch must fail before execution")
	_, err = s.RunSavedFlow(ctx, saved.ID, 1, "tv", "other-context", "test")
	require.ErrorContains(t, err, "mismatch")
	idsAfterContextMismatch, _ := s.LiveRunInventory()
	require.Equal(t, idsBeforeMismatch, idsAfterContextMismatch, "context mismatch must fail before execution")
	s.flowRuns["run2"] = Flow{Steps: []Step{{ID: "verify", Kind: "semantic-assert", Target: "Anything"}}}
	s.runs["run2"] = s.runs["run1"]
	s.runDevices["run2"] = "tv"
	_, err = s.SaveValidatedFlow(ctx, "run2", "tv", "settings:v1", saved.ID, 1)
	require.ErrorContains(t, err, "preserve assertion")
	s.flowRuns["run2"] = flow
	v2, err := s.SaveValidatedFlow(ctx, "run2", "tv", "settings:v1", saved.ID, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, v2.Version)
	s.flowRuns["run3"] = flow
	s.runs["run3"] = s.runs["run1"]
	s.runDevices["run3"] = "tv"
	_, err = s.SaveValidatedFlow(ctx, "run3", "tv", "settings:v1", saved.ID, 1)
	require.ErrorContains(t, err, "version conflict")
	old, err := restarted.Get(ctx, saved.ID, 1)
	require.NoError(t, err)
	require.Equal(t, "run1", old.SourceRunID)
}

func TestFlowPromotionRejectsUnverifiedAndInferredRuns(t *testing.T) { // [REQ:DVC-AGENT-REUSE] [REQ:DEVICECONTROL-EVERYWHERE-FLOW-02] [REQ:DEVICECONTROL-EVERYWHERE-FLOW-03]
	for _, kind := range []string{"failed", "incomplete", "vision", "no-assert", "dry-run"} {
		t.Run(kind, func(t *testing.T) {
			s, _ := testService(t)
			f := Flow{Steps: []Step{{ID: "verify", Kind: "semantic-assert"}}}
			r := RunResult{Disposition: "passed"}
			switch kind {
			case "failed":
				r.Disposition = "failed"
			case "incomplete":
				r.Incomplete = true
			case "vision":
				r.Resolutions = []Resolution{{Rung: "vision"}}
			case "no-assert":
				f.Steps[0].Kind = "key"
			case "dry-run":
				f.SuppressActuation = true
			}
			s.flowRuns["run"] = f
			s.runs["run"] = r
			s.runDevices["run"] = "tv"
			_, err := s.SaveValidatedFlow(context.Background(), "run", "tv", "cohort", "", 0)
			require.Error(t, err)
			saved, listErr := s.ListSavedFlows(context.Background(), "tv", "cohort")
			require.NoError(t, listErr)
			require.Empty(t, saved, "rejected candidates must not create a saved revision")
		})
	}
}

func TestPropertyOutcomeReplayAndRestart(t *testing.T) { // [REQ:DVC-AGENT-REUSE]
	s, db := testService(t)
	adapter := fakes.NewPropertyOnly("property-fixture", strategy.PropertyDescriptor{Name: "volume", ValueType: "number", Writable: true, StateClass: strategy.StateBearing}, 20.0)
	s.registry = strategyregistry.New(adapter)
	s.devices.UpsertIdentity(devicedomain.Record{ID: "fixture-tv", StrategyID: adapter.ID(), Transport: "rest", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	ctx := context.Background()
	candidate := Flow{Transport: "rest", Steps: []Step{{ID: "verify-volume", Kind: "property-assert", Arguments: map[string]any{"name": "volume", "equals": 20.0}}}}
	result, err := s.Run(ctx, candidate, "fixture-tv", "test")
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	saved, err := s.SaveValidatedFlow(ctx, result.RunID, "fixture-tv", "fixture:volume:v1", "", 0)
	require.NoError(t, err)
	s.library = internalflows.NewSQLiteLibrary(db)
	var retainedAtPublication internalflows.RetainedRun
	replay, err := s.runSavedFlow(ctx, saved.ID, saved.Version, "fixture-tv", "fixture:volume:v1", "test", func(published RunResult) {
		// This callback runs synchronously after canonical publication and before
		// RunSavedFlow returns, forcing retention at the publication boundary.
		require.NoError(t, s.RetainRun(ctx, published.RunID, time.Now().UTC().Add(time.Hour)))
		var readErr error
		retainedAtPublication, readErr = s.RetainedRun(ctx, published.RunID)
		require.NoError(t, readErr)
	})
	require.NoError(t, err)
	require.Equal(t, "passed", replay.Disposition)
	require.Equal(t, saved.ID, replay.Binding.SavedFlowID)
	require.Equal(t, saved.Version, replay.Binding.SavedFlowVersion)
	require.Equal(t, saved.ContextKey, replay.Binding.ContextKey)
	require.Equal(t, saved.DeviceID, replay.Binding.DeviceID)
	require.Equal(t, replay.RunID, retainedAtPublication.Result.RunID)
	require.Equal(t, saved.ID, retainedAtPublication.Result.Binding.SavedFlowID)
	require.Equal(t, saved.Version, retainedAtPublication.Result.Binding.SavedFlowVersion)
	require.Equal(t, saved.ContextKey, retainedAtPublication.Result.Binding.ContextKey)
	candidate.Steps[0].Arguments["equals"] = 25.0
	failed, err := s.Run(ctx, candidate, "fixture-tv", "test")
	require.NoError(t, err)
	require.Equal(t, "failed", failed.Disposition)
	_, err = s.SaveValidatedFlow(ctx, failed.RunID, "fixture-tv", "fixture:volume:v1", saved.ID, 1)
	require.Error(t, err)
}

func TestForegroundAssertionCanBePromotedButAcknowledgementsCannot(t *testing.T) {
	require.NoError(t, ValidatePromotionCandidate(Flow{Steps: []Step{{ID: "observed", Kind: "assert-foreground", Target: "com.example.app"}}}))
	require.Error(t, ValidatePromotionCandidate(Flow{Steps: []Step{{ID: "accepted", Kind: "launch", Target: "com.example.app"}}}))
	require.Error(t, ValidatePromotionCandidate(Flow{SuppressActuation: true, Steps: []Step{{ID: "observed", Kind: "assert-foreground", Target: "com.example.app"}}}))
}
