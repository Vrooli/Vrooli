package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/health"
	apilifecycle "github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/provenance"
	// Register the optional program-runtime event payload with the process-wide
	// protobuf resolver. Events remain generic at the envelope boundary, but
	// protojson must know every payload type that the platform accepts.
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/telemetry"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain"
	"github.com/vrooli/vrooli/scenarios/vrooli-events/api/internal/publisherauth"
	"github.com/vrooli/vrooli/scenarios/vrooli-events/internal/broker"
	"github.com/vrooli/vrooli/scenarios/vrooli-events/internal/convert"
	"github.com/vrooli/vrooli/scenarios/vrooli-events/internal/store"
	"github.com/vrooli/vrooli/scenarios/vrooli-events/internal/subscription"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

var (
	protoMarshaler   = protojson.MarshalOptions{EmitUnpopulated: false}
	protoUnmarshaler = protojson.UnmarshalOptions{DiscardUnknown: true}
)

// --- Error codes (centralized so new error categories are added in one place) ---

const (
	ErrCodeReadError      = "READ_ERROR"
	ErrCodeInvalidBody    = "INVALID_BODY"
	ErrCodeMissingField   = "MISSING_FIELD"
	ErrCodeConversion     = "CONVERSION_ERROR"
	ErrCodeStoreWrite     = "STORE_ERROR"
	ErrCodeDuplicate      = "DUPLICATE_EVENT"
	ErrCodeStoreRead      = "QUERY_ERROR"
	ErrCodeMarshal        = "MARSHAL_ERROR"
	ErrCodeSSEUnsupported = "SSE_UNSUPPORTED"
	ErrCodeInvalidParam   = "INVALID_PARAM"
)

const (
	receiptEventType                 = "vrooli.events.receipt.v1"
	obsoleteReceiptObservedEventType = "vrooli.receipt.observed.v1"
)

// validateReceipt keeps the generic event store safe for the platform receipt
// projection. Receipts are still ordinary durable events, but their bounded
// safe projection and correlation fields are validated centrally rather than
// trusted as arbitrary scenario metadata.
func validateReceipt(env *domain.EventEnvelope) *envelopeValidationError {
	if env.EventType != receiptEventType {
		return nil
	}
	if env.Target == nil || strings.TrimSpace(env.Target.Scenario) == "" || strings.TrimSpace(env.Target.Operation) == "" || strings.TrimSpace(env.Target.Protocol) == "" {
		return &envelopeValidationError{Field: "target", Message: "receipt target scenario, operation, and protocol are required"}
	}
	if env.Data == nil || (!strings.HasSuffix(env.Data.TypeUrl, "/vrooli.vrooli_events.v1.domain.ReceiptData") && !strings.HasSuffix(env.Data.TypeUrl, "/vrooli.events.v1.domain.ReceiptData")) {
		return &envelopeValidationError{Field: "data", Message: "receipt data must pack ReceiptData"}
	}
	return nil
}

func (s *Server) handleDeleteEventsByType(w http.ResponseWriter, r *http.Request) {
	eventType := strings.TrimSpace(r.URL.Query().Get("type"))
	if eventType != obsoleteReceiptObservedEventType {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidParam, "only obsolete receipt observation events may be deleted by type")
		return
	}
	cleaner, ok := s.store.(interface {
		DeleteByEventType(context.Context, string) (int64, error)
	})
	if !ok {
		writeError(w, http.StatusInternalServerError, ErrCodeStoreWrite, "event store does not support obsolete receipt cleanup")
		return
	}
	deleted, err := cleaner.DeleteByEventType(r.Context(), eventType)
	if err != nil {
		writeError(w, http.StatusInternalServerError, ErrCodeStoreWrite, "failed to delete obsolete receipt observations")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"event_type": eventType, "deleted": deleted})
}

