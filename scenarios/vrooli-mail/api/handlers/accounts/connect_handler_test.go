package accounts

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts/accounts_v1connect"
	_ "modernc.org/sqlite"
	domain "vrooli-mail/internal/accounts"
	"vrooli-mail/internal/mailbox"
)

type fixturePolicy struct{}

func (fixturePolicy) CanReadAccount(_ context.Context, id string) (bool, error) {
	return id == "a", nil
}

func TestAccountTransportUsesDurableObjectGrant(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(domain.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := domain.NewSQLRepository(db)
	ctx := context.Background()
	if err := repo.Create(ctx, domain.Account{ID: "a", Provider: "gmail", ProviderAccountID: "one", BindingID: "binding-a"}); err != nil {
		t.Fatal(err)
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, Scopes: []string{readCapability}}
	if _, err := db.Exec(`INSERT INTO mail_account_read_grants VALUES (?, ?, ?, ?, ?, ?)`, "a", string(p.Kind), string(p.Source), p.Issuer, p.Subject, time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	_, handler := accountsconnect.NewAccountsServiceHandler(NewHandler(repo, VerifiedAuthority{Grants: domain.NewSQLGrantReader(db)}))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	}))
	defer server.Close()
	client := accountsconnect.NewAccountsServiceClient(server.Client(), server.URL)
	resp, err := client.ListAccounts(ctx, connect.NewRequest(&accountsv1.ListAccountsRequest{}))
	if err != nil || len(resp.Msg.Accounts) != 1 || resp.Msg.Accounts[0].Id != "a" {
		t.Fatalf("granted list: %+v, %v", resp, err)
	}
	if _, err := db.Exec(`DELETE FROM mail_account_read_grants`); err != nil {
		t.Fatal(err)
	}
	resp, err = client.ListAccounts(ctx, connect.NewRequest(&accountsv1.ListAccountsRequest{}))
	if err != nil || len(resp.Msg.Accounts) != 0 {
		t.Fatalf("revoked list: %+v, %v", resp, err)
	}
}

type fixtureAuthority struct{}

func (fixtureAuthority) Resolve(_ context.Context, headers http.Header) (domain.ReadAuthorizer, error) {
	if headers.Get("Authorization") != "fixture-verified" {
		return nil, errors.New("invalid identity")
	}
	return fixturePolicy{}, nil
}

