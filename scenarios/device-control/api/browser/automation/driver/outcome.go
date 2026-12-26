package driver

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	outcomeContentType = "application/protobuf"
	// Includes the driver's 10 MiB screenshot and 10 MiB DOM limits.
	maxOutcomeBytes = 32 << 20
)

// A completed operation is a single generated StepOutcome. Refuse malformed
// or mismatched receipts before the executor can decide to retry an effect.
func decodeStepOutcome(resp *http.Response, executionID string, sequence uint64, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	var out contracts.StepOutcome
	contentType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || contentType != outcomeContentType {
		return out, errors.New("unexpected driver receipt content type")
	}
	if resp.ContentLength > maxOutcomeBytes {
		return out, errors.New("driver receipt exceeds byte limit")
	}
	var wire []byte
	if resp.ContentLength > 0 {
		wire = make([]byte, resp.ContentLength)
		_, err = io.ReadFull(resp.Body, wire)
	} else {
		wire, err = io.ReadAll(io.LimitReader(resp.Body, maxOutcomeBytes+1))
	}
	if err != nil {
		return out, err
	}
	var pb contracts.ProtoStepOutcome
	if len(wire) == 0 || len(wire) > maxOutcomeBytes || (proto.UnmarshalOptions{RecursionLimit: 128}).Unmarshal(wire, &pb) != nil {
		return out, errors.New("invalid driver receipt")
	}
	if pb.SchemaVersion != contracts.StepOutcomeSchemaVersion || pb.PayloadVersion != contracts.PayloadVersion ||
		pb.GetExecutionId() != executionID || pb.Notes["operation_sequence"] != strconv.FormatUint(sequence, 10) ||
		pb.Notes["invocation_id"] != instruction.InvocationID || int(pb.Attempt) != instruction.Attempt ||
		int(pb.StepIndex) != instruction.Index || pb.NodeId != instruction.NodeID ||
		enums.StringToActionType(strings.ReplaceAll(pb.StepType, "-", "")) != instruction.Action.GetType() {
		return out, errors.New("driver receipt does not match the requested operation")
	}
	if !pb.StartedAt.IsValid() || !pb.CompletedAt.IsValid() || pb.GetDurationMs() < 0 ||
		pb.Success != (pb.Failure == nil) || (pb.Success && pb.Assertion != nil && !pb.Assertion.Success) ||
		!validValue(pb.Assertion.GetActual()) || !validValue(pb.Assertion.GetExpected()) ||
		!validValue(pb.Condition.GetActual()) || !validValue(pb.Condition.GetExpected()) {
		return out, errors.New("invalid driver receipt evidence")
	}
	failure, err := decodeFailure(pb.Failure)
	if err != nil {
		return out, err
	}
	// Session brokers may hold opaque operation owners. Always compare the
	// exact owner above. Only workflow UUIDs have a native execution field.
	id, _ := uuid.Parse(executionID)
	completedAt := pb.CompletedAt.AsTime()
	out = contracts.StepOutcome{
		SchemaVersion: pb.SchemaVersion, PayloadVersion: pb.PayloadVersion, ExecutionID: id,
		CorrelationID: pb.GetCorrelationId(), StepIndex: int(pb.StepIndex), Attempt: int(pb.Attempt),
		NodeID: pb.NodeId, StepType: pb.StepType, Instruction: pb.GetInstruction(), Success: pb.Success,
		StartedAt: pb.StartedAt.AsTime(), CompletedAt: &completedAt, DurationMs: int(pb.GetDurationMs()),
		FinalURL: pb.GetFinalUrl(), Notes: pb.Notes, Failure: failure,
		Assertion:     contracts.ProtoToAssertionOutcome(pb.Assertion),
		Condition:     contracts.ProtoToConditionOutcome(pb.Condition),
		ExtractedData: contracts.JsonValueMapToAny(pb.ExtractedData), ProbeResult: contracts.JsonValueMapToAny(pb.ProbeResult),
		ElementBoundingBox: pb.ElementBoundingBox, ClickPosition: pb.ClickPosition, FocusedElement: pb.FocusedElement,
		ElementSnapshot: pb.ElementSnapshot, UsedSelector: pb.GetUsedSelector(), SelectorConfidence: pb.GetSelectorConfidence(),
		SelectorMatchCount: int(pb.GetSelectorMatchCount()), HighlightRegions: pb.HighlightRegions, MaskRegions: pb.MaskRegions,
		ZoomFactor: pb.GetZoomFactor(),
	}
	if frame := pb.Screenshot; frame != nil {
		out.Screenshot = &contracts.Screenshot{
			Data: frame.Data, MediaType: frame.MediaType, CaptureTime: optionalTime(frame.CaptureTime),
			Width: int(frame.Width), Height: int(frame.Height), Hash: frame.GetHash(), FromCache: frame.FromCache,
			Truncated: frame.Truncated, Source: frame.GetSource(),
		}
	}
	if dom := pb.DomSnapshot; dom != nil {
		out.DOMSnapshot = &contracts.DOMSnapshot{
			HTML: dom.GetHtml(), Preview: dom.GetPreview(), Hash: dom.GetHash(),
			CollectedAt: optionalTime(dom.CollectedAt), Truncated: dom.Truncated,
		}
	}
	for _, event := range pb.ConsoleLogs {
		out.ConsoleLogs = append(out.ConsoleLogs, contracts.ConsoleLogEntry{
			Type: event.Type, Text: event.Text, Timestamp: optionalTime(event.Timestamp),
			Stack: event.GetStack(), Location: event.GetLocation(),
		})
	}
	// Step telemetry has no authority to retain network credentials or bodies.
	for _, event := range pb.NetworkEvents {
		out.Network = append(out.Network, contracts.NetworkEvent{
			Type: event.Type, URL: event.Url, Method: event.GetMethod(), ResourceType: event.GetResourceType(),
			Status: int(event.GetStatus()), OK: event.GetOk(), Failure: event.GetFailure(),
			Timestamp: optionalTime(event.Timestamp), Truncated: event.Truncated,
		})
	}
	for _, position := range pb.CursorTrail {
		out.CursorTrail = append(out.CursorTrail, contracts.CursorPosition{
			Point: position.Point, RecordedAt: optionalTime(position.RecordedAt), ElapsedMs: position.GetElapsedMs(),
		})
	}
	out.SelectorAttempted = selectorAttempted(instruction.Action, out)
	return out, nil
}

