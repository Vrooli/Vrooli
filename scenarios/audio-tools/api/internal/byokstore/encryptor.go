package byokstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"audio-tools/internal/envx"
)

// KeyEnvVar names the env var consulted before falling back to a
// persisted key file.
const KeyEnvVar = "AUDIO_TOOLS_DB_KEY"

// Encryptor wraps a 256-bit AES-GCM key.
type Encryptor struct {
	aead cipher.AEAD
}

// NewEncryptor builds an Encryptor from a 32-byte key.
func NewEncryptor(key []byte) (*Encryptor, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("byokstore: key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Encryptor{aead: aead}, nil
}

// Seal returns ciphertext = nonce || gcm(plaintext).
func (e *Encryptor) Seal(plaintext []byte) ([]byte, error) {
	return e.SealWithAAD(plaintext, nil)
}

func (e *Encryptor) SealWithAAD(plaintext, associatedData []byte) ([]byte, error) {
	nonce := make([]byte, e.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ct := e.aead.Seal(nil, nonce, plaintext, associatedData)
	return append(nonce, ct...), nil
}

// Open reverses Seal. Returns ErrInvalidCiphertext when the input is
// malformed.
func (e *Encryptor) Open(ciphertext []byte) ([]byte, error) {
	return e.OpenWithAAD(ciphertext, nil)
}

func (e *Encryptor) OpenWithAAD(ciphertext, associatedData []byte) ([]byte, error) {
	ns := e.aead.NonceSize()
	if len(ciphertext) < ns+e.aead.Overhead() {
		return nil, ErrInvalidCiphertext
	}
	nonce, ct := ciphertext[:ns], ciphertext[ns:]
	return e.aead.Open(nil, nonce, ct, associatedData)
}

// ErrInvalidCiphertext indicates the input is shorter than the AEAD
// requires or otherwise corrupt.
var ErrInvalidCiphertext = errors.New("byokstore: invalid ciphertext")

// LoadOrCreateKey reads the key from AUDIO_TOOLS_DB_KEY (hex). If the
// env var is empty it reads/persists a key file at keyPath, creating a
// new random key on first boot. Returns the 32-byte key.
//
// Production path uses the process environment via envx.OS{}; tests
// inject envx.Reader through LoadOrCreateKeyWith.
func LoadOrCreateKey(keyPath string) ([]byte, error) {
	return LoadOrCreateKeyWith(keyPath, envx.OS{})
}

// LoadOrCreateKeyWith is the env-reader-injected variant. Tests pass a
// mocks.FakeEnv to assert which keys were read without mutating process
// env via t.Setenv.
func LoadOrCreateKeyWith(keyPath string, env envx.Reader) ([]byte, error) {
	if env == nil {
		env = envx.OS{}
	}
	if hexKey := env.Get(KeyEnvVar); hexKey != "" {
		k, err := hex.DecodeString(hexKey)
		if err != nil {
			return nil, fmt.Errorf("byokstore: invalid %s: %w", KeyEnvVar, err)
		}
		if len(k) != 32 {
			return nil, fmt.Errorf("byokstore: %s must be 32 bytes (64 hex chars)", KeyEnvVar)
		}
		return k, nil
	}
	if b, err := os.ReadFile(keyPath); err == nil {
		k, decErr := hex.DecodeString(string(b))
		if decErr != nil || len(k) != 32 {
			return nil, fmt.Errorf("byokstore: existing key file %q is invalid; refusing to replace it", keyPath)
		}
		return k, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("byokstore: read key file %q: %w", keyPath, err)
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(keyPath), ".audio-tools-key-*")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if _, err := tmp.Write([]byte(hex.EncodeToString(k))); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(tmpPath, keyPath); errors.Is(err, os.ErrExist) {
		// Another process initialized the key concurrently. Use its key rather
		// than overwriting it and making previously encrypted data unreadable.
		return LoadOrCreateKeyWith(keyPath, env)
	} else if err != nil {
		return nil, err
	}
	return k, nil
}
