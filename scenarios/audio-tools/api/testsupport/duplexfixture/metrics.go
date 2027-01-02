package duplexfixture

import (
	"fmt"
	"math"
	"sync"
	"time"

	"audio-tools/internal/evidence"
	"audio-tools/internal/session"
)

type ConversationRecord = evidence.ConversationRecord

// Keep the loopback suite, real engines and the evidence reader on one rule.
var conversationSensors = evidence.DefaultSensors()

func ConversationBudgets() evidence.ConverseConfig {
	cfg := conversationSensors.Jobs[string(evidence.JobConverse)]
	return evidence.ConverseConfig{
		MaxResponseMs: cfg.MaxResponseMs, MaxBargeInMs: cfg.MaxBargeInMs,
		MaxMissedTurns: cfg.MaxMissedTurns, MaxIgnoredInterruptions: cfg.MaxIgnoredInterruptions,
	}
}

// Qualify verifies the measured route before running the same turn-taking
// sensor used for stored takes. A fixture never writes to the serving store.
func (trace ConversationTrace) Qualify(route string) error {
	if route == "" || trace.RouteID != route || trace.ProviderID == "" || trace.ModelID == "" {
		return fmt.Errorf("trace identity does not match route %q", route)
	}
	record := trace.Record
	if record.Interruptions != len(record.BargeInLatenciesMs) {
		return fmt.Errorf("missing interruption timing")
	}
	for _, timings := range [][]float64{record.ResponseLatenciesMs, record.BargeInLatenciesMs} {
		for _, ms := range timings {
			if ms <= 0 || math.IsNaN(ms) || math.IsInf(ms, 0) {
				return fmt.Errorf("invalid conversation timing")
			}
		}
	}
	result, err := evidence.EvaluateTake(conversationSensors, evidence.EvaluateInput{Job: evidence.JobConverse, Conversation: &record})
	if err != nil {
		return err
	}
	for _, reading := range result.Readings {
		if !reading.Passed {
			return fmt.Errorf("conversation sensor rejected %s", reading.Metric)
		}
	}
	return nil
}

// TimedEvent is one observed session event with a precise UTC timestamp.
type TimedEvent struct {
	Type       session.EventType `json:"type"`
	At         time.Time         `json:"at"`
	EventID    string            `json:"event_id,omitempty"`
	Detail     string            `json:"detail,omitempty"`
	ResponseID string            `json:"response_id,omitempty"`
}

// TurnTrace is one caller turn and the assistant response that followed it.
type TurnTrace struct {
	TurnID              int       `json:"turn_id"`
	SpeechStartAt       time.Time `json:"speech_start_at,omitempty"`
	LastVoiceAt         time.Time `json:"last_voice_at,omitempty"`
	SpeechEndAt         time.Time `json:"speech_end_at,omitempty"`
	TranscriptFinalAt   time.Time `json:"transcript_final_at,omitempty"`
	ResponseStartedAt   time.Time `json:"response_started_at,omitempty"`
	ResponseFinishedAt  time.Time `json:"response_finished_at,omitempty"`
	ResponseLatencyMs   float64   `json:"response_latency_ms,omitempty"`
	ResponseStatus      string    `json:"response_status,omitempty"`
	Transcript          string    `json:"transcript,omitempty"`
	ResponseText        string    `json:"response_text,omitempty"`
	InterruptionAt      time.Time `json:"interruption_at,omitempty"`
	PlaybackStopAt      time.Time `json:"playback_stop_at,omitempty"`
	BargeInLatencyMs    float64   `json:"barge_in_latency_ms,omitempty"`
	Interrupted         bool      `json:"interrupted,omitempty"`
	ResponseID          string    `json:"response_id,omitempty"`
	PlaybackFramesAfter int       `json:"playback_frames_after_interruption"`
}

