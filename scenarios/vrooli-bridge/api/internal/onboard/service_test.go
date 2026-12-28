package onboard_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"vrooli-bridge/internal/onboard"
	"vrooli-bridge/internal/onboard/mocks"
	"vrooli-bridge/internal/onboarding"

	"github.com/vrooli/api-core/schedule"

	"github.com/stretchr/testify/require"
)

const (
	testNodeID   = "3f2504e0-4f89-41d3-9a0c-0305e82c3301"
	testPassword = "s3cr3t-owner-password"
	testCode     = "PAIRINGCODEABCDEF0123456789ABCDEF"
)

// bootstrapSteps is the ordered step vocabulary the bootstrap script emits
// (14 steps: `toolchain` verifies setup delivered go/pnpm before the build steps,
// and `install-record` freezes the bootstrap-owned uninstall footprint).
// The orchestrator's own phase steps (ssh-setup, push-script, sync-tree,
// verify-online-confirm) are NOT here — this is the remote script's vocabulary.
var bootstrapSteps = []string{
	"detect-os", "prereqs", "clone", "setup", "toolchain", "build-agent", "build-cli",
	"node-key", "pair-redeem", "pin-verify", "service-install", "autostart", "install-record", "verify-online",
}

// successMarkers builds the canonical full-success marker stream (run envelope +
// every step ok), with the node id carried in the pair-redeem / run-ok details.
func successMarkers(nodeID string) []onboard.Marker {
	ms := []onboard.Marker{{Event: "run-start", Detail: "vrooli-bridge node bootstrap"}}
	for _, step := range bootstrapSteps {
		ms = append(ms, onboard.Marker{Event: "step-start", Step: step})
		detail := ""
		switch step {
		case "pair-redeem":
			detail = "paired as " + nodeID
		case "pin-verify":
			detail = "pinned key present, node " + nodeID
		}
		ms = append(ms, onboard.Marker{Event: "step-ok", Step: step, Detail: detail})
	}
	ms = append(ms, onboard.Marker{Event: "run-ok", Detail: "node " + nodeID + " paired and online"})
	return ms
}

func newTestService(repo *mocks.FakeRepository, driver *mocks.FakeSSHDriver, issuer *mocks.FakeCodeIssuer, confirmer *mocks.FakeOnlineConfirmer) onboard.Service {
	return onboard.NewService(repo, driver, issuer, confirmer, schedule.System(), onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}), onboard.WithRevisionResolver(&fakeRevResolver{}))
}

type fixedEnrollmentResolver struct {
	nodeID string
	paired bool
	err    error
}

type fakeProtectionProvisioner struct {
	status      string
	operationID string
	detail      string
	err         error
	calls       int
}

func (p *fakeProtectionProvisioner) ProvisionProtection(_ context.Context, _ onboard.ProtectionInput) (string, string, string, error) {
	p.calls++
	return p.status, p.operationID, p.detail, p.err
}

type recordingHandoff struct {
	request   onboarding.HandoffRequest
	selection onboarding.Selection
	err       error
}

func (h *recordingHandoff) Resolve(_ context.Context, request onboarding.HandoffRequest) (onboarding.Selection, error) {
	h.request = request
	return h.selection, h.err
}

type onboardingRunnerDriver struct {
	*mocks.FakeSSHDriver
	commands []string
	results  []onboarding.Result
}

func (d *onboardingRunnerDriver) Run(_ context.Context, _ onboarding.Target, command string) (onboarding.Result, error) {
	d.commands = append(d.commands, command)
	if len(d.results) == 0 {
		return onboarding.Result{ExitCode: 0}, nil
	}
	result := d.results[0]
	d.results = d.results[1:]
	return result, nil
}

func (r fixedEnrollmentResolver) ResolveEnrollment(context.Context, string) (string, bool, error) {
	return r.nodeID, r.paired, r.err
}

func validInput() onboard.StartInput {
	return onboard.StartInput{
		Actor:           "owner-1",
		Host:            "web-01.example.com",
		User:            "deploy",
		Password:        []byte(testPassword),
		NodeName:        "web-01",
		TargetRevision:  "a1b2c3d",
		ControlPlaneURL: "https://cp.example.com",
	}
}

// waitTerminal drives the block-once Wait to a terminal op.
func waitTerminal(t *testing.T, svc onboard.Service, id string) onboard.Op {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	op, timedOut, err := svc.Wait(ctx, id, 5*time.Second)
	require.NoError(t, err)
	require.False(t, timedOut, "op did not reach a terminal state in time")
	require.True(t, op.State.Terminal())
	return op
}