func TestAccountTransportFiltersAndFailsClosed(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(domain.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := domain.NewSQLRepository(db)
	for _, a := range []domain.Account{
		{ID: "a", Provider: "gmail", ProviderAccountID: "one", BindingID: "binding-a"},
		{ID: "b", Provider: "gmail", ProviderAccountID: "two", BindingID: "binding-b"},
	} {
		if err := repo.Create(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	_, transport := accountsconnect.NewAccountsServiceHandler(NewHandler(repo, fixtureAuthority{}))
	server := httptest.NewServer(transport)
	defer server.Close()
	client := accountsconnect.NewAccountsServiceClient(server.Client(), server.URL)
	ctx := context.Background()
	if _, err := client.ListAccounts(ctx, connect.NewRequest(&accountsv1.ListAccountsRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous: %v", err)
	}
	req := connect.NewRequest(&accountsv1.ListAccountsRequest{})
	req.Header().Set("Authorization", "fixture-verified")
	resp, err := client.ListAccounts(ctx, req)
	if err != nil || len(resp.Msg.Accounts) != 1 || resp.Msg.Accounts[0].Id != "a" {
		t.Fatalf("list: %+v, %v", resp, err)
	}
	get := connect.NewRequest(&accountsv1.GetAccountRequest{AccountId: "b"})
	get.Header().Set("Authorization", "fixture-verified")
	if _, err := client.GetAccount(ctx, get); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("other account: %v", err)
	}
	_, closed := accountsconnect.NewAccountsServiceHandler(NewHandler(repo, nil))
	closedServer := httptest.NewServer(closed)
	defer closedServer.Close()
	closedClient := accountsconnect.NewAccountsServiceClient(closedServer.Client(), closedServer.URL)
	if _, err := closedClient.ListAccounts(ctx, connect.NewRequest(&accountsv1.ListAccountsRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("no resolver: %v", err)
	}
}

type transportBinding struct{ value domain.Binding }

func (b *transportBinding) Resolve(_ context.Context, owner, connection, binding string) (domain.Binding, error) {
	if owner != b.value.OwnerSubject || connection != b.value.ConnectionID || (binding != "" && binding != b.value.BindingID) {
		return domain.Binding{}, domain.ErrBindingUnavailable
	}
	return b.value, nil
}

func TestAccountRegistrationTransportRequiresHumanAndRebinds(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(domain.Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	person := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, Scopes: []string{"vrooli-mail:write", "vrooli-mail:read"}}
	binding := &transportBinding{value: domain.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "first", Provider: "gmail", ProviderAccountID: "provider-id", Address: "owner@example.test"}}
	registrar := &domain.Registrar{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	background := &domain.BackgroundGrantManager{DB: db, Bindings: binding, Now: func() time.Time { return now }}
	_, handler := accountsconnect.NewAccountsServiceHandler(NewHandler(domain.NewSQLRepository(db), nil).WithRegistrar(registrar).WithBackgroundGrants(background))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Fixture-Human") == "yes" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), person))
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := accountsconnect.NewAccountsServiceClient(server.Client(), server.URL)
	request := func() *connect.Request[accountsv1.RegisterAccountRequest] {
		return connect.NewRequest(&accountsv1.RegisterAccountRequest{ConnectionId: "connection", ReadGrantExpiresAtUnix: now.Add(time.Hour).Unix()})
	}
	if _, err := client.RegisterAccount(context.Background(), request()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous: %v", err)
	}
	reg := request()
	reg.Header().Set("X-Fixture-Human", "yes")
	result, err := client.RegisterAccount(context.Background(), reg)
	if err != nil || result.Msg.Account.GetBindingId() != "first" {
		t.Fatalf("register: %+v %v", result, err)
	}
	backgroundReq := connect.NewRequest(&accountsv1.GrantBackgroundRequest{AccountId: result.Msg.Account.Id, GrantId: "grant", AllowSync: true, ExpiresAtUnix: now.Add(30 * time.Minute).Unix()})
	if _, err = client.GrantBackground(context.Background(), backgroundReq); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous background grant: %v", err)
	}
	backgroundReq.Header().Set("X-Fixture-Human", "yes")
	if _, err = client.GrantBackground(context.Background(), backgroundReq); err != nil {
		t.Fatalf("background grant: %v", err)
	}
	revokeBackground := connect.NewRequest(&accountsv1.RevokeBackgroundRequest{AccountId: result.Msg.Account.Id})
	revokeBackground.Header().Set("X-Fixture-Human", "yes")
	if _, err = client.RevokeBackground(context.Background(), revokeBackground); err != nil {
		t.Fatalf("background revoke: %v", err)
	}
	recovery := connect.NewRequest(&accountsv1.ListRecoveryAccountsRequest{})
	if _, err = client.ListRecoveryAccounts(context.Background(), recovery); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous recovery: %v", err)
	}
	recovery.Header().Set("X-Fixture-Human", "yes")
	list, err := client.ListRecoveryAccounts(context.Background(), recovery)
	if err != nil || len(list.Msg.Accounts) != 1 || list.Msg.Accounts[0].BindingId != "first" {
		t.Fatalf("recovery: %+v %v", list, err)
	}
	renew := connect.NewRequest(&accountsv1.RenewReadGrantRequest{AccountId: result.Msg.Account.Id, ExpiresAtUnix: now.Add(2 * time.Hour).Unix()})
	if _, err = client.RenewReadGrant(context.Background(), renew); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous renewal: %v", err)
	}
	renew.Header().Set("X-Fixture-Human", "yes")
	receipt, err := client.RenewReadGrant(context.Background(), renew)
	if err != nil || receipt.Msg.ExpiresAtUnix != renew.Msg.ExpiresAtUnix {
		t.Fatalf("renewal: %+v %v", receipt, err)
	}
	binding.value.BindingID = "second"
	rebind := connect.NewRequest(&accountsv1.RebindAccountRequest{AccountId: result.Msg.Account.Id, ConnectionId: "connection", ExpectedBindingId: "first", ReadGrantExpiresAtUnix: now.Add(time.Hour).Unix()})
	rebind.Header().Set("X-Fixture-Human", "yes")
	rebound, err := client.RebindAccount(context.Background(), rebind)
	if err != nil || rebound.Msg.Account.Id != result.Msg.Account.Id || rebound.Msg.Account.BindingId != "second" {
		t.Fatalf("rebind: %+v %v", rebound, err)
	}
	if _, err = client.RebindAccount(context.Background(), rebind); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("stale binding: %v", err)
	}
}

