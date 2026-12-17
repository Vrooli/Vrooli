package flows

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type decisionFixture struct {
	response *inferencev1.DecideResponse
	request  *inferencev1.DecideRequest
	err      error
	delay    time.Duration
	timeout  time.Duration
	timeouts []time.Duration
}

type leaseDecisionFixture struct {
	decisionFixture
	acquire                                *inferencev1.AcquireLeaseResponse
	renew                                  *inferencev1.RenewLeaseResponse
	acquireErr, renewErr                   error
	acquireCalls, renewCalls, releaseCalls int
	acquireRequest                         *inferencev1.AcquireLeaseRequest
	decideCalls                            int
	acquireDelay                           time.Duration
}

func (f *leaseDecisionFixture) Decide(ctx context.Context, req *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	f.decideCalls++
	return f.decisionFixture.Decide(ctx, req)
}
func (f *leaseDecisionFixture) AcquireLease(_ context.Context, req *connect.Request[inferencev1.AcquireLeaseRequest]) (*connect.Response[inferencev1.AcquireLeaseResponse], error) {
	f.acquireCalls++
	f.acquireRequest = req.Msg
	if f.acquireDelay > 0 {
		time.Sleep(f.acquireDelay)
	}
	if f.acquireErr != nil {
		return nil, f.acquireErr
	}
	return connect.NewResponse(f.acquire), nil
}
func (f *leaseDecisionFixture) RenewLease(_ context.Context, _ *connect.Request[inferencev1.RenewLeaseRequest]) (*connect.Response[inferencev1.RenewLeaseResponse], error) {
	f.renewCalls++
	if f.renewErr != nil {
		return nil, f.renewErr
	}
	return connect.NewResponse(f.renew), nil
}
func (f *leaseDecisionFixture) ReleaseLease(_ context.Context, _ *connect.Request[inferencev1.ReleaseLeaseRequest]) (*connect.Response[inferencev1.ReleaseLeaseResponse], error) {
	f.releaseCalls++
	return connect.NewResponse(&inferencev1.ReleaseLeaseResponse{Released: true}), nil
}

func validLeaseResponse(expiry time.Time) *inferencev1.AcquireLeaseResponse {
	return &inferencev1.AcquireLeaseResponse{Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_ACQUIRED, LeaseId: "opaque-lease", ResourceRole: semanticLeaseRole, Model: "local-decision-model", Digest: "sha256:fixture", ExpiresAtUnixMs: expiry.UnixMilli(), DeclaredVramBytes: 1024, ResidencyMemoryObserved: true, EnsureResidentMs: 7, ObservedVramBytes: 900}
}