// ConversationTrace is the full retained timestamp timeline for one session.
type ConversationTrace struct {
	SessionID              string             `json:"session_id"`
	RouteID                string             `json:"route_id"`
	ProviderID             string             `json:"provider_id"`
	ModelID                string             `json:"model_id"`
	StartedAt              time.Time          `json:"started_at"`
	EndedAt                time.Time          `json:"ended_at,omitempty"`
	Events                 []TimedEvent       `json:"events"`
	Turns                  []TurnTrace        `json:"turns"`
	Record                 ConversationRecord `json:"record"`
	PlaybackFramesBefore   int                `json:"playback_frames_before_stop"`
	PlaybackFramesAfter    int                `json:"playback_frames_after_stop"`
	PlaybackStopped        bool               `json:"playback_stopped"`
	InterruptionExpectedAt time.Time          `json:"interruption_expected_at,omitempty"`
	InterruptionHandledAt  time.Time          `json:"interruption_handled_at,omitempty"`
	InterruptionLatencyMs  float64            `json:"interruption_latency_ms,omitempty"`
}

// TurnCollector observes the session event stream and records timestamps,
// turn-taking metrics and barge-in latency. It is safe for concurrent use.
type TurnCollector struct {
	mu    sync.Mutex
	trace ConversationTrace
	// active is the open caller turn (not yet rotated by a following turn).
	active *TurnTrace
	// currentResponseID / activeResponseTurnID identify the assistant
	// generation currently playing and the turn that owns it.
	currentResponseID    string
	activeResponseTurnID int
	// pendingInterruptionAt is the true caller speech onset that interrupted
	// the playing response; pendingTargetTurnID is the response's turn.
	pendingInterruptionAt time.Time
	pendingResponseID     string
	pendingTargetTurnID   int
	nextTurnID            int
}

func NewTurnCollector(sessionID, routeID, providerID, modelID string, startedAt time.Time) *TurnCollector {
	return &TurnCollector{trace: ConversationTrace{
		SessionID: sessionID, RouteID: routeID, ProviderID: providerID, ModelID: modelID,
		StartedAt: startedAt.UTC(), Turns: []TurnTrace{}, Events: []TimedEvent{},
	}}
}

// RecordVoice is retained for transports that cannot attach timestamps to
// their VAD events. The local chain and hosted adapter attach SpeechStartAt /
// LastVoiceAt directly to the VAD event so ordering is deterministic.
func (c *TurnCollector) RecordVoice(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil || at.IsZero() {
		return
	}
	if at.After(c.active.LastVoiceAt) && c.active.TranscriptFinalAt.IsZero() {
		c.active.LastVoiceAt = at.UTC()
	}
}

// RecordPlaybackStop notes when the transport stopped emitting assistant
// frames.
func (c *TurnCollector) RecordPlaybackStop(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.trace.PlaybackStopped = true
	if c.pendingTargetTurnID != 0 && !at.IsZero() {
		c.updateTurnLocked(c.pendingTargetTurnID, func(t *TurnTrace) {
			if t.PlaybackStopAt.IsZero() {
				t.PlaybackStopAt = at.UTC()
			}
		})
	}
}

func (c *TurnCollector) RecordMissedTurn() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.trace.Record.MissedTurns++
}

func (c *TurnCollector) nextTurn() *TurnTrace {
	c.nextTurnID++
	return &TurnTrace{TurnID: c.nextTurnID}
}

// finishActiveLocked stores the open turn in the trace and clears it.
func (c *TurnCollector) finishActiveLocked() {
	if c.active == nil {
		return
	}
	c.trace.Turns = append(c.trace.Turns, *c.active)
	c.active = nil
}

func (c *TurnCollector) updateTurnLocked(id int, fn func(*TurnTrace)) {
	if id == 0 {
		return
	}
	if c.active != nil && c.active.TurnID == id {
		fn(c.active)
		return
	}
	for i := range c.trace.Turns {
		if c.trace.Turns[i].TurnID == id {
			fn(&c.trace.Turns[i])
			return
		}
	}
}

func (c *TurnCollector) findTurnByResponseIDLocked(responseID string) int {
	if responseID == "" {
		return 0
	}
	if c.active != nil && c.active.ResponseID == responseID {
		return c.active.TurnID
	}
	for i := range c.trace.Turns {
		if c.trace.Turns[i].ResponseID == responseID {
			return c.trace.Turns[i].TurnID
		}
	}
	return 0
}

