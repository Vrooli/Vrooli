package engine

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"

	"bytes"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/observations"

	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	applyv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/apply"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"google.golang.org/protobuf/encoding/protojson"
)

func waitApplyTerminal(t *testing.T, id string) applyRun {
	t.Helper()
	// An apply run now computes the readiness verdict before it decides whether
	// the configuration marker may be written, and that verdict includes a
	// credential-authority diagnosis. The budget is generous because the point
	// of the wait is the terminal state, not the duration.
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if run, ok := applyRunSnapshot(id); ok && run.Status != "pending" && run.Status != "applying" {
			return run
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("apply run %s did not reach a terminal state", id)
	return applyRun{}
}

func startApplyRequest(t *testing.T, server fakecomputer.Server) (*httptest.ResponseRecorder, applyRun) {
	t.Helper()
	startBody := prepareApplyRequest(t, server, "test-"+time.Now().Format("20060102150405.000000000"))
	w := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/StartApply", startBody)
	var response applyv1.StartApplyResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode start apply response: %v; body=%s", err, w.Body.String())
	}
	if response.GetRun() == nil {
		t.Fatalf("start apply response had no run: %s", w.Body.String())
	}
	return w, applyRunFromProto(response.GetRun())
}

func prepareApplyRequest(t *testing.T, server fakecomputer.Server, idempotencyKey string) string {
	t.Helper()
	previousStatusReader := statusReader
	statusReader = fakeApplyPlanStatusReader{
		resources: map[string]*cliv1.ResourceStatusResponse{},
		scenarios: &cliv1.ScenarioStatusListResponse{Success: true},
	}
	t.Cleanup(func() { statusReader = previousStatusReader })
	planResponse := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/GetApplyPlan", `{"target":"local"}`)
	if planResponse.Code != http.StatusOK {
		t.Fatalf("get apply plan status = %d: %s", planResponse.Code, planResponse.Body.String())
	}
	var plan applyv1.GetApplyPlanResponse
	if err := protojson.Unmarshal(planResponse.Body.Bytes(), &plan); err != nil {
		t.Fatalf("decode apply plan: %v; body=%s", err, planResponse.Body.String())
	}
	reviewBody := `{"target":"local","planId":"` + plan.GetPlanId() + `","planDigest":"` + plan.GetPlanDigest() + `","expectedRevision":"` + plan.GetRevision() + `"}`
	reviewResponse := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/ReviewApply", reviewBody)
	if reviewResponse.Code != http.StatusOK {
		t.Fatalf("review apply status = %d: %s", reviewResponse.Code, reviewResponse.Body.String())
	}
	var review applyv1.ReviewApplyResponse
	if err := protojson.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
		t.Fatalf("decode apply review: %v; body=%s", err, reviewResponse.Body.String())
	}
	return `{"target":"local","planId":"` + review.GetPlanId() + `","planDigest":"` + review.GetPlanDigest() + `","expectedRevision":"` + review.GetRevision() + `","consentReceiptId":"` + review.GetConsentReceiptId() + `","idempotencyKey":"` + idempotencyKey + `"}`
}

func getApplyStatusRequest(t *testing.T, server fakecomputer.Server, id string) (*httptest.ResponseRecorder, applyRun) {
	t.Helper()
	w := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/GetApplyRun", `{"runId":"`+id+`"}`)
	var response applyv1.GetApplyRunResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode apply status response: %v; body=%s", err, w.Body.String())
	}
	return w, applyRunFromProto(&response)
}

