package credentialauthority

import (
	"errors"
	"fmt"
	"testing"

	"github.com/vrooli/vrooli/internal/securestore"
)

// authorityStore is a conforming in-memory Store: it answers a missing key
// with securestore.ErrNotFound, which is what separates "no value" from
// "backend broken" everywhere else in this package.
type authorityStore struct {
	values map[string]string
	calls  int
}

func (s *authorityStore) Put(service, key, value string) error {
	s.calls++
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[service+"/"+key] = value
	return nil
}

func (s *authorityStore) Get(service, key string) (string, error) {
	s.calls++
	value, ok := s.values[service+"/"+key]
	if !ok {
		return "", fmt.Errorf("%w: %s/%s", securestore.ErrNotFound, service, key)
	}
	return value, nil
}

func (s *authorityStore) Delete(service, key string) error {
	s.calls++
	delete(s.values, service+"/"+key)
	return nil
}

// failingStore reports a fixed transport failure for every operation, standing
// in for a broken keyring session or a platform with no adapter.
type failingStore struct{ err error }

func (s failingStore) Put(string, string, string) error { return s.err }
func (s failingStore) Get(string, string) (string, error) {
	return "", s.err
}
func (s failingStore) Delete(string, string) error { return s.err }

func TestAuthorityStoresAndInjectsOnlyScopedValue(t *testing.T) {
	authority, err := NewAuthority(&authorityStore{})
	if err != nil {
		t.Fatal(err)
	}
	id, err := ParseIdentity("vrooli/openrouter")
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.Put(id, "api-key", "test-value"); err != nil {
		t.Fatal(err)
	}
	status := authority.Status(id, "api-key")
	if !status.Configured || status.ProviderState != ProviderAvailable {
		t.Fatalf("unsafe status: %+v", status)
	}
	env := map[string]string{}
	if err := authority.Inject(id, "api-key", "OPENROUTER_API_KEY", env); err != nil {
		t.Fatal(err)
	}
	if env["OPENROUTER_API_KEY"] != "test-value" {
		t.Fatal("scoped injection did not resolve value")
	}
	if err := authority.Delete(id, "api-key"); err != nil {
		t.Fatal(err)
	}
	if authority.Status(id, "api-key").Configured {
		t.Fatal("deleted credential remains configured")
	}
}

func TestAuthorityStatusReadsActiveCredentialOnce(t *testing.T) {
	store := &authorityStore{}
	authority, err := NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := ParseIdentity("vrooli/status-read")
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.Put(identity, "api-key", "value"); err != nil {
		t.Fatal(err)
	}
	store.calls = 0

	status := authority.Status(identity, "api-key")
	if !status.Configured || status.ProviderState != ProviderAvailable || status.Version == "" {
		t.Fatalf("status = %+v, want a configured credential with version metadata", status)
	}
	if store.calls != 2 {
		t.Fatalf("store calls = %d, want one active pointer and one value read", store.calls)
	}
}

func TestAuthorityInjectExpectedBindsValueAndVersionAtomically(t *testing.T) {
	authority, err := NewAuthority(&authorityStore{})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := ParseIdentity("vrooli/openrouter")
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := authority.PutCandidate(identity, "api-key", "bound-value")
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.ActivateCandidate(candidate); err != nil {
		t.Fatal(err)
	}

	target := map[string]string{}
	version, err := authority.InjectExpected(identity, "api-key", "OPENROUTER_API_KEY", target, candidate.Version)
	if err != nil {
		t.Fatal(err)
	}
	if version != candidate.Version || target["OPENROUTER_API_KEY"] != "bound-value" {
		t.Fatalf("version = %q target = %#v, want %q and bound value", version, target, candidate.Version)
	}

	delete(target, "OPENROUTER_API_KEY")
	if _, err := authority.InjectExpected(identity, "api-key", "OPENROUTER_API_KEY", target, "stale-version"); err == nil {
		t.Fatal("stale expected version was accepted")
	}
	if len(target) != 0 {
		t.Fatalf("stale version mutated target: %#v", target)
	}
}

func TestAuthorityReadActiveExpectedRejectsRotatedVersion(t *testing.T) {
	store := &authorityStore{}
	authority, err := NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := ParseIdentity("vrooli/version-bound-read")
	if err != nil {
		t.Fatal(err)
	}
	version, err := newCredentialVersion()
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.writeActive(identity, "refresh-token", version, "first-value"); err != nil {
		t.Fatal(err)
	}
	value, gotVersion, err := authority.ReadActiveExpected(identity, "refresh-token", version)
	if err != nil || value != "first-value" || gotVersion != version {
		t.Fatalf("read = %q, %q, %v; want the observed version", value, gotVersion, err)
	}
	rotated, err := newCredentialVersion()
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.writeActive(identity, "refresh-token", rotated, "rotated-value"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := authority.ReadActiveExpected(identity, "refresh-token", version); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("stale read error = %v, want ErrVersionConflict", err)
	}
	if _, _, err := authority.ReadActiveExpected(identity, "refresh-token", ""); err == nil {
		t.Fatal("unbound read unexpectedly succeeded")
	}
}

