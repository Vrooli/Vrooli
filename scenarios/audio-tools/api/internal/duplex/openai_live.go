package duplex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"net/http"
	"strings"
	"sync"
	"time"

	"audio-tools/internal/modelcatalog"
	"audio-tools/internal/session"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	openAILiveURL     = "wss://api.openai.com/v1/live/sessions"
	maxLiveMessage    = 4 << 20
	maxLiveAudioFrame = 1 << 20
	livePingInterval  = 15 * time.Second
	liveCloseDrain    = 3 * time.Second
	liveBillGuard     = time.Second
	liveCloseReserve  = liveCloseDrain + liveBillGuard
)

var (
	ErrLiveFixtureActive    = errors.New("duplex: a GPT-Live output fixture is already active")
	ErrTextInputUnsupported = errors.New("duplex: GPT-Live client delegation does not document user text input")
	ErrUnsupportedLiveModel = errors.New("duplex: selected model has no sourced OpenAI GPT-Live pricing")
	ErrLiveBudgetTooSmall   = errors.New("duplex: GPT-Live budget cannot fund an input window and graceful close")
	ErrLiveSpendCutoff      = errors.New("duplex: GPT-Live session reached its reserved elapsed-time limit")
	liveCatalogOnce         sync.Once
	liveCatalog             *modelcatalog.Catalog
)

var ErrLiveInputDropped = errors.New("duplex: input arrived during the Live output interruption fixture and was dropped")

// KeyResolver is the sole credential boundary. Implementations should resolve
// the provider's key from the approved credential store.
type KeyResolver interface {
	ResolveOpenAIKey(context.Context) (string, error)
}

// OpenAILiveProvider speaks the documented primary Live WebSocket protocol.
// It contains no environment or credential-store access of its own.
type OpenAILiveProvider struct {
	Keys   KeyResolver
	URL    string // injectable only for deterministic contract tests
	Dialer *websocket.Dialer
}

func (p *OpenAILiveProvider) Open(ctx context.Context, req Request, sink Sink) (Connection, error) {
	if ctx == nil || sink == nil || p == nil || p.Keys == nil {
		return nil, errors.New("duplex: invalid OpenAI Live provider configuration")
	}
	model := strings.TrimSpace(req.Model)
	window, err := liveInputWindow(model, req.BudgetMicros)
	if err != nil {
		return nil, err
	}
	key, err := p.Keys.ResolveOpenAIKey(ctx)
	if err != nil {
		return nil, errors.New("duplex: OpenAI credential resolution failed")
	}
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("duplex: OpenAI credential is empty")
	}
	url := p.URL
	if url == "" {
		url = openAILiveURL
	}
	d := p.Dialer
	if d == nil {
		d = websocket.DefaultDialer
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+key)
	// Start counting before the upgrade. Provider startup consumes the same
	// funded window as speech; it never resets the close time.
	cutoff := time.Now().Add(window)
	inputCtx, stopInput := context.WithDeadlineCause(ctx, cutoff, ErrLiveSpendCutoff)
	c, _, err := d.DialContext(inputCtx, url, h)
	if err != nil {
		cause := context.Cause(inputCtx)
		stopInput()
		if cause != nil {
			return nil, cause
		}
		return nil, errors.New("duplex: OpenAI Live WebSocket connection failed")
	}
	c.SetReadLimit(maxLiveMessage)
	conn := &openAILiveConn{ws: c, sink: sink, model: model, inputDeadline: cutoff,
		closeDeadline: cutoff.Add(liveCloseDrain), done: make(chan struct{}), closeSignal: make(chan struct{}), closeComplete: make(chan struct{})}
	if err := startOpenAILiveSession(inputCtx, conn, req.Voice); err != nil {
		cause := context.Cause(inputCtx)
		stopInput()
		if cause != nil {
			return nil, cause
		}
		return nil, err
	}
	// Transport shutdown must not wait for an application callback or an
	// operation lock if the graceful drain cannot finish.
	hardClose := time.AfterFunc(time.Until(conn.closeDeadline), func() { _ = c.Close() })
	go func() {
		defer stopInput()
		defer hardClose.Stop()
		conn.readLoop(inputCtx, livePingInterval)
	}()
	return conn, nil
}