func TestStart_SuccessFullFlow(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	issuer := &mocks.FakeCodeIssuer{Code: testCode}
	confirmer := &mocks.FakeOnlineConfirmer{Online: true}
	svc := newTestService(repo, driver, issuer, confirmer)

	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	require.NotEmpty(t, dec.OpID)
	require.False(t, dec.DryRun)

	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)
	require.Equal(t, testNodeID, op.NodeID)
	require.Equal(t, int32(0), op.ExitCode)
	require.Empty(t, op.FailureReason)

	// The pairing code reached the bootstrap over the injection seam (not argv).
	require.Equal(t, testCode, string(driver.PairingCode()))
	require.NotContains(t, driver.CapturedArgs, testCode, "pairing code must never appear in bootstrap argv")
	require.Contains(t, driver.CapturedArgs, "--control-plane-url")
	require.Contains(t, driver.CapturedArgs, "https://cp.example.com")
	require.Contains(t, driver.CapturedArgs, "--node-name")
	require.Equal(t, "web-01", issuer.LastParams.NodeName)
	require.Equal(t, testNodeID, confirmer.LastID)
	require.Equal(t, 1, driver.VerifyKeyCalls, "successful onboarding must re-check the exact SSH key after bootstrap")

	// The persisted step history covers the orchestrator phases AND every emitted
	// bootstrap step, in order.
	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	stepsSeen := map[string]bool{}
	for _, ev := range events {
		stepsSeen[ev.StepID] = true
	}
	require.True(t, stepsSeen[onboard.StepSSHSetup])
	require.True(t, stepsSeen[onboard.StepPushScript])
	require.True(t, stepsSeen[onboard.StepVerifyOnline])
	require.True(t, stepsSeen[onboard.StepRun])
	for _, step := range bootstrapSteps {
		require.True(t, stepsSeen[step], "missing persisted step %q", step)
	}
	require.False(t, stepsSeen[onboard.StepApplySelection], "unset onboarding handoff must leave selection unapplied")
	// Sequences are strictly increasing.
	for i := 1; i < len(events); i++ {
		require.Greater(t, events[i].Sequence, events[i-1].Sequence)
	}
}

func TestStart_RequestedConfigurationRefusesMissingHandoff(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	svc := newTestService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})

	in := validInput()
	in.MachineID = "machine-1"
	in.Selection = &onboarding.Selection{SchemaVersion: "v1", Target: "machine-1", Apply: true, Scenarios: []string{"system-monitor"}}
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailureOnboarding, op.FailureReason)
	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	var handoffFailure string
	for _, event := range events {
		if event.StepID == onboard.StepApplySelection && event.Status == onboard.StepStatusFailed {
			handoffFailure = event.Detail
		}
	}
	// The handoff is the control plane's dependency; the remedy must name the
	// control plane, never send the operator to the target.
	require.Contains(t, handoffFailure, "onboarding handoff is not wired on this control plane")
	require.Contains(t, handoffFailure, "start vrooli-onboarding on the control plane")
	require.NotContains(t, handoffFailure, "on the target")
}

func TestProtectOnboardingFreshMaterialRecordsNamedStep(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	protector := &fakeProtectionProvisioner{status: "completed", operationID: "cleanup-1", detail: "material established"}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}), onboard.WithProtectionProvisioner(protector), onboard.WithRevisionResolver(&fakeRevResolver{}))
	decision, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, decision.OpID)
	result, err := svc.Protect(context.Background(), onboard.ProtectionInput{OnboardingOpID: op.ID, NodeID: testNodeID, Target: op.Host, CleanupOperationID: "cleanup-1", SealedPassphrase: []byte("opaque"), OperatorID: "owner"})
	require.NoError(t, err)
	require.Equal(t, "completed", result.Status)
	require.Equal(t, 1, protector.calls)
	_, events, err := svc.GetOp(context.Background(), op.ID)
	require.NoError(t, err)
	var recorded bool
	for _, event := range events {
		if event.StepID == onboard.StepProtect && event.Status == onboard.StepStatusOK && event.Detail == "material established" {
			recorded = true
		}
	}
	require.True(t, recorded)
}

func TestProtectOnboardingExistingMaterialSucceedsWithoutOverwrite(t *testing.T) {
	repo := mocks.NewFakeRepository()
	protector := &fakeProtectionProvisioner{status: "completed", operationID: "cleanup-existing", detail: "existing material unchanged"}
	svc := onboard.NewService(repo, &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}), onboard.WithProtectionProvisioner(protector), onboard.WithRevisionResolver(&fakeRevResolver{}))
	decision, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, decision.OpID)
	result, err := svc.Protect(context.Background(), onboard.ProtectionInput{OnboardingOpID: op.ID, NodeID: testNodeID, Target: op.Host, CleanupOperationID: "cleanup-existing", SealedPassphrase: []byte("opaque"), OperatorID: "owner"})
	require.NoError(t, err)
	require.Equal(t, "existing material unchanged", result.Detail)
	require.Equal(t, 1, protector.calls)
}