func applyRunFromProto(response *applyv1.GetApplyRunResponse) applyRun {
	result := applyRun{ID: response.GetRunId(), Status: applyRunStatus(response.GetLegacyStatus()), SelectionDigest: response.GetSelectionDigest(), Error: response.GetError()}
	if result.Status == "" {
		result.Status = applyRunStatus(response.GetStatus().String())
	}
	for _, step := range response.GetSteps() {
		result.Items = append(result.Items, applyItemResult{applyItem: applyItem{ID: step.GetId(), Kind: step.GetKind(), Name: step.GetName(), Dependencies: step.GetDependencies(), Required: step.GetRequired(), Privileged: step.GetPrivileged(), State: step.GetObservedState()}, Outcome: applyItemOutcome(step.GetLegacyOutcome()), Disposition: step.GetDisposition(), Error: step.GetError(), Remediation: step.GetRemediation(), BlockedBy: step.GetBlockedBy(), ErrorCode: step.GetErrorCode()})
	}
	for _, blocker := range response.GetBlockers() {
		result.Blockers = append(result.Blockers, readinessdomain.CompletionBlocker{Kind: blocker.GetKind(), Name: blocker.GetName(), Reason: blocker.GetReason(), Remediation: blocker.GetRemediation()})
	}
	for _, blocker := range response.GetDegraded() {
		result.Degraded = append(result.Degraded, readinessdomain.CompletionBlocker{Kind: blocker.GetKind(), Name: blocker.GetName(), Reason: blocker.GetReason(), Remediation: blocker.GetRemediation()})
	}
	return result
}

// useInProcessApplyRunner replaces the detached runner with an in-process one
// for behaviour tests.
//
// Production hands each accepted run to a separate process so the run survives
// this API being restarted by its own apply. A test does not want a real fork:
// it wants the executor's behaviour, deterministically, against its fixtures.
// The detachment itself is covered separately -- see TestApplyRunnerMode and
// TestObservedApplyRunReportsAnAbandonedRun -- so stubbing here does not leave
// the handoff untested.
func useInProcessApplyRunner(t *testing.T) {
	t.Helper()
	previous := Spawn
	Spawn = func(ctx context.Context, id string) error {
		run, err := loadPersistedApplyRun(id)
		if err != nil {
			return err
		}
		run.RunnerPID = os.Getpid()
		run.Heartbeat = installation.Now().UTC().Format(time.RFC3339)
		updateApplyRun(run)
		go executeApplyRun(ctx, run)
		return nil
	}
	t.Cleanup(func() { Spawn = previous })
}

func TestV2ApplyOrdersDependenciesAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	// Own the home and the external probes. Without this the readiness pass
	// inside apply shells out to the operator's real credential doctor, so the
	// verdict depends on whichever kopia repositories and paired devices happen
	// to exist on the developer's machine -- which is both non-deterministic
	// and order-dependent, because a neighbouring test stubs the same globals.
	observations.New(t)("postgres", true)
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	answerProbes(t)
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","updated_at":"2026-08-11T00:00:00Z","apps":{"alpha":{"mode":"always_on"}}}`)
	testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha","system_required":true},"dependencies":{"resources":{"postgres":{"required":true}}}}`)
	testutil.Write(t, filepath.Join(root, "resources", "postgres", "resource.json"), `{"name":"postgres","hostTools":[],"hostSafeguards":[]}`)
	testutil.Installed(t, root)
	fake := &fakecomputer.Recorder{}
	previous := ExecutorHere
	ExecutorHere = fake
	t.Cleanup(func() { ExecutorHere = previous })
	useInProcessApplyRunner(t)

	w, first := startApplyRequest(t, serve())
	if w.Code != http.StatusOK {
		t.Fatalf("apply status = %d: %s", w.Code, w.Body.String())
	}
	firstTerminal := waitApplyTerminal(t, first.ID)
	if firstTerminal.Status != "applied" {
		t.Fatalf("first apply = %#v", firstTerminal)
	}
	calls := fake.Calls()
	if len(calls) != 2 || calls[0] != "resource:postgres" || calls[1] != "always_on:alpha" {
		t.Fatalf("calls = %#v", calls)
	}

	w, second := startApplyRequest(t, serve())
	if w.Code != http.StatusOK {
		t.Fatalf("second apply status = %d: %s", w.Code, w.Body.String())
	}
	if len(fake.Calls()) != 2 {
		t.Fatalf("second apply issued mutating calls: %#v", fake.Calls())
	}
	if second.Status != "already_satisfied" || !containsJSONString(w.Body.Bytes(), "already_satisfied") {
		t.Fatalf("second apply = %s", w.Body.String())
	}
	status, statusRun := getApplyStatusRequest(t, serve(), second.ID)
	if status.Code != http.StatusOK || statusRun.Status != "already_satisfied" {
		t.Fatalf("apply status = %d: %s", status.Code, status.Body.String())
	}
	missing := fakecomputer.Do(t, serve(), http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/GetApplyRun", `{"runId":"missing"}`)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing apply status = %d", missing.Code)
	}
}

