package googleauth

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"
)

type memoryAttempts struct {
	mu    sync.Mutex
	items map[[32]byte]Attempt
	fail  bool
}

func (s *memoryAttempts) Create(_ context.Context, a Attempt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("failed")
	}
	s.items[a.StateDigest] = a
	return nil
}

func (s *memoryAttempts) Claim(_ context.Context, key [32]byte, owner string, now time.Time) (Attempt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.items[key]
	if !ok || a.Owner != owner || !now.Before(a.ExpiresAt) {
		return Attempt{}, ErrAttemptUnavailable
	}
	delete(s.items, key)
	return a, nil
}

type memoryVault struct{ values map[string]string }

type fixtureProfiles struct{ profile Profile }

func (f *fixtureProfiles) ResolveProfile(_ context.Context, owner, id string) (Profile, error) {
	if owner != "owner" || id != "profile" {
		return Profile{}, errors.New("unknown profile")
	}
	return f.profile, nil
}

func (v *memoryVault) Store(_ context.Context, id, value string) (string, error) {
	v.values[id] = value
	return id, nil
}
func (v *memoryVault) Delete(_ context.Context, ref string) error { delete(v.values, ref); return nil }

func TestAttemptBindsOwnerAndClaimsOnlyOnce(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := &memoryAttempts{items: map[[32]byte]Attempt{}}
	vault := &memoryVault{values: map[string]string{}}
	p := Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test/callback"}
	profiles := &fixtureProfiles{profile: p}
	m := AttemptManager{Attempts: store, Vault: vault, Profiles: profiles, Now: func() time.Time { return now }}
	started, err := m.StartWithPermissions(context.Background(), "owner", "profile", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	state := u.Query().Get("state")
	if state == "" || vault.values[started.AttemptID] == "" {
		t.Fatal("attempt material missing")
	}
	if _, err := m.ClaimCallback(context.Background(), "other", state); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("different owner claimed attempt: %v", err)
	}
	a, err := m.ClaimCallback(context.Background(), "owner", state)
	if err != nil || a.Owner != "owner" || a.ProfileID != "profile" || a.ID != started.AttemptID {
		t.Fatalf("claim: %+v %v", a, err)
	}
	if _, err := m.ClaimCallback(context.Background(), "owner", state); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("replay: %v", err)
	}
	started, err = m.StartWithPermissions(context.Background(), "owner", "profile", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ = url.Parse(started.AuthorizationURL)
	now = now.Add(10 * time.Minute)
	if _, err := m.ClaimCallback(context.Background(), "owner", u.Query().Get("state")); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("expired: %v", err)
	}
}

func TestAttemptRejectsChangedProfile(t *testing.T) {
	store := &memoryAttempts{items: map[[32]byte]Attempt{}}
	vault := &memoryVault{values: map[string]string{}}
	p := Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test/callback"}
	profiles := &fixtureProfiles{profile: p}
	m := AttemptManager{Attempts: store, Vault: vault, Profiles: profiles, Now: time.Now}
	started, err := m.StartWithPermissions(context.Background(), "owner", "profile", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(started.AuthorizationURL)
	profiles.profile.RedirectURI = "https://example.test/changed"
	if _, err := m.ClaimCallback(context.Background(), "owner", u.Query().Get("state")); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("changed profile: %v", err)
	}
	if len(vault.values) != 0 {
		t.Fatal("stale verifier not removed")
	}
}

func TestAttemptRejectsRotatedClientSecret(t *testing.T) {
	store := &memoryAttempts{items: map[[32]byte]Attempt{}}
	vault := &memoryVault{values: map[string]string{}}
	profiles := &fixtureProfiles{profile: Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test/callback"}}
	m := AttemptManager{Attempts: store, Vault: vault, Profiles: profiles, Now: time.Now}
	started, err := m.StartWithPermissions(context.Background(), "owner", "profile", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(started.AuthorizationURL)
	profiles.profile.ClientSecretVersion = "v2"
	if _, err := m.ClaimCallback(context.Background(), "owner", u.Query().Get("state")); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("rotated secret: %v", err)
	}
	if len(vault.values) != 0 {
		t.Fatal("stale verifier not removed")
	}
}

func TestAttemptCreateFailureCleansVerifier(t *testing.T) {
	store := &memoryAttempts{items: map[[32]byte]Attempt{}, fail: true}
	vault := &memoryVault{values: map[string]string{}}
	p := Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test/callback"}
	m := AttemptManager{Attempts: store, Vault: vault, Profiles: &fixtureProfiles{profile: p}, Now: time.Now}
	if _, err := m.StartWithPermissions(context.Background(), "owner", "profile", false, false, false); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("start: %v", err)
	}
	if len(vault.values) != 0 {
		t.Fatal("verifier was not cleaned up")
	}
}
