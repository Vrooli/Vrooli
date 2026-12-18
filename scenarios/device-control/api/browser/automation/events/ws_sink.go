package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/telemetry"
	wsHub "github.com/vrooli/vrooli/scenarios/device-control/api/browser/websocket"
	"google.golang.org/protobuf/encoding/protojson"
)

var ErrExecutionClosed = errors.New("execution event sink is closed")

// WSHubSink bridges contract event envelopes to the websocket hub while
// preserving per-execution ordering and drop policy.
type WSHubSink struct {
	hub    wsHub.HubInterface
	limits contracts.EventBufferLimits
	log    *logrus.Logger

	mu     sync.Mutex
	queues map[uuid.UUID]*executionQueue
	closed map[uuid.UUID]struct{}
}

// NewWSHubSink constructs a WSHubSink. Limits are carried for interface
// completeness; backpressure is handled upstream.
func NewWSHubSink(hub wsHub.HubInterface, log *logrus.Logger, limits contracts.EventBufferLimits) *WSHubSink {
	if limits.Validate() != nil {
		limits = contracts.DefaultEventBufferLimits
	}
	return &WSHubSink{
		hub:    hub,
		limits: limits,
		log:    log,
		queues: make(map[uuid.UUID]*executionQueue),
		closed: make(map[uuid.UUID]struct{}),
	}
}

// Publish pushes the contract envelope into the websocket hub with ordering and
// backpressure handled by the per-execution queue.
func (s *WSHubSink) Publish(_ context.Context, event contracts.EventEnvelope) error {
	if s == nil || s.hub == nil {
		return nil
	}
	queue := s.ensureQueue(event.ExecutionID)
	if queue == nil || !queue.enqueue(event) {
		return ErrExecutionClosed
	}
	return nil
}

// Limits returns configured limits (best-effort parity with EventSink).
func (s *WSHubSink) Limits() contracts.EventBufferLimits {
	return s.limits
}

func (s *WSHubSink) ensureQueue(executionID uuid.UUID) *executionQueue {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, closed := s.closed[executionID]; closed {
		return nil
	}
	if queue, ok := s.queues[executionID]; ok {
		return queue
	}

	queue := newExecutionQueue(executionID, s.hub, s.limits, s.log)
	s.queues[executionID] = queue
	go queue.run()
	return queue
}

// CloseExecution stops admission and lets the worker drain accepted events.
// The worker notifies the hub after delivery and then releases its resources.
func (s *WSHubSink) CloseExecution(executionID uuid.UUID) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if _, closed := s.closed[executionID]; closed {
		s.mu.Unlock()
		return
	}
	queue, ok := s.queues[executionID]
	if ok {
		delete(s.queues, executionID)
	}
	s.closed[executionID] = struct{}{}
	s.mu.Unlock()
	if ok && queue != nil {
		queue.close()
	} else if s.hub != nil {
		s.hub.CloseExecution(executionID)
	}
}

type executionQueue struct {
	executionID uuid.UUID
	hub         wsHub.HubInterface
	limits      contracts.EventBufferLimits
	log         *logrus.Logger

	mu          sync.Mutex
	cond        *sync.Cond
	events      []contracts.EventEnvelope
	perAttempt  map[string]int
	inflight    int
	dropCounter contracts.DropCounters
	closed      bool
}

func newExecutionQueue(executionID uuid.UUID, hub wsHub.HubInterface, limits contracts.EventBufferLimits, log *logrus.Logger) *executionQueue {
	q := &executionQueue{
		executionID: executionID,
		hub:         hub,
		limits:      limits,
		log:         log,
		perAttempt:  make(map[string]int),
	}
	q.cond = sync.NewCond(&q.mu)
	return q
}

