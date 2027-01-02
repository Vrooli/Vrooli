package credentialauthority

import (
	"errors"
	"testing"
)

type markerStore struct {
	authorityStore
	allow string
}

func (s *markerStore) Get(service, key string) (string, error) {
	if s.allow != "" && (service != credentialService || key != s.allow) {
		panic("metadata-only reader attempted to retrieve a credential")
	}
	return s.authorityStore.Get(service, key)
}

func TestActiveReferenceVersionNeverLooksUpAValue(t *testing.T) {
	s := &markerStore{}
	a, err := NewAuthority(s)
	if err != nil {
		t.Fatal(err)
	}
	id, err := ParseIdentity("vrooli/fixture")
	if err != nil {
		t.Fatal(err)
	}
	const field = "api-key"
	s.allow = versionKey(id, field)
	read := func() string {
		t.Helper()
		before := s.calls
		v, err := a.ActiveReferenceVersion(id, field)
		if err != nil || v == "" || s.calls != before+1 {
			t.Fatalf("expected exactly one version marker lookup, error = %v", err)
		}
		return v
	}
	expectAbsent := func() {
		t.Helper()
		v, err := a.ActiveReferenceVersion(id, field)
		if v != "" || !errors.Is(err, ErrUnconfigured) {
			t.Fatalf("expected unavailable reference, error = %v", err)
		}
	}
	expectAbsent()
	put := func(value string) {
		t.Helper()
		s.allow = ""
		if err := a.Put(id, field, value); err != nil {
			t.Fatal(err)
		}
		s.allow = versionKey(id, field)
	}
	put("synthetic-first")
	first := read()
	put("synthetic-second")
	if next := read(); next == first {
		t.Fatal("rotation retained stale version")
	}
	s.allow = ""
	if err := a.Delete(id, field); err != nil {
		t.Fatal(err)
	}
	s.allow = versionKey(id, field)
	expectAbsent()
	if err := s.Put(credentialService, s.allow, first); err != nil {
		t.Fatal(err)
	}
	expectAbsent()
}

func TestActiveReferenceVersionDistinguishesUnavailableStore(t *testing.T) {
	a, err := NewAuthority(failingStore{err: errors.New("keychain disconnected")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.ActiveReferenceVersion(Identity("vrooli/fixture"), "api-key")
	if !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("provider error collapsed: %v", err)
	}
}
