package agentaccess

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

type observationDriver struct {
	streamCalls atomic.Int32
}

func (d *observationDriver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/session/start":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"session_id":"obs-session","lease_id":"obs-lease","active_page_id":"page-1"}`))
	case r.Method == http.MethodPost && r.URL.Path == "/session/obs-session/record/navigate":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"driver_page_id":"page-1","url":"https://allowed.test/start"}`))
	case r.Method == http.MethodGet && r.URL.Path == "/session/obs-session/record/navigation-state":
		if r.URL.Query().Get("execution_id") == "" || r.URL.Query().Get("lease_id") != "obs-lease" || r.URL.Query().Get("expected_page_id") == "" {
			http.Error(w, "wrong lease or page", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"session_id":"obs-session","url":"https://allowed.test/start","title":"Allowed"}`))
	case r.Method == http.MethodGet && r.URL.Path == "/session/obs-session/observations/stream":
		d.streamCalls.Add(1)
		if r.Header.Get(driver.SessionLeaseHeader) != "obs-lease" {
			http.Error(w, "wrong lease", http.StatusForbidden)
			return
		}
		if got := r.URL.Query()["modality"]; len(got) != 2 || got[0] != "console" || got[1] != "network" {
			http.Error(w, "wrong modality selection", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprintln(w, `{"modality":"console","kind":"console","data":{"type":"log","values":["hello"]}}`)
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = fmt.Fprintln(w, `{"modality":"network","kind":"request","data":{"method":"GET","url":"https://allowed.test/a"}}`)
		if flusher != nil {
			flusher.Flush()
		}
	case r.Method == http.MethodPost && r.URL.Path == "/session/obs-session/close":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	default:
		http.NotFound(w, r)
	}
}

func newObservationBroker(t *testing.T) (*Broker, *observationDriver, SessionInfo) {
	t.Helper()
	fake := &observationDriver{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	client, err := driver.NewClientWithURL(server.URL, driver.WithoutCircuitBreaker())
	if err != nil {
		t.Fatal(err)
	}
	manager := session.NewManagerWithClient(client)
	profile := sessionpermission.Profile{
		ID: "obs-profile", ProfileID: "obs-profile", ProfileMode: "fresh",
		Effect: sessionpermission.EffectAct, View: true, Control: true,
		Approval: sessionpermission.ApprovalNone, URLAllow: []string{"https://allowed.test/*"},
	}
	policy, err := sessionpermission.New(profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	trusted := TrustedBrowserOpenContext{
		CallerID: "caller-1", GrantReceipt: "browser:run-1", IdentityToken: "signed-token", PermissionRef: "obs-profile",
	}
	broker, err := NewBroker(manager, bridgeProfileResolver{profile: profile, authorizer: policy}, &bridgeOpenRecorder{}, bridgeCaller(trusted.CallerID))
	if err != nil {
		t.Fatal(err)
	}
	broker.SetTrustedOpenContextResolver(fixedOpenContext(trusted))
	broker.SetCapabilityReporter(crossRunCapabilityReporter{{
		Backend: sessionpermission.BackendManaged, Qualified: true, EvidenceID: "synthetic-observation",
		Capabilities: []sessionpermission.Capability{sessionpermission.CapabilityObserve, sessionpermission.CapabilityControl},
	}})
	broker.SetEvidenceRecorder(identityEvidenceRecorder{})
	ctx := WithBrowserAgentCredentials(context.Background(), trusted.IdentityToken, trusted.GrantReceipt)
	info, err := broker.Open(ctx, OpenRequest{
		PermissionRef: "obs-profile", Backend: string(sessionpermission.BackendManaged),
		StartURL: "https://allowed.test/start", ReuseMode: "fresh",
	})
	if err != nil {
		t.Fatal(err)
	}
	return broker, fake, info
}

func TestManagedSessionObservationStreamProjectsConsoleAndNetworkOverSSE(t *testing.T) {
	broker, _, info := newObservationBroker(t)
	router := chi.NewRouter()
	router.Route("/browser", (&HTTPHandler{Broker: broker}).RegisterRoutes)
	req := httptest.NewRequest(http.MethodGet, "/browser/sessions/"+info.SessionID+"/observations/stream?modality=console&modality=network", nil)
	req.Header.Set("X-Agent-Identity-Token", "signed-token")
	req.Header.Set("X-Vrooli-Browser-Grant-Receipt", "browser:run-1")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
	}
	if !strings.HasPrefix(resp.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("content type = %q", resp.Header().Get("Content-Type"))
	}
	var events []ObservationEvent
	for _, line := range strings.Split(resp.Body.String(), "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "data: ")
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var event ObservationEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("event line %q: %v", line, err)
		}
		events = append(events, event)
	}
	if len(events) != 2 {
		t.Fatalf("events = %#v (body %s)", events, resp.Body.String())
	}
	if events[0].SessionID != info.SessionID || events[0].Modality != "console" || events[0].Kind != "console" || !strings.Contains(string(events[0].Data), "hello") {
		t.Fatalf("first event = %#v", events[0])
	}
	if events[1].Modality != "network" || events[1].Kind != "request" {
		t.Fatalf("second event = %#v", events[1])
	}
}