func TestProtectOnboardingDeclinedRecordsMissingCapability(t *testing.T) {
	repo := mocks.NewFakeRepository()
	protector := &fakeProtectionProvisioner{status: "completed", operationID: "should-not-run"}
	svc := onboard.NewService(repo, &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}), onboard.WithProtectionProvisioner(protector), onboard.WithRevisionResolver(&fakeRevResolver{}))
	decision, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, decision.OpID)
	result, err := svc.Protect(context.Background(), onboard.ProtectionInput{OnboardingOpID: op.ID, NodeID: testNodeID, Target: op.Host, Declined: true, OperatorID: "owner"})
	require.NoError(t, err)
	require.Equal(t, "declined", result.Status)
	require.Equal(t, 0, protector.calls)
	_, events, err := svc.GetOp(context.Background(), op.ID)
	require.NoError(t, err)
	var skipped bool
	for _, event := range events {
		if event.StepID == onboard.StepProtect && event.Status == onboard.StepStatusSkipped {
			skipped = true
			require.Contains(t, event.Detail, "break-glass remains missing")
		}
	}
	require.True(t, skipped)
}

func TestStart_FinalKeyVerificationFailsClosed(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{
		RunBootstrapMarkers: successMarkers(testNodeID),
		VerifyKeyErr:        errors.New("key revoked during bootstrap"),
	}
	svc := newTestService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})

	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)

	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailureVerifyOnline, op.FailureReason)
	require.Equal(t, 1, driver.VerifyKeyCalls)
}

// The handoff is now always wired and resolved per operation. When it cannot
// answer and nothing was requested of it, a node that is already paired and
// online must still finish as pairing-only, with the reason recorded — not be
// failed by a control-plane dependency the operator never asked to use.
func TestStart_UnavailableHandoffWithoutRequestFinishesPairingOnly(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	handoff := &recordingHandoff{err: errors.New("onboarding handoff authorization is not configured on the control plane")}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithOnboardingHandoff(handoff),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
	)

	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State, "pairing-only is the designed terminal state, not a failure")
	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	var skipped string
	for _, event := range events {
		if event.StepID == onboard.StepApplySelection && event.Status == onboard.StepStatusSkipped {
			skipped = event.Detail
		}
	}
	require.Contains(t, skipped, "pairing-only")
	require.Contains(t, skipped, "control plane")
}

// onboard connect supplies a selection that names the durable machine, while
// the handoff names the node. vrooli-onboarding refuses a handoff whose target
// differs from its selection's, so the selection must reach it re-targeted to
// the node; a selection for a different machine is not rewritten.
func TestStart_MachineTargetedSelectionReachesHandoffAsTheNode(t *testing.T) {
	for _, tc := range []struct {
		name, selectionTarget, wantTarget string
	}{
		{"machine id becomes the node", "machine-1", testNodeID},
		{"empty target becomes the node", "", testNodeID},
		{"another machine is left for onboarding to refuse", "machine-2", "machine-2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := mocks.NewFakeRepository()
			driver := &onboardingRunnerDriver{
				FakeSSHDriver: &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)},
				results:       []onboarding.Result{{ExitCode: 0, Stdout: `{"status":"applied"}`}, {ExitCode: 0, Stdout: `{"status":"ready"}`}},
			}
			handoff := &recordingHandoff{selection: onboarding.Selection{Scenarios: []string{"system-monitor"}, Apply: true}}
			svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
				onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
				onboard.WithOnboardingHandoff(handoff),
				onboard.WithRevisionResolver(&fakeRevResolver{}),
			)
			in := validInput()
			in.MachineID = "machine-1"
			in.Selection = &onboarding.Selection{SchemaVersion: "v1", Target: tc.selectionTarget, Apply: true, Scenarios: []string{"system-monitor"}}
			dec, err := svc.Start(context.Background(), in)
			require.NoError(t, err)
			waitTerminal(t, svc, dec.OpID)
			require.NotNil(t, handoff.request.DesiredSelection)
			require.Equal(t, tc.wantTarget, handoff.request.DesiredSelection.Target)
			require.Equal(t, testNodeID, handoff.request.Target)
		})
	}
}

func TestStart_OnboardingHandoffReceivesIdentityAndAppliesReturnedSelection(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &onboardingRunnerDriver{
		FakeSSHDriver: &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)},
		results: []onboarding.Result{
			{ExitCode: 0, Stdout: `{"status":"applied"}`},
			{ExitCode: 0, Stdout: `{"status":"ready"}`},
		},
	}
	handoff := &recordingHandoff{selection: onboarding.Selection{
		Scenarios:         []string{"browser-automation-studio"},
		OptionalResources: []string{"ollama"},
		Apply:             true,
	}}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithOnboardingHandoff(handoff),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
	)

	in := validInput()
	in.MachineID = "machine-1"
	in.NodeKind = "agent"
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateSucceeded, op.State)
	require.Equal(t, onboarding.HandoffRequest{Target: testNodeID, MachineID: "machine-1", NodeID: testNodeID, NodeKind: "agent"}, handoff.request)
	require.Len(t, driver.commands, 2)
	require.Contains(t, driver.commands[0], "handoff apply --selection")
	require.Contains(t, driver.commands[0], "$HOME/.vrooli/bin/vrooli-onboarding")
	require.Contains(t, driver.commands[1], "readiness --json")
	require.Contains(t, driver.commands[1], "$HOME/.vrooli/bin/vrooli-onboarding")

	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	var applied bool
	for _, event := range events {
		if event.StepID == onboard.StepApplySelection && event.Status == onboard.StepStatusOK {
			applied = true
		}
	}
	require.True(t, applied, "returned onboarding selection must be represented in durable operation history")
}