func (q *executionQueue) enqueue(event contracts.EventEnvelope) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}

	// Drop oldest droppable events when execution or attempt buffers are full.
	currentSize := len(q.events) + q.inflight
	if currentSize >= q.limits.PerExecution && isDroppable(event.Kind) {
		if droppedSeq, ok := q.dropOldest(nil, nil); ok && droppedSeq > 0 && q.dropCounter.OldestDropped == 0 {
			q.dropCounter.OldestDropped = droppedSeq
		}
	}
	if event.StepIndex != nil && event.Attempt != nil && isDroppable(event.Kind) {
		key := attemptKey(*event.StepIndex, *event.Attempt)
		if q.perAttempt[key] >= q.limits.PerAttempt {
			if droppedSeq, ok := q.dropOldest(event.StepIndex, event.Attempt); ok && droppedSeq > 0 && q.dropCounter.OldestDropped == 0 {
				q.dropCounter.OldestDropped = droppedSeq
			}
		}
	}

	// Attach drop counters to the event if any were accumulated.
	if q.dropCounter.Dropped > 0 {
		event.Drops = q.dropCounter
	}

	if event.StepIndex != nil && event.Attempt != nil {
		q.perAttempt[attemptKey(*event.StepIndex, *event.Attempt)]++
	}

	q.events = append(q.events, event)
	q.cond.Signal()
	return true
}

func (q *executionQueue) run() {
	defer q.hub.CloseExecution(q.executionID)
	for {
		q.mu.Lock()
		for len(q.events) == 0 && !q.closed {
			q.cond.Wait()
		}
		if q.closed && len(q.events) == 0 {
			q.mu.Unlock()
			return
		}
		event := q.events[0]
		q.events = q.events[1:]
		q.inflight++
		q.mu.Unlock()

		q.emit(event)

		q.mu.Lock()
		q.inflight--
		if event.StepIndex != nil && event.Attempt != nil {
			key := attemptKey(*event.StepIndex, *event.Attempt)
			if q.perAttempt[key] > 0 {
				q.perAttempt[key]--
			}
		}
		q.mu.Unlock()
	}
}

func (q *executionQueue) emit(event contracts.EventEnvelope) {
	protoMap, ok := eventToProtoMap(event)
	if ok {
		logrus.WithFields(logrus.Fields{
			"event_kind":   event.Kind,
			"execution_id": event.ExecutionID,
			"step_index":   event.StepIndex,
			"msg_type":     protoMap["type"],
		}).Debug("Broadcasting proto event via WebSocket")
		q.hub.BroadcastEnvelope(protoMap)
		return
	}
	logrus.WithFields(logrus.Fields{
		"event_kind":   event.Kind,
		"execution_id": event.ExecutionID,
	}).Warn("Proto conversion failed, broadcasting raw event envelope")
	q.hub.BroadcastEnvelope(event)
}

func (q *executionQueue) dropOldest(stepIndex, attempt *int) (uint64, bool) {
	for i, ev := range q.events {
		if !isDroppable(ev.Kind) {
			continue
		}
		if stepIndex != nil && attempt != nil {
			if ev.StepIndex == nil || ev.Attempt == nil || *ev.StepIndex != *stepIndex || *ev.Attempt != *attempt {
				continue
			}
		}
		seq := ev.Sequence
		q.events = append(q.events[:i], q.events[i+1:]...)
		if ev.StepIndex != nil && ev.Attempt != nil {
			key := attemptKey(*ev.StepIndex, *ev.Attempt)
			if q.perAttempt[key] > 0 {
				q.perAttempt[key]--
			}
		}
		q.dropCounter.Dropped++
		return seq, true
	}
	return 0, false
}

func attemptKey(stepIndex, attempt int) string {
	return fmt.Sprintf("%d:%d", stepIndex, attempt)
}

func (q *executionQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
}

func eventToProtoMap(ev contracts.EventEnvelope) (map[string]any, bool) {
	pb, err := convertEventToProto(ev)
	if err != nil || pb == nil {
		return nil, false
	}
	data, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(pb)
	if err != nil {
		return nil, false
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, false
	}
	return out, true
}