func TestManagedSessionObservationStreamRefusesBeforeCommittingOnHumanTakeover(t *testing.T) {
	broker, fake, info := newObservationBroker(t)
	entry := broker.entries[info.SessionID]
	entry.opMu.Lock()
	entry.humanControlUntil = time.Now().Add(time.Minute)
	entry.opMu.Unlock()
	router := chi.NewRouter()
	router.Route("/browser", (&HTTPHandler{Broker: broker}).RegisterRoutes)
	req := httptest.NewRequest(http.MethodGet, "/browser/sessions/"+info.SessionID+"/observations/stream?modality=console", nil)
	req.Header.Set("X-Agent-Identity-Token", "signed-token")
	req.Header.Set("X-Vrooli-Browser-Grant-Receipt", "browser:run-1")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	if resp.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want conflict before stream", resp.Code, resp.Body.String())
	}
	if fake.streamCalls.Load() != 0 {
		t.Fatal("human takeover must be refused before the driver observation stream opens")
	}
}

func TestObservationStreamRejectsSelectedTabWithoutSupportAndRequiresCredentials(t *testing.T) {
	broker := &Broker{entries: map[string]*entry{
		"disconnected": {sessionID: "disconnected", backend: "user_attached"},
		"unsupported":  {sessionID: "unsupported", backend: "user_attached", attachedTab: &snapshotAttachedTab{}},
	}}
	if err := broker.StreamObservations(context.Background(), "disconnected", []string{"console"}, nil, func(ObservationEvent) error { return nil }); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("disconnected selected-tab stream error = %v", err)
	}
	if err := broker.StreamObservations(context.Background(), "unsupported", []string{"console"}, nil, func(ObservationEvent) error { return nil }); !errors.Is(err, errObservationUnavailable) {
		t.Fatalf("unsupported selected-tab stream error = %v", err)
	}

	router := chi.NewRouter()
	router.Route("/browser", (&HTTPHandler{Broker: broker}).RegisterRoutes)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/browser/sessions/session-1/observations/stream?modality=console", nil))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("missing credentials status=%d body=%s", resp.Code, resp.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/browser/sessions/session-1/observations/stream?modality=cdp", nil)
	req.Header.Set("X-Agent-Identity-Token", "signed-token")
	req.Header.Set("X-Vrooli-Browser-Grant-Receipt", "browser:run-1")
	resp = httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("unknown modality status=%d body=%s", resp.Code, resp.Body.String())
	}
}

func configureSelectedTabObservationHarness(t *testing.T, h *selectedTabBrokerHarness, consent sessionpermission.ConsentVerifier) *sessionpermission.Policy {
	t.Helper()
	policy, err := sessionpermission.NewWithVerifiers(h.entry.profile, nil, consent)
	if err != nil {
		t.Fatal(err)
	}
	h.entry.policy = policy
	h.broker.profiles = bridgeProfileResolver{profile: h.entry.profile, authorizer: policy}
	h.broker.caller = bridgeCaller(selectedTabOwner)
	return policy
}

func waitObservationEvent(t *testing.T, events <-chan ObservationEvent) ObservationEvent {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for selected-tab observation event")
		return ObservationEvent{}
	}
}

