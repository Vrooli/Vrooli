package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// An interactive agent session is the persistent, operator-owned control
// channel a coding agent or person uses instead of firing one-shot CLI calls.
// It retains goal, context, selected observation modalities, steering notes
// and an audited action history across requests; each action still runs
// through the same flow owner, lease, readback and evidence path as every
// other Device Control operation.

const (
	AgentSessionActive = "active"
	AgentSessionPaused = "paused"
	// AgentSessionSuspended marks a session restored after an API restart. It
	// keeps every retained fact but cannot act until an operator resumes it, so
	// an action batch or delegated run from before the restart never silently
	// resumes mid-authority.
	AgentSessionSuspended = "suspended"
	AgentSessionTakenOver = "taken_over"
	AgentSessionCancelled = "cancelled"

	agentSessionActorPrefix    = "agent-session:"
	agentSessionMaxActions     = 32
	agentSessionMaxEvents      = 250
	agentSessionMaxSteering    = 64
	agentSessionMaxRuns        = 16
	agentSessionControlLimit   = 24
	agentSessionInstructionMax = 4000
	agentSessionMaxLogLines    = 25
	agentSessionMaxLogLineLen  = 300
	agentSessionMaxProperty    = 16
)

var (
	ErrAgentSessionNotFound = errors.New("agent session not found")
	ErrAgentSessionState    = errors.New("agent session state does not allow this operation")
	ErrAgentSessionStale    = errors.New("agent session revision is stale")
)

type AgentSession struct {
	ID              string                     `json:"id"`
	Owner           string                     `json:"owner"`
	DeviceID        string                     `json:"device_id"`
	Goal            string                     `json:"goal"`
	Context         map[string]string          `json:"context,omitempty"`
	Modalities      []string                   `json:"modalities"`
	State           string                     `json:"state"`
	Automation      bool                       `json:"automation"`
	Revision        int64                      `json:"revision"`
	Steering        []AgentSessionSteering     `json:"steering,omitempty"`
	ActionHistory   []AgentSessionActionResult `json:"action_history,omitempty"`
	ActiveRunID     string                     `json:"active_run_id,omitempty"`
	Runs            []AgentSessionRunSummary   `json:"runs,omitempty"`
	LastObservation *AgentSessionObservation   `json:"last_observation,omitempty"`
	Runtime         *AgentSessionRuntime       `json:"runtime,omitempty"`
	Events          []AgentSessionEvent        `json:"events,omitempty"`
	CreatedAt       time.Time                  `json:"created_at"`
	UpdatedAt       time.Time                  `json:"updated_at"`
}

type AgentSessionSteering struct {
	Instruction string     `json:"instruction"`
	ReplaceGoal bool       `json:"replace_goal,omitempty"`
	At          time.Time  `json:"at"`
	ConsumedAt  *time.Time `json:"consumed_at,omitempty"`
}

// AgentSessionRunSummary is one bounded delegated agent run owned by a
// session. It captures the outcome without carrying private screen text.
type AgentSessionRunSummary struct {
	ID                string                `json:"id"`
	Goal              string                `json:"goal"`
	State             string                `json:"state"` // running, completed, failed, aborted, interrupted
	Disposition       string                `json:"disposition,omitempty"`
	GoalVerified      bool                  `json:"goal_verified,omitempty"`
	ActionAttempts    int                   `json:"action_attempts"`
	ActionCompletions int                   `json:"action_completions"`
	PlannerCalls      int                   `json:"planner_calls"`
	InferenceCalls    int                   `json:"inference_calls"`
	DurationMS        int64                 `json:"duration_ms,omitempty"`
	Error             string                `json:"error,omitempty"`
	StartedAt         time.Time             `json:"started_at"`
	CompletedAt       *time.Time            `json:"completed_at,omitempty"`
	RouteDecisionID   string                `json:"route_decision_id,omitempty"`
	Runtime           *routecapture.Runtime `json:"runtime,omitempty"`
	RouteCapture      *routecapture.Result  `json:"route_capture,omitempty"`
}

type AgentSessionEvent struct {
	Sequence int64          `json:"sequence"`
	At       time.Time      `json:"at"`
	Type     string         `json:"type"`
	Detail   map[string]any `json:"detail,omitempty"`
}

type AgentSessionAction struct {
	Kind      string         `json:"kind"`
	Target    string         `json:"target,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

type AgentSessionActionResult struct {
	Index   int       `json:"index"`
	Kind    string    `json:"kind"`
	Target  string    `json:"target,omitempty"`
	Status  string    `json:"status"`
	Message string    `json:"message,omitempty"`
	RunID   string    `json:"run_id,omitempty"`
	At      time.Time `json:"at"`
}

type AgentSessionBatchResult struct {
	Session  AgentSession               `json:"session"`
	Outcomes []AgentSessionActionResult `json:"outcomes"`
}

// AgentSessionObserveInput selects the live modalities to project and carries
// the bounded per-modality arguments those channels declare (an exact package
// for logs, a loopback CDP endpoint for console/network) plus an optional
// inline image for the screenshot projection.
type AgentSessionObserveInput struct {
	Modalities   []string `json:"modalities,omitempty"`
	Package      string   `json:"package,omitempty"`
	CDPEndpoint  string   `json:"cdp_endpoint,omitempty"`
	InlineImage  bool     `json:"inline_image,omitempty"`
	ImageTimeout int      `json:"image_timeout_ms,omitempty"`
}

// AgentSessionRunInput delegates one bounded autonomous agent run to the
// session's current goal. Steering notes appended while it runs are consumed at
// the next iteration boundary; pause suspends it, takeover/cancel interrupts it.
type AgentSessionRunInput struct {
	ExpectedRevision       int64                 `json:"expected_revision"`
	SkillAvailable         bool                  `json:"skill_available"`
	DryRun                 bool                  `json:"dry_run,omitempty"`
	Confirmed              bool                  `json:"confirmed,omitempty"`
	PlanningMode           string                `json:"planning_mode,omitempty"`
	ObservationPreference  string                `json:"observation_preference,omitempty"`
	InferenceProfile       string                `json:"inference_profile,omitempty"`
	MaxIterations          int                   `json:"max_iterations,omitempty"`
	MaxDurationMS          int                   `json:"max_duration_ms,omitempty"`
	PlannerTimeoutMS       int                   `json:"planner_timeout_ms,omitempty"`
	PlannerMaxOutputTokens int                   `json:"planner_max_output_tokens,omitempty"`
	NavigationMemory       string                `json:"navigation_memory,omitempty"`
	Graph                  map[string]any        `json:"graph,omitempty"`
	ExpectSelected         string                `json:"expect_selected,omitempty"`
	ExpectVisibleText      string                `json:"expect_text,omitempty"`
	ExpectForegroundPkg    string                `json:"expect_foreground_package,omitempty"`
	ExpectScreenState      string                `json:"expect_screen_state,omitempty"`
	Route                  *routecapture.Request `json:"route,omitempty"`
}

type AgentSessionObservation struct {
	SessionID  string                        `json:"session_id"`
	ObservedAt time.Time                     `json:"observed_at"`
	Modalities []AgentSessionObservationItem `json:"modalities"`
	// References is the deduplicated declared guidance for the transports that
	// serve the selected modalities, so a caller gets the docs for the path it
	// chose without loading every surface's catalog.
	References []strategy.GuidanceRef `json:"references,omitempty"`
}

type AgentSessionObservationItem struct {
	Modality   string         `json:"modality"`
	Status     string         `json:"status"`
	Data       map[string]any `json:"data,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	NextAction string         `json:"next_action,omitempty"`
}

type AgentSessionCreateInput struct {
	Owner      string            `json:"owner,omitempty"`
	DeviceID   string            `json:"device_id"`
	Goal       string            `json:"goal"`
	Context    map[string]string `json:"context,omitempty"`
	Modalities []string          `json:"modalities,omitempty"`
}

type AgentSessionControlInput struct {
	Action string `json:"action"` // pause | resume | cancel | take_over | release
}

type AgentSessionSteerInput struct {
	Instruction string `json:"instruction"`
	ReplaceGoal bool   `json:"replace_goal,omitempty"`
}

type AgentSessionConfigureInput struct {
	Goal       *string           `json:"goal,omitempty"`
	Context    map[string]string `json:"context,omitempty"`
	Modalities []string          `json:"modalities,omitempty"`
}

type agentSessionRecord struct {
	mu             sync.Mutex
	execMu         sync.Mutex
	persistMu      sync.Mutex
	session        AgentSession
	events         []AgentSessionEvent
	sequence       int64
	subscribers    map[chan AgentSessionEvent]struct{}
	notify         chan struct{}
	cancel         context.CancelFunc
	runCancel      context.CancelFunc
	fault          *AgentSessionFault
	observationLag map[string][]AgentSessionObservationItem
	batchHook      *agentSessionBatchHook
}