// applyReceiptProvenance makes Agent Manager run attribution optional but
// authoritative when present. Receipt bodies never establish agent ownership:
// only verified token claims can do that.
func applyReceiptProvenance(env *domain.EventEnvelope, p provenance.Provenance) *envelopeValidationError {
	if env.EventType != receiptEventType {
		return nil
	}
	if p.VerificationStatus == provenance.VerificationInvalid {
		return &envelopeValidationError{Field: "identity", Message: "supplied Agent Manager identity token is invalid or expired"}
	}
	if p.VerificationStatus == provenance.VerificationUnavailable {
		return &envelopeValidationError{Field: "identity", Message: "supplied Agent Manager identity token could not be verified"}
	}
	if !p.IsVerifiedAgent() {
		if env.Attribution != nil || (env.Correlation != nil && (strings.TrimSpace(env.Correlation.AgentRunId) != "" || strings.TrimSpace(env.Correlation.TaskId) != "" || strings.TrimSpace(env.Correlation.WorkflowExecutionId) != "" || strings.TrimSpace(env.Correlation.WorkflowNodeId) != "" || env.Correlation.Attempt != 0)) {
			return &envelopeValidationError{Field: "attribution", Message: "agent attribution requires verified Agent Manager identity"}
		}
		return nil
	}
	if strings.TrimSpace(p.ProfileKey) == "" {
		return &envelopeValidationError{Field: "identity", Message: "verified Agent Manager identity has no agent profile"}
	}
	if env.Correlation != nil && strings.TrimSpace(env.Correlation.AgentRunId) != "" && env.Correlation.AgentRunId != p.RunID {
		return &envelopeValidationError{Field: "correlation.agentRunId", Message: "receipt run correlation does not match verified Agent Manager identity"}
	}
	if env.Attribution != nil && (env.Attribution.SubjectId != p.ProfileKey || env.Attribution.SubjectKind != "agent" || !env.Attribution.Verified) {
		return &envelopeValidationError{Field: "attribution", Message: "receipt attribution does not match verified Agent Manager identity"}
	}
	if env.Correlation == nil {
		env.Correlation = &domain.EventCorrelation{}
	}
	env.Correlation.AgentRunId = p.RunID
	env.Correlation.TaskId = p.TaskID
	env.Correlation.WorkflowExecutionId = p.WorkflowExecutionID
	env.Correlation.WorkflowNodeId = p.WorkflowNodeID
	env.Correlation.Attempt = p.Attempt
	env.Attribution = &domain.EventAttribution{SubjectKind: "agent", SubjectId: p.ProfileKey, Verified: true}
	return nil
}

// envelopeValidationError describes a missing or invalid field in an inbound EventEnvelope.
// Keeping validation rules as data (not inline if-chains) means adding a new required
// field is a single-line table entry rather than a scattered code change.
type envelopeValidationError struct {
	Field   string
	Message string
}

// validateEnvelope checks that the EventEnvelope carries the minimum required fields.
// Returns nil when valid, or a description of the first violated rule.
func validateEnvelope(env *domain.EventEnvelope) *envelopeValidationError {
	rules := []struct {
		value   string
		field   string
		message string
	}{
		{env.EventId, "eventId", "eventId is required"},
		{env.EventType, "eventType", "eventType is required"},
		{func() string {
			if env.Source != nil {
				return env.Source.Scenario
			}
			return ""
		}(), "source.scenario", "source scenario is required"},
	}
	for _, r := range rules {
		if r.value == "" {
			return &envelopeValidationError{Field: r.field, Message: r.message}
		}
	}
	for i, reference := range env.WorkReferences {
		if reference == nil {
			return &envelopeValidationError{Field: fmt.Sprintf("workReferences[%d]", i), Message: "work reference must not be null"}
		}
		if reference.Visibility == domain.WorkReferenceVisibility_WORK_REFERENCE_VISIBILITY_UNSPECIFIED {
			reference.Visibility = domain.WorkReferenceVisibility_WORK_REFERENCE_VISIBILITY_PUBLIC
		}
		if reference.State == domain.WorkReferenceState_WORK_REFERENCE_STATE_UNSPECIFIED {
			reference.State = domain.WorkReferenceState_WORK_REFERENCE_STATE_ACTIVE
		}
		if reference.SourceEventId == "" {
			reference.SourceEventId = env.EventId
		}
		if reference.SourceRunId == "" && env.Correlation != nil {
			reference.SourceRunId = env.Correlation.AgentRunId
		}
		if reference.State != domain.WorkReferenceState_WORK_REFERENCE_STATE_ACTIVE && strings.TrimSpace(reference.UnavailableReason) == "" {
			return &envelopeValidationError{Field: fmt.Sprintf("workReferences[%d].unavailableReason", i), Message: "non-active work references require unavailable_reason"}
		}
		if reference.State == domain.WorkReferenceState_WORK_REFERENCE_STATE_ACTIVE && (strings.TrimSpace(reference.Kind) == "" || strings.TrimSpace(reference.Id) == "" || strings.TrimSpace(reference.Relationship) == "") {
			return &envelopeValidationError{Field: fmt.Sprintf("workReferences[%d]", i), Message: "active work reference kind, id, and relationship are required"}
		}
	}
	return nil
}