// startOpenAILiveSession owns the ordered start command and startup handshake.
// It must consume pre-session events in provider order before the read loop
// starts, and close the socket on every unsuccessful handshake.
func startOpenAILiveSession(ctx context.Context, conn *openAILiveConn, voice string) error {
	config := map[string]any{"type": "session.start", "event_id": uuid.NewString(), "session": map[string]any{
		"model": conn.model, "audio": map[string]any{"format": map[string]any{"type": "audio/pcm", "rate": 24000}, "output": map[string]any{"voice": defaultVoice(voice)}},
		"delegation": map[string]any{"type": "client"},
	}}
	if err := conn.write(ctx, config); err != nil {
		_ = conn.ws.Close()
		return errors.New("duplex: OpenAI Live start command failed")
	}
	deadline := time.Now().Add(15 * time.Second)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	_ = conn.ws.SetReadDeadline(deadline)
	stopCloseOnCancel := context.AfterFunc(ctx, func() { _ = conn.ws.Close() })
	defer stopCloseOnCancel()
	for {
		var ev liveEvent
		if err := conn.read(&ev); err != nil {
			_ = conn.ws.Close()
			return errors.New("duplex: OpenAI Live startup handshake failed")
		}
		if ev.Type == "session.started" {
			break
		}
		if ev.Type == "error" {
			_ = conn.ws.Close()
			return errors.New("duplex: OpenAI Live rejected session start")
		}
	}
	return nil
}

func defaultVoice(s string) string {
	if s == "" {
		return "marin"
	}
	return s
}

type liveEvent struct {
	Delegation struct {
		ID     string `json:"id"`
		Target string `json:"target"`
		Type   string `json:"type"`
	} `json:"delegation"`
	Type          string `json:"type"`
	EventID       string `json:"event_id"`
	ClientEventID string `json:"client_event_id"`
	Reason        string `json:"reason"`
	Delta         string `json:"delta"`
	Text          string `json:"text"`
	Audio         string `json:"audio"`
	Response      struct {
		ID string `json:"id"`
	} `json:"response"`
	Session struct {
		ID string `json:"id"`
	} `json:"session"`
	Usage *struct {
		Seconds *uint64 `json:"seconds"`
	} `json:"usage"`
}

type openAILiveConn struct {
	delegationIDs      map[string]struct{}
	delegationRejected bool
	ws                 *websocket.Conn
	sink               Sink
	model              string
	inputDeadline      time.Time
	closeDeadline      time.Time
	writeMu            sync.Mutex
	opMu               sync.RWMutex
	outputMu           sync.RWMutex
	mu                 sync.Mutex
	closing            bool
	terminal           bool
	playbackFenced     bool
	fixtureActive      bool
	fixtureEpoch       uint64
	fixtureID          string
	fixtureWaiters     map[string]chan struct{}
	outputEventID      string
	closeErr           error
	finalUsage         ProviderUsage
	confirmed          bool
	done               chan struct{}
	closeSignal        chan struct{}
	closeComplete      chan struct{}
}

// The provider's active window and the caller's deadline both constrain a
// send already in progress when admission expires.
func (c *openAILiveConn) inputContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.inputDeadline.IsZero() {
		return ctx, func() {}
	}
	return context.WithDeadlineCause(ctx, c.inputDeadline, ErrLiveSpendCutoff)
}