func convertEventToProto(ev contracts.EventEnvelope) (*bastimeline.TimelineStreamMessage, error) {
	switch ev.Kind {
	case contracts.EventKindExecutionStarted,
		contracts.EventKindExecutionProgress,
		contracts.EventKindExecutionCompleted,
		contracts.EventKindExecutionFailed,
		contracts.EventKindExecutionCancelled:
		status := mapExecutionStatus(ev.Kind, ev.Payload)
		progress := int32(extractInt(ev.Payload, "progress"))
		var errMsg *string
		if msg := extractString(ev.Payload, "error"); msg != "" {
			errMsg = &msg
		}
		return &bastimeline.TimelineStreamMessage{
			Type: bastimeline.TimelineMessageType_TIMELINE_MESSAGE_TYPE_STATUS,
			Payload: &bastimeline.TimelineStreamMessage_Status{
				Status: &bastimeline.TimelineStatusUpdate{
					Id:         ev.ExecutionID.String(),
					Status:     status,
					Progress:   progress,
					EntryCount: int32(ev.Sequence),
					Error:      errMsg,
				},
			},
		}, nil

	case contracts.EventKindStepStarted,
		contracts.EventKindStepCompleted,
		contracts.EventKindStepFailed:
		timelineEntry := buildTimelineEntryFromEnvelope(ev)
		if timelineEntry == nil {
			return nil, fmt.Errorf("unable to build timeline entry for event kind %s", ev.Kind)
		}
		return &bastimeline.TimelineStreamMessage{
			Type: bastimeline.TimelineMessageType_TIMELINE_MESSAGE_TYPE_ENTRY,
			Payload: &bastimeline.TimelineStreamMessage_Entry{
				Entry: timelineEntry,
			},
		}, nil

	case contracts.EventKindStepTelemetry:
		if telemetryPayload, ok := ev.Payload.(contracts.StepTelemetry); ok {
			if telemetryPayload.Kind == contracts.TelemetryKindHeartbeat {
				return &bastimeline.TimelineStreamMessage{
					Type: bastimeline.TimelineMessageType_TIMELINE_MESSAGE_TYPE_HEARTBEAT,
					Payload: &bastimeline.TimelineStreamMessage_Heartbeat{
						Heartbeat: &bastimeline.TimelineHeartbeat{
							Timestamp: contracts.TimeToTimestamp(telemetryPayload.Timestamp),
							SessionId: ev.ExecutionID.String(),
						},
					},
				}, nil
			}
			// Non-heartbeat telemetry is embedded in TimelineEvent.telemetry
		}
		return nil, nil

	default:
		return nil, nil
	}
}

// buildTimelineEntryFromEnvelope creates a TimelineEntry from a contracts.EventEnvelope.
// This delegates to the telemetry package for core conversion, then augments with
// envelope-specific fields (sequence, status, progress aggregates).
func buildTimelineEntryFromEnvelope(ev contracts.EventEnvelope) *bastimeline.TimelineEntry {
	var outcome *contracts.StepOutcome
	var payloadMap map[string]any
	if asMap, ok := ev.Payload.(map[string]any); ok {
		payloadMap = asMap
		if out, ok := asMap["outcome"].(contracts.StepOutcome); ok {
			outcome = &out
		}
		// Debug: log payload keys and progress value
		keys := make([]string, 0, len(asMap))
		for k := range asMap {
			keys = append(keys, k)
		}
		logrus.WithFields(logrus.Fields{
			"event_kind":     ev.Kind,
			"payload_keys":   keys,
			"has_outcome":    outcome != nil,
			"progress_value": extractInt(asMap, "progress"),
		}).Debug("Building timeline entry from envelope")
	} else if out, ok := ev.Payload.(contracts.StepOutcome); ok {
		outcome = &out
		logrus.WithField("event_kind", ev.Kind).Debug("Building timeline entry from direct StepOutcome")
	}

	// Use the unified telemetry conversion when we have a StepOutcome
	var entry *bastimeline.TimelineEntry
	if outcome != nil {
		entry = telemetry.BuildExecutionTimelineEntry(*outcome, ev.ExecutionID)
	}

	// Fallback: create minimal entry if no outcome or conversion failed
	if entry == nil {
		stepIndex := int32(ptrOrZero(ev.StepIndex))
		entry = &bastimeline.TimelineEntry{
			Id:          fmt.Sprintf("%s-step-%d", ev.ExecutionID.String(), ptrOrZero(ev.StepIndex)),
			SequenceNum: int32(ev.Sequence),
			StepIndex:   &stepIndex,
			Telemetry:   &basdomain.ActionTelemetry{},
			Context: &basbase.EventContext{
				Origin: &basbase.EventContext_ExecutionId{ExecutionId: ev.ExecutionID.String()},
			},
		}
	}

	// Override sequence number with envelope's sequence (preserves event ordering)
	entry.SequenceNum = int32(ev.Sequence)

	// Ensure context exists and set success based on event kind
	if entry.Context == nil {
		entry.Context = &basbase.EventContext{
			Origin: &basbase.EventContext_ExecutionId{ExecutionId: ev.ExecutionID.String()},
		}
	}
	switch ev.Kind {
	case contracts.EventKindStepCompleted:
		success := true
		entry.Context.Success = &success
	case contracts.EventKindStepFailed:
		success := false
		entry.Context.Success = &success
	}

	// Build aggregates for streaming context (status, progress)
	status := mapStepStatus(ev.Kind)
	progress := int32(extractInt(payloadMap, "progress"))
	entry.Aggregates = &bastimeline.TimelineEntryAggregates{
		Status:   status,
		Progress: &progress,
	}
	if outcome != nil && outcome.FinalURL != "" {
		entry.Aggregates.FinalUrl = &outcome.FinalURL
	}
	if outcome != nil && outcome.FocusedElement != nil {
		entry.Aggregates.FocusedElement = convertElementFocus(outcome.FocusedElement)
	}

	return entry
}