func TestStart_AComputerThatJoinsIsNotLimited(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	issuer := &mocks.FakeCodeIssuer{Code: testCode}
	confirmer := &mocks.FakeOnlineConfirmer{Online: true}
	svc := onboard.NewService(repo, driver, issuer, confirmer, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
	)

	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)
	require.Empty(t, issuer.LastParams.Scopes, "pairing gives a computer that joins full control")
	for _, arg := range driver.CapturedArgs {
		require.NotContains(t, arg, "limit")
	}
}

func TestStart_JoiningAgainKeepsWhatTheComputerMayDo(t *testing.T) {
	for _, scopes := range [][]string{nil, {}, {"vrooli-bridge:read", "scenario-to-cloud:read"}} {
		repo := mocks.NewFakeRepository()
		driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
		issuer := &mocks.FakeCodeIssuer{Code: testCode}
		confirmer := &mocks.FakeOnlineConfirmer{Online: true}
		svc := onboard.NewService(repo, driver, issuer, confirmer, schedule.System(),
			onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
			onboard.WithRevisionResolver(&fakeRevResolver{}),
		)

		in := validInput()
		in.PairingScopes = scopes
		dec, err := svc.Start(context.Background(), in)
		require.NoError(t, err)
		op := waitTerminal(t, svc, dec.OpID)
		require.Equal(t, onboard.StatePaired, op.State)
		require.Equal(t, in.PairingScopes, issuer.LastParams.Scopes)
	}
}

func TestStart_ProvisionSudoThreadsAndNamesOutcome(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{
		RunBootstrapMarkers: successMarkers(testNodeID),
		FirstTouchSudoState: "provisioned",
	}
	issuer := &mocks.FakeCodeIssuer{Code: testCode}
	confirmer := &mocks.FakeOnlineConfirmer{Online: true}
	svc := newTestService(repo, driver, issuer, confirmer)

	in := validInput()
	in.ProvisionSudo = true
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)

	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)

	// The provisioning intent was threaded down to the SSH first-touch seam...
	require.True(t, driver.CapturedProvisionSudo, "provision_sudo must reach FirstTouchParams")

	// ...and the ssh-setup OK step names the sudo outcome (never a credential).
	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	var sshSetupDetail string
	for _, ev := range events {
		if ev.StepID == onboard.StepSSHSetup && ev.Status == onboard.StepStatusOK {
			sshSetupDetail = ev.Detail
		}
	}
	require.Contains(t, sshSetupDetail, "sudo: provisioned")
	require.NotContains(t, sshSetupDetail, testPassword)
}

func TestStart_SetupProfileThreadsToBootstrapArgs(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	issuer := &mocks.FakeCodeIssuer{Code: testCode}
	confirmer := &mocks.FakeOnlineConfirmer{Online: true}
	svc := newTestService(repo, driver, issuer, confirmer)

	in := validInput()
	in.SetupPreset = "production"

	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)

	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)

	// The preset expands to one canonical setup profile at the bootstrap seam.
	requireArgPair(t, driver.CapturedArgs, "--setup-profile", "production")
}

func TestStart_ProvisionServiceUserThreadsToBootstrapArgs(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	svc := newTestService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})

	in := validInput()
	in.User = "matthalloran8"
	in.ProvisionServiceUser = "root"
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	_ = waitTerminal(t, svc, dec.OpID)
	requireArgPair(t, driver.CapturedArgs, "--provision-service-user", "root")
}

func TestStart_SetupProfileOmittedWhenEmpty(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	svc := newTestService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})

	// validInput carries no profile — the node falls through to `vrooli setup`'s
	// own defaults, so none of the profile flags are emitted.
	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)

	for _, flag := range []string{"--setup-profile", "--setup-environment", "--setup-resources", "--setup-scenarios", "--include-optional"} {
		require.NotContains(t, driver.CapturedArgs, flag, "empty profile must not emit %s", flag)
	}
}

func TestStart_SetupProfileValidation(t *testing.T) {
	cases := map[string]struct {
		mutate func(*onboard.StartInput)
		field  string
	}{
		"unknown preset with shell characters": {func(in *onboard.StartInput) { in.SetupPreset = "dev|x" }, "setup_preset"},
		"bad preset":                           {func(in *onboard.StartInput) { in.SetupPreset = "staging" }, "setup_preset"},
		"unsafe provisioning user":             {func(in *onboard.StartInput) { in.ProvisionServiceUser = "root;bad" }, "provision_service_user"},
		"same provisioning user":               {func(in *onboard.StartInput) { in.ProvisionServiceUser = in.User }, "provision_service_user"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc := newTestService(mocks.NewFakeRepository(), &mocks.FakeSSHDriver{}, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{})
			in := validInput()
			tc.mutate(&in)
			_, err := svc.Start(context.Background(), in)
			var invalid onboard.ErrInvalid
			require.ErrorAs(t, err, &invalid)
			require.Equal(t, tc.field, invalid.Field)
			// A rejected request still zeroes the transient password.
			require.Equal(t, strings.Repeat("\x00", len(testPassword)), string(in.Password))
		})
	}
}

