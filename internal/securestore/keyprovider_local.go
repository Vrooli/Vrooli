package securestore

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/tuning"
)

const (
	// providerLocalKey is for a computer with no TPM, no desktop key store and
	// nobody to choose a passphrase: its key is made here and kept here.
	providerLocalKey = "local-key"
	// KeyStoreKeyFile means that the key is a file of this user on the same disk. It
	// keeps out other users, and protects a copy of the store alone. It does not
	// protect against somebody who has the whole disk.
	KeyStoreKeyFile = "key-file"
	localKeyFile    = "secrets.key"
)

// localKeyProvider wraps the data key with a key file beside the store. The
// file exists only where makeLocalKey made one. A store that a person protects
// with a passphrase gets it only through KeepOpen.
type localKeyProvider struct{ path string }

// newLocalKeyProvider finds the key beside the store. The repo contract names
// it "secrets_key" and keeps it out of backups.
func newLocalKeyProvider() localKeyProvider {
	store, err := credentialStorePath()
	if err != nil {
		return localKeyProvider{}
	}
	return localKeyProvider{path: filepath.Join(filepath.Dir(store), localKeyFile)}
}

func (localKeyProvider) Name() string { return providerLocalKey }

func (provider localKeyProvider) key() ([]byte, error) {
	if provider.path == "" {
		return nil, fmt.Errorf("%w: this computer has no place for a key", errKeyProviderUnavailable)
	}
	raw, err := os.ReadFile(provider.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: this computer keeps no key of its own", errKeyProviderUnavailable)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errKeyProviderUnavailable, err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != dataKeyLen {
		return nil, fmt.Errorf("%w: %s holds no key", errKeyProviderUnavailable, provider.path)
	}
	return key, nil
}

func (provider localKeyProvider) Available() (string, error) {
	if _, err := provider.key(); err != nil {
		return "", err
	}
	return KeyStoreKeyFile, nil
}

func (provider localKeyProvider) Wrap(dataKey []byte) (wrappedKey, error) {
	key, err := provider.key()
	if err != nil {
		return wrappedKey{}, err
	}
	ciphertext, err := sealDataKey(key, dataKey, providerLocalKey)
	if err != nil {
		return wrappedKey{}, err
	}
	return wrappedKey{Provider: providerLocalKey, KeyStore: KeyStoreKeyFile, Ciphertext: ciphertext}, nil
}

func (provider localKeyProvider) Unwrap(wrap wrappedKey) ([]byte, error) {
	if err := checkWrapProvider(wrap, providerLocalKey); err != nil {
		return nil, err
	}
	key, err := provider.key()
	if err != nil {
		return nil, err
	}
	return openDataKey(key, wrap.Ciphertext, providerLocalKey, errWrongLocalKey)
}

// errNothingProtects: this computer has nothing yet that can protect a key.
var errNothingProtects = errors.New("no key provider can protect a data key on this host")

var errWrongLocalKey = fmt.Errorf("%w: the key of this computer does not open its store", errKeyProviderUnavailable)

// makeLocalKey makes the key, unless an earlier attempt already did.
func (provider localKeyProvider) makeLocalKey() error {
	if _, err := provider.key(); err == nil {
		return nil
	}
	if provider.path == "" {
		return errKeyProviderUnavailable
	}
	if _, err := os.Lstat(provider.path); err == nil {
		return fmt.Errorf("%s is there but holds no key; move it away and try again", provider.path)
	}
	key, err := newDataKey()
	if err != nil {
		return err
	}
	return config.WriteOwnedFileDurable(provider.path, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), tuning.PermSecret)
}

// forgetLocalKey removes the key. The store must have another way in by then.
func (provider localKeyProvider) forgetLocalKey() error {
	if provider.path == "" {
		return nil
	}
	if err := os.Remove(provider.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove the key of this computer: %w", err)
	}
	return nil
}

// ProtectedByThisComputer says whether the store opens with this computer's own
// key and with nothing a person knows.
func ProtectedByThisComputer() (bool, error) {
	own, persons, err := whatOpensIt()
	return own && !persons, err
}

// HasOwnKey says whether this computer's own key opens the store, alone or
// beside a passphrase.
func HasOwnKey() (bool, error) {
	own, _, err := whatOpensIt()
	return own, err
}

func whatOpensIt() (own, persons bool, err error) {
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil || !encrypted.initialized() {
		return false, false, err
	}
	file, err := readSealedFile(encrypted.path)
	if err != nil {
		return false, false, encrypted.classifyFileError(err)
	}
	_, own = file.wrapFor(providerLocalKey)
	_, persons = file.wrapFor(providerPassphrase)
	return own, persons, nil
}

// ChoosePassphraseStore replaces this computer's own key with a passphrase a
// person chose. From then on the store asks for it after every restart.
func ChoosePassphraseStore(passphrase string) error {
	own, err := ProtectedByThisComputer()
	if err != nil {
		return err
	}
	if !own {
		return errors.New("this store is not protected by a key of this computer")
	}
	if _, err := AddPassphraseWrap(passphrase); err != nil {
		return err
	}
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return err
	}
	if err := encrypted.dropWrap(providerLocalKey); err != nil {
		return err
	}
	return newLocalKeyProvider().forgetLocalKey()
}

// OnlyPassphraseStore takes this computer's own key away from a store that a
// passphrase opens too. The passphrase is proved first, so nobody locks
// themselves out.
func OnlyPassphraseStore(passphrase string) error {
	check, err := VerifyPassphrase(passphrase)
	if err != nil {
		return err
	}
	if !check.Valid {
		return ErrWrongPassphrase
	}
	encrypted, _, err := encryptedStoreForAdmin()
	if err != nil {
		return err
	}
	if err := encrypted.dropWrap(providerLocalKey); err != nil {
		return err
	}
	return newLocalKeyProvider().forgetLocalKey()
}
