package artifacts

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

// A folder transfer never touches a file that holds keys.
func TestEveryFileThatHoldsKeysIsOutOfReachOfAFolderTransfer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("VROOLI_ROOT", filepath.Join("..", "..", "..", "..", ".."))
	places := keyFolders(repocontract.RuntimeHomeEntries, nil)
	for _, file := range []string{".ssh", ".gnupg", ".vrooli/identity", ".vrooli/secrets.json", ".vrooli/secrets.enc.json", ".vrooli/secrets.key"} {
		if !slices.Contains(places, filepath.Join(home, filepath.FromSlash(file))) {
			t.Errorf("%s can be moved to another computer: %v", file, places)
		}
	}
	if slices.Contains(places, filepath.Join(home, ".vrooli")) {
		t.Error("an app's folders in .vrooli could no longer be moved")
	}
}

func TestWithoutTheContractNothingOfVroolisOwnFolderIsMoved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	unreadable := func(string) ([]repocontract.HomeEntry, error) { return nil, errors.New("unreadable") }
	if places := keyFolders(unreadable, nil); !slices.Contains(places, filepath.Join(home, ".vrooli")) {
		t.Fatalf("which files hold keys is unknown, but only these are kept back: %v", places)
	}
}