// requireArgPair asserts args contains flag immediately followed by value.
func requireArgPair(t *testing.T, args []string, flag, value string) {
	t.Helper()
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return
		}
	}
	t.Fatalf("expected args to contain %q %q, got %v", flag, value, args)
}

func TestStart_SecretsNeverPersisted(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	issuer := &mocks.FakeCodeIssuer{Code: testCode}
	confirmer := &mocks.FakeOnlineConfirmer{Online: true}
	svc := newTestService(repo, driver, issuer, confirmer)

	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State)

	// Neither the password nor the pairing code may appear anywhere in the durable
	// op row.
	opBlob := op.Host + op.User + op.NodeName + op.TargetRevision + op.RepoURL + op.NodeID + string(op.FailureReason)
	require.NotContains(t, opBlob, testPassword)
	require.NotContains(t, opBlob, testCode)

	// …nor in any persisted step-event detail.
	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	for _, ev := range events {
		require.NotContains(t, ev.Detail, testPassword, "step %q leaked the password", ev.StepID)
		require.NotContains(t, ev.Detail, testCode, "step %q leaked the pairing code", ev.StepID)
	}
}

func TestStart_DryRunTouchesNothing(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{}
	svc := newTestService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})

	in := validInput()
	in.DryRun = true
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	require.True(t, dec.DryRun)
	require.Empty(t, dec.OpID)

	// No op created, no host touched, password zeroed.
	ops, err := svc.ListOps(context.Background(), onboard.ListFilter{})
	require.NoError(t, err)
	require.Empty(t, ops)
	require.Equal(t, 0, driver.FirstTouchCalls)
	require.Equal(t, strings.Repeat("\x00", len(testPassword)), string(in.Password))
}

func TestStart_Validation(t *testing.T) {
	svc := newTestService(mocks.NewFakeRepository(), &mocks.FakeSSHDriver{}, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{})

	cases := map[string]func(*onboard.StartInput){
		"host":              func(in *onboard.StartInput) { in.Host = "" },
		"control_plane_url": func(in *onboard.StartInput) { in.ControlPlaneURL = "" },
	}
	for field, mutate := range cases {
		t.Run(field, func(t *testing.T) {
			in := validInput()
			mutate(&in)
			_, err := svc.Start(context.Background(), in)
			var invalid onboard.ErrInvalid
			require.ErrorAs(t, err, &invalid)
			require.Equal(t, field, invalid.Field)
		})
	}
}

func TestStart_FailAtEachPhase(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*mocks.FakeSSHDriver, *mocks.FakeCodeIssuer, *mocks.FakeOnlineConfirmer)
		want  onboard.FailureReason
	}{
		{"first-touch", func(driver *mocks.FakeSSHDriver, _ *mocks.FakeCodeIssuer, _ *mocks.FakeOnlineConfirmer) {
			driver.FirstTouchErr = errors.New("auth failed")
		}, onboard.FailureSSHSetup},
		{"push-script", func(driver *mocks.FakeSSHDriver, _ *mocks.FakeCodeIssuer, _ *mocks.FakeOnlineConfirmer) {
			driver.PushScriptErr = errors.New("scp failed")
		}, onboard.FailureScriptPush},
		{"code-issue", func(_ *mocks.FakeSSHDriver, issuer *mocks.FakeCodeIssuer, _ *mocks.FakeOnlineConfirmer) {
			issuer.Err = errors.New("mint failed")
		}, onboard.FailurePairingIssue},
		{"verify-offline", func(driver *mocks.FakeSSHDriver, _ *mocks.FakeCodeIssuer, confirmer *mocks.FakeOnlineConfirmer) {
			driver.RunBootstrapMarkers = successMarkers(testNodeID)
			confirmer.Online = false
		}, onboard.FailureVerifyOnline},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			driver := &mocks.FakeSSHDriver{}
			issuer := &mocks.FakeCodeIssuer{Code: testCode}
			confirmer := &mocks.FakeOnlineConfirmer{Online: true}
			tc.setup(driver, issuer, confirmer)
			svc := newTestService(mocks.NewFakeRepository(), driver, issuer, confirmer)
			dec, err := svc.Start(context.Background(), validInput())
			require.NoError(t, err)
			op := waitTerminal(t, svc, dec.OpID)
			require.Equal(t, onboard.StateFailed, op.State)
			require.Equal(t, tc.want, op.FailureReason)
		})
	}

	t.Run("bootstrap-ok-but-no-node-id", func(t *testing.T) {
		// Bootstrap text is not identity evidence; an absent durable result fails.
		markers := []onboard.Marker{{Event: "run-start"}, {Event: "run-ok", Detail: "done"}}
		driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: markers}
		svc := onboard.NewService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(), onboard.WithEnrollmentResolver(fixedEnrollmentResolver{}), onboard.WithRevisionResolver(&fakeRevResolver{}))
		dec, err := svc.Start(context.Background(), validInput())
		require.NoError(t, err)
		op := waitTerminal(t, svc, dec.OpID)
		require.Equal(t, onboard.StateFailed, op.State)
		require.Equal(t, onboard.FailureVerifyOnline, op.FailureReason)
	})
}

