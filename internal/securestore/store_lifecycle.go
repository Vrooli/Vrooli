package securestore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"
)

// InitializeStore creates the encrypted store on this host. Without a passphrase
// it uses what this computer has: its key store, its TPM, or else a key of its
// own that is made here. So a server comes back after a restart, and is set up,
// with nobody there.
func InitializeStore(passphrase string) (StoreStatus, error) {
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return StoreStatus{}, err
	}
	SetPassphrase(passphrase)
	if passphrase != "" && !encrypted.initialized() {
		// Left by an attempt that stopped halfway. The person's passphrase is
		// not to have an easier way in beside it.
		if err := newLocalKeyProvider().forgetLocalKey(); err != nil {
			return StoreStatus{}, err
		}
	}
	_, err = encrypted.initialize()
	if passphrase == "" && errors.Is(err, errNothingProtects) {
		if err := newLocalKeyProvider().makeLocalKey(); err != nil {
			return StoreStatus{}, fmt.Errorf("make a key for this computer: %w", err)
		}
		_, err = encrypted.initialize()
	}
	if err != nil {
		return StoreStatus{}, err
	}
	return DescribeStore()
}

// lockedStoresFolder is where a store that nothing opens is kept. The repo
// contract names it "backups".
const lockedStoresFolder = "backups"

// StartOver puts a store that is out of reach aside and makes an empty one, so
// that its keys can be typed in again. The locked one is kept: on the computer
// that has its key it still opens. It returns where that file is now.
func StartOver() (string, error) {
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return "", err
	}
	status, err := DescribeStore()
	if err != nil {
		return "", err
	}
	if !status.OutOfReach {
		return "", errors.New("the saved keys on this computer are not out of reach, so nothing was changed")
	}
	// Found out before anything moves: a damaged key file is never replaced.
	local := newLocalKeyProvider()
	if _, err := os.Lstat(local.path); err == nil {
		if _, err := local.key(); err != nil {
			return "", fmt.Errorf("%s is there but holds no key; move it away and try again", local.path)
		}
	}
	folder := filepath.Join(filepath.Dir(encrypted.path), lockedStoresFolder)
	if err := os.MkdirAll(folder, tuning.PermPrivateDir); err != nil {
		return "", fmt.Errorf("make a place for the locked keys: %w", err)
	}
	kept := filepath.Join(folder, "locked-keys-"+time.Now().UTC().Format("20060102T150405.000000000Z")+".json")
	if err := os.Rename(encrypted.path, kept); err != nil {
		return "", fmt.Errorf("put the locked keys aside: %w", err)
	}
	if _, err := InitializeStore(""); err != nil {
		return "", errors.Join(fmt.Errorf("start with no keys: %w", err), os.Rename(kept, encrypted.path))
	}
	return kept, nil
}

// UnlockStore opens the encrypted store with an operator passphrase and keeps
// the result available to later commands. It proves the passphrase before
// reporting success, so an operator never walks away believing a typo unlocked
// anything.
func UnlockStore(passphrase string) (StoreStatus, error) {
	if err := RepairCredentialStoreOwnership(); err != nil {
		return StoreStatus{}, err
	}
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return StoreStatus{}, err
	}
	if !encrypted.initialized() {
		return StoreStatus{}, fmt.Errorf("%w: no credential store on this host; run `vrooli credentials store init`", ErrAbsent)
	}
	SetPassphrase(passphrase)
	if err := encrypted.lock(); err != nil {
		return StoreStatus{}, err
	}
	if _, _, err := encrypted.open(); err != nil {
		// A passphrase that opened nothing must not be tried again later.
		SetPassphrase("")
		if check, checkErr := verifyPassphrase(encrypted, passphrase); checkErr == nil && !check.Valid {
			return StoreStatus{}, ErrWrongPassphrase
		}
		return StoreStatus{}, err
	}
	return DescribeStore()
}

// LockStore discards the open data key immediately, both in this process and
// for later ones.
func LockStore() error {
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return err
	}
	SetPassphrase("")
	return encrypted.lock()
}

// ChangePassphraseStore replaces the passphrase wrap around the existing data
// key. It first opens the store with the current passphrase, so a wrong
// current value leaves the file untouched. Stored credential entries are not
// read or re-encrypted.
func ChangePassphraseStore(current, next string) error {
	current = strings.TrimSpace(current)
	next = strings.TrimSpace(next)
	if current == "" || next == "" {
		return fmt.Errorf("current and new credential store passphrases are required")
	}
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return err
	}
	return changePassphraseStore(encrypted, current, next)
}

// ErrPassphraseWrapExists refuses AddPassphraseWrap on a store that already
// has a passphrase wrap: replacing that one proves the current passphrase
// first, which is ChangePassphraseStore's job.
var ErrPassphraseWrapExists = errors.New("credential store already has a passphrase wrap; change it with `vrooli credentials store change-passphrase`")

// ErrNoPassphraseWrap reports a store that opens only through unattended
// wraps, so there is no passphrase to verify.
var ErrNoPassphraseWrap = errors.New("credential store has no passphrase wrap")

// AddPassphraseWrap gives a store that opens only through an unattended wrap
// (TPM, host key, Keychain, DPAPI) a passphrase wrap as well, so whoever holds
// the passphrase can still open it after that binding is lost. A Bridge
// control plane uses it to escrow a recovery passphrase for a node it
// manages. The store is opened through its existing wraps; the data key and
// every stored value are unchanged, and no existing wrap is touched.
func AddPassphraseWrap(next string) (PassphraseCheck, error) {
	next = strings.TrimSpace(next)
	if next == "" {
		return PassphraseCheck{}, fmt.Errorf("a new credential store passphrase is required")
	}
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return PassphraseCheck{}, err
	}
	return addPassphraseWrap(encrypted, next)
}

