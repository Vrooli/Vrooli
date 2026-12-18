package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	_ "modernc.org/sqlite"
)

type mailPairVerifier struct{ valid bool }

func (*mailPairVerifier) Verify(string) (*cliutil.VerifyResult, error) {
	return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run", Subject: "owner", ExpiresAt: time.Now().Add(time.Hour).Unix()}}, nil
}
func (v *mailPairVerifier) VerifyPair(context.Context, string, string) (*cliutil.VerifyPairResult, error) {
	if !v.valid {
		return &cliutil.VerifyPairResult{Error: "revoked"}, nil
	}
	expires := time.Now().Add(time.Hour)
	grant, _ := json.Marshal(identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"mail.message.read"}, Targets: []string{"vrooli-mail:account/a"}, ExpiresAt: expires})
	return &cliutil.VerifyPairResult{Valid: true, Operation: &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run", Subject: "owner", Scopes: []string{"vrooli-mail:read"}, ExpiresAt: expires.Unix(), Meta: map[string]string{"operation_grant": string(grant)}}}}, nil
}

func TestPairedOperationProofThroughMailIngress(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','provider','binding','owner','owner@example.test'); INSERT INTO mail_account_bindings VALUES ('a','owner','connection','binding')`); err != nil {
		t.Fatal(err)
	}
	resolver := &registrationBindingFixture{available: true, binding: Binding{OwnerSubject: "owner", ConnectionID: "connection", BindingID: "binding", Provider: "gmail", ProviderAccountID: "provider", Address: "owner@example.test"}}
	grants := BindingAwareGrants{Local: NewSQLGrantReader(db), DB: db, Bindings: resolver}
	verifier := &mailPairVerifier{valid: true}
	handler := provenance.Middleware(verifier)(authn.Middleware(authn.Config{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		account := r.URL.Query().Get("account")
		p, err := RequireAccountCapability(r.Context(), "vrooli-mail:read", "mail.message.read", account)
		if err != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		allowed, err := grants.CanRead(r.Context(), p, account)
		if err != nil || !allowed {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	request := func(account string) int {
		req := httptest.NewRequest(http.MethodGet, "http://localhost/?account="+account, nil)
		req.Header.Set(cliutil.HeaderAgentIdentityToken, "baseline")
		req.Header.Set(cliutil.HeaderAgentOperationToken, "operation")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response.Code
	}
	if got := request("a"); got != http.StatusNoContent {
		t.Fatalf("valid pair: %d", got)
	}
	if got := request("b"); got != http.StatusForbidden {
		t.Fatalf("wrong account: %d", got)
	}
	verifier.valid = false
	if got := request("a"); got != http.StatusForbidden {
		t.Fatalf("revoked pair: %d", got)
	}
}