// signalLocked wakes any waiting loop (a delegated run waiting through a pause
// or a resume) without holding the session lock at the wake site.
func (record *agentSessionRecord) signalLocked() {
	if record.notify != nil {
		close(record.notify)
	}
	record.notify = make(chan struct{})
}

func (record *agentSessionRecord) waitChannelLocked() <-chan struct{} {
	if record.notify == nil {
		record.notify = make(chan struct{})
	}
	return record.notify
}

func (s *Service) agentSession(owner, id string) (*agentSessionRecord, error) {
	s.agentSessionMu.Lock()
	record := s.agentSessions[id]
	s.agentSessionMu.Unlock()
	if record == nil || (owner != "" && record.session.Owner != owner) {
		return nil, ErrAgentSessionNotFound
	}
	return record, nil
}

func cloneAgentSession(session AgentSession) AgentSession {
	out := session
	if session.Context != nil {
		out.Context = make(map[string]string, len(session.Context))
		for key, value := range session.Context {
			out.Context[key] = value
		}
	}
	out.Modalities = append([]string(nil), session.Modalities...)
	out.Runtime = cloneAgentSessionRuntime(session.Runtime)
	out.Steering = append([]AgentSessionSteering(nil), session.Steering...)
	out.ActionHistory = append([]AgentSessionActionResult(nil), session.ActionHistory...)
	out.Runs = append([]AgentSessionRunSummary(nil), session.Runs...)
	for i := range out.Steering {
		if session.Steering[i].ConsumedAt != nil {
			consumed := *session.Steering[i].ConsumedAt
			out.Steering[i].ConsumedAt = &consumed
		}
	}
	for i := range out.Runs {
		if session.Runs[i].CompletedAt != nil {
			completed := *session.Runs[i].CompletedAt
			out.Runs[i].CompletedAt = &completed
		}
		if session.Runs[i].RouteCapture != nil {
			captured := *session.Runs[i].RouteCapture
			out.Runs[i].RouteCapture = &captured
		}
		if session.Runs[i].Runtime != nil {
			copied := *session.Runs[i].Runtime
			if copied.Graph != nil {
				raw, _ := json.Marshal(copied.Graph)
				var graph map[string]any
				_ = json.Unmarshal(raw, &graph)
				copied.Graph = graph
			}
			out.Runs[i].Runtime = &copied
		}
	}
	out.Events = append([]AgentSessionEvent(nil), session.Events...)
	if session.LastObservation != nil {
		copied := *session.LastObservation
		copied.Modalities = append([]AgentSessionObservationItem(nil), session.LastObservation.Modalities...)
		out.LastObservation = &copied
	}
	return out
}

func (record *agentSessionRecord) snapshot() AgentSession {
	record.mu.Lock()
	defer record.mu.Unlock()
	return cloneAgentSession(record.session)
}

func (record *agentSessionRecord) appendEventLocked(eventType string, detail map[string]any) AgentSessionEvent {
	record.sequence++
	event := AgentSessionEvent{Sequence: record.sequence, At: time.Now().UTC(), Type: eventType, Detail: detail}
	record.events = append(record.events, event)
	if len(record.events) > agentSessionMaxEvents {
		record.events = record.events[len(record.events)-agentSessionMaxEvents:]
	}
	record.session.Events = append(record.session.Events, event)
	if len(record.session.Events) > agentSessionMaxEvents {
		record.session.Events = record.session.Events[len(record.session.Events)-agentSessionMaxEvents:]
	}
	record.session.Revision++
	record.session.UpdatedAt = event.At
	for subscriber := range record.subscribers {
		select {
		case subscriber <- event:
		default:
		}
	}
	return event
}

// persistAgentSession writes the latest immutable session snapshot. The
// snapshot is taken under the record lock, so an out-of-order caller can never
// overwrite newer state with older state.
func (s *Service) persistAgentSession(record *agentSessionRecord) error {
	if s == nil || s.db == nil {
		return nil
	}
	record.persistMu.Lock()
	defer record.persistMu.Unlock()
	snapshot := record.snapshot()
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(context.Background(), `INSERT INTO device_control_agent_sessions
 (id, owner, device_id, state, revision, session_json, created_at, updated_at)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
 ON CONFLICT(id) DO UPDATE SET
 owner=excluded.owner, device_id=excluded.device_id, state=excluded.state,
 revision=excluded.revision, session_json=excluded.session_json, updated_at=excluded.updated_at`,
		snapshot.ID, snapshot.Owner, snapshot.DeviceID, snapshot.State, snapshot.Revision, string(raw),
		snapshot.CreatedAt.UTC().Format(time.RFC3339Nano), snapshot.UpdatedAt.UTC().Format(time.RFC3339Nano))
	return err
}

// restoreAgentSessions rehydrates durable sessions after an API restart. A
// session that was active or paused becomes suspended with automation off and a
// new revision, so any action batch planned against the pre-restart revision is
// rejected as stale and an in-flight run is reported interrupted rather than
// silently resumed.
func (s *Service) restoreAgentSessions() error {
	if s == nil || s.db == nil {
		return nil
	}
	rows, err := s.db.QueryContext(context.Background(), `SELECT session_json FROM device_control_agent_sessions ORDER BY created_at ASC`)
	if err != nil {
		return fmt.Errorf("load agent sessions: %w", err)
	}
	var payloads []string
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return fmt.Errorf("read agent session: %w", err)
		}
		payloads = append(payloads, raw)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	s.agentSessionMu.Lock()
	if s.agentSessions == nil {
		s.agentSessions = map[string]*agentSessionRecord{}
	}
	for _, raw := range payloads {
		var session AgentSession
		if err := json.Unmarshal([]byte(raw), &session); err != nil || strings.TrimSpace(session.ID) == "" || strings.TrimSpace(session.Owner) == "" {
			continue
		}
		record := &agentSessionRecord{
			session:     session,
			events:      append([]AgentSessionEvent(nil), session.Events...),
			subscribers: map[chan AgentSessionEvent]struct{}{},
			notify:      make(chan struct{}),
		}
		for _, event := range record.events {
			if event.Sequence > record.sequence {
				record.sequence = event.Sequence
			}
		}
		s.agentSessions[session.ID] = record
	}
	s.agentSessionMu.Unlock()

	for _, raw := range payloads {
		var parsed AgentSession
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			continue
		}
		s.agentSessionMu.Lock()
		record := s.agentSessions[parsed.ID]
		s.agentSessionMu.Unlock()
		if record == nil {
			continue
		}
		record.mu.Lock()
		priorState := record.session.State
		if priorState == AgentSessionCancelled {
			record.mu.Unlock()
			continue
		}
		priorRevision := record.session.Revision
		priorRunID := record.session.ActiveRunID
		now := time.Now().UTC()
		if priorRunID != "" {
			for i := range record.session.Runs {
				if record.session.Runs[i].ID == priorRunID && record.session.Runs[i].State == "running" {
					record.session.Runs[i].State = "interrupted"
					record.session.Runs[i].Error = "API restarted while the delegated run was active"
					record.session.Runs[i].CompletedAt = &now
				}
			}
		}
		record.session.ActiveRunID = ""
		record.runCancel = nil
		detail := map[string]any{
			"prior_state": priorState, "prior_revision": priorRevision,
			"prior_run_id": priorRunID, "resume_required": true,
		}
		switch priorState {
		case AgentSessionActive, AgentSessionPaused, AgentSessionSuspended:
			record.session.State = AgentSessionSuspended
			record.session.Automation = false
		case AgentSessionTakenOver:
			record.session.Automation = false
		default:
			record.session.Automation = false
		}
		record.appendEventLocked("restored", detail)
		record.mu.Unlock()
		if err := s.persistAgentSession(record); err != nil {
			return fmt.Errorf("persist restored agent session: %w", err)
		}
	}
	return nil
}

