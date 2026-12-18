package driver

import (
	"bytes"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func testReceipt() *contracts.ProtoStepOutcome {
	stamp := timestamppb.New(time.Date(2026, 1, 1, 0, 0, 0, 123456789, time.UTC))
	return &contracts.ProtoStepOutcome{
		SchemaVersion: contracts.StepOutcomeSchemaVersion, PayloadVersion: contracts.PayloadVersion,
		ExecutionId: proto.String("733b6a0e-6dc8-4f27-94d6-f7ebe6f19392"),
		StepIndex:   4, NodeId: "step", StepType: "conditional", Attempt: 2, Success: true,
		StartedAt: stamp, CompletedAt: stamp,
		Notes: map[string]string{"operation_sequence": "17", "invocation_id": "invocation"},
	}
}

func receiptResponse(t *testing.T, pb *contracts.ProtoStepOutcome) *http.Response {
	t.Helper()
	data, err := proto.Marshal(pb)
	require.NoError(t, err)
	return &http.Response{
		StatusCode:    http.StatusOK,
		Header:        http.Header{"Content-Type": {"application/protobuf"}},
		ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)),
	}
}

func readReceipt(response *http.Response) (contracts.StepOutcome, error) {
	return decodeStepOutcome(response, "733b6a0e-6dc8-4f27-94d6-f7ebe6f19392", 17, contracts.CompiledInstruction{
		Index: 4, NodeID: "step", Attempt: 2, InvocationID: "invocation",
		Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CONDITIONAL},
	})
}

// [REQ:BAS-RH-J24] False predicates are distinct from failed evaluation and
// user objects are not interpreted as proto JSON wrappers.
func TestDecodeStepOutcomeConditionValues(t *testing.T) {
	for _, actual := range []any{false, int64(7), "ready", map[string]any{"boolValue": true}, []any{nil, int64(2), false}} {
		pb := testReceipt()
		operand, err := contracts.EncodeJsonValue(actual)
		require.NoError(t, err)
		pb.Condition = &base.ConditionOutcome{Type: proto.String("expression"), Outcome: false, Negated: true, Actual: operand, Expected: contracts.AnyToJsonValue(true)}
		out, err := readReceipt(receiptResponse(t, pb))
		require.NoError(t, err)
		require.NotNil(t, out.Condition)
		require.False(t, out.Condition.Outcome)
		require.True(t, out.Condition.Negated)
		require.Equal(t, actual, out.Condition.Actual)
		require.Equal(t, true, out.Condition.Expected)
	}
}