func (c *openAILiveConn) write(ctx context.Context, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > maxLiveMessage {
		return errors.New("duplex: Live command too large")
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	_ = c.ws.SetWriteDeadline(deadline)
	return c.ws.WriteMessage(websocket.TextMessage, data)
}

func (c *openAILiveConn) read(out *liveEvent) error {
	_, data, err := c.ws.ReadMessage()
	if err != nil {
		return err
	}
	if len(data) > maxLiveMessage {
		return errors.New("duplex: Live message too large")
	}
	return json.Unmarshal(data, out)
}

func (c *openAILiveConn) readLoop(ctx context.Context, pingInterval time.Duration) {
	defer close(c.done)
	// Canceling a caller stops input immediately. Keep the provider reader
	// alive through Close's bounded drain so it can confirm final usage.
	stopCloseOnCancel := context.AfterFunc(ctx, func() {
		if errors.Is(context.Cause(ctx), ErrLiveSpendCutoff) {
			c.sink.Emit(Event{Err: ErrLiveSpendCutoff})
		}
		_ = c.Close()
	})
	defer stopCloseOnCancel()
	// Application events can be silent while a user listens or pauses. Only a
	// peer that stops answering WebSocket pings should lose its read deadline.
	refreshDeadline := func() error { return c.ws.SetReadDeadline(time.Now().Add(3 * pingInterval)) }
	_ = refreshDeadline()
	c.ws.SetPongHandler(func(string) error { return refreshDeadline() })
	go c.pingPeer(ctx, pingInterval)
	for {
		var ev liveEvent
		if err := c.read(&ev); err != nil {
			if ctx.Err() != nil {
				return
			}
			c.sink.Emit(Event{Err: errors.New("OpenAI Live disconnected before confirmed close")})
			return
		}
		if ev.Type == "session.closed" {
			c.mu.Lock()
			requested := c.closing
			c.terminal = true
			c.fixtureActive = false
			c.fixtureID = ""
			c.fixtureWaiters = nil
			if ev.Usage != nil && ev.Usage.Seconds != nil && strings.TrimSpace(ev.Session.ID) != "" {
				seconds := *ev.Usage.Seconds
				if cost, ok := liveWebSocketCostMicros(c.model, seconds); ok {
					c.confirmed = true
					c.finalUsage = ProviderUsage{
						ProviderReceiptID: strings.TrimSpace(ev.Session.ID),
						Model:             c.model,
						Provider:          openAILiveProviderID,
						ActiveSeconds:     seconds,
						CostMicros:        cost,
					}
				}
			}
			c.mu.Unlock()
			close(c.closeSignal)
			_ = c.ws.Close()
			if !requested {
				c.sink.Emit(Event{Err: fmt.Errorf("GPT-Live session ended remotely (%s)", safeReason(ev.Reason))})
			}
			return
		}
		if ctx.Err() == nil {
			c.mapEvent(ev)
		}
	}
}

func (c *openAILiveConn) pingPeer(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.done:
			return
		case <-ticker.C:
			if err := c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(interval)); err != nil {
				_ = c.ws.Close()
				return
			}
		}
	}
}

func safeReason(reason string) string {
	switch reason {
	case "close_requested", "expired", "content", "remote_hangup", "connection_lost":
		return reason
	default:
		return "unknown reason"
	}
}

func (c *openAILiveConn) mapEvent(e liveEvent) {
	id := e.EventID
	if e.Type == "session.output_audio.fixture.played" {
		c.mu.Lock()
		clientID := e.ClientEventID
		if clientID == "" {
			clientID = c.fixtureID
		}
		if clientID != "" && clientID == c.fixtureID {
			c.fixtureActive = false
			c.fixtureID = ""
		}
		if waiter := c.fixtureWaiters[clientID]; waiter != nil {
			delete(c.fixtureWaiters, clientID)
			close(waiter)
		}
		c.mu.Unlock()
		return
	}
	// Serialize output delivery with Cancel's interruption boundary. Checking
	// fixtureActive and then unlocking before Emit allowed a delta to pass the
	// check, lose the race to Cancel, and arrive at the client after the
	// interruption had started. Cancel holds outputMu exclusively only while
	// changing interruption state; holding a read lock through the check and
	// delivery makes each delta wholly precede or follow that boundary without
	// preventing the read loop from receiving the fixture acknowledgment.
	isAssistantOutput := e.Type == "session.output_transcript.delta" || e.Type == "session.output_audio.delta"
	if isAssistantOutput {
		c.outputMu.RLock()
		defer c.outputMu.RUnlock()
		c.mu.Lock()
		interrupted := c.playbackFenced || c.fixtureActive || c.delegationRejected
		c.mu.Unlock()
		if interrupted {
			return
		}
	}
	switch e.Type {
	case "session.delegation.created":
		c.refuseDelegation(e)
	case "response.event", "decision.event":
		// Client delegation never authorizes provider-managed backends.
		c.rejectDelegation("OpenAI Live offered an unsupported backend")
	case "session.output_audio.delta":
		b, err := base64.StdEncoding.DecodeString(e.Delta)
		if err != nil {
			c.sink.Emit(Event{Err: errors.New("invalid audio payload from OpenAI Live")})
			return
		}
		if len(b) > 0 {
			id = c.recordAssistantOutput(id)
		}
		c.sink.Emit(Event{Value: session.SessionEvent{EventID: id, Type: session.EventAudioOutput, AudioOutput: &session.AudioFrame{Bytes: b, Format: "pcm_s16le", SampleRate: 24000}}})
	case "session.output_transcript.delta":
		if e.Delta != "" {
			id = c.recordAssistantOutput(id)
		}
		c.sink.Emit(Event{Value: session.SessionEvent{EventID: id, Type: session.EventAssistantDelta, AssistantDelta: &session.AssistantDelta{Text: e.Delta}}})
	case "session.input_transcript.delta":
		c.sink.Emit(Event{Value: session.SessionEvent{EventID: id, Type: session.EventTranscriptDelta, TranscriptDelta: &session.TranscriptDelta{Text: e.Delta}}})
	case "error":
		c.sink.Emit(Event{Err: errors.New("OpenAI Live returned an error")})
	}
}