func TestSemanticOptionLeaseIsLazyRunScopedAndPinned(t *testing.T) {
	confidence := 0.9
	runner := &leaseDecisionFixture{acquire: validLeaseResponse(time.Now().Add(time.Minute)), decisionFixture: decisionFixture{response: &inferencev1.DecideResponse{Provider: "local", Model: "local-decision-model", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{Goal: "open Settings", Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	ctx, release := controller.BeginRun(context.Background())
	defer release()
	if _, _, _, err := controller.Choose(ctx, AgentWorld{Goal: "no observation"}); err != nil {
		t.Fatal(err)
	}
	if runner.acquireCalls != 0 {
		t.Fatalf("lease acquired before semantic options existed: calls=%d", runner.acquireCalls)
	}
	_, firstEvidence, used, err := controller.Choose(ctx, world)
	if err != nil || !used {
		t.Fatalf("choose used=%v err=%v", used, err)
	}
	if firstEvidence == nil || firstEvidence.ResidencyLeaseEvent != "acquired" || firstEvidence.ResidencyDecisionClass != "cold_model_admission" || !firstEvidence.ResidencyMemoryObserved || firstEvidence.ResidencyEnsureMS != 7 || firstEvidence.ResidencyObservedVRAMBytes != 900 || firstEvidence.ResidencyResidentBeforeAcquire {
		t.Fatalf("first decision did not retain cold lease admission: %#v", firstEvidence)
	}
	_, secondEvidence, used, err := controller.Choose(ctx, world)
	if err != nil || !used {
		t.Fatalf("second choose used=%v err=%v", used, err)
	}
	if secondEvidence == nil || secondEvidence.ResidencyLeaseEvent != "reused" || secondEvidence.ResidencyDecisionClass != "warm_resident_lease" {
		t.Fatalf("second decision did not retain warm lease reuse: %#v", secondEvidence)
	}
	if runner.acquireCalls != 1 || runner.acquireRequest.GetResourceRole() != semanticLeaseRole || runner.acquireRequest.GetMaxDwellMs() != semanticLeaseMaxDwell.Milliseconds() || runner.acquireRequest.GetQueueTimeoutMs() != semanticLeaseQueueWait.Milliseconds() || runner.decideCalls != 2 {
		t.Fatalf("acquire=%d request=%#v decide=%d", runner.acquireCalls, runner.acquireRequest, runner.decideCalls)
	}
	if runner.request.GetRole() != SemanticOptionRole || runner.request.GetPinResourceRole() != semanticLeaseRole || runner.request.GetResidencyLeaseId() != "opaque-lease" || runner.request.GetProfile() != sharedv1.Profile_PROFILE_LOCAL_ONLY {
		t.Fatalf("decision not bound to local lease: %#v", runner.request)
	}
	if runner.releaseCalls != 0 {
		t.Fatalf("released before run ended: %d", runner.releaseCalls)
	}
	release()
	if runner.releaseCalls != 1 {
		t.Fatalf("release calls=%d, want 1", runner.releaseCalls)
	}
}

func TestSemanticOptionEvidenceSeparatesLeaseWaitFromGatewayDecisionTime(t *testing.T) {
	confidence := 0.9
	runner := &leaseDecisionFixture{
		acquire: validLeaseResponse(time.Now().Add(time.Minute)), acquireDelay: 12 * time.Millisecond,
		decisionFixture: decisionFixture{delay: 17 * time.Millisecond, response: &inferencev1.DecideResponse{Provider: "local", Model: "local-decision-model", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}},
	}
	controller := NewSemanticOptionController(runner)
	ctx, release := controller.BeginRun(context.Background())
	defer release()
	world := AgentWorld{Goal: "open Settings", Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	_, evidence, used, err := controller.Choose(ctx, world)
	if err != nil || !used || evidence == nil {
		t.Fatalf("used=%v evidence=%#v err=%v", used, evidence, err)
	}
	if evidence.ResidencyLeaseMS < 8 || evidence.GatewayDecideMS < 12 {
		t.Fatalf("lease and Gateway timing were not independently measured: %#v", evidence)
	}
	if evidence.LatencyMS != evidence.ResidencyLeaseMS+evidence.GatewayDecideMS {
		t.Fatalf("total semantic latency=%d, lease=%d + Gateway=%d", evidence.LatencyMS, evidence.ResidencyLeaseMS, evidence.GatewayDecideMS)
	}
	if evidence.Provider != "local" || evidence.Model != "local-decision-model" || evidence.ProviderCallsMade != 1 {
		t.Fatalf("provider call identity missing: %#v", evidence)
	}
	if evidence.ResidencyLeaseEvent != "acquired" || evidence.ResidencyDecisionClass != "cold_model_admission" || evidence.ResidencyModel != "local-decision-model" || evidence.ResidencyDigest != "sha256:fixture" || evidence.ResidencyDeclaredVRAMBytes != 1024 || !evidence.ResidencyMemoryObserved || evidence.ResidencyObservedVRAMBytes != 900 {
		t.Fatalf("lease identity and first-admission class missing: %#v", evidence)
	}
}

func TestSemanticOptionResidencyClassUsesPinnedModelPreAcquireState(t *testing.T) {
	confidence := 0.9
	world := AgentWorld{Goal: "open Settings", Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	runner := &leaseDecisionFixture{acquire: validLeaseResponse(time.Now().Add(time.Minute)), decisionFixture: decisionFixture{response: &inferencev1.DecideResponse{Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}}}
	runner.acquire.ResidentBeforeAcquire = true
	controller := NewSemanticOptionController(runner)
	ctx, release := controller.BeginRun(context.Background())
	defer release()
	_, evidence, used, err := controller.Choose(ctx, world)
	if err != nil || !used || evidence == nil {
		t.Fatalf("used=%v evidence=%#v err=%v", used, evidence, err)
	}
	if evidence.ResidencyDecisionClass != "warm_resident_admission" || !evidence.ResidencyResidentBeforeAcquire || !evidence.ResidencyMemoryObserved {
		t.Fatalf("preloaded candidate was not classified as warm: %#v", evidence)
	}
}

func TestSemanticOptionLeaseRefusalAndInvalidIdentityFailClosed(t *testing.T) {
	world := AgentWorld{Goal: "open Settings", Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	for name, lease := range map[string]*inferencev1.AcquireLeaseResponse{
		"refused": {Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_REFUSED, Reason: "capacity"},
		"wrong role": func() *inferencev1.AcquireLeaseResponse {
			r := validLeaseResponse(time.Now().Add(time.Minute))
			r.ResourceRole = "other"
			return r
		}(),
		"missing digest": func() *inferencev1.AcquireLeaseResponse {
			r := validLeaseResponse(time.Now().Add(time.Minute))
			r.Digest = ""
			return r
		}(),
		"expired": validLeaseResponse(time.Now().Add(-time.Second)),
	} {
		t.Run(name, func(t *testing.T) {
			runner := &leaseDecisionFixture{acquire: lease}
			controller := NewSemanticOptionController(runner)
			ctx, release := controller.BeginRun(context.Background())
			defer release()
			_, evidence, used, err := controller.Choose(ctx, world)
			if err != nil || used || evidence == nil || evidence.Outcome == "" {
				t.Fatalf("used=%v evidence=%#v err=%v", used, evidence, err)
			}
			if runner.decideCalls != 0 {
				t.Fatalf("decision called after lease rejected: %d", runner.decideCalls)
			}
			if name == "wrong role" || name == "missing digest" || name == "expired" {
				if runner.releaseCalls != 1 {
					t.Fatalf("malformed acquired lease was not released: %d", runner.releaseCalls)
				}
			}
		})
	}
}

func TestSemanticOptionLeaseRenewalFailureDoesNotDecideAndStillReleases(t *testing.T) {
	runner := &leaseDecisionFixture{acquire: validLeaseResponse(time.Now().Add(time.Second)), decisionFixture: decisionFixture{response: &inferencev1.DecideResponse{Provider: "local", Model: "local-decision-model", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: semanticFallbackOption}}}}, renewErr: context.DeadlineExceeded}
	controller := NewSemanticOptionController(runner)
	ctx, release := controller.BeginRun(context.Background())
	world := AgentWorld{Goal: "open Settings", Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	if _, _, _, err := controller.Choose(ctx, world); err != nil {
		t.Fatal(err)
	}
	_, evidence, used, err := controller.Choose(ctx, world)
	if err != nil || used || evidence == nil || evidence.Outcome != "residency_renewal_failed" {
		t.Fatalf("used=%v evidence=%#v err=%v", used, evidence, err)
	}
	if runner.renewCalls != 1 || runner.decideCalls != 1 {
		t.Fatalf("renew=%d decide=%d", runner.renewCalls, runner.decideCalls)
	}
	release()
	if runner.releaseCalls != 1 {
		t.Fatalf("lease release calls=%d", runner.releaseCalls)
	}
}

func (f *decisionFixture) Decide(ctx context.Context, req *connect.Request[inferencev1.DecideRequest]) (*connect.Response[inferencev1.DecideResponse], error) {
	f.request = req.Msg
	if deadline, ok := ctx.Deadline(); ok {
		f.timeout = time.Until(deadline)
		f.timeouts = append(f.timeouts, f.timeout)
	}
	if f.delay > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(f.delay):
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	return connect.NewResponse(f.response), nil
}

func TestSemanticOptionControllerUsesColdWarmAndPerModelDeadlines(t *testing.T) {
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Provider: "local", Model: "accurate-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: semanticFallbackOption}}}}
	controller := NewSemanticOptionController(runner)
	controller.Timeout = 0 // zero restores the warm default
	controller.DeadlinesByModel["accurate-fixture"] = SemanticOptionDeadlines{Warm: 900 * time.Millisecond, ColdStart: 4 * time.Second}
	world := AgentWorld{Goal: "open Settings", StepKinds: []string{"semantic-target"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	_, evidence, _, err := controller.Choose(context.Background(), world)
	if err != nil {
		t.Fatalf("choose: %v", err)
	}
	if runner.timeout < 19*time.Second || runner.timeout > semanticColdStartTimeout {
		t.Fatalf("first decision timeout=%s, want cold-start budget about %s", runner.timeout, semanticColdStartTimeout)
	}
	if evidence.DeadlineClass != "cold_start" || evidence.DeadlineMS != semanticColdStartTimeout.Milliseconds() {
		t.Fatalf("cold deadline evidence=%#v", evidence)
	}

	runner.response = &inferencev1.DecideResponse{Provider: "local", Model: "accurate-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: semanticFallbackOption}}}
	_, evidence, _, err = controller.Choose(context.Background(), world)
	if err != nil {
		t.Fatalf("warm choose: %v", err)
	}
	if runner.timeout < 800*time.Millisecond || runner.timeout > 900*time.Millisecond || evidence.DeadlineClass != "warm_model" {
		t.Fatalf("per-model warm deadline=%s evidence=%#v", runner.timeout, evidence)
	}

	controller.modelMu.Lock()
	controller.modelWarmAt = time.Now().Add(-controller.WarmModelTTL - time.Second)
	controller.modelMu.Unlock()
	_, evidence, _, err = controller.Choose(context.Background(), world)
	if err != nil {
		t.Fatalf("reload choose: %v", err)
	}
	if runner.timeout < 3900*time.Millisecond || runner.timeout > 4*time.Second || evidence.DeadlineClass != "cold_model_reload" {
		t.Fatalf("per-model reload deadline=%s evidence=%#v", runner.timeout, evidence)
	}
}

func TestSemanticOptionControllerChoosesOnlyVisibleControlLocally(t *testing.T) {
	confidence := 0.9
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Provider: "fixture", Model: "accurate-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{Goal: "open Settings", StepKinds: []string{"semantic-target", "key"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	plan, evidence, used, err := controller.Choose(context.Background(), world)
	if err != nil || !used || plan.StepKind != "semantic-target" || plan.Action != "Settings" {
		t.Fatalf("plan=%#v used=%v err=%v", plan, used, err)
	}
	if evidence == nil || evidence.Model != "accurate-fixture" || evidence.Role != SemanticOptionRole || evidence.Outcome != "selected" {
		t.Fatalf("missing model evidence: %#v", evidence)
	}
	if !reflect.DeepEqual(evidence.InputModalities, []string{"text", "accessibility"}) {
		t.Fatalf("semantic decision modality evidence=%v", evidence.InputModalities)
	}
	if want := []string{"control_000", "press_back", "press_home", semanticFallbackOption}; !reflect.DeepEqual(evidence.OptionIDs, want) {
		t.Fatalf("option IDs=%v, want %v", evidence.OptionIDs, want)
	}
	if evidence.CandidateOptionID != "control_000" || evidence.SelectedOptionID != "control_000" {
		t.Fatalf("choice evidence=%#v, want accepted control_000", evidence)
	}
	if evidence.CandidateConfidence == nil || *evidence.CandidateConfidence != confidence || evidence.AcceptanceThreshold != 0.75 {
		t.Fatalf("decision confidence/acceptance threshold evidence=%#v", evidence)
	}
	encodedEvidence, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encodedEvidence), "Settings") {
		t.Fatalf("inference evidence retained raw control label: %s", encodedEvidence)
	}
	if runner.request.GetRole() != SemanticOptionRole || runner.request.GetProfile() != sharedv1.Profile_PROFILE_LOCAL_ONLY || len(runner.request.GetQuestions()[0].GetOptions()) != 4 {
		t.Fatalf("decision request was not constrained: %#v", runner.request)
	}
	if runner.request.GetState() != "The user wants to: open Settings" || runner.request.GetStateJson() != "" {
		t.Fatalf("decision state must contain only the goal, got state=%q state_json=%q", runner.request.GetState(), runner.request.GetStateJson())
	}
	if options := runner.request.GetQuestions()[0].GetOptions(); options[0].GetLabel() != "control_000" || options[0].GetDescription() != "Settings" {
		t.Fatalf("the closed option set must retain the visible label and opaque ID: %#v", options[0])
	}
}

func TestSemanticOptionChoiceSetOmitsLabelsThatCannotResolveUniquely(t *testing.T) {
	world := AgentWorld{
		Goal:      "Open the unique screen control",
		StepKinds: []string{"semantic-target"},
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
			{Text: "Duplicate", Clickable: true, Enabled: true},
			{Description: "Duplicate", Focusable: true, Enabled: true},
			{Text: "Unique", Description: "Unique", Clickable: true, Enabled: true},
			{Text: "Unique", Clickable: true, Enabled: false},
			{Text: "Unique", Clickable: true, Enabled: true, Editable: true},
		}},
	}
	set := buildSemanticOptionChoiceSet(world)
	if len(set.ControlOptionIDs) != 1 || len(set.Options) != 2 {
		t.Fatalf("ambiguous actionable labels must be omitted while a single-element duplicate field stays resolvable: %#v", set)
	}
	if set.OptionIDs[0] != "control_002" || set.ByID["control_002"].Action != "Unique" {
		t.Fatalf("remaining choice lost its stable source ID or target label: ids=%v plan=%#v", set.OptionIDs, set.ByID)
	}
}

func TestSemanticOptionChoiceSetNeverOffersEditableFields(t *testing.T) {
	world := AgentWorld{
		Goal:      "Continue to the next screen",
		StepKinds: []string{"semantic-target"},
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
			{Text: "private account entry", Clickable: true, Enabled: true, Editable: true},
		}},
	}
	set := buildSemanticOptionChoiceSet(world)
	if len(set.Options) != 0 || len(set.ByID) != 0 {
		t.Fatalf("editable fields must never enter the closed option set: %#v", set)
	}
	runner := &decisionFixture{}
	plan, evidence, used, err := NewSemanticOptionController(runner).Choose(context.Background(), world)
	if err != nil || used || evidence != nil || plan != (AgentPlan{}) || runner.request != nil {
		t.Fatalf("editable-only screen should skip local inference without exposing text; plan=%#v evidence=%#v used=%v err=%v request=%#v", plan, evidence, used, err, runner.request)
	}
}

func TestSemanticOptionControllerCanNavigateWhenScreenHasNoAddressableControls(t *testing.T) {
	confidence := 0.91
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Provider: "fixture", Model: "accurate-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "press_back", Confidence: &confidence}}}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{
		Goal: "Return to the prior screen", StepKinds: []string{"key"},
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Loading", Enabled: true}}},
	}
	plan, evidence, used, err := controller.Choose(context.Background(), world)
	if err != nil || !used || plan.StepKind != "key" || plan.Value != "KEYCODE_BACK" {
		t.Fatalf("expected a closed-set Back plan, plan=%#v used=%v err=%v", plan, used, err)
	}
	if evidence == nil || !reflect.DeepEqual(evidence.OptionIDs, []string{"press_back", "press_home", semanticFallbackOption}) || evidence.SelectedOptionID != "press_back" {
		t.Fatalf("navigation options or selected ID missing: %#v", evidence)
	}
	options := runner.request.GetQuestions()[0].GetOptions()
	if len(options) != 3 || options[0].GetLabel() != "press_back" || options[1].GetLabel() != "press_home" || options[2].GetLabel() != semanticFallbackOption {
		t.Fatalf("expected only available navigation choices and abstain, got %#v", options)
	}
}

func TestSemanticOptionControllerCanNavigateWhenCompleteSnapshotHasNoElements(t *testing.T) {
	confidence := 0.91
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Provider: "fixture", Model: "accurate-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "press_back", Confidence: &confidence}}}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{Goal: "Return to the previous screen", StepKinds: []string{"key"}, Semantics: &strategy.SemanticSnapshot{}}
	plan, evidence, used, err := controller.Choose(context.Background(), world)
	if err != nil || !used || plan.StepKind != "key" || plan.Value != "KEYCODE_BACK" {
		t.Fatalf("complete empty snapshot should offer reversible navigation, plan=%#v used=%v err=%v", plan, used, err)
	}
	if evidence == nil || !reflect.DeepEqual(evidence.OptionIDs, []string{"press_back", "press_home", semanticFallbackOption}) || evidence.SelectedOptionID != "press_back" {
		t.Fatalf("expected only closed-set navigation options and abstain, got %#v", evidence)
	}

	noKeyRunner := &decisionFixture{}
	world.StepKinds = []string{"semantic-target"}
	plan, evidence, used, err = NewSemanticOptionController(noKeyRunner).Choose(context.Background(), world)
	if err != nil || used || evidence != nil || plan != (AgentPlan{}) || noKeyRunner.request != nil {
		t.Fatalf("empty snapshot without a declared navigation key must skip inference: plan=%#v evidence=%#v used=%v err=%v request=%#v", plan, evidence, used, err, noKeyRunner.request)
	}
}

func TestSemanticOptionChoiceSetOffersOneScrollOnlyForDeclaredEnabledScrollableElement(t *testing.T) {
	world := AgentWorld{StepKinds: []string{"scroll-to"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Scrollable: true, Enabled: true}}}}
	set := buildSemanticOptionChoiceSet(world)
	if !reflect.DeepEqual(set.OptionIDs, []string{"scroll_down", "scroll_up", semanticFallbackOption}) || set.ByID["scroll_down"] != (AgentPlan{StepKind: "scroll-to", Value: "down"}) || set.ByID["scroll_up"] != (AgentPlan{StepKind: "scroll-to", Value: "up"}) {
		t.Fatalf("expected bounded up/down scroll choices and abstention: ids=%v plans=%#v", set.OptionIDs, set.ByID)
	}

	for _, tc := range []struct {
		name      string
		kind      string
		el        strategy.SemanticElement
		truncated bool
	}{
		{name: "step not declared", kind: "semantic-target", el: strategy.SemanticElement{Scrollable: true, Enabled: true}},
		{name: "surface not scrollable", kind: "scroll-to", el: strategy.SemanticElement{Enabled: true}},
		{name: "surface disabled", kind: "scroll-to", el: strategy.SemanticElement{Scrollable: true}},
		{name: "snapshot truncated", kind: "scroll-to", el: strategy.SemanticElement{Scrollable: true, Enabled: true}, truncated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := AgentWorld{StepKinds: []string{tc.kind}, Semantics: &strategy.SemanticSnapshot{Truncated: tc.truncated, Elements: []strategy.SemanticElement{tc.el}}}
			if actual := buildSemanticOptionChoiceSet(candidate); slices.Contains(actual.OptionIDs, "scroll_down") || slices.Contains(actual.OptionIDs, "scroll_up") {
				t.Fatalf("unsafe scroll option was offered: %#v", actual)
			}
		})
	}
}