func TestAuthorityRejectsMalformedEnvironmentNamesWithoutMutatingTarget(t *testing.T) {
	authority, err := NewAuthority(&authorityStore{values: map[string]string{
		credentialService + "/vrooli/test/api-key": "test-value",
	}})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := ParseIdentity("vrooli/test")
	if err != nil {
		t.Fatal(err)
	}
	for _, envName := range []string{"A=B", "A-B", "9INVALID"} {
		target := map[string]string{"existing": "preserved"}
		if err := authority.Inject(identity, "api-key", envName, target); err == nil {
			t.Fatalf("Inject(%q) unexpectedly succeeded", envName)
		}
		if len(target) != 1 || target["existing"] != "preserved" {
			t.Fatalf("Inject(%q) mutated target: %#v", envName, target)
		}
	}
}

func TestAuthorityDoesNotOverwriteCallerOwnedEnvironment(t *testing.T) {
	authority, err := NewAuthority(&authorityStore{values: map[string]string{
		credentialService + "/vrooli/test/api-key": "secret-value",
	}})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := ParseIdentity("vrooli/test")
	if err != nil {
		t.Fatal(err)
	}
	target := map[string]string{"TEST_API_KEY": "caller-owned"}
	if err := authority.Inject(identity, "api-key", "TEST_API_KEY", target); err == nil {
		t.Fatal("Inject unexpectedly overwrote caller-owned environment")
	}
	if target["TEST_API_KEY"] != "caller-owned" {
		t.Fatalf("target = %#v, caller-owned value was changed", target)
	}
}

func TestAuthorityRejectsInvalidIdentityAndNeverFallsBack(t *testing.T) {
	if _, err := ParseIdentity("openrouter"); err == nil {
		t.Fatal("unnamespaced identity accepted")
	}
	if _, err := NewAuthority(nil); !errors.Is(err, ErrProviderAbsent) {
		t.Fatalf("error = %v, want ErrProviderAbsent", err)
	}
}

// TestCredentialFailureTaxonomyIsThreeDistinctConditions is the core guarantee
// of this package: a host fault, a missing backend, and an unset value are
// separately detectable, and none of them can masquerade as another.
func TestCredentialFailureTaxonomyIsThreeDistinctConditions(t *testing.T) {
	identity, err := ParseIdentity("vrooli/openrouter")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name          string
		store         securestore.Store
		want          error
		notWant       []error
		providerState ProviderState
	}{
		{
			name:          "unreachable backend is a provider outage",
			store:         failingStore{err: fmt.Errorf("%w: broken session bus", securestore.ErrUnavailable)},
			want:          ErrProviderUnavailable,
			notWant:       []error{ErrUnconfigured, ErrProviderAbsent},
			providerState: ProviderUnavailable,
		},
		{
			name:          "unclassified backend failure is still a provider outage, never unconfigured",
			store:         failingStore{err: errors.New("some adapter forgot to classify this")},
			want:          ErrProviderUnavailable,
			notWant:       []error{ErrUnconfigured, ErrProviderAbsent},
			providerState: ProviderUnavailable,
		},
		{
			name:          "host with no adapter is a provider absence",
			store:         securestore.Absent("no adapter on this platform"),
			want:          ErrProviderAbsent,
			notWant:       []error{ErrUnconfigured, ErrProviderUnavailable},
			providerState: ProviderAbsent,
		},
		{
			name:          "working backend with no stored value is unconfigured",
			store:         &authorityStore{},
			want:          ErrUnconfigured,
			notWant:       []error{ErrProviderAbsent, ErrProviderUnavailable},
			providerState: ProviderAvailable,
		},
		{
			name:          "working backend with an empty stored value is unconfigured",
			store:         &authorityStore{values: map[string]string{credentialService + "/vrooli/openrouter:api-key": "   "}},
			want:          ErrUnconfigured,
			notWant:       []error{ErrProviderAbsent, ErrProviderUnavailable},
			providerState: ProviderAvailable,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			authority, err := NewAuthority(testCase.store)
			if err != nil {
				t.Fatal(err)
			}
			injectErr := authority.Inject(identity, "api-key", "OPENROUTER_API_KEY", map[string]string{})
			if !errors.Is(injectErr, testCase.want) {
				t.Fatalf("Inject error = %v, want %v", injectErr, testCase.want)
			}
			for _, forbidden := range testCase.notWant {
				if errors.Is(injectErr, forbidden) {
					t.Fatalf("Inject error = %v must not also be %v", injectErr, forbidden)
				}
			}
			if state := ProviderStateFor(injectErr); state != testCase.providerState {
				t.Fatalf("ProviderStateFor(%v) = %q, want %q", injectErr, state, testCase.providerState)
			}
			if state := authority.Status(identity, "api-key").ProviderState; state != testCase.providerState {
				t.Fatalf("Status provider state = %q, want %q", state, testCase.providerState)
			}
		})
	}
}

