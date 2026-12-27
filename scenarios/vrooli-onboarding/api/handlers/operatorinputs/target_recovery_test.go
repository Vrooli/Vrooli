package operatorinputs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	operatorinputsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs"
	operatorinputsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs/operatorinputsv1connect"
	domainoperatorinputs "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/operatorinputs"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"google.golang.org/protobuf/proto"
)

type remoteOperatorInputCall struct {
	t      *testing.T
	client operatorinputsconnect.OperatorInputsServiceClient
}

func (r remoteOperatorInputCall) CallScenario(ctx context.Context, request nodereach.ScenarioRequest) ([]byte, error) {
	r.t.Helper()
	if request.NodeID != "node-7" || request.Scenario != "vrooli-onboarding" || !strings.HasPrefix(request.Procedure, "/"+operatorinputsconnect.OperatorInputsServiceName+"/") {
		r.t.Fatalf("remote call = node %q scenario %q procedure %q", request.NodeID, request.Scenario, request.Procedure)
	}
	if request.Procedure == operatorinputsconnect.OperatorInputsServiceListOperatorInputsProcedure {
		response, err := r.client.ListOperatorInputs(ctx, connect.NewRequest(&operatorinputsv1.ListOperatorInputsRequest{Target: "local"}))
		if err != nil {
			return nil, err
		}
		return proto.Marshal(response.Msg)
	}
	var forwarded operatorinputsv1.ResolveOperatorInputsRequest
	if err := proto.Unmarshal(request.Body, &forwarded); err != nil {
		r.t.Fatalf("decode forwarded request: %v", err)
	}
	if forwarded.GetTarget() != "local" {
		r.t.Fatalf("forwarded target = %q, want node-local owner target", forwarded.GetTarget())
	}
	response, err := r.client.ResolveOperatorInputs(ctx, connect.NewRequest(&forwarded))
	if err != nil {
		return nil, err
	}
	return proto.Marshal(response.Msg)
}

type committedReplyLoss struct {
	t           *testing.T
	seen        []operatorcapability.ActionRequest
	committed   map[string]operatorcapability.Result
	effectCount int
}

func (p *committedReplyLoss) ApplyCapability(_ context.Context, request operatorcapability.ActionRequest) (operatorcapability.Result, error) {
	p.t.Helper()
	captured := request
	captured.Inputs = make(map[string]json.RawMessage, len(request.Inputs))
	for key, value := range request.Inputs {
		captured.Inputs[key] = append(json.RawMessage(nil), value...)
	}
	p.seen = append(p.seen, captured)
	if request.TargetID != "local" {
		p.t.Fatalf("capability target = %q, want node-local target", request.TargetID)
	}
	if result, ok := p.committed[request.IdempotencyKey]; ok {
		return result, nil
	}
	p.effectCount++ // The provider commits before its response is lost.
	result := operatorcapability.Result{CapabilityID: request.CapabilityID, State: operatorcapability.StateReady, Outcome: "complete"}
	p.committed[request.IdempotencyKey] = result
	return result, connect.NewError(connect.CodeUnavailable, errors.New("injected provider reply loss after commit"))
}

// anotherComputer asks for the questions of a second computer through this one.
func anotherComputer(t *testing.T, remoteService domainoperatorinputs.Service) operatorinputsconnect.OperatorInputsServiceClient {
	t.Helper()
	remotePath, remoteHandler := operatorinputsconnect.NewOperatorInputsServiceHandler(NewConnectHandler(remoteService),
		connect.WithInterceptors(targetproxy.Interceptor(nil, func() *libraryv1.Computer { return &libraryv1.Computer{Target: "local", Id: "node-7"} })))
	remoteMux := http.NewServeMux()
	remoteMux.Handle(remotePath, remoteHandler)
	remoteServer := httptest.NewServer(remoteMux)
	t.Cleanup(remoteServer.Close)
	remoteClient := operatorinputsconnect.NewOperatorInputsServiceClient(remoteServer.Client(), remoteServer.URL)

	reacher := remoteOperatorInputCall{t: t, client: remoteClient}
	localPath, localHandler := operatorinputsconnect.NewOperatorInputsServiceHandler(
		NewConnectHandler(domainoperatorinputs.Service{}),
		connect.WithInterceptors(targetproxy.Interceptor(reacher, nil)),
	)
	localMux := http.NewServeMux()
	localMux.Handle(localPath, localHandler)
	localServer := httptest.NewServer(testutil.AsPerson(localMux))
	t.Cleanup(localServer.Close)
	return operatorinputsconnect.NewOperatorInputsServiceClient(localServer.Client(), localServer.URL)
}

