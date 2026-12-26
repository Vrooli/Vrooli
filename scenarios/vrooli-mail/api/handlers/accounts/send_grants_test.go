package accounts

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts/accounts_v1connect"
	_ "modernc.org/sqlite"
	domain "vrooli-mail/internal/accounts"
)

type sendBindingFixture struct{ binding domain.Binding }

func (f sendBindingFixture) Resolve(_ context.Context, owner, connection, binding string) (domain.Binding, error) {
	if owner != f.binding.OwnerSubject || connection != f.binding.ConnectionID || (binding != "" && binding != f.binding.BindingID) {
		return domain.Binding{}, domain.ErrBindingUnavailable
	}
	return f.binding, nil
}

type sendProviderFixture struct{}

func (sendProviderFixture) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }
func (sendProviderFixture) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	subject := ""
	switch r.Header.Get("Authorization") {
	case "Bearer owner":
		subject = "owner"
	case "Bearer other":
		subject = "other"
	case "":
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceScenarioAuthenticator)
	default:
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, identity.SourceScenarioAuthenticator)
	}
	return identity.Principal{Kind: identity.ActorHuman, Subject: subject, Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: time.Now().Add(time.Hour)}, nil
}
func TestSendGrantHTTPRequiresOwnerAndExplicitVerifiedAddress(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "mail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(domain.Schema()); err != nil {
		t.Fatal(err)
	}
	binding := sendBindingFixture{binding: domain.Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "google-sub", Address: "owner@example.test", SendEnabled: true}}
	owner := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:write"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), owner)
	account, err := (domain.Registrar{DB: db, Bindings: binding, Now: time.Now}).Register(ctx, "connection", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	mgr := &domain.SendGrantManager{DB: db, Bindings: binding, Verifier: domain.PrimarySenderVerifierFunc(func(context.Context, string) (string, error) { return "owner@example.test", nil }), Now: time.Now}
	_, handler := accountsconnect.NewAccountsServiceHandler(NewHandler(nil, nil).WithSendGrants(mgr).WithDraftGrants(&domain.DraftGrantManager{DB: db, Bindings: binding, Now: time.Now}))
	server := httptest.NewServer(authn.Middleware(authn.Config{Providers: []authn.Provider{sendProviderFixture{}}})(handler))
	defer server.Close()
	client := accountsconnect.NewAccountsServiceClient(server.Client(), server.URL)
	call := func(token, address string) error {
		req := connect.NewRequest(&accountsv1.GrantSendRequest{AccountId: account.ID, ConfirmedAddress: address, ExpiresAtUnix: time.Now().Add(20 * time.Minute).Unix()})
		if token != "" {
			req.Header().Set("Authorization", "Bearer "+token)
		}
		_, err := client.GrantSend(context.Background(), req)
		return err
	}
	for _, token := range []string{"", "other", "invalid"} {
		if err = call(token, account.Address); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("%s: %v", token, err)
		}
	}
	if err = call("owner", "wrong@example.test"); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("wrong address: %v", err)
	}
	if err = call("owner", account.Address); err != nil {
		t.Fatal(err)
	}
	draftReq := connect.NewRequest(&accountsv1.GrantDraftRequest{AccountId: account.ID, ExpiresAtUnix: time.Now().Add(20 * time.Minute).Unix()})
	draftReq.Header().Set("Authorization", "Bearer other")
	if _, err = client.GrantDraft(context.Background(), draftReq); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("other owner draft grant: %v", err)
	}
	draftReq = connect.NewRequest(&accountsv1.GrantDraftRequest{AccountId: account.ID, ExpiresAtUnix: time.Now().Add(20 * time.Minute).Unix()})
	draftReq.Header().Set("Authorization", "Bearer owner")
	if _, err = client.GrantDraft(context.Background(), draftReq); err != nil {
		t.Fatal(err)
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run-1", Owner: "owner", Source: identity.SourceAgentProvenance, Verified: true}
	if ok, err := domain.NewSQLGrantReader(db).CanSend(context.Background(), owner, account.ID); err != nil || !ok {
		t.Fatalf("grant %v %v", ok, err)
	}
	if ok, err := domain.NewSQLGrantReader(db).CanSend(context.Background(), agent, account.ID); err != nil || ok {
		t.Fatalf("owner grant authorized agent %v %v", ok, err)
	}
	if ok, err := domain.NewSQLGrantReader(db).CanDraft(context.Background(), owner, account.ID); err != nil || !ok {
		t.Fatalf("draft grant %v %v", ok, err)
	}
	revokeDraft := connect.NewRequest(&accountsv1.RevokeDraftRequest{AccountId: account.ID})
	revokeDraft.Header().Set("Authorization", "Bearer owner")
	if _, err = client.RevokeDraft(context.Background(), revokeDraft); err != nil {
		t.Fatal(err)
	}
	if ok, err := domain.NewSQLGrantReader(db).CanDraft(context.Background(), owner, account.ID); err != nil || ok {
		t.Fatalf("revoked draft %v %v", ok, err)
	}
	req := connect.NewRequest(&accountsv1.RevokeSendRequest{AccountId: account.ID})
	req.Header().Set("Authorization", "Bearer owner")
	if _, err = client.RevokeSend(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if ok, err := domain.NewSQLGrantReader(db).CanSend(context.Background(), owner, account.ID); err != nil || ok {
		t.Fatalf("revoked %v %v", ok, err)
	}
}