func TestV2ApplyReplaysConsumedConsentWithSameIdempotencyKey(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	answerProbes(t)
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","updated_at":"2026-08-11T00:00:00Z","apps":{"alpha":{"mode":"always_on"}}}`)
	testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha","system_required":true}}`)
	fake := &fakecomputer.Recorder{}
	previous := ExecutorHere
	ExecutorHere = fake
	t.Cleanup(func() { ExecutorHere = previous })
	useInProcessApplyRunner(t)

	server := serve()
	body := prepareApplyRequest(t, server, "replay-consent")
	firstResponse := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/StartApply", body)
	var first applyv1.StartApplyResponse
	if err := protojson.Unmarshal(firstResponse.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode first apply response: %v; body=%s", err, firstResponse.Body.String())
	}
	if first.GetRun() == nil {
		t.Fatalf("first apply response had no run: %s", firstResponse.Body.String())
	}
	waitApplyTerminal(t, first.GetRun().GetRunId())

	secondResponse := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/StartApply", body)
	var second applyv1.StartApplyResponse
	if err := protojson.Unmarshal(secondResponse.Body.Bytes(), &second); err != nil {
		t.Fatalf("decode replay response: %v; body=%s", err, secondResponse.Body.String())
	}
	if secondResponse.Code != http.StatusOK || second.GetRun() == nil || second.GetRun().GetRunId() != first.GetRun().GetRunId() {
		t.Fatalf("replay response = %d %s", secondResponse.Code, secondResponse.Body.String())
	}
	if calls := fake.Calls(); len(calls) > 1 {
		t.Fatalf("replay issued mutating calls: %#v", calls)
	}
}

