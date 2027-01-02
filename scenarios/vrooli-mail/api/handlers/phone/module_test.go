package phone

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	phonev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/phone"

	localdb "vrooli-mail/internal/database"
	internalphone "vrooli-mail/internal/phone"
)

type allowAll struct{}

func (allowAll) AuthorizeRead(context.Context) (identity.Principal, error) {
	return identity.Principal{}, nil
}
func (allowAll) AuthorizeRegister(context.Context) (identity.Principal, error) {
	return identity.Principal{}, nil
}

func testDeps(t *testing.T, token string) Deps {
	t.Helper()
	d := db.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(internalphone.Schema),
	); err != nil {
		t.Fatalf("apply schemas: %v", err)
	}
	routed := apidb.NewFromPrimary(d)
	repo := internalphone.NewSQLRepository(routed)
	messages := internalphone.MessageStore{DB: routed, Now: time.Now}
	return Deps{
		Accounts:         repo,
		Messages:         messages,
		Statuses:         internalphone.ReaderStatusStore{DB: routed, Now: time.Now},
		Codes:            internalphone.PhoneCodeService{Messages: messages, Accounts: repo, Allow: internalphone.PhoneCodePolicyFunc(func(context.Context) (bool, error) { return true, nil }), Now: time.Now},
		Ingest:           internalphone.IngestService{Accounts: repo, Messages: messages, Auth: internalphone.BearerAuthorizer{Token: token}, Now: time.Now},
		Authorizer:       allowAll{},
		IngestConfigured: token != "",
		Now:              time.Now,
	}
}

func TestModuleShapeAndEndpoints(t *testing.T) {
	deps := testDeps(t, "tok")
	m := ModuleWithDeps(deps)
	if m.Name != "phone" {
		t.Fatalf("module name: %q", m.Name)
	}
	if len(m.Endpoints) != 9 {
		t.Fatalf("phone ships 6 connect + 3 rest endpoints, got %d", len(m.Endpoints))
	}
	if !strings.HasSuffix(Endpoints[0].Path, "PhoneService/ListPhoneAccounts") {
		t.Fatalf("first endpoint is not the accounts RPC: %q", Endpoints[0].Path)
	}
}

func TestConnectRegisterAndListAccounts(t *testing.T) {
	deps := testDeps(t, "tok")
	h := Handler{Accounts: deps.Accounts, Messages: deps.Messages, Codes: deps.Codes, Authorizer: deps.Authorizer, Setup: deps.setupStatus}
	ctx := context.Background()

	reg, err := h.RegisterPhoneAccount(ctx, connect.NewRequest(&phonev1.RegisterPhoneAccountRequest{Provider: "phone", Address: "+15550000000", BindingId: "b1", Platform: "ios"}))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if reg.Msg.Account.Id == "" || reg.Msg.Account.Platform != internalphone.PlatformIOS {
		t.Fatalf("registered account: %+v", reg.Msg.Account)
	}
	list, err := h.ListPhoneAccounts(ctx, connect.NewRequest(&phonev1.ListPhoneAccountsRequest{}))
	if err != nil || len(list.Msg.Accounts) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
}

func TestConnectWaitForPhoneCode(t *testing.T) {
	deps := testDeps(t, "tok")
	now := time.Now()
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "agent", Owner: "owner-a", Issuer: "issuer", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{internalphone.PhoneReadScope}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), agent)
	repo := deps.Accounts
	if err := repo.Create(ctx, internalphone.Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}
	if err := deps.Messages.Ingest(ctx, internalphone.Message{AccountID: "p1", MessageID: "g1", Sender: "22395", Body: "Your verification code is 482913", ReceivedUnixMS: time.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	h := Handler{Accounts: repo, Messages: deps.Messages, Codes: deps.Codes, Authorizer: deps.Authorizer, Setup: deps.setupStatus}
	resp, err := h.WaitForPhoneCode(ctx, connect.NewRequest(&phonev1.WaitForPhoneCodeRequest{AccountId: "p1", Purpose: "verification"}))
	if err != nil || !resp.Msg.Found || resp.Msg.Code != "482913" {
		t.Fatalf("wait code: %v %+v", err, resp)
	}
}

func TestRESTSetupStatusPublishedShape(t *testing.T) {
	deps := testDeps(t, "tok")
	router := mux.NewRouter()
	ModuleWithDeps(deps).Mount(router)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/channels/setup/status?kind=phone&platform=ios", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status code: %d (%s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, key := range []string{"kind", "platform", "steps", "messages_signed_in", "forwarding_enabled", "fda_granted", "last_message_at", "ready"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("published contract missing %q: %v", key, body)
		}
	}
	if body["platform"] != "ios" || body["kind"] != "phone" {
		t.Fatalf("platform/kind echoed wrong: %v", body)
	}
	if body["last_message_at"] != nil {
		t.Fatalf("last_message_at must be null when no message is captured: %v", body["last_message_at"])
	}
	steps, _ := body["steps"].([]any)
	if len(steps) == 0 {
		t.Fatal("no steps returned")
	}
	first, _ := steps[0].(map[string]any)
	for _, key := range []string{"id", "status", "detail"} {
		if _, ok := first[key]; !ok {
			t.Fatalf("step missing %q: %v", key, first)
		}
	}

	bad := httptest.NewRecorder()
	router.ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/api/v1/channels/setup/status?kind=phone&platform=windows", nil))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unknown platform should be rejected: %d", bad.Code)
	}
}