// Called within the output gate that serializes delivery with interruption.
func (c *openAILiveConn) recordAssistantOutput(id string) string {
	if id == "" {
		id = uuid.NewString()
	}
	c.mu.Lock()
	c.outputEventID = id
	c.mu.Unlock()
	return id
}

const (
	handoffUnavailable = "duplex_handoff_unavailable"
	maxLiveDelegations = 64
)

// Only the first unsupported offer can end the session. Supplier retries
// must not generate duplicate terminal notices while close drains.
func (c *openAILiveConn) rejectDelegation(message string) {
	c.mu.Lock()
	if c.closing || c.terminal || c.delegationRejected {
		c.mu.Unlock()
		return
	}
	c.delegationRejected = true
	c.mu.Unlock()
	c.sink.Emit(Event{Err: errors.New(message)})
}

func (c *openAILiveConn) refuseDelegation(e liveEvent) {
	offer := e.Delegation
	if offer.Target != "client" || offer.Type != "delegation" || !validDelegationID(offer.ID) {
		c.rejectDelegation("OpenAI Live offered an unsupported delegation")
		return
	}
	// Share the interruption boundary with assistant output. Mark even an
	// interrupted offer as seen so a replay can't resurrect a dismissed task.
	c.outputMu.RLock()
	defer c.outputMu.RUnlock()
	c.mu.Lock()
	if c.terminal || c.closing || c.playbackFenced || c.delegationRejected {
		c.mu.Unlock()
		return
	}
	if _, seen := c.delegationIDs[offer.ID]; seen {
		c.mu.Unlock()
		return
	}
	if len(c.delegationIDs) == maxLiveDelegations {
		c.mu.Unlock()
		c.rejectDelegation("OpenAI Live delegation limit reached")
		return
	}
	if c.delegationIDs == nil {
		c.delegationIDs = make(map[string]struct{})
	}
	c.delegationIDs[offer.ID] = struct{}{}
	interrupted := c.fixtureActive
	c.mu.Unlock()
	if !interrupted {
		// No task text or tool arguments are in a documented offer. The
		// application creates the only displayed notice and sends no result.
		c.sink.Emit(Event{Value: session.SessionEvent{
			Type: session.EventTool, Tool: &session.ToolEvent{Name: handoffUnavailable, PayloadJSON: "{}"},
		}})
	}
}

func validDelegationID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, char := range id {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
			char >= '0' && char <= '9' || char == '_' || char == '-') {
			return false
		}
	}
	return true
}

func (c *openAILiveConn) SendAudio(ctx context.Context, f session.AudioFrame) error {
	if ctx == nil {
		return ErrNilContext
	}
	ctx, cancel := c.inputContext(ctx)
	defer cancel()
	if len(f.Bytes) == 0 || len(f.Bytes) > maxLiveAudioFrame || len(f.Bytes)%2 != 0 || f.Format != "pcm_s16le" || f.SampleRate != 24000 {
		return errors.New("duplex: expected bounded mono PCM16LE 24kHz audio frame")
	}
	c.mu.Lock()
	epoch, active := c.fixtureEpoch, c.fixtureActive
	c.mu.Unlock()
	c.opMu.RLock()
	defer c.opMu.RUnlock()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	dropped := active || epoch != c.fixtureEpoch || c.fixtureActive
	terminal := c.terminal || c.closing || c.playbackFenced || c.delegationRejected
	c.mu.Unlock()
	if dropped {
		return ErrLiveInputDropped
	}
	if terminal {
		return ErrClosed
	}
	err := c.write(ctx, map[string]any{"type": "session.input_audio.append", "event_id": uuid.NewString(), "audio": base64.StdEncoding.EncodeToString(f.Bytes)})
	if err != nil && !c.inputDeadline.IsZero() && !time.Now().Before(c.inputDeadline) {
		return ErrLiveSpendCutoff
	}
	return err
}