func TestSemanticOptionControllerSelectsBoundedScrollChoice(t *testing.T) {
	for _, direction := range []string{"down", "up"} {
		t.Run(direction, func(t *testing.T) {
			confidence := 0.9
			runner := &decisionFixture{response: &inferencev1.DecideResponse{Provider: "fixture", Model: "scroll-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "scroll_" + direction, Confidence: &confidence}}}}
			world := AgentWorld{Goal: "Find the target by scrolling", StepKinds: []string{"scroll-to"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Scrollable: true, Enabled: true}}}}
			plan, evidence, used, err := NewSemanticOptionController(runner).Choose(context.Background(), world)
			if err != nil || !used || plan.StepKind != "scroll-to" || plan.Action != "" || plan.Value != direction {
				t.Fatalf("expected typed %s scroll plan, plan=%#v used=%v err=%v", direction, plan, used, err)
			}
			if evidence == nil || !reflect.DeepEqual(evidence.OptionIDs, []string{"scroll_down", "scroll_up", semanticFallbackOption}) {
				t.Fatalf("scroll decision was not limited to declared directions and abstain: %#v", evidence)
			}
		})
	}
}

func TestSemanticOptionControllerSkipsModelWhenNothingCanBeExecuted(t *testing.T) {
	runner := &decisionFixture{response: &inferencev1.DecideResponse{}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{
		Goal: "Open the requested control", StepKinds: []string{"observe"},
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Loading", Enabled: true}}},
	}
	if plan, evidence, used, err := controller.Choose(context.Background(), world); err != nil || used || plan.StepKind != "" || evidence != nil {
		t.Fatalf("no executable option should abstain without inference: plan=%#v evidence=%#v used=%v err=%v", plan, evidence, used, err)
	}
	if runner.request != nil {
		t.Fatalf("gateway called despite having no executable options: %#v", runner.request)
	}
}

func TestSemanticOptionRequestMatchesFrozenGoalOnlyStateRepresentation(t *testing.T) {
	confidence := 0.9
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Provider: "local-fixture", Model: "laya-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_001", Confidence: &confidence}}}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{
		Goal: "Open the TV apps page", StepKinds: []string{"semantic-target", "key"},
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
			{Text: "Home", Class: "launcher_button", Clickable: true, Focusable: true, Enabled: true},
			{Text: "TV apps", Class: "launcher_button", Clickable: true, Focusable: true, Enabled: true},
			{Text: "Vrooli", Class: "launcher_button", Clickable: true, Focusable: true, Enabled: true},
		}},
	}
	plan, evidence, used, err := controller.Choose(context.Background(), world)
	if err != nil || !used || plan.Action != "TV apps" {
		t.Fatalf("expected closed-set TV apps selection, plan=%#v used=%v err=%v", plan, used, err)
	}
	if runner.request.GetState() != "The user wants to: Open the TV apps page" || runner.request.GetStateJson() != "" {
		t.Fatalf("state must preserve only the goal from the frozen candidate, got state=%q json=%q", runner.request.GetState(), runner.request.GetStateJson())
	}
	options := runner.request.GetQuestions()[0].GetOptions()
	if len(options) != 6 || options[0].GetLabel() != "control_000" || options[0].GetDescription() != "Home" || options[1].GetLabel() != "control_001" || options[1].GetDescription() != "TV apps" || options[2].GetLabel() != "control_002" || options[2].GetDescription() != "Vrooli" {
		t.Fatalf("the original visible closed set was not retained in question options: %#v", options)
	}
	if evidence == nil || evidence.CandidateOptionID != "control_001" || evidence.SelectedOptionID != "control_001" || evidence.Outcome != "selected" {
		t.Fatalf("selected-option evidence missing: %#v", evidence)
	}
}