func TestDecodeStepOutcomePreservesTypedEvidence(t *testing.T) {
	pb := testReceipt()
	pb.Success = false
	pb.Failure = &contracts.ProtoStepFailure{
		Kind: contracts.ProtoFailureKindTimeout, Source: contracts.ProtoFailureSourceEngine, Code: proto.String("WAIT_TIMEOUT"),
		Message: proto.String("timed out"), Retryable: true, OccurredAt: pb.StartedAt,
		Details: map[string]*common.JsonValue{"visible": contracts.AnyToJsonValue(false)},
	}
	pb.ElementBoundingBox = &contracts.BoundingBox{X: 44, Y: 81, Width: 77, Height: 33}
	pb.ClickPosition = &contracts.Point{X: 72.25, Y: 93.5}
	pb.UsedSelector = proto.String("#target")
	pb.SelectorMatchCount = proto.Int32(2)
	pb.SelectorConfidence = proto.Float64(0.75)
	pb.CursorTrail = []*contracts.ProtoCursorPosition{{Point: pb.ClickPosition, RecordedAt: pb.StartedAt, ElapsedMs: proto.Int64(42)}}
	pb.Screenshot = &contracts.ProtoDriverScreenshot{Data: []byte{0, 128, 255}, MediaType: "image/png", CaptureTime: pb.StartedAt, Width: 1280, Height: 720, Hash: proto.String("image"), FromCache: true, Source: proto.String("viewport")}
	pb.DomSnapshot = &contracts.ProtoDOMSnapshot{Html: proto.String("<p>ok</p>"), Hash: proto.String("html"), CollectedAt: pb.StartedAt, Truncated: true}
	pb.ConsoleLogs = []*contracts.ProtoDriverConsoleLogEntry{{Type: "warn", Text: "event", Timestamp: pb.StartedAt}}
	pb.NetworkEvents = []*contracts.ProtoDriverNetworkEvent{{
		Type: "response", Url: "https://fixture.test/page", Status: proto.Int32(200), ResourceType: proto.String("document"), Timestamp: pb.StartedAt,
		RequestHeaders: map[string]string{"Authorization": "private"}, ResponseHeaders: map[string]string{"Set-Cookie": "private"},
		RequestBodyPreview: proto.String("private"), ResponseBodyPreview: proto.String("private"),
	}}
	pb.ExtractedData = map[string]*common.JsonValue{"assertion": contracts.AnyToJsonValue("ordinary value")}
	pb.ProbeResult = map[string]*common.JsonValue{"ready": contracts.AnyToJsonValue(true)}
	out, err := readReceipt(receiptResponse(t, pb))
	require.NoError(t, err)
	require.Equal(t, uuid.MustParse(pb.GetExecutionId()), out.ExecutionID)
	require.Equal(t, pb.StartedAt.AsTime(), out.StartedAt)
	require.Equal(t, pb.CompletedAt.AsTime(), *out.CompletedAt)
	require.Equal(t, contracts.FailureKindTimeout, out.Failure.Kind)
	require.Equal(t, contracts.FailureSourceEngine, out.Failure.Source)
	require.True(t, out.Failure.Retryable)
	require.Equal(t, "WAIT_TIMEOUT", out.Failure.Code)
	require.Equal(t, false, out.Failure.Details["visible"])
	require.Equal(t, out.StartedAt, *out.Failure.OccurredAt)
	require.True(t, proto.Equal(pb.ElementBoundingBox, out.ElementBoundingBox))
	require.True(t, proto.Equal(pb.ClickPosition, out.ClickPosition))
	require.Equal(t, "#target", out.UsedSelector)
	require.Equal(t, 0.75, out.SelectorConfidence)
	require.Equal(t, 2, out.SelectorMatchCount)
	require.Equal(t, int64(42), out.CursorTrail[0].ElapsedMs)
	require.Equal(t, out.StartedAt, out.CursorTrail[0].RecordedAt)
	require.Equal(t, pb.Screenshot.Data, out.Screenshot.Data)
	require.True(t, out.Screenshot.FromCache)
	require.Equal(t, "image", out.Screenshot.Hash)
	require.Equal(t, "viewport", out.Screenshot.Source)
	require.Equal(t, out.StartedAt, out.DOMSnapshot.CollectedAt)
	require.True(t, out.DOMSnapshot.Truncated)
	require.Equal(t, "event", out.ConsoleLogs[0].Text)
	require.Equal(t, "document", out.Network[0].ResourceType)
	require.Equal(t, 200, out.Network[0].Status)
	require.Empty(t, out.Network[0].RequestHeaders)
	require.Empty(t, out.Network[0].ResponseHeaders)
	require.Empty(t, out.Network[0].RequestBodyPreview)
	require.Empty(t, out.Network[0].ResponseBodyPreview)
	require.Nil(t, out.Assertion)
	require.Equal(t, "ordinary value", out.ExtractedData["assertion"])
	require.Equal(t, true, out.ProbeResult["ready"])
}