func TestRemoteOperatorInputRetainsQuestionAndRetriesSameTargetActionAfterProviderLoss(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	requireOperatorInputQueue(t)
	provider := &committedReplyLoss{t: t, committed: make(map[string]operatorcapability.Result)}
	remoteService := domainoperatorinputs.Service{
		Applier:         provider,
		CurrentRevision: func(context.Context) (string, error) { return "node-revision-7", nil },
	}
	client := anotherComputer(t, remoteService)

	queue := []operatorcapability.Request{{
		ID: "endpoint", Kind: operatorcapability.KindChoice, CapabilityID: "fixture/provider-endpoint",
		ActionID: "configure", InputID: "endpoint", Title: "Provider endpoint",
		Options: []string{"https://endpoint-a.example", "https://endpoint-b.example"}, Required: true,
	}}
	if err := operatorcapability.Replace(queue); err != nil {
		t.Fatalf("seed durable operator-input queue: %v", err)
	}
	request := &operatorinputsv1.ResolveOperatorInputsRequest{
		Target: "node-7", ExpectedRevision: "node-revision-7",
		Answers: []*operatorinputsv1.Answer{{RequestId: "endpoint", Value: "https://endpoint-b.example"}},
	}

	// An untargeted request is explicitly unsupported and cannot consume the
	// persisted question or dispatch a capability action.
	untargeted := proto.Clone(request).(*operatorinputsv1.ResolveOperatorInputsRequest)
	untargeted.Target = ""
	_, err := client.ResolveOperatorInputs(context.Background(), connect.NewRequest(untargeted))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("untargeted code = %v, want invalid argument; error=%v", connect.CodeOf(err), err)
	}
	pending, err := operatorcapability.Load()
	if err != nil || len(pending.Requests) != 1 || provider.effectCount != 0 {
		t.Fatalf("untargeted request changed queue/provider: pending=%+v effects=%d err=%v", pending, provider.effectCount, err)
	}

	_, err = client.ResolveOperatorInputs(context.Background(), connect.NewRequest(request))
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("first attempt code = %v, want unavailable; error=%v", connect.CodeOf(err), err)
	}
	if strings.Contains(err.Error(), "injected provider reply loss after commit") {
		t.Fatalf("provider detail leaked to operator: %v", err)
	}
	pending, err = operatorcapability.Load()
	if err != nil || len(pending.Requests) != 1 || pending.Requests[0].Decision != "" {
		t.Fatalf("provider loss did not retain the pending question: pending=%+v err=%v", pending, err)
	}
	if provider.effectCount != 1 || len(provider.seen) != 1 {
		t.Fatalf("first attempt provider effects=%d calls=%d, want one committed action", provider.effectCount, len(provider.seen))
	}
	first := provider.seen[0]
	wantKey := operatorcapability.StableIdempotencyKey("fixture/provider-endpoint", first.Inputs, "local")
	if first.TargetID != "local" || first.IdempotencyKey != wantKey {
		t.Fatalf("first provider action target/key = %q/%q, want local/%q", first.TargetID, first.IdempotencyKey, wantKey)
	}

	response, err := client.ResolveOperatorInputs(context.Background(), connect.NewRequest(proto.Clone(request).(*operatorinputsv1.ResolveOperatorInputsRequest)))
	if err != nil {
		t.Fatalf("retry after provider recovery: %v", err)
	}
	if len(response.Msg.GetOutcomes()) != 1 || response.Msg.GetOutcomes()[0].GetStatus() != operatorinputsv1.AnswerOutcomeStatus_ANSWER_OUTCOME_STATUS_APPLIED {
		t.Fatalf("recovery outcomes = %+v", response.Msg.GetOutcomes())
	}
	if provider.effectCount != 1 || len(provider.seen) != 2 {
		t.Fatalf("recovery replayed provider effect: effects=%d calls=%d", provider.effectCount, len(provider.seen))
	}
	if provider.seen[1].TargetID != first.TargetID || provider.seen[1].IdempotencyKey != first.IdempotencyKey {
		t.Fatalf("recovery changed target/key: first=%q/%q retry=%q/%q", first.TargetID, first.IdempotencyKey, provider.seen[1].TargetID, provider.seen[1].IdempotencyKey)
	}
	pending, err = operatorcapability.Load()
	if err != nil || len(pending.Requests) != 0 {
		t.Fatalf("successful recovery did not retire the answered question: pending=%+v err=%v", pending, err)
	}
}

