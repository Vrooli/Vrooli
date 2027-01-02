package accounts

import (
	"context"
	"errors"
	"testing"
	"time"

	"scenario-authenticator/internal/authcrypto"
	"scenario-authenticator/internal/authorization"
	"scenario-authenticator/internal/redisstate"
	"scenario-authenticator/internal/sessions"
)

type unavailableRefreshState struct {
	redisstate.Store
	getFailure error
}

func (s *unavailableRefreshState) Get(ctx context.Context, key string) (string, bool, error) {
	if s.getFailure != nil {
		return "", false, s.getFailure
	}
	return s.Store.Get(ctx, key)
}

func TestRefreshStateLossKeepsRefreshTokenUsableAfterProviderReturns(t *testing.T) {
	ctx := context.Background()
	repo, _ := newRepo(t)
	account, err := repo.Create(ctx, CreateInput{RealmID: "default", Email: "refresh-recovery@example.test", PasswordHash: "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	keys, err := authcrypto.LoadOrGenerate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := &unavailableRefreshState{Store: redisstate.NewMemory()}
	manager := sessions.NewManager(store, nil)
	service := NewService(ServiceConfig{
		Repo:          repo,
		Signer:        authcrypto.NewSigner(keys, authcrypto.SignerConfig{Issuer: "scenario-authenticator", Expiry: time.Hour}),
		Sessions:      manager,
		Authorization: authorization.NewService(repo.(authorization.ScopeStore), nil),
	})
	original, err := manager.IssueRefresh(ctx, account.ID, "scenario-authenticator:default")
	if err != nil {
		t.Fatal(err)
	}

	providerLoss := errors.New("injected refresh-state provider outage")
	store.getFailure = providerLoss
	_, refreshErr := service.Refresh(ctx, original, RequestMeta{})
	if !errors.Is(refreshErr, ErrRefreshUnavailable) || !errors.Is(refreshErr, providerLoss) {
		t.Fatalf("refresh during provider loss = %v, want the provider failure to remain retryable", refreshErr)
	}
	if errors.Is(refreshErr, ErrRefreshRejected) {
		t.Fatal("provider loss was misclassified as an invalid refresh token")
	}

	store.getFailure = nil
	recovered, err := service.Refresh(ctx, original, RequestMeta{})
	if err != nil {
		t.Fatalf("retry original refresh token after provider recovery: %v", err)
	}
	if recovered.RefreshToken == "" || recovered.RefreshToken == original || recovered.AccessToken == "" {
		t.Fatal("recovered refresh did not rotate the original token into a session")
	}
}
