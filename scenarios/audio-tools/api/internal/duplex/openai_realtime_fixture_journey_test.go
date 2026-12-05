package duplex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/providercatalog"
	"audio-tools/internal/session"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/identity"
)

type realtimeFixtureConsentVerifier struct {
	checks atomic.Int32
}

func (v *realtimeFixtureConsentVerifier) Verify(_ context.Context, subject, receipt, source string) error {
	v.checks.Add(1)
	if subject != "realtime-owner" || receipt != "realtime-fixture-receipt" || source != realtimeFixtureConsent {
		return errors.New("isolated receipt does not cover this route and owner")
	}
	return nil
}

func TestRealtimeFixtureTypedCallIsRefusedThroughDuplexHandler(t *testing.T) {
	require.False(t, CatalogEligibility(realtimeFixtureProvider, realtimeFixtureModel))
	calls := make(chan realtimeFixtureCall, 1)
	usage := make(chan json.RawMessage, 1)
	upstreamCommands := make(chan []string, 1)
	var upstreamOpens atomic.Int32
	audio := make([]byte, 9600)
	audio[0] = 7
	const responseID = "resp-fixture"
	const arguments = `{"order_number":"fixture-only"}`
	// Use the documented function-call form as an unsolicited supplier event.
	// The session explicitly advertises zero tools, and no local action exists.
	item := realtimeFixtureItem{Type: "function_call", Status: "completed", ID: "item-fixture",
		CallID: "call-fixture", Name: "lookup_order", Arguments: arguments}
	supplier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamOpens.Add(1)
		if !assert.Equal(t, "/v1/realtime?model="+realtimeFixtureModel, r.URL.RequestURI()) ||
			!assert.Empty(t, r.Header.Get("Authorization"), "the isolated fixture has no upstream credential") {
			http.Error(w, "unexpected fixture routing", http.StatusBadRequest)
			return
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
		var commands []string
		defer func() { upstreamCommands <- commands }()
		read := func(kind string) map[string]any {
			var value map[string]any
			if !assert.NoError(t, conn.ReadJSON(&value)) {
				return nil
			}
			actual, _ := value["type"].(string)
			commands = append(commands, actual)
			if !assert.Equal(t, kind, actual) {
				return nil
			}
			return value
		}
		write := func(event any) bool { return assert.NoError(t, conn.WriteJSON(event)) }
		if !write(map[string]any{"type": "session.created", "event_id": "created",
			"session": map[string]any{"id": "sess-fixture", "type": "realtime", "model": realtimeFixtureModel}}) {
			return
		}
		update := read("session.update")
		if update == nil {
			return
		}
		settings, ok := update["session"].(map[string]any)
		if !assert.True(t, ok) {
			return
		}
		assert.Equal(t, []any{}, settings["tools"])
		assert.Equal(t, "none", settings["tool_choice"])
		configuredAudio, ok := settings["audio"].(map[string]any)
		if !assert.True(t, ok) {
			return
		}
		input, ok := configuredAudio["input"].(map[string]any)
		if !assert.True(t, ok) {
			return
		}
		detection, sent := input["turn_detection"]
		assert.True(t, sent, "server VAD must be explicitly disabled for the single turn")
		assert.Nil(t, detection)
		if !write(map[string]any{"type": "session.updated", "event_id": "updated", "session": settings}) {
			return
		}
		appendCommand := read("input_audio_buffer.append")
		if appendCommand == nil || !assert.Equal(t, base64.StdEncoding.EncodeToString(audio), appendCommand["audio"]) {
			return
		}
		if read("input_audio_buffer.commit") == nil {
			return
		}
		if !write(map[string]any{"type": "input_audio_buffer.committed", "event_id": "committed", "item_id": "input-fixture"}) {
			return
		}
		responseCreate := read("response.create")
		if responseCreate == nil || !assert.Equal(t, map[string]any{"max_output_tokens": float64(128)}, responseCreate["response"]) {
			return
		}
		progress := item
		progress.Status = "incomplete"
		for _, event := range []map[string]any{
			{"type": "response.created", "event_id": "response-created", "response": map[string]any{"id": responseID, "status": "in_progress"}},
			{"type": "response.function_call_arguments.done", "event_id": "args", "response_id": responseID, "call_id": item.CallID, "arguments": arguments},
			{"type": "response.output_item.done", "event_id": "incomplete", "response_id": responseID, "item": progress, "output_index": 0},
			{"type": "response.output_item.done", "event_id": "done", "response_id": responseID, "item": item, "output_index": 0},
			{"type": "response.output_item.done", "event_id": "replayed", "response_id": responseID, "item": item, "output_index": 0},
			{"type": "response.done", "event_id": "completed", "response": map[string]any{
				"id": responseID, "status": "completed", "usage": map[string]any{"total_tokens": 24,
					"input_tokens": 18, "output_tokens": 6,
					"input_token_details":  map[string]int{"audio_tokens": 2, "text_tokens": 16, "cached_tokens": 0},
					"output_token_details": map[string]int{"text_tokens": 6, "audio_tokens": 0}},
			}},
		} {
			if !write(event) {
				return
			}
		}
		var unexpected map[string]any
		if err := conn.ReadJSON(&unexpected); err == nil {
			actual, _ := unexpected["type"].(string)
			commands = append(commands, actual)
			t.Error("unbound tool sent a command upstream")
		}
	}))
	defer supplier.Close()

	db := openJournalDB(t, filepath.Join(t.TempDir(), "realtime.sqlite"))
	journal, err := NewSQLJournal(db)
	require.NoError(t, err)
	wallet := &lifecycleFixture{dispatch: true}
	var walletMu sync.Mutex
	credit, err := NewAccountCreditClient("http://isolated-wallet.test", testAccountToken("isolated-credit-service"),
		accountCreditDoerFunc(func(r *http.Request) (*http.Response, error) {
			walletMu.Lock()
			defer walletMu.Unlock()
			return wallet.Do(r)
		}))
	require.NoError(t, err)
	verifier := &realtimeFixtureConsentVerifier{}
	policy := NewAdmissionPolicy(nil, realtimeFixtureCap, func(provider, model string) bool {
		return provider == realtimeFixtureProvider && model == realtimeFixtureModel
	}).WithConsentVerifier(verifier)
	policy.consentRequirement = func(provider string) (providercatalog.ConsentRequirement, bool) {
		return providercatalog.ConsentRequirement{Source: realtimeFixtureConsent, RevalidateActiveSessions: true}, provider == realtimeFixtureProvider
	}
	registry, err := NewProviderRegistry(ProviderRegistration{
		ID: realtimeFixtureProvider, Kind: ProviderKindRealtimeDuplex,
		Provider: realtimeFixtureAdapter{endpoint: "ws" + strings.TrimPrefix(supplier.URL, "http") + "/v1/realtime?model=" + realtimeFixtureModel,
			call: calls, usage: usage},
	})
	require.NoError(t, err)
	coordinator, err := NewRoutedCoordinator(registry, &AccountCreditAdmission{Policy: policy, Client: credit.WithJournal(journal)})
	require.NoError(t, err)

	signer, err := consumeridentity.GenerateSigner("realtime-test", "realtime-fixture", time.Minute)
	require.NoError(t, err)
	jwks, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey}).JWKS()
	require.NoError(t, err)
	provider := consumeridentity.NewRequestProvider(consumeridentity.NewCache(signer.Issuer, 0, time.Hour,
		func(*http.Request) ([]byte, error) { return jwks, nil }))
	tokenFor := func(subject string) string {
		t.Helper()
		token, _, err := signer.Sign(consumeridentity.Claims{Subject: subject, UserID: subject})
		require.NoError(t, err)
		return token
	}
	ownerToken := tokenFor("realtime-owner")
	router := mux.NewRouter()
	ProductModule(coordinator, ProductReadiness{
		ProviderID: realtimeFixtureProvider, Model: realtimeFixtureModel,
		MinBudgetMicros: realtimeFixtureCap, MaxBudgetMicros: realtimeFixtureCap,
	})(router)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal, err := provider.VerifyRequest(r.Context(), r); err == nil {
			r = r.WithContext(identity.WithPrincipal(r.Context(), principal))
		}
		router.ServeHTTP(w, r)
	}))
	defer api.Close()
	dial := func(token string) (*websocket.Conn, *http.Response, error) {
		return websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(api.URL, "http")+"/api/v1/duplex/sessions",
			http.Header{"Authorization": {"Bearer " + token}})
	}
	anonymous, unauthorized, err := dial("not-a-signed-user")
	require.Error(t, err)
	require.Nil(t, anonymous)
	require.NotNil(t, unauthorized)
	_ = unauthorized.Body.Close()
	require.Equal(t, http.StatusUnauthorized, unauthorized.StatusCode)

	request := openMessage{Type: "open", ProviderID: realtimeFixtureProvider, Model: realtimeFixtureModel,
		RemoteAllowed: true, Consent: true, ConsentReceipt: "realtime-fixture-receipt", BudgetMicros: realtimeFixtureCap}
	for _, tc := range []struct {
		name   string
		token  string
		change func(*openMessage)
	}{
		{"gpt-live receipt", ownerToken, func(m *openMessage) { m.ConsentReceipt = "gpt-live-fixture-receipt" }},
		{"other signed owner", tokenFor("different-owner"), func(*openMessage) {}},
		{"same-vendor wrong model", ownerToken, func(m *openMessage) { m.Model = "gpt-realtime-2.1" }},
		{"over fixture cap", ownerToken, func(m *openMessage) { m.BudgetMicros++ }},
		{"permission withheld", ownerToken, func(m *openMessage) { m.Consent = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, _, err := dial(tc.token)
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))
			refused := request
			tc.change(&refused)
			require.NoError(t, conn.WriteJSON(refused))
			var event map[string]string
			require.NoError(t, conn.ReadJSON(&event))
			require.Equal(t, "error", event["type"])
		})
	}
	require.Zero(t, upstreamOpens.Load())
	walletMu.Lock()
	deniedWalletPaths := append([]string(nil), wallet.paths...)
	walletMu.Unlock()
	require.Empty(t, deniedWalletPaths, "unadmitted requests do not reach the wallet")

	conn, _, err := dial(ownerToken)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	require.NoError(t, conn.WriteJSON(request))
	var ready map[string]string
	require.NoError(t, conn.ReadJSON(&ready))
	require.Equal(t, "ready", ready["type"])
	require.NoError(t, conn.WriteJSON(clientMessage{Type: "audio", AudioBase64: base64.StdEncoding.EncodeToString(audio),
		Format: "pcm_s16le", SampleRate: 24000}))
	var refusal session.SessionEvent
	require.NoError(t, conn.ReadJSON(&refusal))
	require.Equal(t, session.EventTool, refusal.Type)
	require.Equal(t, &session.ToolEvent{Name: handoffUnavailable, PayloadJSON: "{}"}, refusal.Tool)

	select {
	case call := <-calls:
		require.Equal(t, realtimeFixtureCall{ResponseID: responseID, Item: item}, call)
	case <-time.After(time.Second):
		t.Fatal("typed function call did not reach the local app boundary")
	}
	select {
	case perResponseUsage := <-usage:
		require.JSONEq(t, `{"total_tokens":24,"input_tokens":18,"output_tokens":6,
			"input_token_details":{"audio_tokens":2,"text_tokens":16,"cached_tokens":0},
			"output_token_details":{"text_tokens":6,"audio_tokens":0}}`, string(perResponseUsage))
	case <-time.After(time.Second):
		t.Fatal("per-response usage was not observed")
	}
	require.NoError(t, conn.WriteJSON(map[string]any{"type": "tool_approval", "call_id": item.CallID, "approved": true}))
	var forbidden map[string]string
	require.NoError(t, conn.ReadJSON(&forbidden))
	require.Equal(t, "error", forbidden["type"], "replayed call must not produce a second notice or tool approval route")

	select {
	case commands := <-upstreamCommands:
		require.Equal(t, []string{"session.update", "input_audio_buffer.append", "input_audio_buffer.commit", "response.create"}, commands)
	case <-time.After(2 * time.Second):
		t.Fatal("upstream session did not close")
	}
	require.EqualValues(t, 1, upstreamOpens.Load())
	require.GreaterOrEqual(t, verifier.checks.Load(), int32(4))
	require.Eventually(t, func() bool {
		var count int
		err := db.QueryRow(`SELECT COUNT(*) FROM duplex_accounting_operations
			WHERE provider_id=? AND model_id=? AND phase='uncertain' AND budget_micros=? AND provider_receipt_id=''`,
			realtimeFixtureProvider, realtimeFixtureModel, realtimeFixtureCap).Scan(&count)
		return err == nil && count == 1
	}, 2*time.Second, 10*time.Millisecond)
	walletMu.Lock()
	var effects []string
	for _, path := range wallet.paths {
		switch {
		case path == accountCreditUSDV1ReservePath:
			effects = append(effects, "reserve")
		case strings.HasSuffix(path, "/dispatch"):
			effects = append(effects, "dispatch")
		case strings.HasSuffix(path, "/retain-uncertain"):
			effects = append(effects, "retain")
		case strings.HasSuffix(path, "/settle-usd-v1"), strings.HasSuffix(path, "/release"):
			effects = append(effects, "unexpected terminal wallet action")
		}
	}
	walletMu.Unlock()
	require.Equal(t, []string{"reserve", "dispatch", "retain"}, effects)
	t.Log("one admitted typed call refused; output replay and forged approval caused no upstream tool command; per-response usage left one durable uncertain hold")
}