func requireOperatorInputQueue(t *testing.T) {
	t.Helper()
	if err := operatorcapability.Replace(nil); err != nil {
		t.Fatalf("clear isolated operator-input queue: %v", err)
	}
}

type accepts struct {
	seen []operatorcapability.ActionRequest
}

func (a *accepts) ApplyCapability(_ context.Context, request operatorcapability.ActionRequest) (operatorcapability.Result, error) {
	a.seen = append(a.seen, operatorcapability.ActionRequest{CapabilityID: request.CapabilityID, TargetID: request.TargetID, Confirm: request.Confirm})
	return operatorcapability.Result{CapabilityID: request.CapabilityID, State: operatorcapability.StateReady}, nil
}

// A computer that cannot open its saved keys asks one yes. The first computer shows
// the owner's own sentence, and the yes may come from there.
func TestAYesToAnotherComputersQuestionIsOneAnswer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	requireOperatorInputQueue(t)
	const sentence = "This computer can't open its saved keys. The locked ones are kept."
	if err := operatorcapability.Replace([]operatorcapability.Request{{
		ID: "keys-again:confirm", Kind: operatorcapability.KindConfirmation, CapabilityID: "keys-again", ActionID: "apply", InputID: "confirm",
		Title: "Start with no saved keys", Description: sentence, Required: true,
	}}); err != nil {
		t.Fatal(err)
	}
	there := &accepts{}
	client := anotherComputer(t, domainoperatorinputs.Service{Applier: there})
	asked, err := client.ListOperatorInputs(t.Context(), connect.NewRequest(&operatorinputsv1.ListOperatorInputsRequest{Target: "node-7"}))
	if err != nil || len(asked.Msg.GetRequests()) != 1 {
		t.Fatalf("questions = %v, %v", asked, err)
	}
	if asked.Msg.GetComputer().GetId() != "node-7" {
		t.Errorf("the questions came from %v", asked.Msg.GetComputer())
	}
	question := asked.Msg.GetRequests()[0]
	if question.GetTitle() != "Start with no saved keys" || question.GetDescription() != sentence || question.GetKind() != setupv1.OperatorInputKind_OPERATOR_INPUT_KIND_CONFIRMATION {
		t.Errorf("question = %v", question)
	}
	if _, err := client.ResolveOperatorInputs(t.Context(), connect.NewRequest(&operatorinputsv1.ResolveOperatorInputsRequest{
		Target: "node-7", Answers: []*operatorinputsv1.Answer{{RequestId: question.GetId(), Value: "true"}},
	})); err != nil {
		t.Fatal(err)
	}
	if len(there.seen) != 1 || !there.seen[0].Confirm || there.seen[0].CapabilityID != "keys-again" {
		t.Errorf("done there = %+v", there.seen)
	}
	if left, err := operatorcapability.Load(); err != nil || len(left.Requests) != 0 {
		t.Errorf("still asked: %+v, %v", left.Requests, err)
	}
}

// opensWith is a lock with one right passphrase, and whatever else is asked of it.
type opensWith string

func (right opensWith) ApplyCapability(_ context.Context, request operatorcapability.ActionRequest) (operatorcapability.Result, error) {
	result := operatorcapability.Result{CapabilityID: request.CapabilityID, State: operatorcapability.StateReady}
	if typed, asked := request.Inputs["passphrase"]; asked && string(typed) != `"`+string(right)+`"` {
		result.State, result.Remediation = operatorcapability.StateNeedsInput, "That didn't open your saved keys."
	}
	return result, nil
}

