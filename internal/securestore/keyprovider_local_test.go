package securestore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

// useBareComputer gives a test a computer with no key store, no TPM and nobody.
func useBareComputer(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secrets.enc.json")
	previousPath, previousProviders := credentialStorePath, defaultKeyProviders
	credentialStorePath = func() (string, error) { return path, nil }
	defaultKeyProviders = func() []keyProvider {
		return []keyProvider{newLocalKeyProvider(), passphraseProvider{source: passphraseSource}}
	}
	t.Setenv(BackendOverrideEnv, BackendEncryptedFile)
	t.Cleanup(func() {
		credentialStorePath, defaultKeyProviders = previousPath, previousProviders
		SetPassphrase("")
	})
	return path
}

func TestABareComputerMakesItsOwnKeyAndOpensAfterARestart(t *testing.T) {
	path := useBareComputer(t)
	status, err := InitializeStore("")
	if err != nil {
		t.Fatal(err)
	}
	if !status.Unattended.Enabled || status.Unattended.KeyStore != KeyStoreKeyFile || status.UnlockCache != "" {
		t.Fatalf("status = %+v, want a store that opens by itself with the key file", status)
	}
	if err := Default().Put("svc", "key", "a value"); err != nil {
		t.Fatal(err)
	}
	// Default builds a new handle each time, like a program after a restart.
	if value, err := Default().Get("svc", "key"); err != nil || value != "a value" {
		t.Fatalf("Get = %q, %v", value, err)
	}
	key := filepath.Join(filepath.Dir(path), localKeyFile)
	if info, err := os.Stat(key); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file = %v, %v; want one only this user can read", info, err)
	}
	// The store without its key, as a backup has it, opens for nobody.
	if err := os.Rename(key, key+".away"); err != nil {
		t.Fatal(err)
	}
	if value, err := Default().Get("svc", "key"); err == nil {
		t.Fatalf("the store alone gave %q", value)
	}
}

func TestAChosenPassphraseReplacesTheComputersOwnKey(t *testing.T) {
	path := useBareComputer(t)
	if _, err := InitializeStore(""); err != nil {
		t.Fatal(err)
	}
	if err := Default().Put("svc", "key", "a value"); err != nil {
		t.Fatal(err)
	}
	if err := ChoosePassphraseStore("my own words"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), localKeyFile)); !os.IsNotExist(err) {
		t.Fatalf("the computer's own key is still there: %v", err)
	}
	if _, err := UnlockStore("not my words"); !errors.Is(err, ErrWrongPassphrase) || processPassphrase != "" {
		t.Fatal("a wrong passphrase opened the store")
	}
	if _, err := UnlockStore("my own words"); err != nil {
		t.Fatal(err)
	}
	if value, err := Default().Get("svc", "key"); err != nil || value != "a value" {
		t.Fatalf("Get = %q, %v", value, err)
	}
	if own, err := ProtectedByThisComputer(); err != nil || own {
		t.Fatalf("ProtectedByThisComputer = %v, %v", own, err)
	}
}

func TestAPassphraseFromTheStartGetsNoEasierWayIn(t *testing.T) {
	path := useBareComputer(t)
	if err := newLocalKeyProvider().makeLocalKey(); err != nil { // an attempt that stopped halfway
		t.Fatal(err)
	}
	if _, err := InitializeStore("my own words"); err != nil {
		t.Fatal(err)
	}
	file, err := readSealedFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Wraps) != 1 || file.Wraps[0].Provider != providerPassphrase {
		t.Fatalf("wraps = %+v, want the passphrase alone", file.Wraps)
	}
}

func TestADamagedKeyFileIsNeverReplaced(t *testing.T) {
	path := useBareComputer(t)
	key := filepath.Join(filepath.Dir(path), localKeyFile)
	if err := os.WriteFile(key, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := InitializeStore(""); err == nil || !strings.Contains(err.Error(), key) {
		t.Fatalf("error = %v, want one that names the file", err)
	}
	if kept, err := os.ReadFile(key); err != nil || string(kept) != "half" {
		t.Fatalf("key file = %q, %v", kept, err)
	}
}

// The repo contract is what keeps the key out of backups and away from cleanup.
func TestTheKeyFileIsTheOneTheContractNames(t *testing.T) {
	home := t.TempDir()
	key, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeySecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	store, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeySecretsEnc)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(filepath.Dir(store), localKeyFile); key != want {
		t.Fatalf("contract names %s, the store uses %s", key, want)
	}
	backups, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBackups)
	if want := filepath.Join(filepath.Dir(store), lockedStoresFolder); err != nil || backups != want {
		t.Fatalf("contract names %s, %v; locked stores go to %s", backups, err, want)
	}
}