// Observe records one session event.
func (c *TurnCollector) Observe(evt session.SessionEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	at := evt.EmittedAt.UTC()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	te := TimedEvent{Type: evt.Type, At: at, EventID: evt.EventID}
	switch evt.Type {
	case session.EventVAD:
		if evt.VAD == nil {
			break
		}
		te.Detail = string(evt.VAD.State)
		switch evt.VAD.State {
		case session.VADSpeechStart:
			onset := evt.VAD.SpeechStartAt
			if onset.IsZero() {
				onset = at
			}
			// A caller speech onset during an in-flight response interrupts
			// that response's turn; the new utterance starts a new turn.
			if c.currentResponseID != "" {
				c.pendingInterruptionAt = onset.UTC()
				c.pendingResponseID = c.currentResponseID
				c.pendingTargetTurnID = c.activeResponseTurnID
				c.trace.InterruptionExpectedAt = onset.UTC()
			}
			if c.active == nil || !c.active.TranscriptFinalAt.IsZero() {
				// If the open turn is the one being interrupted, store it so
				// its later response_finished/barge event can update it.
				c.finishActiveLocked()
				c.active = c.nextTurn()
			}
			if c.active.SpeechStartAt.IsZero() {
				c.active.SpeechStartAt = onset.UTC()
			}
		case session.VADSpeechEnd:
			if c.active == nil {
				c.active = c.nextTurn()
			}
			c.active.SpeechEndAt = at
			if !evt.VAD.LastVoiceAt.IsZero() {
				c.active.LastVoiceAt = evt.VAD.LastVoiceAt.UTC()
			} else if c.active.LastVoiceAt.IsZero() || c.active.LastVoiceAt.After(at) {
				c.active.LastVoiceAt = at
			}
		}
	case session.EventTranscriptFinal:
		if c.active == nil || !c.active.TranscriptFinalAt.IsZero() {
			// Defensive: a transcript arriving without a rotated turn gets a
			// fresh turn only when no response is in flight.
			if c.active != nil && !c.active.TranscriptFinalAt.IsZero() && c.currentResponseID != "" {
				// A barge-in transcript for the new turn should attach to the
				// already-created post-onset active turn.
			} else {
				c.finishActiveLocked()
				c.active = c.nextTurn()
			}
		}
		c.active.TranscriptFinalAt = at
		if evt.TranscriptFinal != nil {
			c.active.Transcript = evt.TranscriptFinal.Text
			te.Detail = evt.TranscriptFinal.Text
		}
		if c.active.LastVoiceAt.IsZero() {
			c.active.LastVoiceAt = at
		}
	case session.EventAssistantDelta:
		if evt.AssistantDelta != nil {
			if c.active == nil {
				c.active = c.nextTurn()
			}
			c.active.ResponseText += evt.AssistantDelta.Text
			te.Detail = evt.AssistantDelta.Text
		}
	case session.EventAssistantFinal:
		if evt.AssistantFinal != nil {
			if c.active == nil {
				c.active = c.nextTurn()
			}
			c.active.ResponseText = evt.AssistantFinal.Text
		}
	case session.EventAudioResponseStarted:
		if c.active == nil {
			c.active = c.nextTurn()
		}
		responseID := ""
		if evt.AudioResponseStarted != nil {
			responseID = evt.AudioResponseStarted.ResponseID
			te.ResponseID = responseID
		}
		if c.active.ResponseStartedAt.IsZero() {
			c.active.ResponseStartedAt = at
			base := c.active.LastVoiceAt
			if base.IsZero() {
				base = c.active.SpeechEndAt
			}
			if base.IsZero() {
				base = c.active.TranscriptFinalAt
			}
			if !base.IsZero() {
				c.active.ResponseLatencyMs = msBetween(base, at)
				c.trace.Record.ResponseLatenciesMs = append(c.trace.Record.ResponseLatenciesMs, c.active.ResponseLatencyMs)
			}
		}
		c.active.ResponseID = responseID
		c.currentResponseID = responseID
		c.activeResponseTurnID = c.active.TurnID
	case session.EventAudioOutput:
		responseID := ""
		if evt.AudioOutput != nil {
			responseID = evt.AudioOutput.ResponseID
			te.ResponseID = responseID
		}
		if !c.pendingInterruptionAt.IsZero() && (responseID == "" || responseID == c.pendingResponseID) {
			c.trace.PlaybackFramesAfter++
			if c.pendingTargetTurnID != 0 {
				c.updateTurnLocked(c.pendingTargetTurnID, func(t *TurnTrace) {
					t.PlaybackFramesAfter++
				})
			}
		} else {
			c.trace.PlaybackFramesBefore++
		}
	case session.EventAudioResponseFinished:
		responseID := ""
		status := ""
		if evt.AudioResponseFinished != nil {
			responseID = evt.AudioResponseFinished.ResponseID
			status = evt.AudioResponseFinished.Status
			te.ResponseID = responseID
			te.Detail = status
		}
		targetID := c.findTurnByResponseIDLocked(responseID)
		if targetID == 0 {
			targetID = c.activeResponseTurnID
		}
		if targetID != 0 {
			c.updateTurnLocked(targetID, func(t *TurnTrace) {
				if t.ResponseID == "" {
					t.ResponseID = responseID
				}
				t.ResponseStatus = status
				t.ResponseFinishedAt = at
			})
		}
		if responseID == "" || responseID == c.currentResponseID {
			c.currentResponseID = ""
			c.activeResponseTurnID = 0
		}
	case session.EventBargeInCancel:
		detail := ""
		if evt.BargeInCancel != nil {
			detail = string(evt.BargeInCancel.Reason)
			te.Detail = detail
			te.ResponseID = evt.BargeInCancel.CanceledEventID
		}
		start := c.pendingInterruptionAt
		if start.IsZero() {
			start = at
		}
		latency := msBetween(start, at)
		c.trace.Record.BargeInLatenciesMs = append(c.trace.Record.BargeInLatenciesMs, latency)
		c.trace.Record.Interruptions++
		targetID := c.pendingTargetTurnID
		if targetID == 0 {
			targetID = c.activeResponseTurnID
		}
		if targetID != 0 {
			c.updateTurnLocked(targetID, func(t *TurnTrace) {
				t.Interrupted = true
				t.InterruptionAt = start.UTC()
				t.BargeInLatencyMs = latency
			})
		}
		c.trace.InterruptionHandledAt = at
		c.trace.InterruptionLatencyMs = latency
		c.currentResponseID = ""
		c.activeResponseTurnID = 0
		c.pendingInterruptionAt = time.Time{}
		c.pendingResponseID = ""
		c.pendingTargetTurnID = 0
	case session.EventProviderError:
		if evt.ProviderError != nil {
			te.Detail = evt.ProviderError.Message
		}
	case session.EventClosed:
		c.trace.EndedAt = at
		if evt.Closed != nil {
			te.Detail = evt.Closed.Reason
		}
		c.finishActiveLocked()
	}
	c.trace.Events = append(c.trace.Events, te)
}