// NormalizeSessionObservationModalities validates a session's observation
// selection. Unlike a live stream, a session observe is a bounded snapshot, so
// one-shot direct acquisitions such as screenshot are selectable alongside
// live channels; unknown modalities still fail closed.
func NormalizeSessionObservationModalities(requested []string) ([]string, error) {
	if len(requested) == 0 {
		return []string{strategy.ModalityState}, nil
	}
	seen := make(map[string]bool, len(requested))
	out := make([]string, 0, len(requested))
	for _, raw := range requested {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		view, ok := strategy.Observation(name)
		if !ok {
			return nil, fmt.Errorf("unknown observation modality %q; valid modalities are %s", name, strings.Join(strategy.ObservationModalities(), ", "))
		}
		if !view.Live && !view.Direct {
			return nil, fmt.Errorf("modality %q has no observation channel", name)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return []string{strategy.ModalityState}, nil
	}
	return out, nil
}

func normalizeSessionContext(context map[string]string) (map[string]string, error) {
	if len(context) == 0 {
		return nil, nil
	}
	if len(context) > 16 {
		return nil, fmt.Errorf("session context has %d entries; the bound is 16", len(context))
	}
	out := make(map[string]string, len(context))
	for rawKey, rawValue := range context {
		key, value := strings.TrimSpace(rawKey), strings.TrimSpace(rawValue)
		if key == "" || value == "" {
			return nil, fmt.Errorf("session context requires non-empty key and value")
		}
		if len(key) > 64 || len(value) > 256 {
			return nil, fmt.Errorf("session context key or value exceeds its bound")
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("session context key %q is repeated", key)
		}
		out[key] = value
	}
	return out, nil
}

// CreateAgentSession validates the device and observation selection and
// records a new active session. A session holds no exclusive lease while idle.
func (s *Service) CreateAgentSession(ctx context.Context, input AgentSessionCreateInput) (AgentSession, error) {
	owner := strings.TrimSpace(input.Owner)
	if owner == "" {
		return AgentSession{}, fmt.Errorf("session owner is required")
	}
	deviceID, err := s.resolveAgentSessionDevice(ctx, owner, strings.TrimSpace(input.DeviceID))
	if err != nil {
		return AgentSession{}, err
	}
	if s.devices != nil {
		if _, found := s.devices.Get(deviceID); !found {
			return AgentSession{}, fmt.Errorf("unknown device %q", deviceID)
		}
	}
	modalities, err := NormalizeSessionObservationModalities(input.Modalities)
	if err != nil {
		return AgentSession{}, err
	}
	sessionContext, err := normalizeSessionContext(input.Context)
	if err != nil {
		return AgentSession{}, err
	}
	now := time.Now().UTC()
	session := AgentSession{
		ID: uuid.NewString(), Owner: owner, DeviceID: deviceID,
		Goal: strings.TrimSpace(input.Goal), Context: sessionContext,
		Modalities: modalities, State: AgentSessionActive, Automation: true,
		Runtime:  defaultAgentSessionRuntime(),
		Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	record := &agentSessionRecord{session: session, subscribers: map[chan AgentSessionEvent]struct{}{}, notify: make(chan struct{})}
	record.mu.Lock()
	record.appendEventLocked("created", map[string]any{
		"device_id": deviceID, "goal": session.Goal, "modalities": modalities,
	})
	record.mu.Unlock()
	s.agentSessionMu.Lock()
	if s.agentSessions == nil {
		s.agentSessions = map[string]*agentSessionRecord{}
	}
	s.agentSessions[session.ID] = record
	s.agentSessionMu.Unlock()
	if err := s.persistAgentSession(record); err != nil {
		s.agentSessionMu.Lock()
		delete(s.agentSessions, session.ID)
		s.agentSessionMu.Unlock()
		return AgentSession{}, fmt.Errorf("persist agent session: %w", err)
	}
	return record.snapshot(), nil
}

func (s *Service) ListAgentSessions(owner string) []AgentSession {
	s.agentSessionMu.Lock()
	records := make([]*agentSessionRecord, 0, len(s.agentSessions))
	for _, record := range s.agentSessions {
		if owner == "" || record.session.Owner == owner {
			records = append(records, record)
		}
	}
	s.agentSessionMu.Unlock()
	out := make([]AgentSession, 0, len(records))
	for _, record := range records {
		out = append(out, record.snapshot())
	}
	slices.SortFunc(out, func(left, right AgentSession) int {
		if left.CreatedAt.After(right.CreatedAt) {
			return -1
		}
		if left.CreatedAt.Before(right.CreatedAt) {
			return 1
		}
		return strings.Compare(left.ID, right.ID)
	})
	return out
}

func (s *Service) GetAgentSession(owner, id string) (AgentSession, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSession{}, err
	}
	return record.snapshot(), nil
}

// ObserveAgentSession reads the selected observation modalities once and
// returns a compact, agent-readable projection. Omitting modalities keeps the
// session's current selection; supplying them updates the live selection.
func (s *Service) ObserveAgentSession(ctx context.Context, owner, id string, requested []string) (AgentSessionObservation, error) {
	return s.ObserveAgentSessionInput(ctx, owner, id, AgentSessionObserveInput{Modalities: requested})
}

// ObserveAgentSessionInput reads the selected observation modalities once and
// returns a compact, agent-readable projection. Omitting modalities keeps the
// session's current selection; supplying them updates the live selection.
func (s *Service) ObserveAgentSessionInput(ctx context.Context, owner, id string, input AgentSessionObserveInput) (AgentSessionObservation, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSessionObservation{}, err
	}
	record.mu.Lock()
	state := record.session.State
	deviceID := record.session.DeviceID
	modalities := append([]string(nil), record.session.Modalities...)
	sessionContext := map[string]string{}
	for key, value := range record.session.Context {
		sessionContext[key] = value
	}
	actor := agentSessionActorPrefix + record.session.ID
	record.mu.Unlock()
	if state == AgentSessionCancelled {
		return AgentSessionObservation{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
	}
	if _, _, err := s.ensureAgentSessionDevice(ctx, owner, deviceID); err != nil {
		return AgentSessionObservation{}, err
	}
	if len(input.Modalities) > 0 {
		normalized, err := NormalizeSessionObservationModalities(input.Modalities)
		if err != nil {
			return AgentSessionObservation{}, err
		}
		modalities = normalized
	}
	if strings.TrimSpace(input.Package) == "" {
		input.Package = firstNonEmpty(sessionContext["logs_package"], sessionContext["package"])
	}
	if strings.TrimSpace(input.CDPEndpoint) == "" {
		input.CDPEndpoint = sessionContext["cdp_endpoint"]
	}
	observedAt := time.Now().UTC()
	items := make([]AgentSessionObservationItem, 0, len(modalities))
	for _, modality := range modalities {
		item := s.compactAgentSessionObservationWithFault(ctx, record, deviceID, actor, modality, input)
		items = append(items, item)
	}
	observation := AgentSessionObservation{SessionID: id, ObservedAt: observedAt, Modalities: items}
	if surface, surfaceErr := s.ObservationSurface(ctx, deviceID); surfaceErr == nil {
		observation.References = observationStreamGuidance(surface, modalities)
	}
	record.mu.Lock()
	if record.session.State == AgentSessionCancelled {
		record.mu.Unlock()
		return AgentSessionObservation{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
	}
	changed := !slices.Equal(record.session.Modalities, modalities)
	record.session.Modalities = modalities
	record.session.LastObservation = &observation
	detail := map[string]any{"modalities": modalities, "observed_at": observedAt}
	if changed {
		record.appendEventLocked("modalities_changed", map[string]any{"modalities": modalities})
	}
	record.appendEventLocked("observed", detail)
	record.mu.Unlock()
	record.mu.Lock()
	activeRun := record.session.ActiveRunID != ""
	record.mu.Unlock()
	_ = s.persistAgentSession(record)
	if !activeRun {
		s.releaseDesktopLocalClaim(context.Background(), deviceID)
	}
	return observation, nil
}

// ActOnAgentSession validates and executes an ordered batch of coordinate-free
// actions through the ordinary flow owner. The session state is checked before
// every action, so pause, takeover and cancellation stop the batch at the next
// action boundary; cancellation also interrupts the action in flight.
func (s *Service) ActOnAgentSession(ctx context.Context, owner, id string, actions []AgentSessionAction, expectedRevision int64) (AgentSessionBatchResult, error) {
	if len(actions) == 0 {
		return AgentSessionBatchResult{}, fmt.Errorf("at least one action is required")
	}
	if len(actions) > agentSessionMaxActions {
		return AgentSessionBatchResult{}, fmt.Errorf("action batch has %d actions; the bound is %d", len(actions), agentSessionMaxActions)
	}
	if expectedRevision <= 0 {
		return AgentSessionBatchResult{}, fmt.Errorf("expected_revision is required; read the session and pass its current revision")
	}
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSessionBatchResult{}, err
	}
	record.mu.Lock()
	deviceID := record.session.DeviceID
	record.mu.Unlock()
	if _, _, err := s.ensureAgentSessionDevice(ctx, owner, deviceID); err != nil {
		return AgentSessionBatchResult{}, err
	}
	record.execMu.Lock()
	defer record.execMu.Unlock()

	record.mu.Lock()
	if record.session.State != AgentSessionActive || !record.session.Automation {
		state := record.session.State
		record.mu.Unlock()
		return AgentSessionBatchResult{}, fmt.Errorf("%w: session is %s", ErrAgentSessionState, state)
	}
	if record.session.ActiveRunID != "" {
		record.mu.Unlock()
		return AgentSessionBatchResult{}, fmt.Errorf("%w: a delegated run (%s) is active", ErrAgentSessionState, record.session.ActiveRunID)
	}
	if record.session.Revision != expectedRevision {
		current := record.session.Revision
		record.mu.Unlock()
		return AgentSessionBatchResult{}, fmt.Errorf("%w: expected revision %d, current revision %d; read the session again before acting", ErrAgentSessionStale, expectedRevision, current)
	}
	if record.cancel != nil {
		record.mu.Unlock()
		return AgentSessionBatchResult{}, fmt.Errorf("%w: another action batch is active", ErrAgentSessionState)
	}
	// The caller planned against the snapshot of expectedRevision, so steering
	// already present in that snapshot is acknowledged. Steering appended while
	// the batch runs stays unacknowledged and stops the batch at the next action
	// boundary for replanning.
	acknowledgedAt := time.Now().UTC()
	for i := range record.session.Steering {
		if record.session.Steering[i].ConsumedAt == nil {
			at := acknowledgedAt
			record.session.Steering[i].ConsumedAt = &at
		}
	}
	actor := agentSessionActorPrefix + record.session.ID
	batchCtx, cancel := context.WithCancel(ctx)
	record.cancel = cancel
	record.mu.Unlock()
	defer func() {
		cancel()
		record.mu.Lock()
		record.cancel = nil
		record.mu.Unlock()
	}()

	var lease Session
	if adapter, ok := s.localDesktopStrategy(deviceID); ok {
		lease, err = adapter.AgentLease(batchCtx)
		if err == nil {
			defer adapter.releaseClaim(context.Background())
		}
	} else {
		lease, err = s.AcquireContext(batchCtx, deviceID, actor, 10*time.Minute)
		if err == nil {
			defer func() { _, _ = s.ReleaseContext(context.Background(), lease.ID) }()
		}
	}
	if err != nil {
		record.mu.Lock()
		record.appendEventLocked("action_batch_rejected", map[string]any{"reason": err.Error()})
		record.mu.Unlock()
		return AgentSessionBatchResult{}, err
	}
	// Strategies that own an exclusive short turn (managed browser targets)
	// hold one turn for the whole batch instead of claiming and releasing
	// around every action. The turn is released when the batch returns,
	// including on cancellation, steering or failure.
	if raw, ok := s.strategyForDevice(deviceID); ok {
		if batcher, ok := raw.(strategy.ControlBatch); ok {
			batchedCtx, release, batchErr := batcher.BeginControlBatch(batchCtx)
			if batchErr != nil {
				record.mu.Lock()
				record.appendEventLocked("action_batch_rejected", map[string]any{"reason": batchErr.Error()})
				record.mu.Unlock()
				return AgentSessionBatchResult{}, batchErr
			}
			batchCtx = batchedCtx
			defer release()
		}
	}

	// Validate the whole ordered batch up front so the valid prefix can run as
	// one flow run (one preflight, lease registration, evidence bundle and
	// publish) instead of one flow per action. The step-boundary hooks preserve
	// the same pause, steering, cancellation and per-action outcome semantics.
	steps := make([]Step, 0, len(actions))
	invalidIndex := -1
	invalidMessage := ""
	for index, action := range actions {
		step, stepErr := buildAgentSessionStep(action, index)
		if stepErr != nil {
			invalidIndex, invalidMessage = index, stepErr.Error()
			break
		}
		steps = append(steps, step)
	}
	actionAt := func(index int) AgentSessionAction {
		if index >= 0 && index < len(actions) {
			return actions[index]
		}
		return AgentSessionAction{}
	}
	stepIndex := func(step Step) (int, bool) {
		var ordinal int
		if _, err := fmt.Sscanf(step.ID, "session-%d", &ordinal); err != nil || ordinal <= 0 {
			return 0, false
		}
		return ordinal - 1, true
	}
	outcomes := make([]AgentSessionActionResult, 0, len(actions))
	stopped := false
	stopReason := ""
	batchRunID := ""
	beforeStep := func(step Step) error {
		record.mu.Lock()
		state := record.session.State
		automation := record.session.Automation
		steeringPending := false
		for _, steering := range record.session.Steering {
			if steering.ConsumedAt == nil {
				steeringPending = true
				break
			}
		}
		record.mu.Unlock()
		if state != AgentSessionActive || !automation {
			stopReason = state
			return &flowStepHalt{Disposition: "not_executed", Message: "session is " + state}
		}
		if steeringPending {
			stopReason = "steered"
			return &flowStepHalt{Disposition: "not_executed", Message: "new steering arrived; read the session and replan before continuing"}
		}
		if batchCtx.Err() != nil {
			stopReason = "cancelled"
			return &flowStepHalt{Disposition: "not_executed", Message: batchCtx.Err().Error()}
		}
		if index, ok := stepIndex(step); ok {
			action := actionAt(index)
			record.mu.Lock()
			record.appendEventLocked("action_started", map[string]any{"index": index, "kind": action.Kind, "target": action.Target})
			record.mu.Unlock()
		}
		return nil
	}
	afterStep := func(step Step, chapter Chapter) {
		index, ok := stepIndex(step)
		if !ok {
			return
		}
		action := actionAt(index)
		status := "failed"
		switch chapter.Disposition {
		case "passed":
			status = "passed"
		case "not_executed":
			status = "not_executed"
		}
		outcome := AgentSessionActionResult{
			Index: index, Kind: action.Kind, Target: action.Target,
			Status: status, Message: chapter.Message, At: time.Now().UTC(),
		}
		outcomes = append(outcomes, outcome)
		record.mu.Lock()
		if status == "not_executed" {
			record.appendEventLocked("action_batch_stopped", map[string]any{"reason": stopReason, "completed": index})
		} else {
			record.appendEventLocked("action_finished", map[string]any{
				"index": index, "kind": action.Kind, "target": action.Target,
				"status": status, "message": chapter.Message,
			})
		}
		record.mu.Unlock()
		if status != "passed" {
			stopped = true
		}
	}
	if len(steps) > 0 {
		resolvedDevice, resolveErr := s.resolveDeviceID(deviceID)
		remoteTarget := resolveErr == nil && s.remoteOperationTarget(resolvedDevice)
		var hookTarget *remoteStepHookTarget
		var batchHook *agentSessionBatchHook
		if remoteTarget {
			if target, ok := s.remoteStepHookTargetFor(batchCtx, id); ok {
				hookTarget = target
				batchHook = newAgentSessionBatchHook(target.Token, beforeStep)
				record.mu.Lock()
				record.batchHook = batchHook
				record.mu.Unlock()
				defer func() {
					record.mu.Lock()
					if record.batchHook == batchHook {
						record.batchHook = nil
					}
					record.mu.Unlock()
				}()
			}
		}
		if hookTarget != nil {
			// A reachable control-plane hook lets a remote node execute the whole
			// batch as one flow dispatch while still halting before any step whose
			// session state, steering or cancellation boundary changed.
			flow := Flow{ID: uuid.NewString(), Name: "agent session " + id, Steps: steps}
			result, runErr := s.executeRemoteFlow(batchCtx, flow, deviceID, actor, lease.LeaseToken, lease, remoteFlowExecution{
				confirmed: false, publish: true, stepHook: hookTarget,
			})
			batchHook.mu.Lock()
			if runErr != nil {
				if len(outcomes) == 0 {
					action := actionAt(0)
					outcomes = append(outcomes, AgentSessionActionResult{
						Index: 0, Kind: action.Kind, Target: action.Target,
						Status: "failed", Message: runErr.Error(), At: time.Now().UTC(),
					})
					stopped = true
				}
			} else {
				batchRunID = result.RunID
				for _, chapter := range result.Chapters {
					chapterStep := Step{ID: chapter.ID, Kind: chapter.Title}
					if _, ok := stepIndex(chapterStep); !ok {
						continue
					}
					afterStep(chapterStep, chapter)
					if stopped {
						break
					}
				}
				if len(outcomes) == 0 {
					action := actionAt(0)
					message := "remote flow returned no step outcomes"
					if len(result.Chapters) > 0 && strings.TrimSpace(result.Chapters[len(result.Chapters)-1].Message) != "" {
						message = result.Chapters[len(result.Chapters)-1].Message
					}
					outcomes = append(outcomes, AgentSessionActionResult{
						Index: 0, Kind: action.Kind, Target: action.Target,
						Status: "failed", Message: message, At: time.Now().UTC(),
					})
					stopped = true
				}
				for i := range outcomes {
					if outcomes[i].RunID == "" {
						outcomes[i].RunID = batchRunID
					}
				}
			}
			batchHook.mu.Unlock()
		} else if remoteTarget {
			// Without a reachable step-hook endpoint, remote hosted devices retain
			// one bounded dispatch per action so a mid-batch pause or steering
			// boundary stays consistent with the node.
			for _, step := range steps {
				if haltErr := beforeStep(step); haltErr != nil {
					chapter := Chapter{ID: step.ID, Title: step.Kind, Disposition: "not_executed", Message: haltErr.Error()}
					var halt *flowStepHalt
					if errors.As(haltErr, &halt) && halt.Message != "" {
						chapter.Message = halt.Message
					}
					afterStep(step, chapter)
					break
				}
				flow := Flow{ID: uuid.NewString(), Name: "agent session " + id, Steps: []Step{step}}
				result, runErr := s.RunWithLease(batchCtx, flow, deviceID, actor, lease.LeaseToken)
				chapter := Chapter{ID: step.ID, Title: step.Kind, Disposition: "failed"}
				switch {
				case runErr != nil:
					chapter.Message = runErr.Error()
				case len(result.Chapters) > 0:
					chapter = result.Chapters[len(result.Chapters)-1]
				default:
					chapter.Message = "flow disposition " + result.Disposition
				}
				before := len(outcomes)
				afterStep(step, chapter)
				if len(outcomes) > before && result.RunID != "" {
					outcomes[len(outcomes)-1].RunID = result.RunID
				}
				if stopped {
					break
				}
			}
		} else {
			flow := Flow{ID: uuid.NewString(), Name: "agent session " + id, Steps: steps}
			result, runErr := s.runWithLeaseOptions(batchCtx, flow, deviceID, actor, lease.LeaseToken, flowOptions{
				beforeStep: beforeStep, afterStep: afterStep,
			})
			if runErr != nil {
				if len(outcomes) == 0 {
					action := actionAt(0)
					outcomes = append(outcomes, AgentSessionActionResult{
						Index: 0, Kind: action.Kind, Target: action.Target,
						Status: "failed", Message: runErr.Error(), At: time.Now().UTC(),
					})
					stopped = true
				}
			} else {
				batchRunID = result.RunID
				if len(outcomes) == 0 && result.Disposition != "passed" {
					action := actionAt(0)
					message := "flow disposition " + result.Disposition
					if len(result.Chapters) > 0 {
						message = result.Chapters[len(result.Chapters)-1].Message
					}
					outcomes = append(outcomes, AgentSessionActionResult{
						Index: 0, Kind: action.Kind, Target: action.Target,
						Status: "failed", Message: message, At: time.Now().UTC(),
					})
					stopped = true
				}
				for i := range outcomes {
					if outcomes[i].RunID == "" {
						outcomes[i].RunID = batchRunID
					}
				}
			}
		}
	}
	if invalidIndex >= 0 && !stopped {
		action := actionAt(invalidIndex)
		outcomes = append(outcomes, AgentSessionActionResult{
			Index: invalidIndex, Kind: action.Kind, Target: action.Target,
			Status: "invalid", Message: invalidMessage, At: time.Now().UTC(),
		})
	}
	record.mu.Lock()
	for _, outcome := range outcomes {
		if outcome.Status == "not_executed" {
			continue
		}
		record.session.ActionHistory = append(record.session.ActionHistory, outcome)
	}
	if len(record.session.ActionHistory) > agentSessionMaxActions*4 {
		record.session.ActionHistory = record.session.ActionHistory[len(record.session.ActionHistory)-agentSessionMaxActions*4:]
	}
	if invalidIndex >= 0 && len(outcomes) > 0 {
		last := outcomes[len(outcomes)-1]
		if last.Status == "invalid" {
			record.appendEventLocked("action_rejected", map[string]any{"index": invalidIndex, "kind": last.Kind, "reason": invalidMessage})
		}
	}
	if !stopped {
		record.appendEventLocked("action_batch_finished", map[string]any{"outcomes": len(outcomes)})
	}
	record.mu.Unlock()
	_ = s.persistAgentSession(record)
	return AgentSessionBatchResult{Session: record.snapshot(), Outcomes: outcomes}, nil
}

// RunAgentSessionSkill executes one named workflow (a declared sequence of
// coordinate-free session actions) as one delegated skill turn. The skill
// shares the session's state, steering, lease and flow owner with an ordinary
// act batch and records an explicit skill_executed event with its run and
// outcome counts for downstream delegation benchmarks and audits.
func (s *Service) RunAgentSessionSkill(ctx context.Context, owner, id, skill string, actions []AgentSessionAction, expectedRevision int64) (AgentSessionBatchResult, error) {
	return s.runAgentSessionSkill(ctx, owner, id, skill, actions, expectedRevision, nil)
}

func (s *Service) runAgentSessionSkill(ctx context.Context, owner, id, skill string, actions []AgentSessionAction, expectedRevision int64, detail map[string]any) (AgentSessionBatchResult, error) {
	skill = strings.TrimSpace(skill)
	if skill == "" || len(skill) > 128 {
		return AgentSessionBatchResult{}, fmt.Errorf("skill name is required and bounded to 128 bytes")
	}
	result, err := s.ActOnAgentSession(ctx, owner, id, actions, expectedRevision)
	if err != nil {
		return AgentSessionBatchResult{}, err
	}
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSessionBatchResult{}, err
	}
	passed, failed := 0, 0
	runID := ""
	for _, outcome := range result.Outcomes {
		switch outcome.Status {
		case "passed":
			passed++
		case "failed":
			failed++
		}
		if runID == "" && outcome.RunID != "" {
			runID = outcome.RunID
		}
	}
	eventDetail := map[string]any{
		"skill": skill, "run_id": runID, "actions": len(result.Outcomes),
		"passed": passed, "failed": failed,
	}
	for key, value := range detail {
		eventDetail[key] = value
	}
	record.mu.Lock()
	record.appendEventLocked("skill_executed", eventDetail)
	snapshot := cloneAgentSession(record.session)
	record.mu.Unlock()
	if err := s.persistAgentSession(record); err != nil {
		return AgentSessionBatchResult{}, fmt.Errorf("persist agent session: %w", err)
	}
	result.Session = snapshot
	return result, nil
}