func TestStart_BootstrapExitCodes(t *testing.T) {
	cases := []struct {
		exit   int
		reason onboard.FailureReason
	}{
		{2, onboard.FailureBootstrapUsage},
		{3, onboard.FailureUnsupportedPlatform},
		{4, onboard.FailurePairing},
		{1, onboard.FailureBootstrap},
		{7, onboard.FailureBootstrap},
	}
	for _, tc := range cases {
		t.Run(string(tc.reason), func(t *testing.T) {
			// run-fail markers up to a point, then a non-zero exit.
			markers := []onboard.Marker{{Event: "run-start"}, {Event: "step-start", Step: "clone"}, {Event: "step-fail", Step: "clone", Detail: "boom"}, {Event: "run-fail", Detail: "boom"}}
			driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: markers, RunBootstrapExit: tc.exit}
			svc := newTestService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})
			dec, err := svc.Start(context.Background(), validInput())
			require.NoError(t, err)
			op := waitTerminal(t, svc, dec.OpID)
			require.Equal(t, onboard.StateFailed, op.State)
			require.Equal(t, tc.reason, op.FailureReason)
			require.Equal(t, int32(tc.exit), op.ExitCode)
		})
	}
}

func TestStart_BootstrapControlPlanePreflightFailureIsReachability(t *testing.T) {
	markers := []onboard.Marker{
		{Event: "run-start"},
		{Event: "step-start", Step: "control-plane"},
		{Event: "step-fail", Step: "control-plane", Detail: "control plane at http://cp:18767 is unreachable"},
		{Event: "run-fail", Detail: "control plane at http://cp:18767 is unreachable"},
	}
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: markers, RunBootstrapExit: 1}
	svc := newTestService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})
	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailureControlPlaneUnreachable, op.FailureReason)
}

func TestStart_FailedOpPersistsNodeDiagnostics(t *testing.T) {
	// A bootstrap that fails carries the node-side diagnostic tail (the concrete
	// cause — e.g. the make setup error) onto the durable op so the operator can
	// read it after the fact (CLI status / UI re-read), not just the reason code.
	const nodeOutput = "make[1]: *** [setup] Error 2\nvrooli setup failed: postgres not reachable"
	markers := []onboard.Marker{{Event: "run-start"}, {Event: "step-start", Step: "setup"}, {Event: "step-fail", Step: "setup", Detail: "make setup failed (exit 2) — see output above"}, {Event: "run-fail", Detail: "boom"}}
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: markers, RunBootstrapExit: 1, RunBootstrapDiagnostics: nodeOutput}
	svc := newTestService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})
	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailureBootstrap, op.FailureReason)
	require.Equal(t, nodeOutput, op.FailureDetail, "the node's failing-step output must be persisted on the op")
}

func TestStart_BootstrapFailureDoesNotRequirePairingRow(t *testing.T) {
	driver := &mocks.FakeSSHDriver{
		RunBootstrapExit:        1,
		RunBootstrapDiagnostics: "vrooli setup failed: required tool missing",
	}
	resolver := fixedEnrollmentResolver{err: sql.ErrNoRows}
	svc := onboard.NewService(
		mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode},
		&mocks.FakeOnlineConfirmer{Online: true}, schedule.System(), onboard.WithEnrollmentResolver(resolver),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
	)

	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailureBootstrap, op.FailureReason)
	require.Equal(t, int32(1), op.ExitCode)
	require.Equal(t, "vrooli setup failed: required tool missing", op.FailureDetail)
}

func TestStart_ControlPlaneSideFailureHasNoDiagnostics(t *testing.T) {
	// A failure BEFORE the remote script runs (here: SSH first touch) produced no
	// node output, so FailureDetail stays empty — we never fabricate a tail.
	driver := &mocks.FakeSSHDriver{FirstTouchErr: errors.New("connection refused")}
	svc := newTestService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})
	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailureSSHSetup, op.FailureReason)
	require.Empty(t, op.FailureDetail)
}

func TestCancel_DrivesToCancelled(t *testing.T) {
	// RunBootstrap blocks until the op-scoped context is cancelled.
	driver := &mocks.FakeSSHDriver{RunBootstrapBlock: true}
	svc := newTestService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})

	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)

	// Wait until the orchestrator is in the bootstrapping phase, then cancel.
	require.Eventually(t, func() bool {
		op, _, err := svc.GetOp(context.Background(), dec.OpID)
		return err == nil && op.State == onboard.StateBootstrapping
	}, 3*time.Second, 10*time.Millisecond)

	_, err = svc.Cancel(context.Background(), dec.OpID)
	require.NoError(t, err)

	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateCancelled, op.State)
}

