package sessions

import (
	"context"
	"errors"
	"testing"

	"scenario-authenticator/internal/authcrypto"
	"scenario-authenticator/internal/redisstate"
)

type refreshMarkerFailureStore struct {
	redisstate.Store
	key string
	err error
}

func (s refreshMarkerFailureStore) Get(ctx context.Context, key string) (string, bool, error) {
	if key == s.key {
		return "", false, s.err
	}
	return s.Store.Get(ctx, key)
}

func TestRotateRefreshPropagatesUnavailableReplayMarkerAndReconcilesOnRecovery(t *testing.T) {
	ctx := context.Background()
	store := redisstate.NewMemory()
	manager := NewManager(store, nil)
	original, err := manager.IssueRefresh(ctx, "user-1", "scenario-authenticator:default")
	if err != nil {
		t.Fatal(err)
	}
	familyID, _, err := manager.RefreshFamilyForToken(ctx, original)
	if err != nil {
		t.Fatal(err)
	}
	hash := authcrypto.HashToken(original)
	if err := store.Del(ctx, refreshKey(hash)); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(ctx, refreshUsedKey(hash), familyID, refreshTTL); err != nil {
		t.Fatal(err)
	}

	providerLoss := errors.New("injected replay-marker provider outage")
	unavailable := NewManager(refreshMarkerFailureStore{Store: store, key: refreshUsedKey(hash), err: providerLoss}, nil)
	if _, _, _, err := unavailable.RotateRefresh(ctx, original); !errors.Is(err, providerLoss) {
		t.Fatalf("rotation during marker loss = %v, want provider error", err)
	}
	if _, _, _, err := manager.RotateRefresh(ctx, original); !errors.Is(err, ErrRefreshReuse) {
		t.Fatalf("rotation after marker provider recovery = %v, want replay rejection", err)
	}
}