// parseQueryFilters builds store.QueryFilters from URL query parameters.
// Returns a non-nil error string (code + message) if a parameter is malformed.
func parseQueryFilters(q map[string][]string) (store.QueryFilters, *paramError) {
	get := func(key string) string {
		if vs, ok := q[key]; ok && len(vs) > 0 {
			return vs[0]
		}
		return ""
	}

	filters := store.QueryFilters{
		EventType:     get("type"),
		Source:        get("source"),
		Target:        get("target"),
		CorrelationID: get("correlation_id"),
		EventID:       get("event_id"),
		WorkKind:      get("work_kind"),
		WorkID:        get("work_id"),
		Visibility:    get("visibility"),
	}
	order := get("order")
	if order != "" && order != "asc" && order != "desc" {
		return filters, &paramError{Param: "order", Message: "order must be asc or desc"}
	}
	filters.NewestFirst = order == "desc"
	filters.BeforeEventID = get("before_event_id")
	if filters.BeforeEventID != "" && !filters.NewestFirst {
		return filters, &paramError{Param: "before_event_id", Message: "before_event_id requires order=desc"}
	}
	// agent_run_id is the canonical receipt correlation query. The storage
	// index intentionally reuses the correlation column for this one universal
	// high-cardinality key; richer correlation coordinates are filtered from the
	// canonical envelope below.
	if runID := get("agent_run_id"); runID != "" {
		filters.CorrelationID = runID
	}

	if v := get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return filters, &paramError{Param: "since", Message: "since must be an integer"}
		}
		filters.Since = n
	}
	if filters.BeforeEventID != "" && filters.Since > 0 {
		return filters, &paramError{Param: "before_event_id", Message: "before_event_id cannot be combined with since"}
	}
	if v := get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return filters, &paramError{Param: "limit", Message: "limit must be an integer"}
		}
		filters.Limit = n
	}
	if visibility := get("visibility"); visibility != "" && visibility != "public" && visibility != "private" {
		return filters, &paramError{Param: "visibility", Message: "visibility must be public or private"}
	}

	return filters, nil
}

// paramError describes a malformed query parameter.
type paramError struct {
	Param   string
	Message string
}

// isDryRun checks whether the request carries the X-Dry-Run header.
func isDryRun(r *http.Request) bool {
	return r.Header.Get("X-Dry-Run") == "true"
}