// buildAgentSessionStep maps a coordinate-free session action onto the same
// flow step schema every other operation owner validates and executes.
func buildAgentSessionStep(action AgentSessionAction, index int) (Step, error) {
	kind := strings.TrimSpace(action.Kind)
	if kind == "" {
		return Step{}, fmt.Errorf("action kind is required")
	}
	op := strategy.Operation(kind)
	if op.Kind == "" {
		return Step{}, fmt.Errorf("unknown action kind %q", kind)
	}
	if op.Coordinate {
		return Step{}, fmt.Errorf("coordinate action %q is not allowed in an agent session; use semantic-target", kind)
	}
	if op.Confirm {
		return Step{}, fmt.Errorf("action %q requires one-shot confirmation outside a session", kind)
	}
	arguments := make(map[string]any, len(action.Arguments))
	for key, value := range action.Arguments {
		arguments[key] = value
	}
	target := strings.TrimSpace(action.Target)
	if op.Route == strategy.RouteLifecycle || op.Route == strategy.RouteInstall {
		pkg, _ := arguments["package"].(string)
		if strings.TrimSpace(pkg) == "" {
			if target == "" {
				return Step{}, fmt.Errorf("action %q requires a package target", kind)
			}
			arguments["package"] = target
			target = ""
		}
	}
	step := Step{ID: fmt.Sprintf("session-%d", index+1), Kind: kind, Target: target, Arguments: arguments}
	if op.Capability != "" {
		step.RequiredCapabilities = []string{op.Capability}
	}
	return step, nil
}

