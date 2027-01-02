package owner_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"scenario-authenticator/internal/authorization"
	"scenario-authenticator/internal/realm"
	"strings"
	"testing"

	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"

	"scenario-authenticator/handlers/auth"
	"scenario-authenticator/handlers/owner"
	"scenario-authenticator/internal/accounts"
	"scenario-authenticator/internal/authcrypto"
	"scenario-authenticator/internal/redisstate"
	"scenario-authenticator/internal/sessions"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/browsersession"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
)

// An app's sign-in forwards what a browser sent, so a caller from the network
// chooses those headers. The authenticator, not the door, decides what they are
// worth: made-up ones make no account.
func TestAMadeUpProofSentThroughAnAppsDoorMakesNoAccount(t *testing.T) {
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(context.Background(), db,
		apidb.SchemaProviderFunc(accounts.Schema), apidb.SchemaProviderFunc(authorization.Schema),
	); err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	repo := accounts.NewSQLiteRepository(db, schedule.System())
	service := accounts.NewService(accounts.ServiceConfig{
		Repo: repo, Signer: authcrypto.NewSigner(authcrypto.NewKeysFromPair(key, &key.PublicKey), authcrypto.SignerConfig{Issuer: realm.Issuer}),
		Sessions: sessions.NewManager(redisstate.NewMemory(), nil), Clock: schedule.System(),
		Authorization: authorization.NewService(repo.(authorization.ScopeStore), nil),
	})
	accessProvider := authn.NewManagedCloudflareProvider("web-console")
	proofs := owner.Handler{Accounts: service, Proofs: []authn.Config{
		{Providers: []authn.Provider{accessProvider}},
		{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("desktop-session")}},
	}}
	mux := http.NewServeMux()
	mux.Handle(accountsconnect.NewAccountsServiceHandler(auth.NewConnectHandler(auth.Deps{Service: service})))
	mux.Handle(owner.Path, proofs)
	server := httptest.NewServer(proofs.Presence(mux))
	t.Cleanup(server.Close)

	door := browsersession.NewDoor(authn.Config{}, "scenario-authenticator:write")
	door.Authenticator = func(context.Context) (string, error) { return server.URL, nil }
	door.Edge.Accounts = func(context.Context) (browsersession.Accounts, error) {
		return accountsconnect.NewAccountsServiceClient(server.Client(), server.URL), nil
	}
	make := func(name, value string) {
		r := httptest.NewRequest(http.MethodPost, browsersession.DoorPath+"account", strings.NewReader(`{"email":"o@example.test","password":"Passw0rd"}`))
		r.RemoteAddr = "203.0.113.9:4000"
		r.Header.Set("Content-Type", "application/json")
		if name != "" {
			r.Header.Set(name, value)
		}
		door.ServeHTTP(httptest.NewRecorder(), r)
	}
	has := func() bool {
		got, err := service.HasAccounts(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	for _, sent := range [][2]string{{}, {"X-Vrooli-Local-Session", "guessed"}, {"Cf-Access-Jwt-Assertion", "made-up"}, {"Authorization", "Bearer desktop-session"}} {
		make(sent[0], sent[1])
		if has() {
			t.Fatalf("%q made the first account", sent[0])
		}
	}
	make("X-Vrooli-Local-Session", "desktop-session")
	if !has() {
		t.Fatal("the desktop app could not make the first account")
	}
}