// DOC: docs/reference/api-endpoints.md#event-ingestion
// DOC: docs/internal/ERROR-SEMANTICS.md
func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, s.config.MaxBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, ErrCodeReadError, "failed to read request body")
		return
	}

	var env domain.EventEnvelope
	if err := protoUnmarshaler.Unmarshal(body, &env); err != nil {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidBody, "invalid request body: "+err.Error())
		return
	}

	if ve := validateEnvelope(&env); ve != nil {
		writeError(w, http.StatusBadRequest, ErrCodeMissingField, ve.Message)
		return
	}
	if ve := validateReceipt(&env); ve != nil {
		writeError(w, http.StatusBadRequest, ErrCodeMissingField, ve.Message)
		return
	}
	if ve := applyReceiptProvenance(&env, provenance.FromContext(r.Context())); ve != nil {
		status := http.StatusBadRequest
		if ve.Field == "identity" {
			status = http.StatusUnauthorized
		}
		writeError(w, status, ErrCodeValidation, ve.Message)
		return
	}

	event, err := convert.EnvelopeToEvent(&env)
	if err != nil {
		writeError(w, http.StatusBadRequest, ErrCodeConversion, err.Error())
		return
	}

	// Dry-run: full validation passes, but skip persistence and broadcast.
	if isDryRun(r) {
		writeJSON(w, 0, map[string]any{
			"dry_run":    true,
			"event_id":   env.EventId,
			"event_type": env.EventType,
			"source":     env.GetSource(),
		})
		return
	}

	// Classify the claimed source before admission so the result travels with
	// the deliveries this admission enqueues. Classification never refuses,
	// alters or fails an event; it is counted once the event is accepted.
	claimed := env.GetSource().GetScenario()
	class, authenticated := s.publishers.Classify(r.Context(), r.Header, claimed)
	event.PublisherVerified = class == publisherauth.Authenticated

	id, err := s.admitEvent(r.Context(), event)
	if err != nil {
		if errors.Is(err, store.ErrDuplicateEvent) {
			writeError(w, http.StatusConflict, ErrCodeDuplicate, fmt.Sprintf("event_id %q already exists", env.EventId))
			return
		}
		writeError(w, http.StatusInternalServerError, ErrCodeStoreWrite, "failed to store event")
		log.Printf("insert error: %v", err)
		return
	}

	event.ID = id

	s.publishers.Record(claimed, authenticated, env.EventType, env.EventId, class)

	// Broadcast asynchronously so ingestion latency is not affected by slow subscribers.
	go func() {
		envOut, err := convert.EventToEnvelope(event)
		if err != nil {
			log.Printf("convert for broadcast: %v", err)
			return
		}
		data, err := protoMarshaler.Marshal(envOut)
		if err != nil {
			log.Printf("marshal for broadcast: %v", err)
			return
		}
		s.broker.Publish(event, string(data))
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "eventId": env.EventId})
}

type transactionalEventStore interface {
	InsertTx(context.Context, *sql.Tx, store.Event) (int64, error)
}

// admitEvent keeps event persistence and durable webhook fan-out in the same
// transaction whenever the server has its shared database seam configured.
// The no-database branch is retained for lightweight mocked handler servers;
// production and SQLite integration servers always set db and fail closed if
// either repository lacks the transaction-aware capability.
func (s *Server) admitEvent(ctx context.Context, event store.Event) (id int64, retErr error) {
	if s.db == nil {
		id, err := s.store.Insert(ctx, event)
		if err != nil {
			return 0, err
		}
		event.ID = id
		if err := s.enqueueSubscriptions(ctx, event); err != nil {
			return 0, fmt.Errorf("subscription fan-out enqueue: %w", err)
		}
		return id, nil
	}

	return s.withEventAdmissionTx(ctx, func(tx *sql.Tx, writer transactionalEventStore, queue subscription.AtomicQueueStore) (int64, error) {
		return s.admitEventTx(ctx, tx, writer, queue, event)
	})
}

// withEventAdmissionTx is the single commit boundary for event admission and
// related durable records. No caller may treat the callback result as an ack
// until this method has successfully committed.
func (s *Server) withEventAdmissionTx(ctx context.Context, admit func(*sql.Tx, transactionalEventStore, subscription.AtomicQueueStore) (int64, error)) (id int64, retErr error) {
	if s.db == nil {
		return 0, errors.New("durable event admission requires a database")
	}
	eventWriter, ok := s.store.(transactionalEventStore)
	if !ok {
		return 0, errors.New("event store does not support atomic admission")
	}
	queue, ok := s.subStore.(subscription.AtomicQueueStore)
	if !ok {
		return 0, errors.New("subscription store does not support atomic admission")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin event admission: %w", err)
	}
	defer func() {
		combinedErr := joinAdmissionRollbackError(retErr, tx.Rollback())
		if retErr == nil && combinedErr != nil {
			id = 0
		}
		retErr = combinedErr
	}()

	id, err = admit(tx, eventWriter, queue)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit event admission: %w", err)
	}
	return id, nil
}

// admitEventTx preserves one implementation of event insertion and durable
// subscription matching/fan-out for public ingestion and dormant owner seams.
func (s *Server) admitEventTx(ctx context.Context, tx *sql.Tx, writer transactionalEventStore, queue subscription.AtomicQueueStore, event store.Event) (int64, error) {
	id, err := writer.InsertTx(ctx, tx, event)
	if err != nil {
		return 0, err
	}
	event.ID = id
	if err := s.enqueueSubscriptionsTx(ctx, tx, queue, event); err != nil {
		return 0, fmt.Errorf("subscription fan-out enqueue: %w", err)
	}
	return id, nil
}