func TestRemoveFailed_RemovesOnlyFailedLocalHistory(t *testing.T) {
	repo := mocks.NewFakeRepository()
	repo.Seed(onboard.Op{ID: "failed", Host: "build-node.example.test", State: onboard.StateFailed, CreatedAt: time.Now().UTC()})
	repo.Seed(onboard.Op{ID: "succeeded", Host: "build-node.example.test", State: onboard.StateSucceeded, CreatedAt: time.Now().UTC()})
	svc := newTestService(repo, &mocks.FakeSSHDriver{}, &mocks.FakeCodeIssuer{}, &mocks.FakeOnlineConfirmer{})

	require.NoError(t, svc.RemoveFailed(context.Background(), "failed"))
	_, _, err := svc.GetOp(context.Background(), "failed")
	require.ErrorAs(t, err, new(onboard.ErrOpNotFound))

	err = svc.RemoveFailed(context.Background(), "succeeded")
	require.ErrorAs(t, err, new(onboard.ErrInvalid))
	_, _, err = svc.GetOp(context.Background(), "succeeded")
	require.NoError(t, err)
}

func TestResumeInterrupted_MarksOrphansFailed(t *testing.T) {
	repo := mocks.NewFakeRepository()
	svc := newTestService(repo, &mocks.FakeSSHDriver{}, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{})

	// Seed an op left mid-flight by a "previous process".
	repo.Seed(onboard.Op{ID: "orphan-1", Host: "h", State: onboard.StateBootstrapping, CreatedAt: time.Now().UTC()})
	repo.Seed(onboard.Op{ID: "done-1", Host: "h", State: onboard.StateSucceeded, CreatedAt: time.Now().UTC()})

	n, err := svc.ResumeInterrupted(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, n)

	orphan, _, err := svc.GetOp(context.Background(), "orphan-1")
	require.NoError(t, err)
	require.Equal(t, onboard.StateFailed, orphan.State)
	require.Equal(t, onboard.FailureInterrupted, orphan.FailureReason)
	require.False(t, orphan.FinishedAt.IsZero())

	done, _, err := svc.GetOp(context.Background(), "done-1")
	require.NoError(t, err)
	require.Equal(t, onboard.StateSucceeded, done.State)
}

func TestWait_TimesOutWhileRunning(t *testing.T) {
	driver := &mocks.FakeSSHDriver{RunBootstrapBlock: true}
	svc := newTestService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true})
	dec, err := svc.Start(context.Background(), validInput())
	require.NoError(t, err)

	op, timedOut, err := svc.Wait(context.Background(), dec.OpID, 100*time.Millisecond)
	require.NoError(t, err)
	require.True(t, timedOut)
	require.False(t, op.State.Terminal())

	// Clean up the blocked goroutine.
	_, _ = svc.Cancel(context.Background(), dec.OpID)
	waitTerminal(t, svc, dec.OpID)
}

// An update whose selection applied but still waits on operator input (an
// unset credential, a check still settling) is a successful update with an
// incomplete configuration, not a failed onboarding.
func TestStart_IncompleteConfigurationFinishesSucceededAndNamesBlockers(t *testing.T) {
	repo := mocks.NewFakeRepository()
	blocked := "Error: configuration is not complete: 2 blocking item(s) remain; blockers: credential vrooli/openrouter:api-key — the credential is declared and not configured. | readiness credential_store — credential_store status is still being checked."
	driver := &onboardingRunnerDriver{
		FakeSSHDriver: &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)},
		results: []onboarding.Result{
			{ExitCode: onboarding.ExitConfigurationIncomplete, Stderr: blocked},
			{ExitCode: onboarding.ExitConfigurationIncomplete, Stderr: blocked, Stdout: `{"status":"READINESS_STATE_MISSING"}`},
		},
	}
	handoff := &recordingHandoff{selection: onboarding.Selection{Scenarios: []string{"system-monitor"}, Apply: true}}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithOnboardingHandoff(handoff),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
	)
	in := validInput()
	in.MachineID = "machine-1"
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateSucceeded, op.State)
	require.Empty(t, op.FailureReason)

	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	var detail string
	for _, event := range events {
		if event.StepID == onboard.StepApplySelection && event.Status == onboard.StepStatusOK {
			detail = event.Detail
		}
	}
	require.Contains(t, detail, "configuration is incomplete")
	require.Contains(t, detail, "credential vrooli/openrouter:api-key")
	require.Contains(t, detail, "readiness credential_store")
}

// vrooli-onboarding rebuilds itself from the shipped sources and re-executes;
// the same incomplete-configuration result then surfaces with a different exit
// code. The verdict follows the named blockers, not the number.
func TestStart_IncompleteConfigurationIsRecognisedOnAnyExitCodeThatNamesBlockers(t *testing.T) {
	repo := mocks.NewFakeRepository()
	blocked := "Error: configuration is not complete: 1 blocking item(s) remain; blockers: credential vrooli/postgres:password — the credential is declared and not configured."
	driver := &onboardingRunnerDriver{
		FakeSSHDriver: &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)},
		results: []onboarding.Result{
			{ExitCode: 255, Stderr: blocked},
			{ExitCode: 255, Stderr: blocked},
		},
	}
	handoff := &recordingHandoff{selection: onboarding.Selection{Scenarios: []string{"system-monitor"}, Apply: true}}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithOnboardingHandoff(handoff),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
	)
	in := validInput()
	in.MachineID = "machine-1"
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateSucceeded, op.State)
	require.Empty(t, op.FailureReason)
}