// ControlAgentSession applies a lifecycle transition: pause, resume, cancel,
// take_over or release. Takeover cancels an action in flight so a person can
// stop the agent without waiting for inference or a queued action.
func (s *Service) ControlAgentSession(owner, id, action string) (AgentSession, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSession{}, err
	}
	action = strings.ToLower(strings.TrimSpace(action))
	var cancels []context.CancelFunc
	record.mu.Lock()
	switch action {
	case "pause":
		if record.session.State != AgentSessionActive {
			record.mu.Unlock()
			return AgentSession{}, fmt.Errorf("%w: cannot pause %s", ErrAgentSessionState, record.session.State)
		}
		record.session.State = AgentSessionPaused
		record.appendEventLocked("paused", nil)
		record.signalLocked()
	case "resume":
		if record.session.State != AgentSessionPaused && record.session.State != AgentSessionSuspended {
			record.mu.Unlock()
			return AgentSession{}, fmt.Errorf("%w: cannot resume %s", ErrAgentSessionState, record.session.State)
		}
		prior := record.session.State
		record.session.State = AgentSessionActive
		record.session.Automation = true
		record.appendEventLocked("resumed", map[string]any{"from": prior})
		record.signalLocked()
	case "cancel":
		if record.session.State == AgentSessionCancelled {
			record.mu.Unlock()
			return AgentSession{}, fmt.Errorf("%w: session is already cancelled", ErrAgentSessionState)
		}
		record.session.State = AgentSessionCancelled
		record.session.Automation = false
		cancels = appendControlCancel(cancels, record.cancel)
		cancels = appendControlCancel(cancels, record.runCancel)
		record.cancel, record.runCancel = nil, nil
		record.appendEventLocked("cancelled", nil)
		record.signalLocked()
	case "take_over":
		if record.session.State == AgentSessionCancelled {
			record.mu.Unlock()
			return AgentSession{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
		}
		record.session.State = AgentSessionTakenOver
		record.session.Automation = false
		cancels = appendControlCancel(cancels, record.cancel)
		cancels = appendControlCancel(cancels, record.runCancel)
		record.cancel, record.runCancel = nil, nil
		record.appendEventLocked("taken_over", nil)
		record.signalLocked()
	case "release":
		if record.session.State != AgentSessionTakenOver {
			record.mu.Unlock()
			return AgentSession{}, fmt.Errorf("%w: cannot release control in state %s", ErrAgentSessionState, record.session.State)
		}
		record.session.State = AgentSessionActive
		record.session.Automation = true
		record.appendEventLocked("released", nil)
		record.signalLocked()
	default:
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("unknown session control action %q", action)
	}
	snapshot := cloneAgentSession(record.session)
	record.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if err := s.persistAgentSession(record); err != nil {
		return AgentSession{}, fmt.Errorf("persist agent session: %w", err)
	}
	return snapshot, nil
}