type syncGrantFixture struct{}

func (syncGrantFixture) CanRead(context.Context, identity.Principal, string) (bool, error) {
	return true, nil
}

type syncAccountFixture struct{}

func (syncAccountFixture) Get(_ context.Context, id string) (domain.Account, error) {
	return domain.Account{ID: id, BindingID: "binding"}, nil
}

type syncStateFixture struct{}

func (syncStateFixture) Load(context.Context, string, string) (mailbox.State, error) {
	return mailbox.State{Phase: "full"}, nil
}

type syncEngineFixture struct{ calls int }

func (e *syncEngineFixture) Begin(context.Context, string) (mailbox.State, error) {
	e.calls++
	return mailbox.State{Phase: "full", ReconcileFull: true}, nil
}
func (e *syncEngineFixture) BeginIncremental(context.Context, string) (mailbox.State, error) {
	e.calls++
	return mailbox.State{Phase: "catchup"}, nil
}
func (e *syncEngineFixture) Step(context.Context, string) (mailbox.State, error) {
	e.calls++
	return mailbox.State{Phase: "catchup", CapturedCount: 5}, nil
}
func (e *syncEngineFixture) CatchUpStep(context.Context, string) (mailbox.State, error) {
	e.calls++
	return mailbox.State{Phase: "idle"}, nil
}
func TestSyncTransportRequiresHumanAndPerformsOneStep(t *testing.T) {
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: now.Add(time.Hour)}
	engine := &syncEngineFixture{}
	svc := &mailbox.Service{Accounts: syncAccountFixture{}, Grants: syncGrantFixture{}, Engine: engine, States: syncStateFixture{}, Now: func() time.Time { return now }}
	_, handler := accountsconnect.NewAccountsServiceHandler(NewHandler(nil, nil).WithSync(svc))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Fixture-Human") == "yes" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := accountsconnect.NewAccountsServiceClient(server.Client(), server.URL)
	ctx := context.Background()
	req := connect.NewRequest(&accountsv1.StartSyncRequest{AccountId: "account", Mode: "full"})
	if _, err := client.StartSync(ctx, req); connect.CodeOf(err) != connect.CodePermissionDenied || engine.calls != 0 {
		t.Fatalf("anonymous %v calls=%d", err, engine.calls)
	}
	req = connect.NewRequest(&accountsv1.StartSyncRequest{AccountId: "account", Mode: "full"})
	req.Header().Set("X-Fixture-Human", "yes")
	start, err := client.StartSync(ctx, req)
	if err != nil || start.Msg.Phase != "full" || !start.Msg.ReconcilingFullScan || engine.calls != 1 {
		t.Fatalf("start %+v %v", start, err)
	}
	step := connect.NewRequest(&accountsv1.AdvanceSyncRequest{AccountId: "account"})
	step.Header().Set("X-Fixture-Human", "yes")
	result, err := client.AdvanceSync(ctx, step)
	if err != nil || result.Msg.Phase != "catchup" || result.Msg.CapturedCount != 5 || engine.calls != 2 {
		t.Fatalf("advance %+v %v calls=%d", result, err, engine.calls)
	}
}