// A wrong passphrase is an answer, not an error: over the way to another computer
// every error looks the same, and "could not try" must not read as "wrong".
func TestAWrongPassphraseIsToldAndTheQuestionStays(t *testing.T) {
	requireOperatorInputQueue(t)
	if err := operatorcapability.Replace([]operatorcapability.Request{
		{ID: "keys:passphrase", Kind: operatorcapability.KindSecret, CapabilityID: "keys", InputID: "passphrase", Title: "Open your saved keys", Required: true},
		{ID: "lamp:confirm", Kind: operatorcapability.KindConfirmation, CapabilityID: "lamp", InputID: "confirm", Title: "Use the lamp", Required: true},
	}); err != nil {
		t.Fatal(err)
	}
	client := anotherComputer(t, domainoperatorinputs.Service{Applier: opensWith("right")})
	type outcome struct {
		id     string
		status operatorinputsv1.AnswerOutcomeStatus
		say    string
	}
	const no, done = operatorinputsv1.AnswerOutcomeStatus_ANSWER_OUTCOME_STATUS_NOT_TAKEN, operatorinputsv1.AnswerOutcomeStatus_ANSWER_OUTCOME_STATUS_APPLIED
	for _, step := range []struct {
		typed string
		left  int
		want  []outcome
	}{
		{"wrong", 2, []outcome{{"keys:passphrase", no, "That didn't open your saved keys."}, {"lamp:confirm", no, ""}}},
		{"right", 0, []outcome{{"keys:passphrase", done, ""}, {"lamp:confirm", done, ""}}},
	} {
		answer, err := client.ResolveOperatorInputs(t.Context(), connect.NewRequest(&operatorinputsv1.ResolveOperatorInputsRequest{
			Target: "node-7", Answers: []*operatorinputsv1.Answer{{RequestId: "keys:passphrase", Value: step.typed}, {RequestId: "lamp:confirm", Value: "true"}},
		}))
		if err != nil {
			t.Fatalf("%s: %v", step.typed, err)
		}
		var got []outcome
		for _, one := range answer.Msg.GetOutcomes() {
			got = append(got, outcome{one.GetRequestId(), one.GetStatus(), one.GetRemediation()})
		}
		left, err := operatorcapability.Load()
		if err != nil || !slices.Equal(got, step.want) || len(left.Requests) != step.left || answer.Msg.GetComputer().GetId() != "node-7" {
			t.Errorf("%s: %+v from %v, %d left, %v", step.typed, got, answer.Msg.GetComputer(), len(left.Requests), err)
		}
	}
}

// One question is answered while others stay as they are, and a no can become a yes.
func TestOneAnswerLeavesTheOtherQuestionsAlone(t *testing.T) {
	requireOperatorInputQueue(t)
	if err := operatorcapability.Replace([]operatorcapability.Request{
		{ID: "keys:confirm", Kind: operatorcapability.KindBoolean, CapabilityID: "keys", InputID: "confirm", Title: "Open your saved keys", Declinable: true, Decision: operatorcapability.DecisionDeclined},
		{ID: "lamp:confirm", Kind: operatorcapability.KindConfirmation, CapabilityID: "lamp", InputID: "confirm", Title: "Use the lamp", Required: true},
	}); err != nil {
		t.Fatal(err)
	}
	there := &accepts{}
	client := anotherComputer(t, domainoperatorinputs.Service{Applier: there})
	if _, err := client.ResolveOperatorInputs(t.Context(), connect.NewRequest(&operatorinputsv1.ResolveOperatorInputsRequest{
		Target: "node-7", Answers: []*operatorinputsv1.Answer{{RequestId: "keys:confirm", Value: "true"}},
	})); err != nil {
		t.Fatal(err)
	}
	left, err := operatorcapability.Load()
	if err != nil || len(left.Requests) != 1 || left.Requests[0].ID != "lamp:confirm" || len(there.seen) != 1 || there.seen[0].CapabilityID != "keys" || !there.seen[0].Confirm {
		t.Errorf("done %+v, left %+v, %v", there.seen, left.Requests, err)
	}
}