// TestV2ApplyInterruptedRecoveryAcrossServerReconstruction carries the saved
// uncertainty through the public API after an API instance is discarded. A
// partial readback must preserve the barrier; after positive status evidence,
// the ordinary plan/review/start path may accept the retry. All state and
// executors are temporary/fake, so this exercises the source contract without
// applying anything to the host.
func TestV2ApplyInterruptedRecoveryAcrossServerReconstruction(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	t.Setenv("BUNDLE_ROOT", "")
	record := observations.New(t)
	answerProbes(t)
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","updated_at":"2026-08-11T00:00:00Z","apps":{"alpha":{"mode":"always_on"}}}`)
	testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha","system_required":true},"dependencies":{"resources":{"postgres":{"required":true}}}}`)
	testutil.Write(t, filepath.Join(root, "resources", "postgres", "resource.json"), `{"name":"postgres","hostTools":[],"hostSafeguards":[]}`)
	testutil.Installed(t, root)

	interrupted := applyRun{
		ID: "api-reconstructed-recovery", Target: "local", Status: applyRunApplying,
		RunnerPID: 4242, Heartbeat: installation.Now().UTC().Add(-2 * staleApplyHeartbeat).Format(time.RFC3339),
		Items: []applyItemResult{
			{applyItem: applyItem{ID: "resource:postgres", Kind: "resource", Name: "postgres", Action: applydomain.SetEngine, Value: applydomain.On}, Outcome: applyItemApplying},
			{applyItem: applyItem{ID: "scenario:alpha", Kind: "scenario", Name: "alpha", Action: applydomain.SetMode, Value: "always_on"}, Outcome: applyItemApplying},
		},
	}
	if err := persistApplyRun(interrupted); err != nil {
		t.Fatalf("persist interrupted journal: %v", err)
	}
	// A new API has no useful in-memory Apply cache; the disk journal is its
	// only source for recovery and replay admission.
	applyRuns.Lock()
	applyRuns.items = map[string]applyRun{}
	applyRuns.Unlock()
	server := serve()

	reader := fakeApplyPlanStatusReader{
		resources: map[string]*cliv1.ResourceStatusResponse{
			"postgres": {Success: true, Name: "postgres", Resource: &cliv1.ResourceStatus{Resource: &cliv1.Resource{Name: "postgres", Enabled: true}}},
		},
		scenarios: &cliv1.ScenarioStatusListResponse{Success: true, Scenarios: []*cliv1.ScenarioStatusItem{{Name: "alpha", Status: "stopped"}}},
	}
	previousReader := statusReader
	statusReader = &reader
	t.Cleanup(func() { statusReader = previousReader })
	previousAlive := processAliveObserved
	processAliveObserved = func(int) (bool, error) { return false, nil }
	t.Cleanup(func() { processAliveObserved = previousAlive })

	makeConsent := func(key string) string {
		t.Helper()
		planResponse := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/GetApplyPlan", `{"target":"local"}`)
		if planResponse.Code != http.StatusOK {
			t.Fatalf("get recovery plan = %d: %s", planResponse.Code, planResponse.Body.String())
		}
		var plan applyv1.GetApplyPlanResponse
		if err := protojson.Unmarshal(planResponse.Body.Bytes(), &plan); err != nil {
			t.Fatalf("decode recovery plan: %v; body=%s", err, planResponse.Body.String())
		}
		reviewBody := `{"target":"local","planId":"` + plan.GetPlanId() + `","planDigest":"` + plan.GetPlanDigest() + `","expectedRevision":"` + plan.GetRevision() + `"}`
		reviewResponse := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/ReviewApply", reviewBody)
		if reviewResponse.Code != http.StatusOK {
			t.Fatalf("review recovery plan = %d: %s", reviewResponse.Code, reviewResponse.Body.String())
		}
		var review applyv1.ReviewApplyResponse
		if err := protojson.Unmarshal(reviewResponse.Body.Bytes(), &review); err != nil {
			t.Fatalf("decode recovery review: %v; body=%s", err, reviewResponse.Body.String())
		}
		return `{"target":"local","planId":"` + review.GetPlanId() + `","planDigest":"` + review.GetPlanDigest() + `","expectedRevision":"` + review.GetRevision() + `","consentReceiptId":"` + review.GetConsentReceiptId() + `","idempotencyKey":"` + key + `"}`
	}

	blockedBody := makeConsent("partial-readback")
	blocked := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/StartApply", blockedBody)
	if blocked.Code == http.StatusOK || !strings.Contains(blocked.Body.String(), "scenario:alpha") {
		t.Fatalf("partial recovery start = %d %s; want unresolved scenario to block", blocked.Code, blocked.Body.String())
	}
	// The denied attempt must leave the consent usable and the old uncertain
	// journal unchanged. A fresh plan after positive readback can then retry.
	record("postgres", true)
	reader.scenarios = &cliv1.ScenarioStatusListResponse{Success: true, Scenarios: []*cliv1.ScenarioStatusItem{{Name: "alpha", Status: "running"}}}
	acceptedBody := makeConsent("positive-readback")
	fake := &fakecomputer.Recorder{}
	previousExecutor := ExecutorHere
	ExecutorHere = fake
	t.Cleanup(func() { ExecutorHere = previousExecutor })
	useInProcessApplyRunner(t)
	accepted := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/StartApply", acceptedBody)
	if accepted.Code != http.StatusOK {
		t.Fatalf("positive recovery start = %d: %s", accepted.Code, accepted.Body.String())
	}
	var started applyv1.StartApplyResponse
	if err := protojson.Unmarshal(accepted.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode accepted recovery start: %v; body=%s", err, accepted.Body.String())
	}
	if started.GetRun() == nil {
		t.Fatalf("accepted recovery had no run: %s", accepted.Body.String())
	}
	waitApplyTerminal(t, started.GetRun().GetRunId())
	status, recovered := getApplyStatusRequest(t, serve(), started.GetRun().GetRunId())
	if status.Code != http.StatusOK || recovered.Status != "applied" {
		t.Fatalf("recovered run status = %d %s; run=%+v", status.Code, status.Body.String(), recovered)
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("positive evidence admitted unexpected host effects: %#v", calls)
	}
	durable, err := loadPersistedApplyRun(interrupted.ID)
	if err != nil || durable.Items[0].Outcome != applyItemApplying || durable.Items[1].Outcome != applyItemApplying {
		t.Fatalf("recovery rewrote original uncertainty: %+v, %v", durable.Items, err)
	}
}

