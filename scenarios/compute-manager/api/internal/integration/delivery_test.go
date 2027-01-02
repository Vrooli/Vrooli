package integration

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type history struct {
	onboardconnect.UnimplementedOnboardServiceHandler
	ops    []*onboardv1.OnboardingOp
	events map[string][]*onboardv1.OnboardingStepEvent
}

func (h *history) ListOnboardings(context.Context, *connect.Request[onboardv1.ListOnboardingsRequest]) (*connect.Response[onboardv1.ListOnboardingsResponse], error) {
	return connect.NewResponse(&onboardv1.ListOnboardingsResponse{Ops: h.ops}), nil
}

func (h *history) GetOnboarding(_ context.Context, r *connect.Request[onboardv1.GetOnboardingRequest]) (*connect.Response[onboardv1.GetOnboardingResponse], error) {
	for _, op := range h.ops {
		if op.GetId() == r.Msg.GetId() {
			return connect.NewResponse(&onboardv1.GetOnboardingResponse{Op: op, Events: h.events[op.GetId()]}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, nil)
}

// What a computer was sent is read from the latest join of it, whatever the
// order Bridge lists them in.
func TestDeliveryIsWhatTheLatestJoinDid(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	join := func(id string, minute int, state onboardv1.OnboardingState) *onboardv1.OnboardingOp {
		return &onboardv1.OnboardingOp{Id: id, MachineId: "m", State: state, CreatedAt: timestamppb.New(at.Add(time.Duration(minute) * time.Minute)), FinishedAt: timestamppb.New(at.Add(time.Duration(minute+1) * time.Minute))}
	}
	sent := func(status onboardv1.OnboardingStepStatus) []*onboardv1.OnboardingStepEvent {
		return []*onboardv1.OnboardingStepEvent{{StepId: "packaged-apps", Status: onboardv1.OnboardingStepStatus_ONBOARDING_STEP_STATUS_STARTED}, {StepId: "packaged-apps", Status: status}}
	}
	const paired, failed, working = onboardv1.OnboardingState_ONBOARDING_STATE_SUCCEEDED, onboardv1.OnboardingState_ONBOARDING_STATE_FAILED, onboardv1.OnboardingState_ONBOARDING_STATE_BOOTSTRAPPING
	lost := sent(onboardv1.OnboardingStepStatus_ONBOARDING_STEP_STATUS_FAILED)
	arrived := sent(onboardv1.OnboardingStepStatus_ONBOARDING_STEP_STATUS_OK)
	for name, c := range map[string]struct {
		history history
		want    rental.Delivery
	}{
		"nothing is known":        {history{}, rental.Delivery{}},
		"it arrived":              {history{ops: []*onboardv1.OnboardingOp{join("a", 0, paired)}, events: map[string][]*onboardv1.OnboardingStepEvent{"a": arrived}}, rental.Delivery{Ended: at.Add(time.Minute)}},
		"it did not":              {history{ops: []*onboardv1.OnboardingOp{join("a", 0, paired)}, events: map[string][]*onboardv1.OnboardingStepEvent{"a": lost}}, rental.Delivery{Missing: true, Ended: at.Add(time.Minute)}},
		"sent again and there":    {history{ops: []*onboardv1.OnboardingOp{join("b", 5, paired), join("a", 0, paired)}, events: map[string][]*onboardv1.OnboardingStepEvent{"a": lost, "b": arrived}}, rental.Delivery{Ended: at.Add(6 * time.Minute)}},
		"being sent again":        {history{ops: []*onboardv1.OnboardingOp{join("a", 0, paired), join("b", 5, working)}, events: map[string][]*onboardv1.OnboardingStepEvent{"a": lost}}, rental.Delivery{Running: true}},
		"the next join failed":    {history{ops: []*onboardv1.OnboardingOp{join("a", 0, paired), join("b", 5, failed)}, events: map[string][]*onboardv1.OnboardingStepEvent{"a": lost}}, rental.Delivery{Missing: true, Ended: at.Add(6 * time.Minute)}},
		"another computer's join": {history{ops: []*onboardv1.OnboardingOp{{Id: "a", MachineId: "other", State: failed}}}, rental.Delivery{}},
	} {
		_, handler := onboardconnect.NewOnboardServiceHandler(&c.history)
		server := httptest.NewServer(handler)
		client := &BridgeClient{Address: func(context.Context) (string, error) { return server.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer fixture-owner", nil }}
		got, err := client.Delivery(t.Context(), "203.0.113.3", "m")
		if err != nil || got.Running != c.want.Running || got.Missing != c.want.Missing || !got.Ended.Equal(c.want.Ended) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		server.Close()
	}
}
