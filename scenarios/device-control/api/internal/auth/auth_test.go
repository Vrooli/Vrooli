package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/stretchr/testify/require"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	_ "modernc.org/sqlite"
)

type fakeResolver struct {
	value        string
	identity     string
	field        string
	status       ProviderStatus
	err          error
	resolveCalls int
}

type memoryAuthorityStore struct {
	mu     sync.Mutex
	values map[string]string
}

func (s *memoryAuthorityStore) Put(service, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = make(map[string]string)
	}
	s.values[service+"\x00"+key] = value
	return nil
}

func (s *memoryAuthorityStore) Get(service, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.values[service+"\x00"+key]
	if !ok {
		return "", credentialauthority.ErrNotFound
	}
	return value, nil
}

func (s *memoryAuthorityStore) Delete(service, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, service+"\x00"+key)
	return nil
}

func (f *fakeResolver) Provision(_ context.Context, identity, field, value string) error {
	f.identity, f.field = identity, field
	f.value, f.status.Configured = value, true
	return nil
}

func (f *fakeResolver) Resolve(_ context.Context, identity, field string) (string, error) {
	f.identity, f.field = identity, field
	f.resolveCalls++
	return f.value, f.err
}
func (f *fakeResolver) Delete(context.Context, string, string) error          { f.value = ""; return nil }
func (f *fakeResolver) Status(context.Context, string, string) ProviderStatus { return f.status }

type fakeUnlocker struct {
	request strategy.UnlockRequest
	result  strategy.UnlockResult
}

func (f *fakeUnlocker) Unlock(_ context.Context, request strategy.UnlockRequest) (strategy.UnlockResult, error) {
	f.request = request
	return f.result, nil
}

func testProfile() Profile {
	return Profile{ID: "profile-1", DeviceID: "android-test", Method: MethodPIN, CredentialIdentity: CredentialNamespace + "android-test/profile-1", CredentialField: "unlock", Verification: "fresh_lock_state_unlocked"}
}

func TestRoutedGuestReachTokenUsesCredentialAuthority(t *testing.T) {
	resolver := &fakeResolver{status: ProviderStatus{Provider: "fake", ProviderState: "available"}}
	store, err := NewStore(nil, resolver)
	require.NoError(t, err)
	require.NoError(t, store.SaveRoutedGuestReachToken(context.Background(), "guest-reach-123", "reach-token-fixture"))
	require.Equal(t, "reach-token-fixture", resolver.value)
	require.NotContains(t, resolver.identity, "guest-reach-123")
	require.Equal(t, routedGuestReachField, resolver.field)
	loaded, err := store.LoadRoutedGuestReachToken(context.Background(), "guest-reach-123")
	require.NoError(t, err)
	require.Equal(t, "reach-token-fixture", loaded)
	require.NoError(t, store.DeleteRoutedGuestReachToken(context.Background(), "guest-reach-123"))
	require.Empty(t, resolver.value)
}

func TestProfilePersistenceNeverStoresCredentialMaterial(t *testing.T) {
	db, err := sql.Open("sqlite", "file:auth-profile-test?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	resolver := &fakeResolver{status: ProviderStatus{Provider: "fake", ProviderState: "available"}}
	_, err = db.ExecContext(t.Context(), Schema())
	require.NoError(t, err)
	store, err := NewStore(db, resolver)
	require.NoError(t, err)
	profile, err := store.Create(context.Background(), testProfile())
	require.NoError(t, err)
	_, err = store.Provision(context.Background(), profile.ID, strings.NewReader("runtime-only-fixture"))
	require.NoError(t, err)
	rows, err := db.Query(`SELECT id, device_id, method, credential_identity, credential_field, verification, status FROM device_control_auth_profiles`)
	require.NoError(t, err)
	defer rows.Close()
	var values []string
	for rows.Next() {
		var v [7]string
		require.NoError(t, rows.Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6]))
		values = append(values, v[:]...)
	}
	require.NotContains(t, values, "runtime-only-fixture")
}

func TestAuthorityResolverProvisionActivatesVersionedCredential(t *testing.T) {
	authority, err := credentialauthority.NewAuthority(&memoryAuthorityStore{})
	require.NoError(t, err)
	resolver := authorityResolver{authority: authority}
	identity := CredentialNamespace + "android-test"

	require.NoError(t, resolver.Provision(context.Background(), identity, "pin", "fixture-pin"))

	parsed, err := credentialauthority.ParseIdentity(identity)
	require.NoError(t, err)
	status := authority.Status(parsed, "pin")
	require.True(t, status.Configured)
	require.NotEmpty(t, status.Version)
	require.Empty(t, status.ProviderDetail)
	value, err := resolver.Resolve(context.Background(), identity, "pin")
	require.NoError(t, err)
	require.Equal(t, "fixture-pin", value)
}

