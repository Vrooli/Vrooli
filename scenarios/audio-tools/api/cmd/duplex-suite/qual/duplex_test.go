package qual

import (
	. "audio-tools/internal/duplex"
	. "audio-tools/testsupport/duplexfixture"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"audio-tools/internal/session"
	"github.com/vrooli/api-core/identity"
)

func TestEnergyVADCleanSpeechStartsAndSilenceEnds(t *testing.T) {
	vad := NewEnergyVAD(DefaultVADConfig())
	frames := EncodeToneSpeech("hello", -120, 0.24)
	base := time.Unix(1700000000, 0).UTC()
	var start *VADTransition
	for i, frame := range frames {
		if tr := vad.Process(frame, base.Add(time.Duration(i*20)*time.Millisecond)); tr != nil {
			if tr.Kind == "speech_start" {
				start = tr
			}
		}
	}
	if start == nil {
		t.Fatal("clean speech starting on frame 0 never produced speech_start")
	}
	if !vad.Speaking() {
		t.Fatal("VAD should be speaking after utterance")
	}
	var end *VADTransition
	offset := len(frames)
	for i := 0; i < 40; i++ {
		tr := vad.Process(make([]byte, localFrameBytes), base.Add(time.Duration(offset+i)*20*time.Millisecond))
		if tr != nil && tr.Kind == "speech_end" {
			end = tr
			break
		}
	}
	if end == nil {
		t.Fatal("silence never ended the turn")
	}
	gotSilenceMs := end.At.Sub(end.LastVoiceAt).Milliseconds()
	if want := int64(DefaultVADConfig().EndSilenceMs); gotSilenceMs != want {
		t.Fatalf("silence before speech_end = %dms, want %dms", gotSilenceMs, want)
	}
}

func TestEnergyVADNoiseFloorAndClickRejection(t *testing.T) {
	vad := NewEnergyVAD(DefaultVADConfig())
	base := time.Unix(1700000000, 0).UTC()
	// 500 ms of steady background noise at -40 dBFS: never speech.
	for i, frame := range SilenceFrames(25, -40, 7) {
		if tr := vad.Process(frame, base.Add(time.Duration(i*20)*time.Millisecond)); tr != nil && tr.Kind == "speech_start" {
			t.Fatalf("background noise produced speech_start at frame %d", i)
		}
	}
	// A short loud click (2 frames = 40ms < MinSpeechMs 100ms) is rejected.
	click := EncodeToneSpeech("a", -120, 0.5)[:2]
	for i, frame := range click {
		if tr := vad.Process(frame, base.Add(time.Duration((25+i)*20)*time.Millisecond)); tr != nil && tr.Kind == "speech_start" {
			t.Fatal("40ms click was accepted as speech")
		}
	}
	// Speech over the same noise triggers.
	spoke := false
	for i, frame := range EncodeToneSpeech("hello", -40, 0.24) {
		if tr := vad.Process(frame, base.Add(time.Duration((27+i)*20)*time.Millisecond)); tr != nil && tr.Kind == "speech_start" {
			spoke = true
			break
		}
	}
	if !spoke {
		t.Fatal("speech over -40 dBFS noise never triggered VAD")
	}
}

func TestToneCodecRoundTripRepeatedLettersAndSpaces(t *testing.T) {
	texts := []string{"hello", "hello there", "stop", "aabbcc", "this is a long turn"}
	for _, text := range texts {
		frames := EncodeToneSpeech(text, -120, 0.24)
		if got := decodeFramesTranscript(frames); got != text {
			t.Errorf("clean roundtrip %q = %q", text, got)
		}
		noisy := EncodeToneSpeech(text, -40, 0.24)
		if got := decodeFramesTranscript(noisy); got != text {
			t.Errorf("noise -40 roundtrip %q = %q", text, got)
		}
	}
}