func appendControlCancel(cancels []context.CancelFunc, cancel context.CancelFunc) []context.CancelFunc {
	if cancel != nil {
		cancels = append(cancels, cancel)
	}
	return cancels
}

// SteerAgentSession records a human or coding-agent correction. The note is
// retained with the session and returned on every read; replace_goal swaps the
// session's goal instead of appending a correction.
func (s *Service) SteerAgentSession(owner, id string, input AgentSessionSteerInput) (AgentSession, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSession{}, err
	}
	instruction := strings.TrimSpace(input.Instruction)
	if instruction == "" {
		return AgentSession{}, fmt.Errorf("steering instruction is required")
	}
	if len(instruction) > agentSessionInstructionMax {
		return AgentSession{}, fmt.Errorf("steering instruction exceeds %d bytes", agentSessionInstructionMax)
	}
	record.mu.Lock()
	if record.session.State == AgentSessionCancelled {
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
	}
	steering := AgentSessionSteering{Instruction: instruction, ReplaceGoal: input.ReplaceGoal, At: time.Now().UTC()}
	if input.ReplaceGoal {
		previous := record.session.Goal
		record.session.Goal = instruction
		record.appendEventLocked("goal_replaced", map[string]any{"previous": previous, "goal": instruction})
		record.signalLocked()
		snapshot := cloneAgentSession(record.session)
		record.mu.Unlock()
		if err := s.persistAgentSession(record); err != nil {
			return AgentSession{}, fmt.Errorf("persist agent session: %w", err)
		}
		return snapshot, nil
	}
	record.session.Steering = append(record.session.Steering, steering)
	if len(record.session.Steering) > agentSessionMaxSteering {
		record.session.Steering = record.session.Steering[len(record.session.Steering)-agentSessionMaxSteering:]
	}
	record.appendEventLocked("steered", map[string]any{"instruction": instruction})
	record.signalLocked()
	snapshot := cloneAgentSession(record.session)
	record.mu.Unlock()
	if err := s.persistAgentSession(record); err != nil {
		return AgentSession{}, fmt.Errorf("persist agent session: %w", err)
	}
	return snapshot, nil
}

// ConfigureAgentSession updates the goal, context and/or observation selection
// of a live session without discarding its history.
func (s *Service) ConfigureAgentSession(owner, id string, input AgentSessionConfigureInput) (AgentSession, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSession{}, err
	}
	var modalities []string
	if len(input.Modalities) > 0 {
		modalities, err = NormalizeSessionObservationModalities(input.Modalities)
		if err != nil {
			return AgentSession{}, err
		}
	}
	var sessionContext map[string]string
	if input.Context != nil {
		sessionContext, err = normalizeSessionContext(input.Context)
		if err != nil {
			return AgentSession{}, err
		}
	}
	record.mu.Lock()
	if record.session.State == AgentSessionCancelled {
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
	}
	detail := map[string]any{}
	if input.Goal != nil {
		record.session.Goal = strings.TrimSpace(*input.Goal)
		detail["goal"] = record.session.Goal
	}
	if input.Context != nil {
		record.session.Context = sessionContext
		detail["context"] = sessionContext
	}
	if len(modalities) > 0 {
		record.session.Modalities = modalities
		detail["modalities"] = modalities
	}
	record.appendEventLocked("configured", detail)
	record.signalLocked()
	snapshot := cloneAgentSession(record.session)
	record.mu.Unlock()
	if err := s.persistAgentSession(record); err != nil {
		return AgentSession{}, fmt.Errorf("persist agent session: %w", err)
	}
	return snapshot, nil
}

// StartAgentSessionRun delegates the session's current goal to the ordinary
// bounded agent loop in the background. The session retains the run summary,
// events and steering; the returned snapshot includes the running summary.
func (s *Service) StartAgentSessionRun(ctx context.Context, owner, id string, input AgentSessionRunInput) (AgentSession, error) {
	if input.ExpectedRevision <= 0 {
		return AgentSession{}, fmt.Errorf("expected_revision is required; read the session and pass its current revision")
	}
	if !input.SkillAvailable {
		return AgentSession{}, fmt.Errorf("agent mode refused: prompt-manager device-control skill is unavailable")
	}
	if input.Route != nil && input.DryRun {
		return AgentSession{}, fmt.Errorf("route capture: %w: dry runs cannot be scored as live outcomes", routecapture.ErrInvalidRequest)
	}
	route, binding, selectedRuntime, err := s.bindRouteRuntime(ctx, input.Route)
	if err != nil {
		return AgentSession{}, fmt.Errorf("route capture: %w", err)
	}
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSession{}, err
	}
	record.mu.Lock()
	sessionRuntime := cloneAgentSessionRuntime(record.session.Runtime)
	record.mu.Unlock()
	if sessionRuntime != nil {
		if strings.TrimSpace(input.PlanningMode) == "" && (selectedRuntime == nil || strings.TrimSpace(selectedRuntime.PlanningMode) == "") {
			input.PlanningMode = sessionRuntime.PlanningMode
		}
		if strings.TrimSpace(input.ObservationPreference) == "" && (selectedRuntime == nil || strings.TrimSpace(selectedRuntime.ObservationPreference) == "") {
			input.ObservationPreference = sessionRuntime.ObservationPreference
		}
		if strings.TrimSpace(input.InferenceProfile) == "" && (selectedRuntime == nil || strings.TrimSpace(selectedRuntime.InferenceProfile) == "") {
			input.InferenceProfile = sessionRuntime.InferenceProfile
		}
	}
	runtimeSettings, err := resolveAgentSessionRuntime(input, selectedRuntime)
	if err != nil {
		return AgentSession{}, err
	}
	policy, err := internalflows.AgentPolicyWithRunBounds(runtimeSettings.MaxIterations, runtimeSettings.MaxDurationMS)
	if err != nil {
		return AgentSession{}, err
	}
	mode := AgentPlanningMode(runtimeSettings.PlanningMode)
	preference := runtimeSettings.ObservationPreference
	policy.ObservationPreference = preference
	if len(runtimeSettings.Graph) > 0 && mode != AgentPlanningAutomatic {
		return AgentSession{}, fmt.Errorf("live graph runtime requires planning_mode automatic")
	}
	runtimeOptions := internalflows.AgentRuntimeOptions{
		PlannerTimeoutMS:       runtimeSettings.PlannerTimeoutMS,
		PlannerMaxOutputTokens: runtimeSettings.PlannerMaxOutputTokens,
		NavigationMemory:       runtimeSettings.NavigationMemory,
		InferenceProfile:       runtimeSettings.InferenceProfile,
	}
	if len(runtimeSettings.Graph) > 0 {
		spec, err := DecodeLiveGraphSpec(runtimeSettings.Graph)
		if err != nil {
			return AgentSession{}, fmt.Errorf("live graph runtime: %w", err)
		}
		runtimeOptions.GraphSpec = &spec
	}
	if runtimeOptions, err = internalflows.NormalizeAgentRuntimeOptions(runtimeOptions); err != nil {
		return AgentSession{}, err
	}

	record.mu.Lock()
	deviceID := record.session.DeviceID
	record.mu.Unlock()
	if _, _, err := s.ensureAgentSessionDevice(ctx, owner, deviceID); err != nil {
		return AgentSession{}, err
	}
	record.mu.Lock()
	if record.session.State != AgentSessionActive || !record.session.Automation {
		state := record.session.State
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: session is %s", ErrAgentSessionState, state)
	}
	if record.session.ActiveRunID != "" {
		runID := record.session.ActiveRunID
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: delegated run %s is already active", ErrAgentSessionState, runID)
	}
	if record.cancel != nil {
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: an action batch is active", ErrAgentSessionState)
	}
	if record.session.Revision != input.ExpectedRevision {
		current := record.session.Revision
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: expected revision %d, current revision %d; read the session again before running", ErrAgentSessionStale, input.ExpectedRevision, current)
	}
	if strings.TrimSpace(record.session.Goal) == "" {
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("session goal is required before delegating a run")
	}
	now := time.Now().UTC()
	runID := uuid.NewString()
	runCtx, cancel := context.WithCancel(context.Background())
	if runCtx, err = internalflows.WithAgentRuntimeOptions(runCtx, runtimeOptions); err != nil {
		cancel()
		return AgentSession{}, err
	}
	record.runCancel = cancel
	record.session.ActiveRunID = runID
	effectiveRuntime := runtimeSettings
	summary := AgentSessionRunSummary{
		ID: runID, Goal: record.session.Goal, State: "running", StartedAt: now,
		Runtime: &effectiveRuntime,
	}
	if route != nil {
		summary.RouteDecisionID = route.DecisionID
	}
	record.session.Runs = append(record.session.Runs, summary)
	if len(record.session.Runs) > agentSessionMaxRuns {
		record.session.Runs = record.session.Runs[len(record.session.Runs)-agentSessionMaxRuns:]
	}
	startedDetail := map[string]any{
		"run_id": runID, "goal": record.session.Goal, "planning_mode": string(mode),
		"observation_preference": preference, "max_iterations": policy.MaxIterations,
		"max_duration_ms":   policy.MaxDurationMS,
		"navigation_memory": effectiveRuntime.NavigationMemory,
		"inference_profile": effectiveRuntime.InferenceProfile,
	}
	if effectiveRuntime.PlannerTimeoutMS > 0 {
		startedDetail["planner_timeout_ms"] = effectiveRuntime.PlannerTimeoutMS
	}
	if effectiveRuntime.PlannerMaxOutputTokens > 0 {
		startedDetail["planner_max_output_tokens"] = effectiveRuntime.PlannerMaxOutputTokens
	}
	if len(effectiveRuntime.Graph) > 0 {
		startedDetail["graph"] = effectiveRuntime.Graph
	}
	if !effectiveRuntime.IsZero() {
		startedDetail["runtime"] = effectiveRuntime
	}
	if route != nil {
		startedDetail["route_decision_id"] = route.DecisionID
	}
	record.appendEventLocked("run_started", startedDetail)
	record.signalLocked()
	snapshot := cloneAgentSession(record.session)
	record.mu.Unlock()
	if err := s.persistAgentSession(record); err != nil {
		cancel()
		record.mu.Lock()
		record.session.ActiveRunID = ""
		record.runCancel = nil
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("persist agent session: %w", err)
	}
	go s.executeAgentSessionRun(runCtx, record, runID, input, policy, mode, route, binding)
	return snapshot, nil
}