func TestPairingCertificateUsesCredentialAuthority(t *testing.T) {
	resolver := &fakeResolver{status: ProviderStatus{ProviderState: "available"}}
	store, err := NewStore(nil, resolver)
	require.NoError(t, err)
	bundle := []byte(`{"certificate":"fixture-cert","private_key":"fixture-key"}`)
	require.False(t, store.HasPairingCertificate(t.Context(), "TV-Serial"))
	require.NoError(t, store.SavePairingCertificate(context.Background(), "TV-Serial", bundle))
	require.True(t, store.HasPairingCertificate(t.Context(), "TV-Serial"))
	require.Zero(t, resolver.resolveCalls, "enumeration must not load a paired private key")
	loaded, err := store.LoadPairingCertificate(context.Background(), "TV-Serial")
	require.NoError(t, err)
	require.Equal(t, bundle, loaded)
	require.Equal(t, CredentialNamespace+"android-tv-remote/tv-serial", resolver.identity)
	require.Equal(t, "pairing_certificate", resolver.field)
}

func TestPairingCertificateIdentityCanonicalizesBluetoothMAC(t *testing.T) {
	resolver := &fakeResolver{status: ProviderStatus{ProviderState: "available"}}
	store, err := NewStore(nil, resolver)
	require.NoError(t, err)
	bundle := []byte(`{"certificate":"fixture-cert","private_key":"fixture-key"}`)
	require.NoError(t, store.SavePairingCertificate(context.Background(), "E0:D8:C4:C1:2D:B1", bundle))
	require.Equal(t, CredentialNamespace+"android-tv-remote/e0d8c4c12db1", resolver.identity)
}

func TestProfileUpdateChangesMetadataWithoutResolvingCredential(t *testing.T) {
	resolver := &fakeResolver{status: ProviderStatus{ProviderState: "available"}}
	store, err := NewStore(nil, resolver)
	require.NoError(t, err)
	profile, err := store.Create(context.Background(), testProfile())
	require.NoError(t, err)
	updated, err := store.Update(context.Background(), profile.ID, Profile{Method: MethodNumeric, Verification: "fresh_lock_state_unlocked", Policy: Policy{MaxAttempts: 1}})
	require.NoError(t, err)
	require.Equal(t, MethodNumeric, updated.Method)
	require.Equal(t, profile.CredentialIdentity, updated.CredentialIdentity)
	require.Equal(t, profile.CreatedAt, updated.CreatedAt)
	require.NotEqual(t, profile.UpdatedAt, updated.UpdatedAt)
	require.Empty(t, resolver.value)
}

func TestUnlockShortCircuitsAlreadyUnlockedWithoutResolving(t *testing.T) {
	resolver := &fakeResolver{err: errors.New("resolver must not be called"), status: ProviderStatus{ProviderState: "available"}}
	store, err := NewStore(nil, resolver)
	require.NoError(t, err)
	profile, err := store.Create(context.Background(), testProfile())
	require.NoError(t, err)
	unlocker := &fakeUnlocker{result: strategy.UnlockResult{Outcome: OutcomeUnlocked}}
	result, err := store.Unlock(context.Background(), profile.ID, profile.DeviceID, strategy.DeviceState{LockState: "unlocked"}, unlocker, func(context.Context) (strategy.DeviceState, error) {
		return strategy.DeviceState{LockState: "unlocked"}, nil
	})
	require.NoError(t, err)
	require.Equal(t, OutcomeAlreadyUnlocked, result.Outcome)
	require.Nil(t, unlocker.request.Secret)
}

func TestUnverifiedWakeLeavesAutomaticProfileEligibilityUnchanged(t *testing.T) {
	ctx := context.Background()
	store, err := NewStore(nil, &fakeResolver{value: "1234"})
	require.NoError(t, err)
	profile, err := store.Create(ctx, testProfile())
	require.NoError(t, err)
	unlocker := &fakeUnlocker{result: strategy.UnlockResult{Outcome: strategy.UnlockWakeUnverified}}
	result, err := store.Unlock(ctx, profile.ID, profile.DeviceID, strategy.DeviceState{LockState: "locked"}, unlocker, func(context.Context) (strategy.DeviceState, error) {
		t.Fatal("unlock verification must not run after an unverified wake")
		return strategy.DeviceState{}, nil
	})
	require.NoError(t, err)
	require.Equal(t, OutcomeWakeUnverified, result.Outcome)
	require.Zero(t, result.Attempts)
	require.Contains(t, result.NextAction, "device display is awake")

	store.RecordOutcome(ctx, profile.ID, result.Outcome)
	candidate, reason := UnlockCandidate(store.List(ctx), profile.DeviceID)
	require.Empty(t, reason)
	require.Equal(t, result.Outcome, candidate.LastOutcome)

	store.RecordOutcome(ctx, profile.ID, OutcomeWrongCredential)
	store.RecordOutcome(ctx, profile.ID, result.Outcome)
	candidate, reason = UnlockCandidate(store.List(ctx), profile.DeviceID)
	require.Equal(t, NeedsReprovide, reason)
	require.Equal(t, OutcomeWrongCredential, candidate.LastOutcome)
}