func TestRealtimeFixtureRejectsMalformedBindingsAndNonLoopbackTargets(t *testing.T) {
	base := realtimeFixtureItem{ID: "item-fixture", CallID: "call-fixture", Name: "lookup_order",
		Type: "function_call", Status: "completed", Arguments: `{"order_number":"fixture-only"}`}
	for _, tc := range []struct {
		name     string
		response string
		change   func(*realtimeFixtureItem)
	}{
		{"different response", "resp-other", func(*realtimeFixtureItem) {}},
		{"missing item id", "resp-fixture", func(item *realtimeFixtureItem) { item.ID = "" }},
		{"invalid call id", "resp-fixture", func(item *realtimeFixtureItem) { item.CallID = "call / other" }},
		{"non-object arguments", "resp-fixture", func(item *realtimeFixtureItem) { item.Arguments = `["fixture-only"]` }},
		{"trailing JSON arguments", "resp-fixture", func(item *realtimeFixtureItem) { item.Arguments = `{}{}` }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := base
			tc.change(&item)
			_, ok := parseRealtimeFixtureCall(realtimeFixtureEvent{ResponseID: tc.response, Item: &item}, "resp-fixture")
			require.False(t, ok)
		})
	}
	for _, endpoint := range []string{
		"ws://supplier.example:80/v1/realtime?model=" + realtimeFixtureModel,
		"ws://127.0.0.1:1/v1/realtime?model=gpt-realtime-2.1",
		"ws://user@127.0.0.1:1/v1/realtime?model=" + realtimeFixtureModel,
	} {
		adapter := realtimeFixtureAdapter{endpoint: endpoint}
		_, err := adapter.Open(t.Context(), Request{
			ProviderID: realtimeFixtureProvider, Model: realtimeFixtureModel, BudgetMicros: realtimeFixtureCap,
		}, nil)
		require.ErrorContains(t, err, "pinned loopback endpoint")
	}
}