func TestSemanticOptionRequestKeepsKnownSelectionStateWithTypedOptions(t *testing.T) {
	confidence := 0.9
	selected, checked := false, true
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Provider: "local-fixture", Model: "laya-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{
		Goal:      "Select the Timer tab and verify Wi-Fi is enabled",
		StepKinds: []string{"semantic-target"},
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
			{Text: "Timer", Clickable: true, Enabled: true, Selected: &selected},
			{Text: "Wi-Fi", Clickable: true, Enabled: true, Checked: &checked},
			{Text: "Settings", Clickable: true, Enabled: true},
		}},
	}
	if _, _, used, err := controller.Choose(context.Background(), world); err != nil || !used {
		t.Fatalf("used=%v err=%v", used, err)
	}
	request := runner.request
	if request.GetState() != "The user wants to: Select the Timer tab and verify Wi-Fi is enabled" || request.GetStateJson() != "" {
		t.Fatalf("goal-only state changed: state=%q json=%q", request.GetState(), request.GetStateJson())
	}
	options := request.GetQuestions()[0].GetOptions()
	if len(options) != 4 || options[0].GetLabel() != "control_000" || options[0].GetDescription() != "Timer (not currently selected)" || options[1].GetLabel() != "control_001" || options[1].GetDescription() != "Wi-Fi (currently checked)" || options[2].GetDescription() != "Settings" {
		t.Fatalf("known state not attached to its opaque option, or unknown state was invented: %#v", options)
	}
}