func TestUnlockMapsProviderStatesWithoutExposingValue(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"absent", credentialauthority.ErrProviderAbsent, OutcomeProviderAbsent},
		{"unavailable", credentialauthority.ErrProviderUnavailable, OutcomeProviderDown},
		{"unconfigured", credentialauthority.ErrUnconfigured, OutcomeUnconfigured},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resolver := &fakeResolver{err: tc.err, status: ProviderStatus{ProviderState: tc.name}}
			store, err := NewStore(nil, resolver)
			require.NoError(t, err)
			profile, err := store.Create(context.Background(), testProfile())
			require.NoError(t, err)
			result, err := store.Unlock(context.Background(), profile.ID, profile.DeviceID, strategy.DeviceState{LockState: "locked"}, &fakeUnlocker{}, func(context.Context) (strategy.DeviceState, error) { return strategy.DeviceState{}, nil })
			require.NoError(t, err)
			require.Equal(t, tc.want, result.Outcome)
		})
	}
}

func TestUnlockRejectsHumanOnlyMethodsBeforeResolvingCredential(t *testing.T) {
	for _, tc := range []struct {
		method  string
		outcome string
	}{
		{MethodBiometric, OutcomeHumanRequired},
		{MethodHumanGated, OutcomeHumanRequired},
	} {
		t.Run(tc.method, func(t *testing.T) {
			resolver := &fakeResolver{value: "runtime-only-fixture", status: ProviderStatus{ProviderState: "available", Configured: true}}
			store, err := NewStore(nil, resolver)
			require.NoError(t, err)
			profile := testProfile()
			profile.Method = tc.method
			profile, err = store.Create(context.Background(), profile)
			require.NoError(t, err)
			result, err := store.Unlock(context.Background(), profile.ID, profile.DeviceID, strategy.DeviceState{LockState: "locked"}, &fakeUnlocker{}, func(context.Context) (strategy.DeviceState, error) { return strategy.DeviceState{}, nil })
			require.NoError(t, err)
			require.Equal(t, tc.outcome, result.Outcome)
			require.Zero(t, resolver.resolveCalls)
		})
	}
	resolver := &fakeResolver{status: ProviderStatus{ProviderState: "available"}}
	store, err := NewStore(nil, resolver)
	require.NoError(t, err)
	invalid := testProfile()
	invalid.Method = "mystery"
	_, err = store.Create(context.Background(), invalid)
	require.ErrorContains(t, err, "unsupported authentication method")
	require.Zero(t, resolver.resolveCalls)
}

func TestUnlockRequiresFreshUnlockedPostcondition(t *testing.T) {
	resolver := &fakeResolver{value: "runtime-only-fixture", status: ProviderStatus{ProviderState: "available", Configured: true}}
	store, err := NewStore(nil, resolver)
	require.NoError(t, err)
	profile, err := store.Create(context.Background(), testProfile())
	require.NoError(t, err)
	result, err := store.Unlock(context.Background(), profile.ID, profile.DeviceID, strategy.DeviceState{LockState: "locked"}, &fakeUnlocker{result: strategy.UnlockResult{Outcome: OutcomeUnlocked, Attempts: 1}}, func(context.Context) (strategy.DeviceState, error) {
		return strategy.DeviceState{LockState: "locked"}, nil
	})
	require.NoError(t, err)
	require.Equal(t, OutcomeVerifiedFailed, result.Outcome)
}

func TestUnlockFailsClosedForMissingRevokedAndUnknownState(t *testing.T) {
	resolver := &fakeResolver{value: "runtime-only-fixture", status: ProviderStatus{ProviderState: "available", Configured: true}}
	store, err := NewStore(nil, resolver)
	require.NoError(t, err)
	profile, err := store.Create(context.Background(), testProfile())
	require.NoError(t, err)

	unknown, err := store.Unlock(context.Background(), profile.ID, profile.DeviceID, strategy.DeviceState{LockState: "unknown"}, &fakeUnlocker{}, func(context.Context) (strategy.DeviceState, error) { return strategy.DeviceState{}, nil })
	require.NoError(t, err)
	require.Equal(t, OutcomeUnknownState, unknown.Outcome)
	require.Zero(t, resolver.resolveCalls)

	revoked, err := store.Revoke(context.Background(), profile.ID)
	require.NoError(t, err)
	require.Equal(t, ProfileRevoked, revoked.Status)
	revokedResult, err := store.Unlock(context.Background(), profile.ID, profile.DeviceID, strategy.DeviceState{LockState: "locked"}, &fakeUnlocker{}, func(context.Context) (strategy.DeviceState, error) { return strategy.DeviceState{}, nil })
	require.NoError(t, err)
	require.Equal(t, OutcomeProfileRevoked, revokedResult.Outcome)
	require.Zero(t, resolver.resolveCalls)

	missing, err := store.Unlock(context.Background(), "missing", profile.DeviceID, strategy.DeviceState{LockState: "locked"}, &fakeUnlocker{}, func(context.Context) (strategy.DeviceState, error) { return strategy.DeviceState{}, nil })
	require.NoError(t, err)
	require.Equal(t, OutcomeProfileMissing, missing.Outcome)
	require.Zero(t, resolver.resolveCalls)
}