func joinAdmissionRollbackError(primary, rollback error) error {
	if rollback == nil || errors.Is(rollback, sql.ErrTxDone) {
		return primary
	}
	rollback = fmt.Errorf("rollback event admission: %w", rollback)
	if primary == nil {
		return rollback
	}
	return errors.Join(primary, rollback)
}

// DOC: docs/reference/api-endpoints.md#event-query
func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	filters, pe := parseQueryFilters(r.URL.Query())
	if pe != nil {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidParam, pe.Message)
		return
	}

	events, err := queryStoreEvents(r.Context(), s.store, filters)
	if err != nil {
		if errors.Is(err, store.ErrEventCursorNotFound) {
			writeError(w, http.StatusBadRequest, ErrCodeInvalidParam, "before_event_id does not identify a retained event")
			return
		}
		writeError(w, http.StatusInternalServerError, ErrCodeStoreRead, "failed to query events")
		log.Printf("query error: %v", err)
		return
	}

	writeEventList(w, filterCanonicalEvents(events, r.URL.Query()))
}

// queryStoreEvents keeps the Store abstraction at the API boundary. Store
// implementations own any database cursor; callers receive an already
// materialized event slice rather than a raw *sql.Rows handle.
func queryStoreEvents(ctx context.Context, events store.Store, filters store.QueryFilters) ([]store.Event, error) {
	return events.Query(ctx, filters)
}

func filterCanonicalEvents(events []store.Event, query map[string][]string) []store.Event {
	get := func(key string) string {
		if values := query[key]; len(values) > 0 {
			return values[0]
		}
		return ""
	}
	workflow, node, task := get("workflow_execution_id"), get("workflow_node_id"), get("task_id")
	filtered := make([]store.Event, 0, len(events))
	for _, event := range events {
		env, err := convert.EventToEnvelope(event)
		if err != nil {
			continue
		}
		correlation := env.GetCorrelation()
		if workflow != "" && correlation.GetWorkflowExecutionId() != workflow {
			continue
		}
		if node != "" && correlation.GetWorkflowNodeId() != node {
			continue
		}
		if task != "" && correlation.GetTaskId() != task {
			continue
		}
		matchedReference := false
		workKind, workID, visibility := get("work_kind"), get("work_id"), get("visibility")
		for _, reference := range env.WorkReferences {
			if workKind != "" && reference.GetKind() != workKind {
				continue
			}
			if workID != "" && reference.GetId() != workID {
				continue
			}
			if visibility != "" && workReferenceVisibilityName(reference.GetVisibility()) != visibility {
				continue
			}
			matchedReference = workKind != "" || workID != "" || visibility != ""
			break
		}
		if (workKind != "" || workID != "" || visibility != "") && !matchedReference {
			continue
		}
		if sanitizePrivateReferences(env) {
			payload, marshalErr := proto.Marshal(env)
			if marshalErr != nil {
				continue
			}
			event.Payload = payload
		}
		filtered = append(filtered, event)
	}
	return filtered
}

func workReferenceVisibilityName(visibility domain.WorkReferenceVisibility) string {
	if visibility == domain.WorkReferenceVisibility_WORK_REFERENCE_VISIBILITY_PRIVATE {
		return "private"
	}
	return "public"
}

// sanitizePrivateReferences keeps the existence of withheld evidence visible
// without returning private work identifiers to an unauthenticated query.
func sanitizePrivateReferences(env *domain.EventEnvelope) bool {
	changed := false
	for _, reference := range env.WorkReferences {
		if reference.GetVisibility() != domain.WorkReferenceVisibility_WORK_REFERENCE_VISIBILITY_PRIVATE {
			continue
		}
		reference.Kind = ""
		reference.Id = ""
		reference.Revision = ""
		reference.Relationship = ""
		reference.SourceEventId = ""
		reference.SourceRunId = ""
		reference.EvidenceDigest = ""
		reference.Verified = false
		reference.State = domain.WorkReferenceState_WORK_REFERENCE_STATE_UNAVAILABLE
		reference.UnavailableReason = "private work-reference evidence withheld"
		changed = true
	}
	return changed
}