// What a backup brings to another computer is the store without its key.
func TestKeysOutOfReachAreKeptAndCanBeTypedInAgain(t *testing.T) {
	path := useBareComputer(t)
	if _, err := InitializeStore(""); err != nil {
		t.Fatal(err)
	}
	if err := Default().Put("svc", "key", "a value"); err != nil {
		t.Fatal(err)
	}
	if _, err := StartOver(); err == nil {
		t.Fatal("a store that opens was put aside")
	}
	key := filepath.Join(filepath.Dir(path), localKeyFile)
	if err := os.Rename(key, key+".away"); err != nil {
		t.Fatal(err)
	}
	if status, err := DescribeStore(); err != nil || !status.OutOfReach {
		t.Fatalf("status = %+v, %v; want keys out of reach", status, err)
	}
	if _, err := InitializeStore(""); err == nil {
		t.Fatal("a store without its key got a new one without a person's yes")
	}
	if err := os.WriteFile(key, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := StartOver(); err == nil {
		t.Fatal("started over beside a damaged key file")
	}
	if status, err := DescribeStore(); err != nil || status.Entries != 1 {
		t.Fatalf("after the refusal: %+v, %v; want the locked store in its place", status, err)
	}
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}

	kept, err := StartOver()
	if err != nil {
		t.Fatal(err)
	}
	if err := Default().Put("svc", "key", "typed again"); err != nil {
		t.Fatal(err)
	}
	if status, err := DescribeStore(); err != nil || status.OutOfReach || status.Entries != 1 {
		t.Fatalf("status = %+v, %v; want a store that opens", status, err)
	}
	// On the computer that has its key, the kept one still opens.
	if err := os.Rename(key+".away", key); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(kept, path); err != nil {
		t.Fatal(err)
	}
	if value, err := Default().Get("svc", "key"); err != nil || value != "a value" {
		t.Fatalf("the kept store gave %q, %v", value, err)
	}
}

func TestAStoreWithAPassphraseIsNeverOutOfReach(t *testing.T) {
	useBareComputer(t)
	if _, err := InitializeStore("my own words"); err != nil {
		t.Fatal(err)
	}
	if err := LockStore(); err != nil {
		t.Fatal(err)
	}
	SetPassphrase("")
	if status, err := DescribeStore(); err != nil || status.OutOfReach {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if _, err := StartOver(); err == nil {
		t.Fatal("a store somebody can open was put aside")
	}
}

// asServer says what kind of computer a test runs on.
func asServer(t *testing.T, server bool) {
	t.Helper()
	previous := withoutDesktop
	withoutDesktop = func() bool { return server }
	t.Cleanup(func() { withoutDesktop = previous })
}

func TestHowLongAnAnswerLasts(t *testing.T) {
	for name, tc := range map[string]struct {
		server, session bool
		want            Kept
		next, restarted bool // who still opens it
	}{
		"server":                    {server: true, want: KeptByThisComputer, next: true, restarted: true},
		"server with a session":     {server: true, session: true, want: KeptByThisComputer, next: true, restarted: true},
		"desktop":                   {session: true, want: KeptUntilRestart, next: true},
		"desktop without a session": {want: KeptForThisProgram},
	} {
		t.Run(name, func(t *testing.T) {
			path := useBareComputer(t)
			asServer(t, tc.server)
			var session fileUnlockCache
			if tc.session {
				session = useTestUnlockCache(t)
			}
			if _, err := InitializeStore("my own words"); err != nil {
				t.Fatal(err)
			}
			if err := Default().Put("svc", "key", "a value"); err != nil {
				t.Fatal(err)
			}
			if err := LockStore(); err != nil {
				t.Fatal(err)
			}
			if _, err := UnlockStore("my own words"); err != nil {
				t.Fatal(err)
			}
			if kept, err := KeepOpen("my own words"); err != nil || kept != tc.want {
				t.Fatalf("KeepOpen = %v, %v", kept, err)
			}
			opens := func(when string, want bool) {
				t.Helper()
				if value, err := Default().Get("svc", "key"); (err == nil && value == "a value") != want {
					t.Errorf("%s: %q, %v", when, value, err)
				}
			}
			SetPassphrase("") // the next program, which nobody told anything
			opens("the next program", tc.next)
			if tc.session {
				if err := os.RemoveAll(session.dir); err != nil {
					t.Fatal(err)
				}
			}
			opens("after a restart", tc.restarted)
			if check, err := VerifyPassphrase("my own words"); err != nil || !check.Valid {
				t.Errorf("the passphrase no longer opens it: %+v, %v", check, err)
			}
			if !tc.server {
				if _, err := os.Stat(filepath.Join(filepath.Dir(path), localKeyFile)); !os.IsNotExist(err) {
					t.Errorf("a desktop got a key file: %v", err)
				}
			}
		})
	}
}

func TestTheComputersKeyCanBeTakenAwayAgain(t *testing.T) {
	path := useBareComputer(t)
	asServer(t, true)
	if _, err := InitializeStore("my own words"); err != nil {
		t.Fatal(err)
	}
	if err := Default().Put("svc", "key", "a value"); err != nil {
		t.Fatal(err)
	}
	if _, err := KeepOpen("my own words"); err != nil {
		t.Fatal(err)
	}
	SetPassphrase("")
	if err := OnlyPassphraseStore("other words"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("a wrong passphrase: %v", err)
	}
	if _, err := Default().Get("svc", "key"); err != nil {
		t.Fatalf("a wrong passphrase took the key away: %v", err)
	}
	if err := OnlyPassphraseStore("my own words"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), localKeyFile)); !os.IsNotExist(err) {
		t.Errorf("the key file is still there: %v", err)
	}
	if value, err := Default().Get("svc", "key"); err == nil {
		t.Errorf("the store still opens by itself: %q", value)
	}
	if _, err := UnlockStore("my own words"); err != nil {
		t.Errorf("the passphrase: %v", err)
	}
}

func TestAServerWithADamagedKeyFileSaysTheAnswerDoesNotLast(t *testing.T) {
	path := useBareComputer(t)
	asServer(t, true)
	if _, err := InitializeStore("my own words"); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(filepath.Dir(path), localKeyFile)
	if err := os.WriteFile(key, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if kept, err := KeepOpen("my own words"); err == nil || kept != KeptForThisProgram {
		t.Fatalf("KeepOpen = %v, %v", kept, err)
	}
	if held, err := os.ReadFile(key); err != nil || string(held) != "half" {
		t.Errorf("key file = %q, %v", held, err)
	}
}
