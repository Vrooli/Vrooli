package duplex

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"audio-tools/internal/httpc"
	"audio-tools/internal/session"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

func TestDuplexRecoveryJourneyClient(t *testing.T) {
	base := os.Getenv("VROOLI_JOURNEY_DUPLEX_LPBS")
	if base == "" {
		t.Skip("helper invoked by the isolated LPBS duplex journey")
	}
	target, err := url.Parse(base)
	require.NoError(t, err)
	require.Equal(t, "http", target.Scheme)
	require.True(t, net.ParseIP(target.Hostname()).IsLoopback(), "fixture LPBS must be on loopback")

	path := filepath.Join(t.TempDir(), "duplex.sqlite")
	db := openJournalDB(t, path)
	journal, err := NewSQLJournal(db)
	require.NoError(t, err)
	var settleLost atomic.Bool
	direct := httpc.NoRedirectDoer(5 * time.Second)
	transport := accountCreditDoerFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/settle-usd-v1") && settleLost.CompareAndSwap(false, true) {
			return nil, errors.New("fixture settlement request lost before LPBS")
		}
		return direct.Do(r)
	})
	credit, err := NewAccountCreditClient(base, testAccountToken("duplex-fixture-app"), transport)
	require.NoError(t, err)

	verifier := &revocableConsentVerifier{source: declaredOpenAIConsentSource()}
	policy := NewAdmissionPolicy(nil, 3000, eligibleTestProvider).WithConsentVerifier(verifier)
	provider := &journeyDuplexProvider{usage: ProviderUsage{
		Provider: "openai-gpt-live", Model: "gpt-live-1.1", ProviderReceiptID: "synthetic-duplex-final",
		ActiveSeconds: 3, PausedSeconds: 1, CostMicros: 17,
	}}
	coordinator, err := NewCoordinator(provider, &AccountCreditAdmission{Policy: policy, Client: credit.WithJournal(journal)})
	require.NoError(t, err)
	coordinator.consentRecheckInterval = 10 * time.Millisecond
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "human", Source: identity.SourceConsumerAccessToken, Verified: true}
	serve := func(coordinator *Coordinator) *httptest.Server {
		router := mux.NewRouter()
		HTTPModule(coordinator)(router)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "Bearer duplex-fixture-user" {
				r = r.WithContext(identity.WithPrincipal(r.Context(), principal))
			}
			router.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		return server
	}
	connect := func(server *httptest.Server) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/v1/duplex/sessions",
			http.Header{"Authorization": []string{"Bearer duplex-fixture-user"}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
		require.NoError(t, conn.WriteJSON(openMessage{Type: "open", ProviderID: provider.usage.Provider, Model: provider.usage.Model,
			RemoteAllowed: true, Consent: true, ConsentReceipt: "opaque", BudgetMicros: 3000}))
		return conn
	}
	server := serve(coordinator)
	conn := connect(server)
	var status map[string]string
	require.NoError(t, conn.ReadJSON(&status))
	require.Equal(t, "ready", status["type"])
	competing := connect(server)
	status = nil
	require.NoError(t, competing.ReadJSON(&status))
	require.Equal(t, "error", status["type"])
	require.EqualValues(t, 1, provider.opens.Load(), "the second wallet hold must fail before provider dispatch")

	require.NoError(t, conn.WriteJSON(clientMessage{Type: "audio", AudioBase64: base64.StdEncoding.EncodeToString([]byte{1, 0, 2, 0}),
		Format: "pcm_s16le", SampleRate: 16000, Sequence: 1}))
	for _, want := range []session.EventType{session.EventTranscriptDelta, session.EventAudioOutput} {
		var event session.SessionEvent
		require.NoError(t, conn.ReadJSON(&event))
		require.Equal(t, want, event.Type)
	}
	verifier.mu.Lock()
	verifier.revoked = true
	verifier.mu.Unlock()
	var event session.SessionEvent
	require.NoError(t, conn.ReadJSON(&event))
	require.Equal(t, session.EventProviderError, event.Type)
	require.NoError(t, conn.ReadJSON(&event))
	require.Equal(t, session.EventClosed, event.Type)
	require.Equal(t, "consent-revoked-or-unavailable", event.Closed.Reason)
	require.True(t, settleLost.Load())
	server.Close()

	require.NoError(t, db.Close())
	restarted, err := NewSQLJournal(openJournalDB(t, path))
	require.NoError(t, err)
	ctx, err := WithVerifiedHumanBearer(identity.WithPrincipal(t.Context(), principal), "Bearer duplex-fixture-user")
	require.NoError(t, err)
	recovery, err := NewAccountCreditClient(base, testAccountToken("duplex-fixture-app"), nil)
	require.NoError(t, err)
	// The fresh authenticated Open runs recovery before trying another hold.
	// A full-size second hold still cannot fit once measured usage settles.
	restartedProvider := &journeyDuplexProvider{usage: provider.usage}
	restartedPolicy := NewAdmissionPolicy(nil, 3000, eligibleTestProvider).WithConsentVerifier(consentVerifierFixture{})
	restartedCoordinator, err := NewCoordinator(restartedProvider, &AccountCreditAdmission{Policy: restartedPolicy, Client: recovery.WithJournal(restarted)})
	require.NoError(t, err)
	reopened := connect(serve(restartedCoordinator))
	status = nil
	require.NoError(t, reopened.ReadJSON(&status))
	require.Equal(t, "error", status["type"])
	require.Zero(t, restartedProvider.opens.Load(), "journal recovery must not open a replacement provider")
	owner, err := verifiedHumanOwnerKey(ctx)
	require.NoError(t, err)
	pending, err := restarted.Recoverable(ctx, owner)
	require.NoError(t, err)
	require.Len(t, pending, 2)
	for _, operation := range pending {
		require.Equal(t, "reserve_pending", operation.Phase)
		require.Empty(t, operation.ProviderReceiptID)
	}
}

type journeyDuplexProvider struct {
	usage ProviderUsage
	opens atomic.Int32
}

func (p *journeyDuplexProvider) Open(ctx context.Context, req Request, sink Sink) (Connection, error) {
	p.opens.Add(1)
	underlying := &fakeProvider{}
	_, err := underlying.Open(ctx, req, sink)
	return durableConnectionFixture{fakeConnection: underlying.conn, usage: p.usage, confirmed: true}, err
}