func TestV2ApplyAdmissionReadFailureDoesNotConsumeConsentOrCreateRun(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("HOME", t.TempDir())
	answerProbes(t)
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","updated_at":"2026-08-11T00:00:00Z","apps":{"alpha":{"mode":"always_on"}}}`)
	testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha","system_required":true}}`)

	server := serve()
	body := prepareApplyRequest(t, server, "blocked-admission-read")
	var request applyv1.StartApplyRequest
	if err := protojson.Unmarshal([]byte(body), &request); err != nil {
		t.Fatalf("decode apply request: %v", err)
	}
	admissionPath, err := applyAdmissionPath(request.GetIdempotencyKey())
	if err != nil {
		t.Fatalf("resolve admission path: %v", err)
	}
	// A directory at the expected file path reliably causes a non-ENOENT read
	// error without changing shared state or relying on root-sensitive chmod.
	if err := os.MkdirAll(filepath.Dir(admissionPath), 0o700); err != nil {
		t.Fatalf("create admission directory: %v", err)
	}
	if err := os.Mkdir(admissionPath, 0o700); err != nil {
		t.Fatalf("create unreadable admission fixture: %v", err)
	}

	response := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/StartApply", body)
	if response.Code == http.StatusOK {
		t.Fatalf("apply admission unexpectedly succeeded: %s", response.Body.String())
	}
	reviewPath, err := applyReviewPath(request.GetConsentReceiptId())
	if err != nil {
		t.Fatalf("resolve review path: %v", err)
	}
	data, err := os.ReadFile(reviewPath)
	if err != nil {
		t.Fatalf("read retained review: %v", err)
	}
	var review applyReviewRecord
	if err := json.Unmarshal(data, &review); err != nil {
		t.Fatalf("decode retained review: %v", err)
	}
	if review.ConsumedBy != "" {
		t.Fatalf("failed admission consumed consent for run %q", review.ConsumedBy)
	}
	statePath, err := installation.SettingsPath()
	if err != nil {
		t.Fatalf("resolve operator state path: %v", err)
	}
	runs, err := filepath.Glob(filepath.Join(filepath.Dir(statePath), "apply-runs", "*.json"))
	if err != nil {
		t.Fatalf("list apply runs: %v", err)
	}
	if len(runs) != 0 {
		t.Fatalf("failed admission published runs: %v", runs)
	}
}