func (c *openAILiveConn) SendText(ctx context.Context, text string) error {
	if ctx == nil {
		return ErrNilContext
	}
	ctx, cancel := c.inputContext(ctx)
	defer cancel()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	return ErrTextInputUnsupported
}

func (c *openAILiveConn) Cancel(ctx context.Context, _ session.BargeInReason, _ string) error {
	_, err := c.cancelOutput(ctx, false)
	return err
}

func (c *openAILiveConn) fenceLegacyPlayback() string {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.outputMu.Lock()
	defer c.outputMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.playbackFenced = true
	eventID := c.outputEventID
	c.outputEventID = ""
	return eventID
}

func (c *openAILiveConn) cancelOutput(ctx context.Context, requireOutput bool) (string, error) {
	if ctx == nil {
		return "", ErrNilContext
	}
	ctx, cancel := c.inputContext(ctx)
	defer cancel()
	if err := context.Cause(ctx); err != nil {
		return "", err
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.outputMu.Lock()
	c.mu.Lock()
	if c.closing || c.terminal || c.delegationRejected {
		c.mu.Unlock()
		c.outputMu.Unlock()
		return "", ErrClosed
	}
	if c.fixtureActive {
		c.mu.Unlock()
		c.outputMu.Unlock()
		return "", ErrLiveFixtureActive
	}
	outputID := c.outputEventID
	if outputID == "" && requireOutput {
		c.mu.Unlock()
		c.outputMu.Unlock()
		return "", nil
	}
	c.outputEventID = ""
	c.fixtureEpoch++
	c.fixtureActive = true
	if c.fixtureWaiters == nil {
		c.fixtureWaiters = make(map[string]chan struct{})
	}
	eventID := uuid.NewString()
	c.fixtureID = eventID
	played := make(chan struct{})
	c.fixtureWaiters[eventID] = played
	c.mu.Unlock()
	// Do not hold outputMu during the provider acknowledgment wait: the
	// read loop must remain free to process session.output_audio.fixture.played.
	c.outputMu.Unlock()
	// 10 ms raw mono PCM16LE at 24 kHz. The documented fixture operation
	// interrupts current model speech and mutes input until fixture.played.
	const silenceSamples = 240
	if err := c.write(ctx, map[string]any{"type": "session.output_audio.fixture.play", "event_id": eventID, "audio": base64.StdEncoding.EncodeToString(make([]byte, silenceSamples*2))}); err != nil {
		c.mu.Lock()
		delete(c.fixtureWaiters, eventID)
		if c.fixtureID == eventID {
			c.fixtureActive = false
			c.fixtureID = ""
		}
		c.mu.Unlock()
		return "", err
	}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case <-played:
		return outputID, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.fixtureWaiters, eventID)
		c.mu.Unlock()
		return "", context.Cause(ctx)
	case <-c.closeSignal:
		c.mu.Lock()
		delete(c.fixtureWaiters, eventID)
		c.mu.Unlock()
		return "", ErrClosed
	case <-timer.C:
		c.mu.Lock()
		delete(c.fixtureWaiters, eventID)
		c.mu.Unlock()
		return "", errors.New("duplex: Live interruption fixture was not acknowledged")
	case <-c.done:
		c.mu.Lock()
		delete(c.fixtureWaiters, eventID)
		c.mu.Unlock()
		return "", ErrClosed
	}
}

