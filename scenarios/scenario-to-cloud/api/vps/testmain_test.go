package vps

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/storage/storagetest"
	repocontract "github.com/vrooli/repo-contract-go"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

func TestMain(m *testing.M) { os.Exit(runWithStandIns(m)) }

// runWithStandIns gives the package its own home, with a stand-in for the
// installed vrooli-autoheal that a deploy delivers to its target, and its own
// credential store. No test here looks at the live system.
func runWithStandIns(m *testing.M) int {
	home, err := os.MkdirTemp("", "scenario-to-cloud-vps-")
	if err == nil {
		defer os.RemoveAll(home)
		err = standIn(home)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "set up test stand-ins: %v\n", err)
		return 1
	}
	return storagetest.RunWithIsolatedStorage(m)
}

func standIn(home string) error {
	for name, value := range map[string]string{"HOME": home, "USERPROFILE": home, "VROOLI_HOME": filepath.Join(home, ".vrooli")} {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return err
	}
	// The CLI travels with its two sidecars.
	for _, name := range []string{"vrooli-autoheal", "vrooli-autoheal.manifest.json", "vrooli-autoheal.build.meta"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
			return err
		}
	}
	authority, err := credentialauthority.OpenEncryptedFile(filepath.Join(home, "credentials.enc"), "private-test-passphrase")
	if err != nil {
		return err
	}
	// A store file exists from its first write; until then it reports no store.
	if err := authority.Put(credentialauthority.Identity("vrooli/stand-in"), "seed", "seed"); err != nil {
		return err
	}
	openCredentialAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	return nil
}
