package securestore

import (
	"os/user"
	"path/filepath"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
)

// A test program never reaches the keys of the person at this computer. A home
// of its own is not enough for that: the desktop's key store is found through
// the session and not through HOME. So both roads end here, whatever the
// environment says.

// errPersonsStore says how a test does it right. It counts as "no store here".
var errPersonsStore error = personsStore{}

type personsStore struct{}

func (personsStore) Error() string {
	return "a test may not use the keys of the person at this computer: give it a stand-in store, or a home of its own with an encrypted store in it"
}

func (personsStore) Is(target error) bool { return target == ErrAbsent }

// nativeStore is the operating system's own key store.
func nativeStore() Store {
	if testing.Testing() {
		return Absent(errPersonsStore.Error())
	}
	return nativeDefault()
}

// homeStorePath is the encrypted store in the home this program works for.
func homeStorePath() (string, error) {
	path, err := config.VrooliPath(repocontract.HomeKeySecretsEnc)
	if err == nil && testing.Testing() && isPersonsStore(path) {
		return "", errPersonsStore
	}
	return path, err
}

// isPersonsStore compares with the home that the computer's accounts name, not
// with HOME. The file does not have to exist: writing it would create it.
func isPersonsStore(path string) bool {
	account, err := user.Current()
	if err != nil {
		return true // nobody can say whose it is
	}
	theirs, err := repocontract.RuntimeHomeEntryPath(account.HomeDir, repocontract.HomeKeySecretsEnc)
	return err != nil || followed(path) == followed(theirs)
}

// followed is where a path really leads, for a file that may not exist yet.
func followed(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(dir, filepath.Base(path))
	}
	return filepath.Clean(path)
}