// resolveAgentSessionRuntime merges explicit run settings with the runtime
// owned by a selected route configuration. Explicit conflicts fail closed so a
// caller cannot silently override the configuration whose benchmark evidence
// justified the route.
func resolveAgentSessionRuntime(input AgentSessionRunInput, selected *routecapture.Runtime) (routecapture.Runtime, error) {
	explicitMode := strings.TrimSpace(input.PlanningMode)
	if explicitMode != "" {
		switch AgentPlanningMode(explicitMode) {
		case AgentPlanningAutomatic, AgentPlanningDirect, AgentPlanningDecision:
		default:
			return routecapture.Runtime{}, fmt.Errorf("planning mode must be automatic, direct, or decide_accurate_controller")
		}
	}
	explicitPreference := ""
	if strings.TrimSpace(input.ObservationPreference) != "" {
		normalized, err := internalflows.NormalizeObservationPreference(input.ObservationPreference)
		if err != nil {
			return routecapture.Runtime{}, err
		}
		explicitPreference = normalized
	}
	explicitProfile := ""
	if strings.TrimSpace(input.InferenceProfile) != "" {
		normalized, err := internalflows.NormalizeInferenceProfile(input.InferenceProfile)
		if err != nil {
			return routecapture.Runtime{}, err
		}
		explicitProfile = normalized
	}
	chosen := routecapture.Runtime{
		PlanningMode:           explicitMode,
		ObservationPreference:  explicitPreference,
		MaxIterations:          input.MaxIterations,
		MaxDurationMS:          input.MaxDurationMS,
		PlannerTimeoutMS:       input.PlannerTimeoutMS,
		PlannerMaxOutputTokens: input.PlannerMaxOutputTokens,
		NavigationMemory:       strings.TrimSpace(input.NavigationMemory),
		InferenceProfile:       explicitProfile,
		Graph:                  input.Graph,
	}
	if selected != nil {
		normalized, err := routecapture.NormalizeRuntime(*selected)
		if err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeString(&chosen.PlanningMode, normalized.PlanningMode, "planning_mode"); err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeString(&chosen.ObservationPreference, normalized.ObservationPreference, "observation_preference"); err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeInt(&chosen.MaxIterations, normalized.MaxIterations, "max_iterations"); err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeInt(&chosen.MaxDurationMS, normalized.MaxDurationMS, "max_duration_ms"); err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeInt(&chosen.PlannerTimeoutMS, normalized.PlannerTimeoutMS, "planner_timeout_ms"); err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeInt(&chosen.PlannerMaxOutputTokens, normalized.PlannerMaxOutputTokens, "planner_max_output_tokens"); err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeString(&chosen.NavigationMemory, normalized.NavigationMemory, "navigation_memory"); err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeString(&chosen.InferenceProfile, normalized.InferenceProfile, "inference_profile"); err != nil {
			return routecapture.Runtime{}, err
		}
		if err := mergeRuntimeGraph(&chosen.Graph, normalized.Graph, "graph"); err != nil {
			return routecapture.Runtime{}, err
		}
	}
	if len(chosen.Graph) > 0 {
		document, err := NormalizeLiveGraphDocument(chosen.Graph)
		if err != nil {
			return routecapture.Runtime{}, fmt.Errorf("%w: graph: %v", routecapture.ErrRuntimeNotApplicable, err)
		}
		chosen.Graph = document
	}
	options, err := internalflows.NormalizeAgentRuntimeOptions(internalflows.AgentRuntimeOptions{
		PlannerTimeoutMS:       chosen.PlannerTimeoutMS,
		PlannerMaxOutputTokens: chosen.PlannerMaxOutputTokens,
		NavigationMemory:       chosen.NavigationMemory,
		InferenceProfile:       chosen.InferenceProfile,
	})
	if err != nil {
		return routecapture.Runtime{}, err
	}
	chosen.PlannerTimeoutMS = options.PlannerTimeoutMS
	chosen.PlannerMaxOutputTokens = options.PlannerMaxOutputTokens
	chosen.NavigationMemory = options.NavigationMemory
	chosen.InferenceProfile = options.InferenceProfile
	if chosen.PlanningMode == "" {
		chosen.PlanningMode = routecapture.PlanningModeAutomatic
	}
	if chosen.ObservationPreference == "" {
		chosen.ObservationPreference = routecapture.ObservationSemanticFirst
	}
	if chosen.NavigationMemory == "" {
		chosen.NavigationMemory = routecapture.NavigationMemoryAuto
	}
	if chosen.InferenceProfile == "" {
		chosen.InferenceProfile = routecapture.InferenceProfileLocalOnly
	}
	return chosen, nil
}

func mergeRuntimeString(current *string, selected, field string) error {
	if selected == "" {
		return nil
	}
	if *current != "" && *current != selected {
		return fmt.Errorf("%w: %s=%q conflicts with selected configuration %q", routecapture.ErrRuntimeConflict, field, *current, selected)
	}
	*current = selected
	return nil
}

func mergeRuntimeInt(current *int, selected int, field string) error {
	if selected == 0 {
		return nil
	}
	if *current != 0 && *current != selected {
		return fmt.Errorf("%w: %s=%d conflicts with selected configuration %d", routecapture.ErrRuntimeConflict, field, *current, selected)
	}
	*current = selected
	return nil
}

func mergeRuntimeGraph(current *map[string]any, selected map[string]any, field string) error {
	if len(selected) == 0 {
		return nil
	}
	if len(*current) > 0 {
		left, _ := json.Marshal(*current)
		right, _ := json.Marshal(selected)
		if string(left) != string(right) {
			return fmt.Errorf("%w: %s conflicts with selected configuration", routecapture.ErrRuntimeConflict, field)
		}
	}
	*current = selected
	return nil
}