func TestGatewayConsentVerifierAcceptsValidAndRefusesRedirectAndDenial(t *testing.T) {
	var mu sync.Mutex
	redirected := false
	var seenAuth, seenSource string
	var server *httptest.Server
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect-target" {
			mu.Lock()
			redirected = true
			mu.Unlock()
			_, _ = w.Write([]byte(`{"valid":true}`))
			return
		}
		if r.URL.Path != "/api/v1/ai/privacy-consent/verify" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		seenAuth = r.Header.Get("Authorization")
		mu.Unlock()
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		seenSource = body["source"]
		mu.Unlock()
		if body["receipt"] == "redirect" {
			http.Redirect(w, r, server.URL+"/redirect-target", http.StatusFound)
			return
		}
		if body["receipt"] != "valid-receipt" || body["source"] != "audio-tools-openai-realtime" {
			_, _ = w.Write([]byte(`{"valid":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"valid":true}`))
	})
	server = httptest.NewServer(handler)
	defer server.Close()
	verifier, err := NewGatewayConsentVerifier(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "human-1", Source: identity.SourceConsumerAccessToken, Verified: true,
	})
	ctx, err = WithVerifiedHumanBearer(ctx, "Bearer human-token")
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.Verify(ctx, "human-1", "valid-receipt", "audio-tools-openai-realtime"); err != nil {
		t.Fatalf("valid receipt refused: %v", err)
	}
	if seenAuth != "Bearer human-token" || seenSource != "audio-tools-openai-realtime" {
		t.Fatalf("verifier sent auth=%q source=%q", seenAuth, seenSource)
	}
	if err := verifier.Verify(ctx, "human-1", "redirect", "audio-tools-openai-realtime"); !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("redirect receipt err=%v, want consent invalid", err)
	}
	if redirected {
		t.Fatal("consent verifier followed a redirect and replayed the receipt body")
	}
	if err := verifier.Verify(ctx, "human-1", "bad", "audio-tools-openai-realtime"); !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("denied receipt err=%v, want consent invalid", err)
	}
	// Negative control: missing verified human identity is refused locally
	// without contacting the authority.
	noIdentity, _ := WithVerifiedHumanBearer(context.Background(), "Bearer x")
	if err := verifier.Verify(noIdentity, "human-1", "valid-receipt", "audio-tools-openai-realtime"); !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("unverified caller err=%v, want consent invalid", err)
	}
}

type staticTokenSource struct{ token string }

func (s staticTokenSource) Token(context.Context) (string, error) { return s.token, nil }