func TestDecodeStepOutcomeRejectsAmbiguousReceipts(t *testing.T) {
	for name, mutate := range map[string]func(*contracts.ProtoStepOutcome){
		"schema":                  func(m *contracts.ProtoStepOutcome) { m.SchemaVersion = "unknown" },
		"payload":                 func(m *contracts.ProtoStepOutcome) { m.PayloadVersion = "unknown" },
		"owner":                   func(m *contracts.ProtoStepOutcome) { m.ExecutionId = proto.String("another") },
		"invocation":              func(m *contracts.ProtoStepOutcome) { delete(m.Notes, "invocation_id") },
		"sequence":                func(m *contracts.ProtoStepOutcome) { m.Notes["operation_sequence"] = "16" },
		"attempt":                 func(m *contracts.ProtoStepOutcome) { m.Attempt++ },
		"node":                    func(m *contracts.ProtoStepOutcome) { m.NodeId = "different" },
		"action":                  func(m *contracts.ProtoStepOutcome) { m.StepType = "click" },
		"index":                   func(m *contracts.ProtoStepOutcome) { m.StepIndex++ },
		"partial":                 func(m *contracts.ProtoStepOutcome) { m.CompletedAt = nil },
		"unknown comparison":      func(m *contracts.ProtoStepOutcome) { m.Condition = &base.ConditionOutcome{Actual: &common.JsonValue{}} },
		"contradictory assertion": func(m *contracts.ProtoStepOutcome) { m.Assertion = &contracts.ProtoAssertionOutcome{Success: false} },
		"unclassified failure":    func(m *contracts.ProtoStepOutcome) { m.Success = false; m.Failure = &contracts.ProtoStepFailure{} },
		"contradictory retry": func(m *contracts.ProtoStepOutcome) {
			m.Success = false
			m.Failure = &contracts.ProtoStepFailure{
				Kind: contracts.ProtoFailureKindInfra, Source: contracts.ProtoFailureSourceEngine, Code: proto.String(contracts.FailureCodeInstructionOutcomeUncertain), Retryable: true}
		},
	} {
		t.Run(name, func(t *testing.T) {
			pb := testReceipt()
			mutate(pb)
			_, err := readReceipt(receiptResponse(t, pb))
			require.Error(t, err)
		})
	}
	for _, n := range []int64{1, maxOutcomeBytes + 1} {
		res := receiptResponse(t, testReceipt())
		res.ContentLength = n
		_, err := readReceipt(res)
		require.Error(t, err)
	}
}

func TestSelectorReceiptNeedsEvidenceOfAnAttempt(t *testing.T) {
	target := &actions.WaitParams{WaitFor: &actions.WaitParams_Selector{Selector: "#private-field"}}
	timed := &actions.WaitParams{WaitFor: &actions.WaitParams_DurationMs{DurationMs: 250}}
	for _, tc := range []struct {
		name string
		wait *actions.WaitParams
		kind contracts.ProtoFailureKind
		want bool
	}{
		{"successful wait", target, 0, true},
		{"missing locator returned no element context", target, contracts.ProtoFailureKindTimeout, true},
		{"timer without a locator", timed, 0, false},
		{"timed out timer", timed, contracts.ProtoFailureKindTimeout, false},
		{"unobserved target after transport failure", target, contracts.ProtoFailureKindInfra, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pb := testReceipt()
			pb.StepType = "wait"
			if tc.kind != 0 {
				pb.Success = false
				pb.Failure = &contracts.ProtoStepFailure{Kind: tc.kind, Source: contracts.ProtoFailureSourceEngine, Code: proto.String("WAIT_FAILED"), OccurredAt: pb.CompletedAt}
			}
			out, err := decodeStepOutcome(receiptResponse(t, pb), pb.GetExecutionId(), 17, contracts.CompiledInstruction{
				Index: 4, NodeID: "step", Attempt: 2, InvocationID: "invocation",
				Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_WAIT, Params: &actions.ActionDefinition_Wait{Wait: tc.wait}},
			})
			require.NoError(t, err)
			require.Equal(t, tc.want, out.SelectorAttempted)
			require.Empty(t, out.UsedSelector, "do not synthesize unobserved selector contents")
		})
	}
}