func (s *Service) executeAgentSessionRun(runCtx context.Context, record *agentSessionRecord, runID string, input AgentSessionRunInput, policy internalflows.AgentPolicy, mode AgentPlanningMode, route *routecapture.Request, binding routecapture.Binding) {
	record.mu.Lock()
	sessionDeviceID := record.session.DeviceID
	record.mu.Unlock()
	defer func() {
		// Release before advertising an idle session. A successor can claim
		// the desktop as soon as ActiveRunID clears.
		s.releaseDesktopLocalClaim(context.Background(), sessionDeviceID)
		record.mu.Lock()
		if record.session.ActiveRunID == runID {
			record.session.ActiveRunID = ""
		}
		record.runCancel = nil
		record.signalLocked()
		record.mu.Unlock()
		_ = s.persistAgentSession(record)
	}()
	updateSummary := func(mutate func(*AgentSessionRunSummary)) {
		record.mu.Lock()
		for i := range record.session.Runs {
			if record.session.Runs[i].ID == runID {
				mutate(&record.session.Runs[i])
				break
			}
		}
		record.mu.Unlock()
	}
	directives := make([]string, 0, 4)
	hooks := &agentRunHooks{
		BeforeIteration: func(ctx context.Context, iteration int) (string, []string, error) {
			if err := waitAgentSessionRunnable(ctx, record); err != nil {
				return "", nil, err
			}
			now := time.Now().UTC()
			record.mu.Lock()
			goal := record.session.Goal
			consumed := 0
			for i := range record.session.Steering {
				if record.session.Steering[i].ConsumedAt != nil {
					continue
				}
				at := now
				record.session.Steering[i].ConsumedAt = &at
				directives = append(directives, record.session.Steering[i].Instruction)
				consumed++
			}
			if len(directives) > 16 {
				directives = directives[len(directives)-16:]
			}
			if consumed > 0 {
				record.appendEventLocked("steering_consumed", map[string]any{"run_id": runID, "iteration": iteration, "count": consumed})
			}
			steering := append([]string(nil), directives...)
			record.mu.Unlock()
			if consumed > 0 {
				_ = s.persistAgentSession(record)
			}
			return goal, steering, nil
		},
		AfterIteration: func(_ context.Context, iteration int, completed bool, disposition string) {
			record.mu.Lock()
			record.appendEventLocked("run_iteration", map[string]any{
				"run_id": runID, "iteration": iteration, "completed": completed, "disposition": disposition,
			})
			record.mu.Unlock()
			_ = s.persistAgentSession(record)
		},
	}
	record.mu.Lock()
	goal := record.session.Goal
	deviceID := record.session.DeviceID
	startedAt := time.Now().UTC()
	for i := range record.session.Runs {
		if record.session.Runs[i].ID == runID {
			startedAt = record.session.Runs[i].StartedAt
			break
		}
	}
	record.mu.Unlock()
	assertions := AgentOutcomeAssertions{
		SelectedControl: input.ExpectSelected, VisibleText: input.ExpectVisibleText, ForegroundPackage: input.ExpectForegroundPkg, ScreenState: input.ExpectScreenState,
	}
	agent, runErr := s.startAgentWithPlanningModeHooks(runCtx, goal, deviceID, agentSessionActorPrefix+record.session.ID+":run",
		input.SkillAvailable, input.DryRun, policy, input.Confirmed, assertions, mode, hooks)
	completedAt := time.Now().UTC()
	state := agent.State
	disposition := agent.Result.Disposition
	errorMessage := ""
	if runErr != nil {
		state, errorMessage = "failed", runErr.Error()
		if errors.Is(runErr, context.Canceled) || errors.Is(runErr, ErrAgentSessionState) {
			state = "aborted"
		}
	} else if disposition == "aborted" {
		state = "aborted"
	}
	if state == "" {
		state = "failed"
	}
	if errorMessage == "" && state == "failed" {
		errorMessage = agentRunFailureMessage(agent)
	}
	var captured *routecapture.Result
	if route != nil {
		note := route.Note
		if errorMessage != "" {
			note = routeCaptureNote(note, "run error: "+errorMessage)
		} else if state != "completed" {
			note = routeCaptureNote(note, fmt.Sprintf("run state=%s disposition=%s", state, disposition))
		}
		inputTokens, outputTokens, costMicros := agentInferenceUsage(agent.InferenceCalls)
		outcome := routecapture.Outcome{
			DecisionID: route.DecisionID, Source: "agent-session",
			SourceID: record.session.ID + "/" + runID,
			Success:  state == "completed" && agent.GoalVerified, Metric: route.Metric,
			WallMS: completedAt.Sub(startedAt).Milliseconds(), Actions: agent.ActionAttempts,
			CostMicros: costMicros, InferenceCalls: len(agent.InferenceCalls),
			InputTokens: inputTokens, OutputTokens: outputTokens, Note: note,
		}
		if outcome.Metric == nil {
			outcome.Metric = binding.Metric.TelemetryValue(outcome.WallMS, outcome.Actions, outcome.InferenceCalls)
		}
		result := s.recordRouteCapture(runCtx, binding, outcome)
		captured = &result
	}
	updateSummary(func(summary *AgentSessionRunSummary) {
		summary.State = state
		summary.Disposition = disposition
		summary.GoalVerified = agent.GoalVerified
		summary.ActionAttempts = agent.ActionAttempts
		summary.ActionCompletions = agent.ActionCompletions
		summary.PlannerCalls = agent.PlannerCalls
		summary.InferenceCalls = len(agent.InferenceCalls)
		summary.DurationMS = completedAt.Sub(summary.StartedAt).Milliseconds()
		summary.Error = errorMessage
		summary.CompletedAt = &completedAt
		summary.RouteCapture = captured
	})
	record.mu.Lock()
	record.appendEventLocked("run_finished", map[string]any{
		"run_id": runID, "state": state, "disposition": disposition,
		"goal_verified": agent.GoalVerified, "duration_ms": completedAt.Sub(startedAt).Milliseconds(),
		"error": errorMessage,
	})
	if captured != nil {
		detail := map[string]any{"run_id": runID, "decision_id": captured.DecisionID}
		if captured.FeedbackID != "" {
			detail["feedback_id"] = captured.FeedbackID
		}
		if captured.Error != "" {
			detail["error"] = captured.Error
		}
		record.appendEventLocked("route_capture", detail)
	}
	record.signalLocked()
	record.mu.Unlock()
	_ = s.persistAgentSession(record)
}

// agentRunFailureMessage surfaces the chapter-level failure that ended an
// agent run. The loop records planning, observation and action failures as
// chapters without returning a Go error, so a session summary would otherwise
// report a failed run with an empty error string.
func agentRunFailureMessage(agent AgentRun) string {
	for index := len(agent.Result.Chapters) - 1; index >= 0; index-- {
		chapter := agent.Result.Chapters[index]
		if chapter.Disposition == "failed" && strings.TrimSpace(chapter.Message) != "" {
			return chapter.Message
		}
	}
	if disposition := strings.TrimSpace(agent.Result.Disposition); disposition != "" && disposition != "failed" {
		return disposition
	}
	return "agent run failed"
}

func agentInferenceUsage(calls []internalflows.AgentInferenceEvidence) (inputTokens, outputTokens int, costMicros int64) {
	for _, call := range calls {
		if call.InputTokens != nil {
			inputTokens += int(*call.InputTokens)
		}
		if call.OutputTokens != nil {
			outputTokens += int(*call.OutputTokens)
		}
		if call.CostMicros != nil {
			costMicros += *call.CostMicros
		}
	}
	return inputTokens, outputTokens, costMicros
}

// waitAgentSessionRunnable blocks while the session is paused or suspended,
// waking on resume/takeover/cancel. A delegated run never bypasses a pause.
func waitAgentSessionRunnable(ctx context.Context, record *agentSessionRecord) error {
	for {
		record.mu.Lock()
		state := record.session.State
		automation := record.session.Automation
		signal := record.waitChannelLocked()
		record.mu.Unlock()
		if state == AgentSessionActive && automation {
			return nil
		}
		switch state {
		case AgentSessionPaused, AgentSessionSuspended:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-signal:
				continue
			}
		case AgentSessionTakenOver:
			return fmt.Errorf("%w: a person holds control", ErrAgentSessionState)
		case AgentSessionCancelled:
			return fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
		default:
			return fmt.Errorf("%w: session is %s", ErrAgentSessionState, state)
		}
	}
}

// SubscribeAgentSession returns the backlog after sequence and a live channel
// for new events. The caller closes nothing; Unsubscribe removes the channel.
// It follows the same monotonic-sequence pattern as experiment events.
func (s *Service) SubscribeAgentSession(owner, id string, after int64) ([]AgentSessionEvent, <-chan AgentSessionEvent, func(), error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return nil, nil, nil, err
	}
	record.mu.Lock()
	defer record.mu.Unlock()
	backlog := make([]AgentSessionEvent, 0)
	for _, event := range record.events {
		if event.Sequence > after {
			backlog = append(backlog, event)
		}
	}
	channel := make(chan AgentSessionEvent, 32)
	if record.subscribers == nil {
		record.subscribers = map[chan AgentSessionEvent]struct{}{}
	}
	record.subscribers[channel] = struct{}{}
	unsubscribe := func() {
		record.mu.Lock()
		delete(record.subscribers, channel)
		record.mu.Unlock()
	}
	return backlog, channel, unsubscribe, nil
}