func (c *openAILiveConn) Close() error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		<-c.closeComplete
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.closeErr
	}
	c.closing = true
	terminal := c.terminal
	c.mu.Unlock()
	defer close(c.closeComplete)
	if terminal {
		<-c.done
		var err error
		if _, confirmed := c.FinalProviderUsage(); !confirmed {
			err = errors.New("duplex: Live session closed without final usage")
		}
		c.mu.Lock()
		c.closeErr = err
		c.mu.Unlock()
		return err
	}
	deadline := time.Now().Add(liveCloseDrain)
	if !c.closeDeadline.IsZero() && c.closeDeadline.Before(deadline) {
		deadline = c.closeDeadline
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	err := c.write(ctx, map[string]any{"type": "session.close", "event_id": uuid.NewString()})
	if err == nil {
		select {
		case <-c.done:
			if _, confirmed := c.FinalProviderUsage(); !confirmed {
				err = errors.New("duplex: Live session closed without final usage")
			}
		case <-ctx.Done():
			err = fmt.Errorf("duplex: Live close was not confirmed")
		}
	}
	if err != nil {
		_ = c.ws.Close()
		<-c.done
		// The timeout and a terminal event already read from the socket
		// can race. Let a confirmed receipt take precedence after join.
		if _, confirmed := c.FinalProviderUsage(); confirmed {
			err = nil
		}
	}
	c.mu.Lock()
	c.closeErr = err
	c.mu.Unlock()
	return err
}

func (c *openAILiveConn) FinalProviderUsage() (ProviderUsage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.finalUsage, c.confirmed
}

func (p *OpenAILiveProvider) validateSessionBudget(req Request) error {
	_, err := liveInputWindow(strings.TrimSpace(req.Model), req.BudgetMicros)
	return err
}

// Convert the hold to whole supplier seconds without rounding it up. Leave
// a second of estimation headroom as well as the full shutdown drain.
func liveInputWindow(modelID string, budget uint64) (time.Duration, error) {
	rate, ok := liveActiveRate(modelID)
	if !ok {
		return 0, ErrUnsupportedLiveModel
	}
	wholeSeconds := uint64(math.MaxInt64 / int64(time.Second))
	if high, low := bits.Mul64(budget, 60); high < rate {
		affordable, _ := bits.Div64(high, low, rate)
		wholeSeconds = min(wholeSeconds, affordable)
	}
	available := time.Duration(wholeSeconds)*time.Second - liveCloseReserve
	if available <= 0 {
		return 0, ErrLiveBudgetTooSmall
	}
	return available, nil
}

// MinimumOpenAILiveBudgetMicros includes the shutdown allowance and at least
// one whole second of input at the catalog's active rate.
func MinimumOpenAILiveBudgetMicros(modelID string) (uint64, bool) {
	rate, ok := liveActiveRate(modelID)
	if !ok {
		return 0, false
	}
	seconds := uint64(liveCloseReserve/time.Second) + 1
	high, low := bits.Mul64(rate, seconds)
	minimum, remainder := bits.Div64(high, low, 60)
	if remainder != 0 {
		minimum++
	}
	return minimum, true
}

// Primary WebSocket time is billed at the active rate. Standby rates apply to
// separately configured WebRTC sessions. Round fractional micros up once.
func liveWebSocketCostMicros(modelID string, seconds uint64) (uint64, bool) {
	activeRate, ok := liveActiveRate(modelID)
	if !ok {
		return 0, false
	}
	max := ^uint64(0)
	if activeRate > 0 && seconds > (max-59)/activeRate {
		return max, true
	}
	return (seconds*activeRate + 59) / 60, true
}

func liveActiveRate(modelID string) (uint64, bool) {
	liveCatalogOnce.Do(func() { liveCatalog = modelcatalog.Default() })
	model, ok := liveCatalog.ByID(modelID)
	if !ok || !validLiveModelRecord(model) || *model.Pricing.ActiveMicrosPerMinute == 0 {
		return 0, false
	}
	return uint64(*model.Pricing.ActiveMicrosPerMinute), true
}

func validLiveModelRecord(model modelcatalog.Model) bool {
	if model.Capability != modelcatalog.CapabilityDuplex || model.Pricing == nil || model.Pricing.Currency != "USD" || model.Pricing.Unit != "minute" || model.Pricing.ActiveMicrosPerMinute == nil || model.Pricing.StandbyMicrosPerMinute == nil || model.Pricing.BillingIncrementSeconds != 1 || strings.TrimSpace(model.Pricing.SourceURL) == "" {
		return false
	}
	if *model.Pricing.ActiveMicrosPerMinute < 0 || *model.Pricing.StandbyMicrosPerMinute < 0 {
		return false
	}
	owned := false
	for _, providerID := range model.ProviderIDs {
		if providerID == "openai-gpt-live" {
			owned = true
			break
		}
	}
	return owned
}