func TestSelectedTabObservationStreamRelaysConsoleAndNetworkEvents(t *testing.T) {
	h := newSelectedTabBrokerHarness(t)
	consent := &exactOriginConsent{origin: "https://example.test"}
	configureSelectedTabObservationHarness(t, h, consent)

	ctx, cancel := context.WithCancel(withBridgeContextCaller(context.Background(), selectedTabOwner))
	defer cancel()
	opened := make(chan struct{})
	events := make(chan ObservationEvent, 4)
	done := make(chan error, 1)
	go func() {
		done <- h.broker.StreamObservations(ctx, h.entry.sessionID, []string{"console", "network"}, func() { close(opened) }, func(event ObservationEvent) error {
			events <- event
			return nil
		})
	}()
	waitForSignal(t, h.peer.observationStarted, "selected-tab observation start")
	waitForSignal(t, opened, "selected-tab observation open")

	requestID, modalities := h.peer.observation()
	if requestID == "" || len(modalities) != 2 || modalities[0] != "console" || modalities[1] != "network" {
		t.Fatalf("extension observation request=%q modalities=%#v", requestID, modalities)
	}
	if got := consent.calls.Load(); got < 2 {
		t.Fatalf("pre-read and result consent checks=%d, want at least 2", got)
	}
	h.peer.sendObservation("console", "console", map[string]any{"type": "error", "values": []string{"boom"}})
	h.peer.sendObservation("network", "request", map[string]any{"method": "POST", "url": "https://example.test/public/api"})

	first := waitObservationEvent(t, events)
	if first.SessionID != h.entry.sessionID || first.Modality != "console" || first.Kind != "console" || !strings.Contains(string(first.Data), `"boom"`) {
		t.Fatalf("first event = %#v", first)
	}
	second := waitObservationEvent(t, events)
	if second.Modality != "network" || second.Kind != "request" || !strings.Contains(string(second.Data), "https://example.test/public/api") {
		t.Fatalf("second event = %#v", second)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("selected-tab observation stream after cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("selected-tab observation stream did not stop after cancel")
	}
	waitForSignal(t, h.peer.observationStopped, "selected-tab observation stop")
}

func TestSelectedTabObservationStreamOverSSEAndGapOnHumanTakeover(t *testing.T) {
	h := newSelectedTabBrokerHarness(t)
	consent := &exactOriginConsent{origin: "https://example.test"}
	configureSelectedTabObservationHarness(t, h, consent)

	router := chi.NewRouter()
	router.Route("/browser", (&HTTPHandler{Broker: h.broker}).RegisterRoutes)
	server := httptest.NewServer(router)
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/browser/sessions/"+h.entry.sessionID+"/observations/stream?modality=console&modality=network", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Agent-Identity-Token", "signed-token")
	req.Header.Set("X-Vrooli-Browser-Grant-Receipt", "browser:run-1")
	type responseResult struct {
		resp *http.Response
		err  error
	}
	responses := make(chan responseResult, 1)
	go func() {
		resp, err := server.Client().Do(req)
		responses <- responseResult{resp: resp, err: err}
	}()
	waitForSignal(t, h.peer.observationStarted, "SSE selected-tab observation start")
	var resp *http.Response
	select {
	case result := <-responses:
		if result.err != nil {
			t.Fatal(result.err)
		}
		resp = result.resp
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE response headers")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status=%d content-type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	scanner := bufio.NewScanner(resp.Body)
	readEvent := func() ObservationEvent {
		t.Helper()
		type readResult struct {
			event ObservationEvent
			err   error
		}
		result := make(chan readResult, 1)
		go func() {
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				var event ObservationEvent
				err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event)
				result <- readResult{event: event, err: err}
				return
			}
			result <- readResult{err: errors.New("SSE stream ended before an event arrived")}
		}()
		select {
		case got := <-result:
			if got.err != nil {
				t.Fatal(got.err)
			}
			return got.event
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for SSE observation event")
			return ObservationEvent{}
		}
	}
	h.peer.sendObservation("console", "console", map[string]any{"type": "log", "values": []string{"hello"}})
	event := readEvent()
	if event.SessionID != h.entry.sessionID || event.Modality != "console" || event.Kind != "console" || !strings.Contains(string(event.Data), "hello") {
		t.Fatalf("SSE event = %#v", event)
	}

	h.entry.opMu.Lock()
	h.entry.humanControlUntil = time.Now().Add(time.Minute)
	h.entry.opMu.Unlock()
	h.peer.sendObservation("network", "request", map[string]any{"method": "GET", "url": "https://example.test/public/late"})
	gap := readEvent()
	if gap.Kind != "gap" || !strings.Contains(gap.Reason, "human control") || gap.NextAction == "" {
		t.Fatalf("human takeover gap = %#v", gap)
	}
	waitForSignal(t, h.peer.observationStopped, "selected-tab observation stop after takeover")
	cancel()
}