func TestLPBSWalletUsesSharedAccountCreditLifecycleContract(t *testing.T) {
	var mu sync.Mutex
	phases := []string{}
	var authUser, authService string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/account-credits/reservations/usd-v1" && r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			authUser = r.Header.Get("Authorization")
			authService = r.Header.Get("X-Vrooli-Account-Credit-Authorization")
			phases = append(phases, "reserve")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"reservation_id": body["operation_id"], "created": true, "phase": "reserved",
				"contract_version": 1, "budget_micros": body["budget_micros"], "reserved_amount": body["budget_micros"], "cost_multiplier": 1,
			})
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) >= 5 && parts[0] == "api" {
			op := parts[4]
			switch {
			case strings.HasSuffix(r.URL.Path, "/dispatch"):
				mu.Lock()
				phases = append(phases, "dispatch")
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"reservation_id": op, "dispatch_authorized": true, "phase": "dispatched", "contract_version": 1})
			case strings.HasSuffix(r.URL.Path, "/settle-usd-v1"):
				mu.Lock()
				phases = append(phases, "settle")
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"reservation_id": op, "phase": "settled", "contract_version": 1})
			case strings.HasSuffix(r.URL.Path, "/release"):
				mu.Lock()
				phases = append(phases, "release")
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"reservation_id": op, "phase": "released", "contract_version": 1})
			default:
				http.NotFound(w, r)
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	wallet, err := NewLPBSWallet(server.URL, staticTokenSource{token: "service-token"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "human-1", Source: identity.SourceConsumerAccessToken, Verified: true,
	})
	ctx, err = WithVerifiedHumanBearer(ctx, "Bearer human-access")
	if err != nil {
		t.Fatal(err)
	}
	hold, err := wallet.Reserve(ctx, WalletReserveRequest{OperationID: "op-1", Model: "gpt-realtime-2.1", Provider: "openai-realtime", BudgetMicros: 50000})
	if err != nil {
		t.Fatal(err)
	}
	if err := hold.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if err := hold.Settle(ctx, ProviderUsage{CostMicros: 1000, ActiveSeconds: 5, Model: "gpt-realtime-2.1", Provider: "openai-realtime", ProviderReceiptID: "resp-1", Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if authUser != "Bearer human-access" {
		t.Fatalf("user Authorization = %q", authUser)
	}
	if !strings.Contains(authService, "service-token") {
		t.Fatalf("service identity header = %q", authService)
	}
	if strings.Join(phases, ",") != "reserve,dispatch,settle" {
		t.Fatalf("lifecycle phases = %v", phases)
	}
}

func TestToneSpeechChainBargeInPromptlyWithinBudget(t *testing.T) {
	// Direct unit check of the chain's own barge-in with no admission.
	chain := NewLocalChain(LocalChainConfig{Recognizer: NewToneRecognizer(), Synthesizer: NewToneSynthesizer(), Responder: ScriptedResponder{Replies: map[string]string{"hello": "this reply is long enough to interrupt"}}})
	coord, err := newLocalCoordinator(chain)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h, err := coord.Open(ctx, Request{RouteID: "local"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")
	mon := startMonitor(ctx, h)
	defer mon.stop()
	_ = streamFrames(ctx, h, callerFrames("hello", 34, -120, 21), 20*time.Millisecond)
	if !mon.waitFor(5*time.Second, func(events []session.SessionEvent) bool { return hasEvent(events, session.EventAudioResponseStarted) }) {
		t.Fatal("assistant never started playback")
	}
	_ = streamFrames(ctx, h, callerFrames("stop", 34, -120, 22), 20*time.Millisecond)
	if !mon.waitFor(5*time.Second, func(events []session.SessionEvent) bool { return hasEvent(events, session.EventBargeInCancel) }) {
		t.Fatal("barge-in cancel never emitted")
	}
	time.Sleep(50 * time.Millisecond)
	trace := traceOf(h)
	if len(trace.Record.BargeInLatenciesMs) == 0 || trace.Record.BargeInLatenciesMs[0] > DefaultSuiteBudgets.MaxBargeInMs {
		t.Fatalf("barge-in latency = %v, want <= %v", trace.Record.BargeInLatenciesMs, DefaultSuiteBudgets.MaxBargeInMs)
	}
}

func TestHostedActiveSessionRevokedWhenConsentStopsVerifying(t *testing.T) {
	vendor := NewFakeRealtimeVendor(ShapeOpenAIRealtime, FakeVendorOptions{})
	defer vendor.Close()
	adapter := NewOpenAIRealtimeAdapter("openai-realtime", "gpt-realtime-2.1", KeySourceFunc(func(context.Context) (string, error) { return "test-key-not-live", nil }))
	adapter.URL = vendor.URL()
	consent := &suiteConsent{}
	capacity := &suiteCapacity{}
	wallet := &suiteWallet{}
	coord, _, err := newHostedCoordinator(localChainFixture(nil, 0), adapter, consent, capacity, wallet)
	if err != nil {
		t.Fatal(err)
	}
	coord.SetConsentRecheckInterval(40 * time.Millisecond)
	ctx := hostedContext()
	h, err := coord.Open(ctx, Request{RouteID: "openai-realtime", RemoteAllowed: true, Consent: true, ConsentReceipt: "receipt-au9", BudgetMicros: 50000})
	if err != nil {
		t.Fatal(err)
	}
	mon := startMonitor(ctx, h)
	consent.mu.Lock()
	consent.deny = true
	consent.mu.Unlock()
	closed := mon.waitFor(3*time.Second, func(events []session.SessionEvent) bool {
		for _, e := range events {
			if e.Type == session.EventClosed && e.Closed != nil && e.Closed.Reason == "consent-revoked" {
				return true
			}
		}
		return false
	})
	mon.stop()
	if !closed {
		t.Fatal("revoked active consent did not close the hosted session")
	}
	time.Sleep(80 * time.Millisecond)
	res, disp, settled, rel, retained := wallet.evidence()
	adm, admRel := capacity.counts()
	if res != 1 || disp != 1 || settled != 0 || rel != 0 || retained != 1 {
		t.Fatalf("wallet after revocation = reserved:%d dispatched:%d settled:%d released:%d retained:%d", res, disp, settled, rel, retained)
	}
	if adm != 1 || admRel != 1 {
		t.Fatalf("capacity after revocation = admitted:%d released:%d", adm, admRel)
	}
}
