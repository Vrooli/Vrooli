package mfa

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
	mfav1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/mfa"
	"scenario-authenticator/handlers/auth"
	"scenario-authenticator/handlers/jwks"
	"scenario-authenticator/internal/accounts"
	"scenario-authenticator/internal/audit"
	"scenario-authenticator/internal/authcrypto"
	intmfa "scenario-authenticator/internal/mfa"
	"scenario-authenticator/internal/realm"
	"scenario-authenticator/internal/redisstate"
	"scenario-authenticator/internal/sessions"
)

// TestHubFixture is started only by the isolated cross-scenario regression. It
// exposes real authenticator handlers and test-only credentials over loopback.
func TestHubFixture(t *testing.T) {
	path := os.Getenv("HUB_AUTH_FIXTURE_FILE")
	if path == "" {
		t.Skip("cross-scenario fixture")
	}
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(accounts.Schema), apidb.SchemaProviderFunc(audit.Schema), apidb.SchemaProviderFunc(intmfa.Schema)); err != nil {
		t.Fatal(err)
	}
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keys := authcrypto.NewKeysFromPair(privateKey, &privateKey.PublicKey)
	clk := schedule.System()
	repo := accounts.NewSQLiteRepository(db, clk)
	logger := audit.NewSQLiteLogger(db, clk)
	store, err := intmfa.NewStore(db, keys.StorageKey("mfa-seeds"), clk)
	if err != nil {
		t.Fatal(err)
	}
	signer := authcrypto.NewSigner(keys, authcrypto.SignerConfig{Issuer: realm.Issuer})
	svc := accounts.NewService(accounts.ServiceConfig{Repo: repo, Signer: signer, Sessions: sessions.NewManager(redisstate.NewMemory(), nil), Audit: logger, MachineBindings: repo.(accounts.MachineBindingStore), MFA: store, Clock: clk})
	ah := auth.NewConnectHandler(auth.Deps{Service: svc})
	mh := NewConnectHandler(Deps{Accounts: svc, Store: store, Audit: logger})
	registered, err := ah.Register(accounts.WithOwnerPresent(ctx), connect.NewRequest(&accountsv1.RegisterRequest{Email: "owner@example.test", Password: "Passw0rd"}))
	if err != nil {
		t.Fatal(err)
	}
	started, err := mh.BeginEnrollment(ctx, connect.NewRequest(&mfav1.BeginEnrollmentRequest{AccessToken: registered.Msg.Tokens.AccessToken}))
	if err != nil {
		t.Fatal(err)
	}
	uri, err := url.Parse(started.Msg.ProvisioningUri)
	if err != nil {
		t.Fatal(err)
	}
	code, err := intmfa.Code(uri.Query().Get("secret"), clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := mh.ConfirmEnrollment(ctx, connect.NewRequest(&mfav1.ConfirmEnrollmentRequest{AccessToken: registered.Msg.Tokens.AccessToken, EnrollmentId: started.Msg.EnrollmentId, TotpCode: code}))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	route, handler := accountsconnect.NewAccountsServiceHandler(ah)
	mux.Handle(route, handler)
	mux.Handle(jwks.Path, jwks.NewHandler(keys))
	server := httptest.NewServer(mux)
	defer server.Close()
	data, err := json.Marshal(struct {
		URL      string
		Account  string
		Recovery []string
	}{server.URL, registered.Msg.Account.Id, confirmed.Msg.RecoveryCodes})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	// The parent removes the ready file at cleanup; bound the lifetime if it crashes.
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}