// writeEventList serializes a slice of store.Event as a JSON array of proto EventEnvelopes.
func writeEventList(w http.ResponseWriter, events []store.Event) {
	w.Header().Set("Content-Type", "application/json")

	if len(events) == 0 {
		_, _ = w.Write([]byte("[]"))
		return
	}

	_, _ = w.Write([]byte("["))
	for i, e := range events {
		if i > 0 {
			_, _ = w.Write([]byte(","))
		}
		env, err := convert.EventToEnvelope(e)
		if err != nil {
			writeError(w, http.StatusInternalServerError, ErrCodeConversion, err.Error())
			return
		}
		data, err := protoMarshaler.Marshal(env)
		if err != nil {
			writeError(w, http.StatusInternalServerError, ErrCodeMarshal, err.Error())
			return
		}
		_, _ = w.Write(data)
	}
	_, _ = w.Write([]byte("]"))
}

// DOC: docs/reference/api-endpoints.md#sse-subscribe
// DOC: docs/internal/TEMPORAL-FLOWS.md
func (s *Server) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, ErrCodeSSEUnsupported, "streaming not supported")
		return
	}

	q := r.URL.Query()
	opts := broker.SubscribeOpts{
		EventTypePattern:      q.Get("type"),
		SourceScenarioPattern: q.Get("source"),
		TargetScenarioPattern: q.Get("target"),
	}

	ch, subCtx, cleanup := s.broker.Subscribe(r.Context(), opts)
	defer cleanup()

	writeSSEHeaders(w, flusher, s.config.SSERetryMs)

	// Replay missed events so subscribers that reconnect (via Last-Event-ID)
	// don't lose events that arrived while they were disconnected.
	s.replayMissedEvents(w, r, flusher)

	// Stream live events until the client disconnects or the broker shuts down.
	s.streamLiveEvents(w, flusher, ch, subCtx, r.Context())
}

// replayMissedEvents sends stored events newer than the client's Last-Event-ID,
// enabling gap-free reconnection for SSE subscribers.
func (s *Server) replayMissedEvents(w http.ResponseWriter, r *http.Request, flusher http.Flusher) {
	lastIDStr := r.Header.Get("Last-Event-ID")
	if lastIDStr == "" {
		return
	}

	lastID, err := strconv.ParseInt(lastIDStr, 10, 64)
	if err != nil {
		log.Printf("replay: invalid Last-Event-ID %q: %v", lastIDStr, err)
		return
	}

	events, err := s.store.GetSince(r.Context(), lastID, s.config.ReplayLimit)
	if err != nil {
		log.Printf("replay: GetSince(lastID=%d) failed: %v", lastID, err)
		return
	}

	replayed, skipped := 0, 0
	for _, e := range events {
		env, err := convert.EventToEnvelope(e)
		if err != nil {
			skipped++
			log.Printf("replay: convert event %d: %v", e.ID, err)
			continue
		}
		data, err := protoMarshaler.Marshal(env)
		if err != nil {
			skipped++
			log.Printf("replay: marshal event %d: %v", e.ID, err)
			continue
		}
		fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.ID, e.EventType, data)
		replayed++
	}
	if skipped > 0 {
		log.Printf("replay: %d replayed, %d skipped (from Last-Event-ID=%d)", replayed, skipped, lastID)
	}
	flusher.Flush()
}

// streamLiveEvents is the main SSE event loop. It writes heartbeats (as SSE
// comments) and data events until one of the contexts is cancelled.
func (s *Server) streamLiveEvents(w http.ResponseWriter, flusher http.Flusher, ch <-chan broker.SSEMessage, subCtx, reqCtx context.Context) {
	for {
		select {
		case <-subCtx.Done():
			return
		case <-reqCtx.Done():
			return
		case <-apilifecycle.Closing(reqCtx):
			// A restart is draining: end the stream so the drain can finish. Clients reconnect with
			// Last-Event-ID and replay from the new instance; an open stream used to hold admission
			// closed indefinitely (2026-11-20, notifications stopped twice).
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			writeSSEMessage(w, msg)
			flusher.Flush()
		}
	}
}