// A locator can time out before element context exists. Count that case
// only for instructions which directly operate on the supplied selector.
// A generic browser, admission or transport failure cannot prove an attempt.
func selectorAttempted(action *actions.ActionDefinition, out contracts.StepOutcome) bool {
	if strings.TrimSpace(out.UsedSelector) != "" || (out.Assertion != nil && strings.TrimSpace(out.Assertion.Selector) != "") {
		return true
	}
	if !out.Success && (out.Failure == nil || (out.Failure.Kind != contracts.FailureKindTimeout && out.Failure.Code != "SELECTOR_NOT_FOUND")) {
		return false
	}
	var target string
	switch p := action.GetParams().(type) {
	case *actions.ActionDefinition_Click:
		target = p.Click.GetSelector()
	case *actions.ActionDefinition_Input:
		target = p.Input.GetSelector()
	case *actions.ActionDefinition_Hover:
		target = p.Hover.GetSelector()
	case *actions.ActionDefinition_Focus:
		target = p.Focus.GetSelector()
	case *actions.ActionDefinition_Blur:
		target = p.Blur.GetSelector()
	case *actions.ActionDefinition_SelectOption:
		target = p.SelectOption.GetSelector()
	case *actions.ActionDefinition_Wait:
		target = p.Wait.GetSelector()
	case *actions.ActionDefinition_Assert:
		target = p.Assert.GetSelector()
	case *actions.ActionDefinition_Extract:
		target = p.Extract.GetSelector()
	case *actions.ActionDefinition_Scroll:
		target = p.Scroll.GetSelector()
	default:
		return false
	}
	return strings.TrimSpace(target) != ""
}

// Null is an explicit JsonValue kind. Missing optional operands are valid,
// while an unrecognized oneof must not silently turn into a null assertion.
func validValue(value *common.JsonValue) bool {
	if value == nil {
		return true
	}
	switch kind := value.Kind.(type) {
	case nil:
		return false
	case *common.JsonValue_ObjectValue:
		for _, child := range kind.ObjectValue.Fields {
			if !validValue(child) {
				return false
			}
		}
	case *common.JsonValue_ListValue:
		for _, child := range kind.ListValue.Values {
			if !validValue(child) {
				return false
			}
		}
	}
	return true
}

func optionalTime(ts *timestamppb.Timestamp) time.Time {
	if ts == nil {
		return time.Time{}
	}
	return ts.AsTime()
}

var failureKinds = map[contracts.ProtoFailureKind]contracts.FailureKind{
	contracts.ProtoFailureKindEngine:        contracts.FailureKindEngine,
	contracts.ProtoFailureKindInfra:         contracts.FailureKindInfra,
	contracts.ProtoFailureKindOrchestration: contracts.FailureKindOrchestration,
	contracts.ProtoFailureKindUser:          contracts.FailureKindUser,
	contracts.ProtoFailureKindTimeout:       contracts.FailureKindTimeout,
	contracts.ProtoFailureKindCancelled:     contracts.FailureKindCancelled,
}

var failureSources = map[contracts.ProtoFailureSource]contracts.FailureSource{
	contracts.ProtoFailureSourceEngine:   contracts.FailureSourceEngine,
	contracts.ProtoFailureSourceExecutor: contracts.FailureSourceExecutor,
	contracts.ProtoFailureSourceRecorder: contracts.FailureSourceRecorder,
}

func decodeFailure(pb *contracts.ProtoStepFailure) (*contracts.StepFailure, error) {
	if pb == nil {
		return nil, nil
	}
	kind, source := failureKinds[pb.Kind], failureSources[pb.Source]
	if kind == "" || source == "" || (pb.Retryable && (pb.Fatal || pb.GetCode() == contracts.FailureCodeInstructionOutcomeUncertain)) {
		return nil, errors.New("invalid driver failure classification")
	}
	out := &contracts.StepFailure{
		Kind: kind, Source: source, Code: pb.GetCode(), Message: pb.GetMessage(), Fatal: pb.Fatal,
		Retryable: pb.Retryable, Details: contracts.JsonValueMapToAny(pb.Details),
	}
	if pb.OccurredAt != nil {
		at := pb.OccurredAt.AsTime()
		out.OccurredAt = &at
	}
	return out, nil
}
