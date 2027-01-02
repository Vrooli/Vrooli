package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"

	"connectrpc.com/connect"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	"scenario-authenticator/internal/accounts"
	"scenario-authenticator/internal/audit"
	"scenario-authenticator/internal/authcrypto"
	"scenario-authenticator/internal/authorization"
	"scenario-authenticator/internal/redisstate"
	"scenario-authenticator/internal/sessions"
)

type refreshOutageState struct {
	redisstate.Store
	failure error
}

func (s *refreshOutageState) Get(ctx context.Context, key string) (string, bool, error) {
	if s.failure != nil {
		return "", false, s.failure
	}
	return s.Store.Get(ctx, key)
}

func TestRefreshStateProviderLossReturnsUnavailableAndRetainsTokenForRecovery(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db,
		apidb.SchemaProviderFunc(accounts.Schema),
		apidb.SchemaProviderFunc(audit.Schema),
		apidb.SchemaProviderFunc(authorization.Schema),
	); err != nil {
		t.Fatal(err)
	}
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer := authcrypto.NewSigner(authcrypto.NewKeysFromPair(privateKey, &privateKey.PublicKey), authcrypto.SignerConfig{Issuer: "scenario-authenticator"})
	clock := schedule.System()
	repo := accounts.NewSQLiteRepository(db, clock)
	auditLog := audit.NewSQLiteLogger(db, clock)
	state := &refreshOutageState{Store: redisstate.NewMemory()}
	service := accounts.NewService(accounts.ServiceConfig{
		Repo: repo, Signer: signer, Sessions: sessions.NewManager(state, nil),
		Audit: auditLog, Authorization: authorization.NewService(repo.(authorization.ScopeStore), auditLog),
		MachineBindings: repo.(accounts.MachineBindingStore), Clock: clock,
	})
	handler := NewConnectHandler(Deps{Service: service})
	registered, err := handler.Register(accounts.WithOwnerPresent(ctx), connect.NewRequest(&accountsv1.RegisterRequest{Email: "refresh-recovery@example.test", Password: "FixturePassw0rd!"}))
	if err != nil {
		t.Fatal("register fixture account")
	}
	original := registered.Msg.GetTokens().GetRefreshToken()
	if original == "" {
		t.Fatal("registration returned no refresh token")
	}

	state.failure = errors.New("injected hot-state provider outage")
	if _, err := handler.Refresh(ctx, connect.NewRequest(&accountsv1.RefreshRequest{RefreshToken: original})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("refresh during provider loss code = %s, want unavailable", connect.CodeOf(err))
	}

	state.failure = nil
	recovered, err := handler.Refresh(ctx, connect.NewRequest(&accountsv1.RefreshRequest{RefreshToken: original}))
	if err != nil {
		t.Fatalf("retry same refresh token after provider recovery: %v", err)
	}
	rotated := recovered.Msg.GetTokens().GetRefreshToken()
	if rotated == "" || rotated == original || recovered.Msg.GetTokens().GetAccessToken() == "" {
		t.Fatal("refresh recovery did not return a new authenticated session")
	}
}
