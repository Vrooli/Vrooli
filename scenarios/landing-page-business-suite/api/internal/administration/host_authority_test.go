package administration

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// useThrowawayCredentialStore keeps every credential this package writes in
// memory. A test that installs its own authority puts this one back after.
func useThrowawayCredentialStore() {
	authority, err := credentialauthority.NewAuthority(&rotationAuthorityStore{})
	if err != nil {
		panic(err)
	}
	SetCredentialAuthorityProvider(func() (*credentialauthority.Authority, error) { return authority, nil })
}

func TestMain(m *testing.M) {
	useThrowawayCredentialStore()
	os.Exit(m.Run())
}

func TestATestCannotOpenTheRealCredentialStore(t *testing.T) {
	SetCredentialAuthorityProvider(nil)
	defer useThrowawayCredentialStore()
	defer func() {
		if recover() == nil {
			t.Fatal("the real credential store was opened")
		}
	}()
	_, _ = OpenCredentialAuthority()
}

// The refusal only covers what goes through it, so nothing else in the website
// may open the machine's store.
func TestOnlyOnePlaceOpensTheRealCredentialStore(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || filepath.Base(path) == "host_authority.go" {
			return err
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, call := range []string{"credentialauthority." + "Default()", "credentialauthority." + "DefaultAuthority("} {
			if strings.Contains(string(source), call) {
				t.Errorf("%s opens the machine's credential store itself", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