func TestRESTIngestRequiresTokenAndStores(t *testing.T) {
	deps := testDeps(t, "tok")
	router := mux.NewRouter()
	ModuleWithDeps(deps).Mount(router)
	if err := deps.Accounts.Create(context.Background(), internalphone.Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}

	payload := `{"platform":"ios","sender":"+15551234567","body":"Your verification code is 482913","received_at":"2026-12-30T10:00:00Z"}`
	unauth := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/channels/phone/inbound", strings.NewReader(payload))
	router.ServeHTTP(unauth, req)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("missing token should be rejected: %d", unauth.Code)
	}

	ok := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/channels/phone/inbound", strings.NewReader(payload))
	req.Header.Set("Authorization", "Bearer tok")
	router.ServeHTTP(ok, req)
	if ok.Code != http.StatusAccepted {
		t.Fatalf("authorized ingest failed: %d (%s)", ok.Code, ok.Body.String())
	}
	items, err := deps.Messages.Recent(context.Background(), "p1", 0, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("message not stored: %v %+v", err, items)
	}
}

// fakeSyncRelay stands in for the bridge relay in the handler test.
type fakeSyncRelay struct{ data string }

func (f fakeSyncRelay) Call(context.Context, internalphone.RelayRequest) (internalphone.RelayResult, error) {
	return internalphone.RelayResult{Outcome: internalphone.RelayOutcomeCompleted, Data: []byte(f.data)}, nil
}

func TestConnectSyncPhoneReader(t *testing.T) {
	deps := testDeps(t, "tok")
	now := time.Now()
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "agent", Owner: "owner-a", Issuer: "issuer", Source: identity.SourceAgentProvenance, Verified: true, Scopes: []string{internalphone.PhoneReadScope}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), agent)
	if err := deps.Accounts.Create(ctx, internalphone.Account{ID: "p1", Provider: "phone", ProviderAccountID: "+1", BindingID: "b1", Address: "+1"}); err != nil {
		t.Fatal(err)
	}

	// No node configured: the sync fails closed rather than guessing a node.
	unconfigured := Handler{Accounts: deps.Accounts, Messages: deps.Messages, Codes: deps.Codes, Sync: internalphone.SyncService{Accounts: deps.Accounts, Messages: deps.Messages, Statuses: deps.Statuses, Now: time.Now}, Authorizer: deps.Authorizer, Setup: deps.setupStatus}
	if _, err := unconfigured.SyncPhoneReader(ctx, connect.NewRequest(&phonev1.SyncPhoneReaderRequest{})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("unconfigured sync should fail closed: %v", err)
	}
	readerJSON := `{"diagnosis":{"reader_available":true,"messages_signed_in":true,"forwarding_enabled":true,"fda_granted":true,"last_message_unix_ms":1,"detail":"ready"},` +
		`"messages":[{"message_id":"GUID-1","source":"sms","sender":"22395","received_unix_ms":1,"body":"Your verification code is 482913","platform":"ios"}]}`
	h := Handler{
		Accounts: deps.Accounts, Messages: deps.Messages, Codes: deps.Codes,
		Sync: internalphone.SyncService{
			Relay: fakeSyncRelay{data: readerJSON}, Accounts: deps.Accounts,
			Messages: deps.Messages, Statuses: deps.Statuses, NodeID: "node-minimouse", Now: time.Now,
		},
		Authorizer: deps.Authorizer, Setup: deps.setupStatus,
	}
	resp, err := h.SyncPhoneReader(ctx, connect.NewRequest(&phonev1.SyncPhoneReaderRequest{Limit: 10}))
	if err != nil {
		t.Fatalf("sync reader: %v", err)
	}
	if resp.Msg.GetAccountId() != "p1" || resp.Msg.GetNodeId() != "node-minimouse" || resp.Msg.GetMessagesIngested() != 1 || !resp.Msg.GetReaderAvailable() {
		t.Fatalf("unexpected sync response: %+v", resp.Msg)
	}

	// The captured message is visible through the ordinary read surface.
	list, err := h.ListPhoneMessages(ctx, connect.NewRequest(&phonev1.ListPhoneMessagesRequest{AccountId: "p1", Limit: 10}))
	if err != nil || len(list.Msg.Messages) != 1 || list.Msg.Messages[0].GetMessageId() != "GUID-1" {
		t.Fatalf("captured message not listed: %v %+v", err, list.Msg)
	}

	// An account the channel cannot resolve is the caller's mistake.
	if _, err := h.SyncPhoneReader(ctx, connect.NewRequest(&phonev1.SyncPhoneReaderRequest{AccountId: "missing"})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unknown account should be invalid argument: %v", err)
	}
}
