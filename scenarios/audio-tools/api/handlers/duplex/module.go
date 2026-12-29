// Package duplex mounts the full-duplex conversation transport: a readiness
// route describing the local chain and hosted ceiling routes, and the
// authenticated WebSocket session route with server-side resume for dropped
// client connections.
package duplex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"

	intduplex "audio-tools/internal/duplex"
	"audio-tools/internal/evidence"
	"audio-tools/internal/httporigin"
	"audio-tools/internal/logx"
	"audio-tools/internal/modulekit"
	"audio-tools/internal/session"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
)

const (
	maxClientMessage = 2 << 20
	maxOpenMessage   = 16 << 10
	defaultResumeTTL = 30 * time.Second
)

type Deps struct {
	Coordinator *intduplex.Coordinator
	Logger      logx.Logger
	Clock       schedule.Clock
	ResumeGrace time.Duration
}

type module struct {
	deps        Deps
	mu          sync.Mutex
	attachments map[string]int
}

func Module(d Deps) modulekit.Module {
	if d.Logger == nil {
		panic("duplex.Module requires Logger")
	}
	if d.Clock == nil {
		panic("duplex.Module requires Clock")
	}
	if d.ResumeGrace <= 0 {
		d.ResumeGrace = defaultResumeTTL
	}
	m := &module{deps: d, attachments: make(map[string]int)}
	return modulekit.Module{
		Name: "duplex",
		Mount: func(r *mux.Router) {
			if m.deps.Coordinator == nil {
				return
			}
			r.HandleFunc("/api/v1/duplex/readiness", m.handleReadiness).Methods(http.MethodGet)
			r.HandleFunc("/api/v1/duplex/sessions", m.handleSessions).Methods(http.MethodGet)
		},
		Endpoints: Endpoints,
	}
}