// writeSSEHeaders sets the standard SSE response headers and writes the retry
// directive. Both event and policy SSE endpoints share this setup.
func writeSSEHeaders(w http.ResponseWriter, flusher http.Flusher, retryMs int) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // nginx-specific: disable proxy buffering
	fmt.Fprintf(w, "retry: %d\n\n", retryMs)
	flusher.Flush()
}

// writeSSEMessage formats a single SSE frame. Heartbeats are written as SSE
// comments (lines starting with ":") so they don't trigger client-side event
// handlers but still keep the TCP connection alive.
func writeSSEMessage(w http.ResponseWriter, msg broker.SSEMessage) {
	if msg.Event == "heartbeat" {
		if msg.Data != "" {
			fmt.Fprintf(w, ": heartbeat %s\n\n", msg.Data)
		} else {
			fmt.Fprintf(w, ": heartbeat\n\n")
		}
	} else {
		fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", msg.ID, msg.Event, msg.Data)
	}
}

// DOC: docs/reference/api-endpoints.md#health
// handleHealth reports store reachability and key counters through
// api-core/health, so it serves the lifecycle build and start identity the
// control plane verifies. Returning 503 when the store is unreachable lets load
// balancers route traffic away from this instance.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if s.descriptorSource != nil {
		if snapshot, err := s.descriptorSource.Snapshot(); snapshot != nil {
			w.Header().Set("X-Proto-Descriptor-Digest", snapshot.Digest)
			w.Header().Set("X-Proto-Descriptor-Generation", strconv.FormatUint(snapshot.Generation, 10))
			w.Header().Set("X-Proto-Descriptor-Loaded-At", snapshot.LoadedAt.Format(time.RFC3339Nano))
			if reloadErr := s.descriptorSource.LastReloadError(); reloadErr != nil {
				w.Header().Set("X-Proto-Descriptor-Reload-Error", reloadErr.Error())
			}
		} else if err != nil {
			w.Header().Set("X-Proto-Descriptor-Reload-Error", err.Error())
		}
	}

	stats, statsErr := s.store.Stats(r.Context())
	health.New("vrooli-events").
		Check(health.Func("store", func(context.Context) error { return statsErr }), health.Critical).
		Metric("subscribers", func(time.Time) any { return s.broker.SubscriberCount() }).
		Metric("totalEvents", func(time.Time) any { return stats.TotalEvents }).
		Metric("totalPayloadBytes", func(time.Time) any { return stats.TotalPayloadBytes }).
		Handler()(w, r)
}

// orEmpty returns s if non-nil, otherwise an empty slice of the same type.
// Ensures JSON serialization produces "[]" instead of "null" for list endpoints.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// writeJSON sends a JSON response with the given status code.
// Centralizes Content-Type header and encoding so handlers stay focused on logic.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	if status != 0 {
		w.WriteHeader(status)
	}
	_ = json.NewEncoder(w).Encode(v)
}

// writeError sends a structured JSON error response.
// All error responses share the same shape {error, code} so clients can
// switch on the machine-readable code field rather than parsing messages.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{
		"error": message,
		"code":  code,
	})
}

// decodeJSONBody reads and JSON-decodes the request body into v.
// Returns true on success; on failure it writes a 400 error and returns false.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidBody, "invalid request body: "+err.Error())
		return false
	}
	return true
}

// requireByID parses a path parameter as an int64 ID, fetches the entity via
// fetch, and handles 400/404/500 error responses. On success it returns the ID,
// entity, and true. Callers can skip to business logic without the repeated
// parse → fetch → ErrNoRows boilerplate.
func requireByID[T any](w http.ResponseWriter, r *http.Request, param string, fetch func(context.Context, int64) (T, error), readCode, entity string) (int64, T, bool) {
	var zero T
	id, err := parsePathID(r, param)
	if err != nil {
		writeError(w, http.StatusBadRequest, ErrCodeInvalidParam, "invalid "+entity+" ID")
		return 0, zero, false
	}
	val, err := fetch(r.Context(), id)
	if err != nil {
		if err == sql.ErrNoRows {
			writeError(w, http.StatusNotFound, ErrCodeNotFound, entity+" not found")
			return 0, zero, false
		}
		writeError(w, http.StatusInternalServerError, readCode, "failed to get "+entity)
		log.Printf("%s get error: %v", entity, err)
		return 0, zero, false
	}
	return id, val, true
}