func mapExecutionStatus(kind contracts.EventKind, payload any) basbase.ExecutionStatus {
	if status := extractString(payload, "status"); status != "" {
		switch strings.ToLower(status) {
		case "pending":
			return basbase.ExecutionStatus_EXECUTION_STATUS_PENDING
		case "running":
			return basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING
		case "completed", "success", "succeeded":
			return basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED
		case "failed", "error":
			return basbase.ExecutionStatus_EXECUTION_STATUS_FAILED
		case "cancelled", "canceled":
			return basbase.ExecutionStatus_EXECUTION_STATUS_CANCELLED
		}
	}
	switch kind {
	case contracts.EventKindExecutionStarted:
		return basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING
	case contracts.EventKindExecutionCompleted:
		return basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED
	case contracts.EventKindExecutionFailed:
		return basbase.ExecutionStatus_EXECUTION_STATUS_FAILED
	case contracts.EventKindExecutionCancelled:
		return basbase.ExecutionStatus_EXECUTION_STATUS_CANCELLED
	default:
		return basbase.ExecutionStatus_EXECUTION_STATUS_UNSPECIFIED
	}
}

func mapStepStatus(kind contracts.EventKind) basbase.StepStatus {
	switch kind {
	case contracts.EventKindStepStarted:
		return basbase.StepStatus_STEP_STATUS_RUNNING
	case contracts.EventKindStepCompleted:
		return basbase.StepStatus_STEP_STATUS_COMPLETED
	case contracts.EventKindStepFailed:
		return basbase.StepStatus_STEP_STATUS_FAILED
	default:
		return basbase.StepStatus_STEP_STATUS_UNSPECIFIED
	}
}

func extractInt(payload any, keys ...string) int {
	asMap, ok := payload.(map[string]any)
	if !ok || asMap == nil {
		return 0
	}
	for _, key := range keys {
		if raw, ok := asMap[key]; ok {
			switch v := raw.(type) {
			case int:
				return v
			case int32:
				return int(v)
			case int64:
				return int(v)
			case float64:
				return int(v)
			}
		}
	}
	return 0
}

func extractString(payload any, keys ...string) string {
	asMap, ok := payload.(map[string]any)
	if !ok || asMap == nil {
		return ""
	}
	for _, key := range keys {
		if raw, ok := asMap[key]; ok {
			if v, ok := raw.(string); ok {
				return v
			}
		}
	}
	return ""
}

func ptrOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// convertElementFocus converts a contracts.ElementFocus to the proto type.
// Since contracts.ElementFocus is an alias for bastimeline.ElementFocus,
// this is a direct pass-through (kept for nil-safety and code clarity).
func convertElementFocus(f *contracts.ElementFocus) *bastimeline.ElementFocus {
	// contracts.ElementFocus = bastimeline.ElementFocus (type alias)
	return f
}
