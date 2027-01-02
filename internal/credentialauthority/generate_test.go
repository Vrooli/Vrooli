package credentialauthority

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/testenv"
)

type namedStore struct {
	securestore.Store
	name string
}

func (s namedStore) AdapterName() string { return s.name }

// The store is chosen per process: the desktop store when the host has one,
// else the encrypted file. Once a generated credential lives in one of them,
// the choice must not differ at a later start, or the other store answers
// "not configured" and a second value is made.
func TestGeneratedCredentialKeepsItsStore(t *testing.T) {
	for _, pair := range []struct{ first, later, backend string }{
		{first: "encrypted-file", later: "libsecret", backend: securestore.BackendEncryptedFile},
		{first: "libsecret", later: "encrypted-file", backend: securestore.BackendNative},
	} {
		t.Run(pair.backend, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("VROOLI_HOME", home+"/.vrooli")
			t.Setenv(securestore.BackendOverrideEnv, "")
			process := func(adapter string) *Authority {
				authority, err := NewAuthority(namedStore{testenv.NewCredentialStore(securestore.ErrNotFound), adapter})
				if err != nil {
					t.Fatal(err)
				}
				authority.choosesStore = true
				return authority
			}
			if _, found, err := securestore.SelectedBackend(); err != nil || found {
				t.Fatalf("the private home already has a choice (%t, %v)", found, err)
			}
			if err := process(pair.first).KeepStoreChoice(); err != nil {
				t.Fatal(err)
			}
			if recorded, _, _ := securestore.SelectedBackend(); recorded != pair.backend {
				t.Fatalf("recorded %q, want %q", recorded, pair.backend)
			}
			// A later start asks the recorded store, whatever the host now offers.
			// Naming it performs no store I/O.
			if reached := securestore.AdapterName(securestore.Default()); (reached == "encrypted-file") != (pair.backend == securestore.BackendEncryptedFile) {
				t.Fatalf("a later process reaches %q", reached)
			}
			// A process that had already reached the other store makes nothing.
			if _, err := process(pair.later).ClaimGeneration(context.Background()); !errors.Is(err, ErrProviderUnavailable) {
				t.Fatalf("ClaimGeneration() over the other store = %v, want a refusal", err)
			}
			release, err := process(pair.first).ClaimGeneration(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			release()
		})
	}
}

// The label of an encrypted store names its lock once it was opened. The choice
// must be the same before and after, or a process that has just read its key is
// told that it reached another store, and gets no key at all.
func TestAnOpenedStoreIsStillTheRecordedOne(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", home+"/.vrooli")
	t.Setenv(securestore.BackendOverrideEnv, "")
	store, err := securestore.OpenEncryptedFile(filepath.Join(home, "secrets.enc.json"), "made up for this test")
	if err != nil {
		t.Fatal(err)
	}
	authority, err := NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	authority.choosesStore = true
	const identity, field = Identity("vrooli/test-app"), "signing-key"
	if err := authority.Put(identity, field, "a made-up value"); err != nil {
		t.Fatal(err)
	}
	if label := authority.Provider(); label == securestore.BackendEncryptedFile {
		t.Fatalf("the store calls itself %q, so this test opened nothing", label)
	}
	for _, moment := range []string{"nothing is recorded yet", "it is recorded"} {
		if err := authority.KeepStoreChoice(); err != nil {
			t.Fatalf("while %s: %v", moment, err)
		}
	}
	if recorded, _, _ := securestore.SelectedBackend(); recorded != securestore.BackendEncryptedFile {
		t.Fatalf("recorded %q", recorded)
	}
	release, err := authority.ClaimGeneration(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	release()
}