func TestSelectedTabObservationStreamRechecksConsentDuringEvents(t *testing.T) {
	originalInterval := observationRevalidationInterval
	observationRevalidationInterval = 5 * time.Millisecond
	t.Cleanup(func() { observationRevalidationInterval = originalInterval })

	h := newSelectedTabBrokerHarness(t)
	consent := &exactOriginConsent{origin: "https://example.test"}
	configureSelectedTabObservationHarness(t, h, consent)
	ctx, cancel := context.WithCancel(withBridgeContextCaller(context.Background(), selectedTabOwner))
	defer cancel()
	opened := make(chan struct{})
	events := make(chan ObservationEvent, 4)
	done := make(chan error, 1)
	go func() {
		done <- h.broker.StreamObservations(ctx, h.entry.sessionID, []string{"console"}, func() { close(opened) }, func(event ObservationEvent) error {
			events <- event
			return nil
		})
	}()
	waitForSignal(t, h.peer.observationStarted, "consent revalidation observation start")
	waitForSignal(t, opened, "consent revalidation observation open")
	consent.revoked.Store(true)
	time.Sleep(20 * time.Millisecond)
	h.peer.sendObservation("console", "console", map[string]any{"type": "log", "values": []string{"after-consent-revoke"}})
	select {
	case err := <-done:
		if err == nil || !errors.Is(err, sessionpermission.ErrDenied) {
			t.Fatalf("consent revocation stream error = %v, want denied", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("consent revocation did not end the selected-tab observation stream")
	}
	select {
	case event := <-events:
		t.Fatalf("event was delivered after consent revocation: %#v", event)
	default:
	}
	waitForSignal(t, h.peer.observationStopped, "selected-tab observation stop after consent revocation")
}

func TestSelectedTabObservationMessagesFailClosedWhenMalformed(t *testing.T) {
	for name, message := range map[string]bridgeMessage{
		"unsupported modality": {Type: "observation_event", Modality: "cdp", Kind: "console", Data: json.RawMessage(`{}`)},
		"empty kind":           {Type: "observation_event", Modality: "console", Kind: " ", Data: json.RawMessage(`{}`)},
		"invalid json":         {Type: "observation_event", Modality: "console", Kind: "console", Data: json.RawMessage(`{bad`)},
		"empty data":           {Type: "observation_event", Modality: "console", Kind: "console"},
		"oversized data":       {Type: "observation_event", Modality: "console", Kind: "console", Data: json.RawMessage(`"` + strings.Repeat("x", selectedTabMaxObservationDataBytes) + `"`)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := selectedTabObservationFromMessage(message, []string{"console", "network"}); err == nil {
				t.Fatalf("malformed message %#v was accepted", message)
			}
		})
	}
	observation, err := selectedTabObservationFromMessage(bridgeMessage{
		Type: "observation_event", Modality: "console", Kind: "console", Data: json.RawMessage(`{"type":"log","values":["ok"]}`),
	}, []string{"console"})
	if err != nil || observation == nil || observation.Modality != "console" || observation.Kind != "console" {
		t.Fatalf("valid observation = %#v err=%v", observation, err)
	}
	if observation, err := selectedTabObservationFromMessage(bridgeMessage{
		Type: "observation_event", Modality: "network", Kind: "request", Data: json.RawMessage(`{}`),
	}, []string{"console"}); err != nil || observation != nil {
		t.Fatalf("unselected modality should be ignored, observation=%#v err=%v", observation, err)
	}
	if err := selectedTabObservationBridgeError(bridgeMessage{Type: "denied", Reason: "private_content"}); !errors.Is(err, errPrivateInputRequired) {
		t.Fatalf("private content error = %v", err)
	}
	if err := selectedTabObservationBridgeError(bridgeMessage{Type: "error", Error: "observation_interrupted"}); !errors.Is(err, errObservationInterrupted) {
		t.Fatalf("interrupted error = %v", err)
	}
}
