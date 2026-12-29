package credentialauthority

import (
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/testenv"
)

const missingWords = "made-up-words-for-a-test"

var missingKeys = []RecoveryEntry{{Identity: "vrooli/one", Field: "api-key"}, {Identity: "vrooli/two", Field: "api-key"}}

// interrupted runs once after the first read that finds nothing under a name.
type interrupted struct {
	*testenv.CredentialStore
	name string
	then func()
}

func (s *interrupted) Get(service, key string) (string, error) {
	value, err := s.CredentialStore.Get(service, key)
	if then := s.then; then != nil && err != nil && strings.Contains(key, s.name) {
		s.then = nil
		then()
	}
	return value, err
}

func authorityOn(t *testing.T, store securestore.Store) *Authority {
	t.Helper()
	authority, err := NewAuthority(store)
	if err != nil {
		t.Fatal(err)
	}
	return authority
}

func bundleOf(t *testing.T, value string) []byte {
	t.Helper()
	old := authorityOn(t, testenv.NewCredentialStore(securestore.ErrNotFound))
	for _, key := range missingKeys {
		if err := old.Put(key.Identity, key.Field, value); err != nil {
			t.Fatal(err)
		}
	}
	bundle, err := old.ExportRecovery(missingKeys, missingWords)
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

func TestAKeySavedMeanwhileIsNotOverwritten(t *testing.T) {
	t.Setenv("VROOLI_HOME", t.TempDir())
	bundle := bundleOf(t, "from-the-bundle")
	store := &interrupted{CredentialStore: testenv.NewCredentialStore(securestore.ErrNotFound), name: "vrooli/two"}
	here := authorityOn(t, store)
	store.then = func() {
		if err := here.Put("vrooli/two", "api-key", "typed-meanwhile"); err != nil {
			t.Error(err)
		}
	}
	written, kept, err := here.RestoreRecoveryCounted(bundle, missingWords, true)
	if err != nil || written != 1 || !slices.Equal(kept, missingKeys[1:]) {
		t.Fatalf("%d, %v, %v", written, kept, err)
	}
	if value, err := here.Resolve("vrooli/two", "api-key"); err != nil || value != "typed-meanwhile" {
		t.Errorf("%q, %v", value, err)
	}
}

func TestTwoRestoresAtOnceWriteEachKeyOnce(t *testing.T) {
	t.Setenv("VROOLI_HOME", t.TempDir())
	bundles := [][]byte{bundleOf(t, "first"), bundleOf(t, "second")}
	here := authorityOn(t, testenv.NewCredentialStore(securestore.ErrNotFound))
	written, kept := make([]int, 2), make([]int, 2)
	var both sync.WaitGroup
	for i, bundle := range bundles {
		both.Go(func() {
			count, left, err := here.RestoreRecoveryCounted(bundle, missingWords, true)
			if err != nil {
				t.Error(err)
			}
			written[i], kept[i] = count, len(left)
		})
	}
	both.Wait()
	if written[0]+written[1] != 2 || written[0]+kept[0] != 2 || written[1]+kept[1] != 2 {
		t.Errorf("written %v, kept %v", written, kept)
	}
}