func TestV2ApplySkipsDependentAfterFailure(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	// Own the home and the external probes. Without this the readiness pass
	// inside apply shells out to the operator's real credential doctor, so the
	// verdict depends on whichever kopia repositories and paired devices happen
	// to exist on the developer's machine -- which is both non-deterministic
	// and order-dependent, because a neighbouring test stubs the same globals.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	answerProbes(t)
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","updated_at":"2026-08-11T00:00:00Z","apps":{"alpha":{"mode":"always_on"}}}`)
	testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha","system_required":true},"dependencies":{"resources":{"postgres":{"required":true}}}}`)
	testutil.Write(t, filepath.Join(root, "resources", "postgres", "resource.json"), `{"name":"postgres"}`)
	fake := &fakecomputer.Recorder{FailOn: "resource:postgres"}
	previous := ExecutorHere
	ExecutorHere = fake
	t.Cleanup(func() { ExecutorHere = previous })
	useInProcessApplyRunner(t)

	w, run := startApplyRequest(t, serve())
	if w.Code != http.StatusOK {
		t.Fatalf("apply = %d: %s", w.Code, w.Body.String())
	}
	terminal := waitApplyTerminal(t, run.ID)
	if terminal.Status != "partially_applied" || !containsJSONString(mustJSON(t, terminal), "blocked") {
		t.Fatalf("apply = %#v", terminal)
	}
	if calls := fake.Calls(); len(calls) != 1 {
		t.Fatalf("dependent scenario was executed: %#v", calls)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestApplyNeverRestartsItself pins the guard that keeps an apply run alive.
//
// vrooli-onboarding is a scenario like any other, so it appears in its own
// selection closure and therefore in its own apply plan. Executing that item
// means `vrooli scenario start vrooli-onboarding`, which stops the process
// running the apply: the run never reaches a terminal state, every item after
// it never executes, and the operator's wizard loses the API it is polling
// immediately after answering the consent prompt.
func TestApplyNeverRestartsItself(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	t.Setenv("BUNDLE_ROOT", "")
	// Own the home and the external probes. Without this the readiness pass
	// inside apply shells out to the operator's real credential doctor, so the
	// verdict depends on whichever kopia repositories and paired devices happen
	// to exist on the developer's machine -- which is both non-deterministic
	// and order-dependent, because a neighbouring test stubs the same globals.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	answerProbes(t)
	testutil.Write(t, testutil.SettingsFile(t, root),
		`{"version":"1.0.0","updated_at":"2026-08-11T00:00:00Z","apps":{"`+installation.ScenarioName+`":{"mode":"always_on"},"alpha":{"mode":"always_on"}}}`)
	testutil.Write(t, filepath.Join(root, "scenarios", installation.ScenarioName, ".vrooli", "service.json"),
		`{"service":{"name":"`+installation.ScenarioName+`","system_required":true}}`)
	testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"),
		`{"service":{"name":"alpha","system_required":true}}`)

	fake := &fakecomputer.Recorder{}
	previous := ExecutorHere
	ExecutorHere = fake
	t.Cleanup(func() { ExecutorHere = previous })
	useInProcessApplyRunner(t)

	w, started := startApplyRequest(t, serve())
	if w.Code != http.StatusOK {
		t.Fatalf("apply status = %d: %s", w.Code, w.Body.String())
	}
	run := waitApplyTerminal(t, started.ID)

	for _, call := range fake.Calls() {
		if call == "scenario:"+installation.ScenarioName {
			t.Fatalf("apply restarted the scenario serving the run; calls = %#v", fake.Calls())
		}
	}

	// Skipping silently would be its own defect: the operator must be able to
	// see that the item was not executed, and why.
	var found bool
	for _, item := range run.Items {
		if item.Kind != "scenario" || item.Name != installation.ScenarioName {
			continue
		}
		found = true
		if item.Outcome != "skipped_self" {
			t.Fatalf("self item outcome = %q, want skipped_self", item.Outcome)
		}
		if !strings.Contains(item.Remediation, "already running") {
			t.Fatalf("a skipped item must explain itself, got %q", item.Remediation)
		}
	}
	if !found {
		t.Fatal("the plan did not contain the onboarding scenario; this test no longer covers the self-restart path")
	}

	// The skip must not be laundered into a failure. The run may still end
	// short of "applied" on its readiness verdict -- that is a separate,
	// legitimate outcome -- but it must not be reported as partially applied,
	// which is the status reserved for an item that actually failed.
	if run.Status == "partially_applied" {
		t.Fatalf("a skipped self-item was counted as a failure; status = %q", run.Status)
	}
	for _, item := range run.Items {
		if item.Outcome == "blocked" && item.BlockedBy == "scenario:"+installation.ScenarioName {
			t.Fatalf("item %s was blocked by the skipped self-item", item.Name)
		}
	}
}

func containsJSONString(data []byte, want string) bool {
	var value any
	if json.Unmarshal(data, &value) != nil {
		return false
	}
	encoded, _ := json.Marshal(value)
	return bytes.Contains(encoded, []byte(want))
}