func TestSemanticOptionControllerAbstainsBelowCalibratedThreshold(t *testing.T) {
	confidence := 0.4
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{Goal: "open Settings", StepKinds: []string{"semantic-target"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Focusable: true, Enabled: true}}}}
	_, evidence, used, err := controller.Choose(context.Background(), world)
	if err != nil || used {
		t.Fatalf("expected abstention, used=%v err=%v", used, err)
	}
	if evidence == nil || evidence.Outcome != "low_confidence" {
		t.Fatalf("expected low-confidence outcome evidence, got %#v", evidence)
	}
	if evidence.CandidateOptionID != "control_000" || evidence.SelectedOptionID != "" {
		t.Fatalf("low-confidence choice must be recorded as candidate only: %#v", evidence)
	}
	if evidence.CandidateConfidence == nil || *evidence.CandidateConfidence != confidence || evidence.AcceptanceThreshold != 0.75 {
		t.Fatalf("abstention must retain candidate confidence and threshold: %#v", evidence)
	}
}

func TestSemanticOptionControllerAbstainsOnNonFiniteOrOutOfRangeCalibration(t *testing.T) {
	confidence := 0.99
	world := AgentWorld{Goal: "open Settings", StepKinds: []string{"semantic-target"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	for name, threshold := range map[string]float64{
		"negative": -0.01, "above_one": 1.01, "nan": math.NaN(), "positive_infinity": math.Inf(1), "negative_infinity": math.Inf(-1),
	} {
		t.Run(name, func(t *testing.T) {
			runner := &decisionFixture{response: &inferencev1.DecideResponse{Model: "fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}}
			controller := NewSemanticOptionController(runner)
			controller.ThresholdByModel["fixture"] = threshold
			_, evidence, used, err := controller.Choose(context.Background(), world)
			if err != nil || used || evidence == nil || evidence.Outcome != "invalid_acceptance_threshold" || evidence.SelectedOptionID != "" {
				t.Fatalf("invalid threshold must abstain, used=%v evidence=%#v err=%v", used, evidence, err)
			}
		})
	}
}

func TestSemanticOptionControllerAbstainsOnNonFiniteOrOutOfRangeConfidence(t *testing.T) {
	world := AgentWorld{Goal: "open Settings", StepKinds: []string{"semantic-target"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	for name, confidence := range map[string]float64{
		"negative": -0.01, "above_one": 1.01, "nan": math.NaN(), "positive_infinity": math.Inf(1), "negative_infinity": math.Inf(-1),
	} {
		t.Run(name, func(t *testing.T) {
			runner := &decisionFixture{response: &inferencev1.DecideResponse{Model: "fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: "control_000", Confidence: &confidence}}}}
			controller := NewSemanticOptionController(runner)
			_, evidence, used, err := controller.Choose(context.Background(), world)
			if err != nil || used || evidence == nil || evidence.Outcome != "invalid_confidence" || evidence.SelectedOptionID != "" {
				t.Fatalf("invalid confidence must abstain, used=%v evidence=%#v err=%v", used, evidence, err)
			}
		})
	}
}

func TestSemanticOptionControllerReportsExplicitAbstention(t *testing.T) {
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: semanticFallbackOption}}}}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{Goal: "open Settings", StepKinds: []string{"semantic-target"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	_, evidence, used, err := controller.Choose(context.Background(), world)
	if err != nil || used || evidence == nil || evidence.Outcome != "abstained_no_suitable_control" {
		t.Fatalf("expected explicit abstention, used=%v evidence=%#v err=%v", used, evidence, err)
	}
}

func TestSemanticOptionControllerReportsGatewayDeadlineWithoutRawError(t *testing.T) {
	runner := &decisionFixture{err: context.DeadlineExceeded}
	controller := NewSemanticOptionController(runner)
	world := AgentWorld{Goal: "open Settings", StepKinds: []string{"semantic-target"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	_, evidence, used, err := controller.Choose(context.Background(), world)
	if err != nil || used {
		t.Fatalf("expected safe fallback, used=%v err=%v", used, err)
	}
	if evidence == nil || evidence.Outcome != "deadline_exceeded" || evidence.Role != SemanticOptionRole || evidence.ProviderCallsMade != 0 {
		t.Fatalf("expected privacy-safe deadline evidence, got %#v", evidence)
	}
	if evidence.DeadlineClass != "cold_start" || evidence.DeadlineMS != semanticColdStartTimeout.Milliseconds() {
		t.Fatalf("deadline budget provenance missing: %#v", evidence)
	}
}

func TestSemanticOptionTimeoutInvalidatesWarmResidencyForNextCall(t *testing.T) {
	runner := &decisionFixture{response: &inferencev1.DecideResponse{Provider: "local", Model: "accurate-fixture", Answers: []*inferencev1.DecisionAnswer{{Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: semanticFallbackOption}}}}
	controller := NewSemanticOptionController(runner)
	controller.Timeout = 800 * time.Millisecond
	controller.ColdStartTimeout = 3 * time.Second
	world := AgentWorld{Goal: "open Settings", StepKinds: []string{"semantic-target"}, Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}}}
	if _, _, _, err := controller.Choose(context.Background(), world); err != nil {
		t.Fatalf("initial choose: %v", err)
	}
	runner.err = context.DeadlineExceeded
	_, evidence, _, err := controller.Choose(context.Background(), world)
	if err != nil || evidence == nil || evidence.Outcome != "deadline_exceeded" || evidence.DeadlineClass != "warm_model" {
		t.Fatalf("warm timeout evidence=%#v err=%v", evidence, err)
	}
	runner.err = nil
	_, evidence, _, err = controller.Choose(context.Background(), world)
	if err != nil || evidence == nil || evidence.DeadlineClass != "cold_model_reload" || evidence.DeadlineMS != 3000 {
		t.Fatalf("call after warm timeout evidence=%#v err=%v", evidence, err)
	}
}
