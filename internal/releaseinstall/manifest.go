package releaseinstall

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// ManifestAsset is the signed, newline-delimited "sha256  name" list in a
	// Vrooli release.
	ManifestAsset = "SHA256SUMS"
	// SignatureAsset carries the base64 RSA-SHA256 signature over ManifestAsset.
	SignatureAsset = "SHA256SUMS.sig"
	// PublicKeyAsset is the release trust anchor published beside the manifest.
	PublicKeyAsset = "vrooli-release.pub"
	// SourceAsset is the authenticated repository archive.
	SourceAsset = "vrooli-source.tar.gz"
	// ResourceIndexAsset selects managed-service artifacts for this release.
	ResourceIndexAsset = "resource-artifacts-v1.txt"
)

// Manifest maps release asset names to lowercase SHA-256 digests.
type Manifest map[string]string

// LoadManifest reads and validates a release checksum manifest. Every
// non-empty line must be a 64-hex digest followed by a safe asset name, so a
// malformed manifest fails before any checksum can be trusted.
func LoadManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read release manifest: %w", err)
	}
	return parseManifest(data)
}

func parseManifest(data []byte) (Manifest, error) {
	manifest := make(Manifest)
	for lineNumber, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("release manifest line %d is malformed", lineNumber+1)
		}
		digest := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "*")
		if !isHexSHA256(digest) {
			return nil, fmt.Errorf("release manifest line %d has an invalid SHA-256 digest", lineNumber+1)
		}
		if !SafeAssetName(name) {
			return nil, fmt.Errorf("release manifest line %d has an unsafe asset name %q", lineNumber+1, name)
		}
		if _, exists := manifest[name]; exists {
			return nil, fmt.Errorf("release manifest repeats asset %q", name)
		}
		manifest[name] = digest
	}
	if len(manifest) == 0 {
		return nil, errors.New("release manifest is empty")
	}
	return manifest, nil
}

// VerifyManifestSignature authenticates the manifest bytes with the release
// public key. Both the shell/PowerShell bootstrap shims and the Go installer
// perform this check, so a verifier cannot be bypassed by substituting the
// other path.
func VerifyManifestSignature(manifestPath, signaturePath, publicKeyPath string) error {
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("read release manifest: %w", err)
	}
	publicPEM, err := os.ReadFile(publicKeyPath)
	if err != nil {
		return fmt.Errorf("read release public key: %w", err)
	}
	encodedSignature, err := os.ReadFile(signaturePath)
	if err != nil {
		return fmt.Errorf("read release signature: %w", err)
	}
	return verifySignature(manifestBytes, encodedSignature, publicPEM)
}

func verifySignature(manifestBytes, encodedSignature, publicPEM []byte) error {
	block, _ := pem.Decode(publicPEM)
	if block == nil {
		return errors.New("release public key is not valid PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse release public key: %w", err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return errors.New("release public key is not RSA")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encodedSignature)))
	if err != nil {
		return fmt.Errorf("decode release signature: %w", err)
	}
	digest := sha256.Sum256(manifestBytes)
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return fmt.Errorf("release signature verification failed")
	}
	return nil
}

// VerifyFile checks one asset against its manifest digest.
func (m Manifest) VerifyFile(name, path string) error {
	expected, ok := m[name]
	if !ok {
		return fmt.Errorf("release checksum manifest does not contain %s", name)
	}
	actual, err := fileSHA256(path)
	if err != nil {
		return fmt.Errorf("checksum %s: %w", name, err)
	}
	if actual != expected {
		return fmt.Errorf("checksum mismatch for %s\nexpected: %s\nactual:   %s", name, expected, actual)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func isHexSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// SafeAssetName accepts only flat release asset/file names. Paths are never
// accepted from a manifest or resource index.
func SafeAssetName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