var Endpoints = []modulekit.EndpointDescriptor{
	{
		ID: "duplex.readiness", Path: "/api/v1/duplex/readiness", Method: http.MethodGet,
		Summary: "Describe mounted local and hosted full-duplex conversation routes and latency budgets", Category: "conversation",
		RESTException: &modulekit.RESTException{
			Reason: modulekit.RESTReasonThirdPartyShape,
			Note:   "Browser Conversation readiness reads these JSON fields directly.",
			ProtoPayloads: &modulekit.RESTProtoPayloads{
				Request:  modulekit.RESTPayload{Transport: "none", Conformance: "none"},
				Response: modulekit.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    modulekit.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
	{
		ID: "duplex.sessions", Path: "/api/v1/duplex/sessions", Method: http.MethodGet,
		Summary: "Full-duplex conversation WebSocket: open/resume a session, stream PCM16 audio, receive session events", Category: "conversation",
		RESTException: &modulekit.RESTException{
			Reason: modulekit.RESTReasonStreamUpgrade,
			Note:   "Bidirectional audio and session events use the WebSocket upgrade after the first JSON open message.",
			ProtoPayloads: &modulekit.RESTProtoPayloads{
				Request:  modulekit.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Response: modulekit.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    modulekit.RESTPayload{Transport: "json", Conformance: "external_shape"},
			},
		},
	},
}

func (m *module) handleReadiness(w http.ResponseWriter, req *http.Request) {
	principal, ok := identity.PrincipalFromContext(req.Context())
	if !ok || !principal.Verified || principal.Kind != identity.ActorHuman ||
		principal.Source != identity.SourceConsumerAccessToken || strings.TrimSpace(principal.Subject) == "" {
		http.Error(w, "verified human identity required", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if m.deps.Coordinator == nil {
		http.Error(w, "duplex service unavailable", http.StatusServiceUnavailable)
		return
	}
	routes := m.deps.Coordinator.Routes()
	var providerID, modelID string
	budget := evidence.DefaultSensors().Jobs[string(evidence.JobConverse)]
	var minBudget, maxBudget uint64
	for _, route := range routes {
		if route.Default {
			providerID, modelID = route.ProviderID, route.ModelID
		}
		// Keep the top-level descriptor for legacy hosted-only clients.
		if route.Kind == intduplex.RouteHosted && route.Configured {
			providerID, modelID = route.ProviderID, route.ModelID
			minBudget, maxBudget = route.MinBudgetMicros, route.MaxBudgetMicros
			break
		}
	}
	response := map[string]any{
		"provider_id":       providerID,
		"model":             modelID,
		"min_budget_micros": minBudget,
		"max_budget_micros": maxBudget,
		"routes":            routes,
		"default_route":     defaultRouteID(routes),
		"hosted_admission":  m.deps.Coordinator.HostedAdmissionConfigured(),
		"budgets":           map[string]float64{"max_response_ms": budget.MaxResponseMs, "max_barge_in_ms": budget.MaxBargeInMs},
		"transport":         "websocket",
		"socket_url":        "/api/v1/duplex/sessions",
	}
	_ = json.NewEncoder(w).Encode(response)
}

func defaultRouteID(routes []intduplex.Route) string {
	for _, route := range routes {
		if route.Default {
			return route.ID
		}
	}
	return ""
}

type openMessage struct {
	PlaybackRate   int32  `json:"playback_sample_rate,omitempty"`
	Type           string `json:"type"`
	SessionID      string `json:"session_id,omitempty"`
	FromEventID    string `json:"from_event_id,omitempty"`
	RouteID        string `json:"route_id,omitempty"`
	ProviderID     string `json:"provider_id,omitempty"`
	Model          string `json:"model,omitempty"`
	Voice          string `json:"voice,omitempty"`
	Language       string `json:"language,omitempty"`
	Instructions   string `json:"instructions,omitempty"`
	RemoteAllowed  bool   `json:"remote_allowed,omitempty"`
	Consent        bool   `json:"consent,omitempty"`
	ConsentReceipt string `json:"consent_receipt,omitempty"`
	BudgetMicros   uint64 `json:"budget_micros,omitempty"`
}

type clientMessage struct {
	Type        string `json:"type"`
	AudioBase64 string `json:"audio_base64,omitempty"`
	Format      string `json:"format,omitempty"`
	SampleRate  int32  `json:"sample_rate,omitempty"`
	Sequence    uint64 `json:"sequence,omitempty"`
	Text        string `json:"text,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

func (m *module) handleSessions(w http.ResponseWriter, req *http.Request) {
	if m.deps.Coordinator == nil {
		http.Error(w, "duplex service unavailable", http.StatusServiceUnavailable)
		return
	}
	conn, err := upgradeWebSocket(w, req)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(maxClientMessage)

	kind, payload, err := conn.ReadMessage()
	if err != nil || kind != websocket.TextMessage || len(payload) > maxOpenMessage {
		writeError(conn, "first message must be an open request")
		return
	}
	var open openMessage
	if json.Unmarshal(payload, &open) != nil || open.Type != "open" {
		writeError(conn, "first message must be an open request")
		return
	}
	if open.PlaybackRate != 0 && open.PlaybackRate != 24000 {
		writeError(conn, "unsupported playback sample rate")
		return
	}
	baseCtx := req.Context()
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	var handle *intduplex.Handle
	resumed := false
	if strings.TrimSpace(open.SessionID) != "" {
		existing, ok := m.deps.Coordinator.Resume(open.SessionID)
		if !ok {
			writeError(conn, "session not found or expired")
			return
		}
		handle = existing
		resumed = true
		if handle.Route().Kind == intduplex.RouteHosted {
			authed, err := verifiedHumanContext(baseCtx, req)
			if err != nil {
				writeError(conn, "verified human identity required for hosted resume")
				return
			}
			baseCtx = authed
		}
		if !handle.CanResume(baseCtx) {
			writeError(conn, "session not found or expired")
			return
		}
	} else {
		request := intduplex.Request{
			RouteID: open.RouteID, ProviderID: open.ProviderID, Model: open.Model,
			Voice: open.Voice, Language: open.Language, Instructions: open.Instructions,
			RemoteAllowed: open.RemoteAllowed, Consent: open.Consent,
			ConsentReceipt: open.ConsentReceipt, BudgetMicros: open.BudgetMicros,
		}
		route, err := m.deps.Coordinator.RouteFor(request)
		if err != nil {
			writeError(conn, "unknown conversation route")
			return
		}
		openCtx := baseCtx
		if route.Kind == intduplex.RouteHosted {
			authed, err := verifiedHumanContext(baseCtx, req)
			if err != nil {
				writeError(conn, "verified human identity and bearer required for hosted route")
				return
			}
			openCtx = authed
		}
		opened, err := m.deps.Coordinator.Open(openCtx, request)
		if err != nil {
			writeError(conn, "session admission or startup failed: "+safeError(err))
			return
		}
		handle = opened
	}

	m.attach(handle.ID())
	defer m.detachAfter(handle)
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	ready := map[string]any{
		"type": "ready", "session_id": handle.ID(), "route_id": handle.Route().ID,
		"provider_id": handle.Route().ProviderID, "model": handle.Route().ModelID, "resumed": resumed,
	}
	if err := conn.WriteJSON(ready); err != nil {
		return
	}
	ctx, cancel := context.WithCancel(baseCtx)
	defer cancel()
	var events <-chan session.SessionEvent
	if resumed && strings.TrimSpace(open.FromEventID) != "" {
		_, ch, err := handle.SubscribeFrom(ctx, 64, open.FromEventID)
		if err != nil {
			writeError(conn, "invalid resume cursor")
			return
		}
		events = ch
	} else {
		_, ch, err := handle.Subscribe(ctx, 64)
		if err != nil {
			writeError(conn, "unable to subscribe to session")
			return
		}
		events = ch
	}
	writeDone := make(chan struct{})
	go func() {
		defer close(writeDone)
		defer conn.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case evt, ok := <-events:
				if !ok {
					return
				}
				// Normalize a copy for browser playback. The retained event and
				// internal trace keep the provider's native format.
				if audio := evt.AudioOutput; open.PlaybackRate == 24000 && audio != nil && audio.Format == "pcm16" {
					out := *audio
					if out.SampleRate != 24000 {
						out.Bytes = intduplex.ResamplePCM16Mono(out.Bytes, int(out.SampleRate), 24000)
						out.SampleRate = 24000
					}
					out.Format = "pcm_s16le"
					evt.AudioOutput = &out
				}
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				err := conn.WriteJSON(evt)
				if err != nil {
					return
				}
				if evt.Type == session.EventClosed {
					return
				}
			}
		}
	}()
	m.readClient(ctx, conn, handle)
	cancel()
	<-writeDone
	// The read pump ended because the client dropped. The deferred detach
	// keeps the server-side session alive for ResumeGrace so a reconnect with
	// session_id can replay missed events; an unreconnected session closes.
}

func (m *module) attach(sessionID string) {
	m.mu.Lock()
	m.attachments[sessionID]++
	m.mu.Unlock()
}

func (m *module) detachAfter(handle *intduplex.Handle) {
	m.mu.Lock()
	id := handle.ID()
	m.attachments[id]--
	remaining := m.attachments[id]
	if remaining <= 0 {
		delete(m.attachments, id)
	}
	m.mu.Unlock()
	if remaining > 0 {
		return
	}
	time.AfterFunc(m.deps.ResumeGrace, func() {
		m.mu.Lock()
		still := m.attachments[id]
		m.mu.Unlock()
		if still > 0 {
			return
		}
		if h, ok := m.deps.Coordinator.Resume(id); ok {
			_ = h.Close("client-disconnected-timeout")
		}
	})
}

func (m *module) readClient(ctx context.Context, conn *websocket.Conn, handle *intduplex.Handle) {
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if kind == websocket.BinaryMessage {
			if err := handle.SendAudio(ctx, session.AudioFrame{Bytes: data, Format: "pcm16", SampleRate: 16000}); err != nil {
				return
			}
			continue
		}
		var msg clientMessage
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "audio":
			raw, err := base64.StdEncoding.DecodeString(msg.AudioBase64)
			if err != nil || len(raw) == 0 {
				continue
			}
			format := msg.Format
			if format == "" {
				format = "pcm16"
			}
			rate := msg.SampleRate
			if rate <= 0 {
				rate = 16000
			}
			if err := handle.SendAudio(ctx, session.AudioFrame{Bytes: raw, Format: format, SampleRate: rate, Sequence: msg.Sequence}); err != nil {
				return
			}
		case "text":
			if strings.TrimSpace(msg.Text) != "" {
				_ = handle.SendText(ctx, msg.Text)
			}
		case "cancel", "barge_in":
			reason := session.BargeInExplicit
			if strings.EqualFold(msg.Reason, "vad") {
				reason = session.BargeInVAD
			}
			handle.BargeIn(reason)
		case "close":
			_ = handle.Close("client-request")
			return
		}
	}
}

func verifiedHumanContext(base context.Context, req *http.Request) (context.Context, error) {
	principal, ok := identity.PrincipalFromContext(base)
	if !ok || !principal.Verified || principal.Kind != identity.ActorHuman ||
		principal.Source != identity.SourceConsumerAccessToken || strings.TrimSpace(principal.Subject) == "" {
		return nil, errors.New("verified human identity required")
	}
	return intduplex.WithVerifiedHumanRequest(base, req)
}

func upgradeWebSocket(w http.ResponseWriter, req *http.Request) (*websocket.Conn, error) {
	upgrader := websocket.Upgrader{
		HandshakeTimeout: 10 * time.Second, ReadBufferSize: 4096, WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			if origin == "" {
				return true
			}
			if origin == "null" {
				return false
			}
			return httporigin.Matches(r, origin)
		},
	}
	return upgrader.Upgrade(w, req, nil)
}

func writeError(conn *websocket.Conn, message string) {
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = conn.WriteJSON(map[string]any{"type": "error", "error": message})
}

func safeError(err error) string {
	if err == nil {
		return ""
	}
	// Keep error text bounded and free of credentials; domain errors are
	// public-safe strings.
	text := err.Error()
	if len(text) > 240 {
		text = text[:240]
	}
	return text
}