func addPassphraseWrap(encrypted *encryptedStore, next string) (PassphraseCheck, error) {
	if !encrypted.initialized() {
		return PassphraseCheck{}, fmt.Errorf("%w: no credential store on this host; run `vrooli credentials store init`", ErrAbsent)
	}
	file, err := readSealedFile(encrypted.path)
	if err != nil {
		return PassphraseCheck{}, encrypted.classifyFileError(err)
	}
	if _, found := file.wrapFor(providerPassphrase); found {
		return PassphraseCheck{}, ErrPassphraseWrapExists
	}
	wrap, err := encrypted.addWrap(passphraseProvider{passphrase: next})
	// Zero the opened data key, but leave the session unlock cache alone:
	// adding a recovery wrap is not a lock, and clearing it would end an
	// operator's unlocked session as a side effect.
	encrypted.forgetDataKey()
	if err != nil {
		return PassphraseCheck{}, err
	}
	generation, err := passphraseWrapGeneration(wrap)
	if err != nil {
		return PassphraseCheck{}, err
	}
	return PassphraseCheck{Valid: true, Generation: generation}, nil
}

// forgetDataKey zeroes this process's copy of the data key without touching
// the session unlock cache (compare lock).
func (store *encryptedStore) forgetDataKey() {
	store.mu.Lock()
	defer store.mu.Unlock()
	for index := range store.dataKey {
		store.dataKey[index] = 0
	}
	store.dataKey = nil
	store.openedBy = ""
	store.keyStore = ""
}

// PassphraseCheck is the non-secret answer to "does this passphrase open the
// store's passphrase wrap", with the wrap's rotation counter.
type PassphraseCheck struct {
	Valid      bool   `json:"valid"`
	Generation uint64 `json:"generation,omitempty"`
}

// VerifyPassphrase reports whether passphrase opens the store's own passphrase
// wrap. It consults no other wrap, no unlock cache, and no node unlock socket,
// so a working TPM or host-bound wrap cannot make a wrong passphrase look
// right, and it changes nothing on disk or in any cache.
func VerifyPassphrase(passphrase string) (PassphraseCheck, error) {
	passphrase = strings.TrimSpace(passphrase)
	if passphrase == "" {
		return PassphraseCheck{}, fmt.Errorf("a credential store passphrase is required")
	}
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return PassphraseCheck{}, err
	}
	return verifyPassphrase(encrypted, passphrase)
}

func verifyPassphrase(encrypted *encryptedStore, passphrase string) (PassphraseCheck, error) {
	if !encrypted.initialized() {
		return PassphraseCheck{}, fmt.Errorf("%w: no credential store on this host; run `vrooli credentials store init`", ErrAbsent)
	}
	file, err := readSealedFile(encrypted.path)
	if err != nil {
		return PassphraseCheck{}, encrypted.classifyFileError(err)
	}
	wrap, found := file.wrapFor(providerPassphrase)
	if !found {
		return PassphraseCheck{}, ErrNoPassphraseWrap
	}
	generation, err := passphraseWrapGeneration(wrap)
	if err != nil {
		return PassphraseCheck{}, err
	}
	dataKey, err := (passphraseProvider{passphrase: passphrase}).Unwrap(wrap)
	for index := range dataKey {
		dataKey[index] = 0
	}
	if errors.Is(err, ErrWrongPassphrase) {
		return PassphraseCheck{Valid: false, Generation: generation}, nil
	}
	if err != nil {
		return PassphraseCheck{}, err
	}
	return PassphraseCheck{Valid: true, Generation: generation}, nil
}

func changePassphraseStore(encrypted *encryptedStore, current, next string) error {
	// Validate the supplied current passphrase against its own wrap. The
	// normal store chain may also have a host-bound wrap; using it here would let
	// a typo pass and would violate the command's promise that the current
	// passphrase is required before rotation.
	currentStore := newEncryptedStore(encrypted.path, passphraseProvider{passphrase: current})
	currentStore.cache = noUnlockCache{}
	if _, _, err := currentStore.open(); err != nil {
		currentStore.forgetDataKey()
		return err
	}
	currentStore.forgetDataKey()
	file, err := readSealedFile(encrypted.path)
	if err != nil {
		return err
	}
	currentWrap, found := file.wrapFor(providerPassphrase)
	if !found {
		return fmt.Errorf("credential store has no passphrase wrap")
	}
	currentGeneration, err := passphraseWrapGeneration(currentWrap)
	if err != nil {
		return err
	}
	SetPassphrase(current)
	if _, err := encrypted.addWrap(passphraseProvider{passphrase: next, generation: currentGeneration + 1}); err != nil {
		_ = encrypted.lock()
		SetPassphrase("")
		return err
	}
	SetPassphrase("")
	// Nothing stays unlocked across a change of passphrase. The change gives the
	// store a new fingerprint, and the key kept under the old one still opens it.
	if err := errors.Join(encrypted.lock(), encrypted.clearUnlocks(unlockIdentities(file))); err != nil {
		return fmt.Errorf("the passphrase is changed, but this login session may still open the store: %w", err)
	}
	return nil
}