// A remote failure that names no blockers still fails the op.
func TestStart_RemoteFailureWithoutBlockersStillFails(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &onboardingRunnerDriver{
		FakeSSHDriver: &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)},
		results: []onboarding.Result{
			{ExitCode: 70, Stderr: "Error: the node ran out of disk"},
			{ExitCode: 70, Stderr: "Error: the node ran out of disk"},
		},
	}
	handoff := &recordingHandoff{selection: onboarding.Selection{Scenarios: []string{"system-monitor"}, Apply: true}}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithOnboardingHandoff(handoff),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
	)
	in := validInput()
	in.MachineID = "machine-1"
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StateFailed, op.State)
	require.Equal(t, onboard.FailureOnboarding, op.FailureReason)
}

// A later check may find a missing credential on the same machine where an
// application failed. That does not turn the failed change into an applied one.
func TestStart_FailedChangeCannotBeHiddenByReadinessBlockers(t *testing.T) {
	blocked := "configuration is not complete: 1 blocking item(s) remain; blockers: readiness credential_store — still checking"
	for _, tc := range []struct {
		name  string
		apply onboarding.Result
	}{
		{"start failed", onboarding.Result{ExitCode: 1, Stderr: "1 of 3 steps were not done", Stdout: `{"items":[{"name":"system-monitor","disposition":"done"},{"name":"vrooli-bridge","disposition":"failed","error":"dependency did not start"}]}`}},
		{"setup refused", onboarding.Result{ExitCode: 1, Stderr: strings.Repeat("building packages\n", 1024) + "scenario setup failed"}},
		{"reported failed step", onboarding.Result{ExitCode: onboarding.ExitConfigurationIncomplete, Stderr: blocked, Stdout: `{"items":[{"name":"vrooli-bridge","disposition":"failed"}]}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			driver := &onboardingRunnerDriver{
				FakeSSHDriver: &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)},
				results:       []onboarding.Result{tc.apply, {ExitCode: onboarding.ExitConfigurationIncomplete, Stderr: blocked, Stdout: `{"diagnostic":"full readiness report"}`}},
			}
			svc := onboard.NewService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
				onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
				onboard.WithOnboardingHandoff(&recordingHandoff{selection: onboarding.Selection{Scenarios: []string{"vrooli-bridge"}, Apply: true}}),
				onboard.WithRevisionResolver(&fakeRevResolver{}),
			)
			in := validInput()
			in.MachineID = "machine-1"
			dec, err := svc.Start(context.Background(), in)
			require.NoError(t, err)
			op := waitTerminal(t, svc, dec.OpID)
			require.Equal(t, onboard.StateFailed, op.State)
			require.Equal(t, onboard.FailureOnboarding, op.FailureReason)
			require.Equal(t, testNodeID, op.NodeID)
			require.LessOrEqual(t, len(op.FailureDetail), 8*1024)
			require.NotContains(t, op.FailureDetail, "full readiness report")
			if tc.name == "setup refused" {
				require.Contains(t, op.FailureDetail, "scenario setup failed")
			}
			_, events, err := svc.GetOp(t.Context(), dec.OpID)
			require.NoError(t, err)
			for _, event := range events {
				if event.Status == onboard.StepStatusFailed {
					require.NotEmpty(t, event.Detail)
					require.Less(t, len(event.Detail), 512)
					require.NotContains(t, event.Detail, "\n")
					require.NotContains(t, event.Detail, "full readiness report")
				}
			}
			if tc.apply.Stdout != "" {
				require.NotEmpty(t, op.ConfigurationDispositions)
				require.Equal(t, "failed", op.ConfigurationDispositions[len(op.ConfigurationDispositions)-1].Disposition)
			}
		})
	}
}

// A join-only setup installs nothing that could apply a selection, so what the
// control plane itself would choose is not asked for either.
func TestStart_JoinOnlySetupAsksForNoSelection(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	handoff := &recordingHandoff{selection: onboarding.Selection{Scenarios: []string{"vrooli-bridge"}, Apply: true}}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithOnboardingHandoff(handoff),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
		onboard.WithWorkingTreeSource(&mocks.FakeWorkingTreeSource{}),
		onboard.WithArtifactBuilder(&mocks.FakeArtifactBuilder{}),
	)
	in := validInput()
	in.SetupPreset = "presence"
	in.SourceMode = onboard.SourceModeWorkingTree
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	require.Equal(t, onboard.StatePaired, waitTerminal(t, svc, dec.OpID).State)
	require.Empty(t, handoff.request)
}