// Snapshot returns a copy of the trace for evidence or JSON.
func (c *TurnCollector) Snapshot() ConversationTrace {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.trace
	out.Events = append([]TimedEvent(nil), c.trace.Events...)
	out.Turns = append([]TurnTrace(nil), c.trace.Turns...)
	if c.active != nil {
		out.Turns = append(out.Turns, *c.active)
	}
	out.Record.ResponseLatenciesMs = append([]float64(nil), c.trace.Record.ResponseLatenciesMs...)
	out.Record.BargeInLatenciesMs = append([]float64(nil), c.trace.Record.BargeInLatenciesMs...)
	if out.EndedAt.IsZero() && len(out.Events) > 0 {
		out.EndedAt = out.Events[len(out.Events)-1].At
	}
	// An interruption that was never cancelled within the grace window is an
	// ignored interruption.
	if !c.pendingInterruptionAt.IsZero() &&
		time.Since(c.pendingInterruptionAt) > time.Duration(ConversationBudgets().MaxBargeInMs*float64(time.Millisecond)) {
		out.Record.IgnoredInterruptions++
	}
	return out
}

// ConversationRecord returns the sensor-shaped turn-taking record.
func (c *TurnCollector) ConversationRecord() ConversationRecord {
	return c.Snapshot().Record
}

func msBetween(from, to time.Time) float64 {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return 0
	}
	return float64(to.Sub(from).Microseconds()) / 1000.0
}