// TestAvailabilityIsLazyAndProbesAtMostOnce pins the property that broke the
// start path: constructing an authority must not touch the operator keyring.
func TestAvailabilityIsLazyAndProbesAtMostOnce(t *testing.T) {
	store := &authorityStore{}
	authority, err := NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	if store.calls != 0 {
		t.Fatalf("NewAuthority performed %d store calls, want 0", store.calls)
	}
	if err := authority.Availability(); err != nil {
		t.Fatalf("Availability() = %v, want nil for a reachable backend", err)
	}
	after := store.calls
	if after == 0 {
		t.Fatal("Availability() did not probe the store")
	}
	for range 5 {
		if err := authority.Availability(); err != nil {
			t.Fatal(err)
		}
	}
	if store.calls != after {
		t.Fatalf("Availability() probed %d extra times, want a cached result", store.calls-after)
	}
}

func TestAvailabilityReportsProviderConditions(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		store securestore.Store
		want  error
	}{
		{"absent", securestore.Absent("no adapter"), ErrProviderAbsent},
		{"unavailable", securestore.Unavailable("session unreachable"), ErrProviderUnavailable},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			authority, err := NewAuthority(testCase.store)
			if err != nil {
				t.Fatal(err)
			}
			if err := authority.Availability(); !errors.Is(err, testCase.want) {
				t.Fatalf("Availability() = %v, want %v", err, testCase.want)
			}
		})
	}
}

// recoveringStore is unreachable until it is opened, which is what a
// host-bound encrypted store looks like to a process that started before the
// operator unlocked it.
type recoveringStore struct {
	opened bool
	probes int
}

func (s *recoveringStore) Put(string, string, string) error { return s.get() }

func (s *recoveringStore) Get(string, string) (string, error) {
	return "", s.get()
}

func (s *recoveringStore) Delete(string, string) error { return s.get() }

func (s *recoveringStore) get() error {
	s.probes++
	if s.opened {
		return fmt.Errorf("%w: probe", securestore.ErrNotFound)
	}
	return fmt.Errorf("%w: store is locked", securestore.ErrUnavailable)
}

// A long-lived process must be able to observe a store that was opened after
// it started. Without Recheck the first verdict is final for the whole process
// lifetime, which is the defect that made the onboarding wizard report every
// credential unsupported hours after a transient store outage.
func TestRecheckObservesAStoreOpenedAfterTheFirstProbe(t *testing.T) {
	store := &recoveringStore{}
	authority, err := NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := authority.Availability(); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("first availability = %v, want ErrProviderUnavailable", err)
	}
	store.opened = true
	if err := authority.Availability(); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("cached availability = %v, want the cached ErrProviderUnavailable", err)
	}
	if store.probes != 1 {
		t.Fatalf("store probes = %d, want the verdict to be cached after one probe", store.probes)
	}
	authority.Recheck()
	if err := authority.Availability(); err != nil {
		t.Fatalf("availability after Recheck = %v, want nil", err)
	}
	if store.probes != 2 {
		t.Fatalf("store probes = %d, want exactly one more probe after Recheck", store.probes)
	}
}

func TestRecheckOnNilAuthorityIsSafe(t *testing.T) {
	var authority *Authority
	authority.Recheck()
}

func TestDeleteExpectedCannotRemoveRotatedCredential(t *testing.T) {
	authority, err := NewAuthority(&authorityStore{})
	if err != nil {
		t.Fatal(err)
	}
	id, err := ParseIdentity("vrooli/test-delete-expected")
	if err != nil {
		t.Fatal(err)
	}
	if err = authority.Put(id, "token", "first"); err != nil {
		t.Fatal(err)
	}
	first := authority.Status(id, "token").Version
	if err = authority.Put(id, "token", "second"); err != nil {
		t.Fatal(err)
	}
	second := authority.Status(id, "token").Version
	if first == "" || second == "" || first == second {
		t.Fatal("missing distinct credential versions")
	}
	if err = authority.DeleteExpected(id, "token", first); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("stale delete: %v", err)
	}
	if value, err := authority.Resolve(id, "token"); err != nil || value != "second" {
		t.Fatalf("new value was lost: %v", err)
	}
	if err = authority.DeleteExpected(id, "token", second); err != nil {
		t.Fatal(err)
	}
	if err = authority.DeleteExpected(id, "token", second); err != nil {
		t.Fatalf("repeat cleanup: %v", err)
	}
	if _, err = authority.Resolve(id, "token"); !errors.Is(err, ErrUnconfigured) {
		t.Fatalf("expected unconfigured: %v", err)
	}
}

func TestDeleteExpectedCleansPointerWhenValueAlreadyMissing(t *testing.T) {
	store := &authorityStore{}
	authority, err := NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	id, err := ParseIdentity("vrooli/test-partial-cleanup")
	if err != nil {
		t.Fatal(err)
	}
	if err = authority.Put(id, "token", "value"); err != nil {
		t.Fatal(err)
	}
	version := authority.Status(id, "token").Version
	if err = store.Delete(credentialService, activeValueKey(id, "token", version)); err != nil {
		t.Fatal(err)
	}
	if err = authority.DeleteExpected(id, "token", version); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Get(credentialService, versionKey(id, "token")); !errors.Is(err, securestore.ErrNotFound) {
		t.Fatalf("active pointer remains: %v", err)
	}
}
