// Package releaseauthority owns the project-local release signing authority.
//
// The private key is held by the existing credential authority, which writes
// only to the operating system's secure credential facility. This package
// never creates a private-key file, accepts a key through argv, or returns key
// material to a caller. The public trust anchor remains repository-visible so
// desktop packaging and offline verification can remain deterministic.
package releaseauthority

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	authorityParameterB = 3072
)

const (
	identityName = "vrooli/release-authority"
	privateField = "rsa-pkcs8-v1"
	publicPath   = "install/vrooli-release.pub"
)

// Status intentionally contains public operational state only.
type Status struct {
	Configured       bool   `json:"configured"`
	TrustAnchorMatch bool   `json:"trust_anchor_match"`
	KeyID            string `json:"key_id,omitempty"`
	Provider         string `json:"provider"`
}

// Authority generates, retains, and uses a release signing key without
// exposing its private material outside the native credential authority.
type Authority struct {
	credentials *credentialauthority.Authority
	identity    credentialauthority.Identity
}

func New(credentials *credentialauthority.Authority) (*Authority, error) {
	if credentials == nil {
		return nil, errors.New("release authority requires a native credential authority")
	}
	identity, err := credentialauthority.ParseIdentity(identityName)
	if err != nil {
		return nil, fmt.Errorf("parse release authority identity: %w", err)
	}
	return &Authority{credentials: credentials, identity: identity}, nil
}

// Initialize creates the authority only if none exists. Existing public trust
// anchors are protected: replacing one requires explicit operator intent.
func (a *Authority) Initialize(root string, replaceTrustAnchor bool) (Status, error) {
	before := a.credentials.Status(a.identity, privateField)
	key, configured, err := a.privateKey()
	if err != nil {
		return Status{}, err
	}
	if !configured {
		key, err = rsa.GenerateKey(rand.Reader, authorityParameterB)
		if err != nil {
			return Status{}, fmt.Errorf("generate release authority key: %w", err)
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return Status{}, fmt.Errorf("marshal release authority key: %w", err)
		}
		privatePEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
		err = a.activatePrivateKey(privatePEM, before.Version)
		if err != nil {
			return Status{}, fmt.Errorf("activate release authority key: %w", err)
		}
	}

	if err := writeTrustAnchors(root, publicPEM(key), replaceTrustAnchor); err != nil {
		return Status{}, err
	}
	return a.statusWithKey(root, key), nil
}

// Regenerate replaces the private key and trust anchor together. It is a
// destructive trust-root reset and is deliberately separate from Initialize.
func (a *Authority) Regenerate(root string) (Status, error) {
	before := a.credentials.Status(a.identity, privateField)
	if !before.Configured || before.Version == "" {
		return Status{}, errors.New("release authority must have a versioned active key before rotation")
	}
	key, err := rsa.GenerateKey(rand.Reader, authorityParameterB)
	if err != nil {
		return Status{}, fmt.Errorf("generate replacement release authority key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return Status{}, fmt.Errorf("marshal replacement release authority key: %w", err)
	}
	err = a.activatePrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), before.Version)
	if err != nil {
		return Status{}, fmt.Errorf("activate replacement release authority key: %w", err)
	}
	if err := writeTrustAnchors(root, publicPEM(key), true); err != nil {
		return Status{}, err
	}
	return a.statusWithKey(root, key), nil
}

// activatePrivateKey stages generated signing material and commits it only
// against the authority version observed before generation. The private PEM
// remains inside the credential authority API; callers receive only a version.
func (a *Authority) activatePrivateKey(privatePEM []byte, expectedVersion string) error {
	candidate, err := a.credentials.PutCandidate(a.identity, privateField, string(privatePEM))
	if err != nil {
		return err
	}
	if candidate.ExpectedVersion != expectedVersion {
		return credentialauthority.ErrVersionConflict
	}
	if err := a.credentials.ActivateCandidateIfVersion(candidate, expectedVersion); err != nil {
		return err
	}
	return nil
}

func (a *Authority) Status(root string) (Status, error) {
	key, configured, err := a.privateKey()
	if err != nil {
		return Status{}, err
	}
	status := Status{Configured: configured, Provider: "native-secure-store"}
	if !configured {
		return status, nil
	}
	return a.statusWithKey(root, key), nil
}

// SignStage writes the production detached envelope after validating the
// staged manifest and its artifact hashes. It never signs an unchecked stage.
func (a *Authority) SignStage(root, stage string, overwrite bool) (resourcedeployment.ReleaseSignature, error) {
	key, configured, err := a.privateKey()
	if err != nil {
		return resourcedeployment.ReleaseSignature{}, err
	}
	if !configured {
		return resourcedeployment.ReleaseSignature{}, errors.New("release authority is not initialized")
	}
	if !a.statusWithKey(root, key).TrustAnchorMatch {
		return resourcedeployment.ReleaseSignature{}, errors.New("managed release authority does not match install/vrooli-release.pub; initialize with an explicit trust-anchor replacement before signing")
	}
	manifest, err := resourcedeployment.LoadReleaseManifest(stage)
	if err != nil {
		return resourcedeployment.ReleaseSignature{}, err
	}
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		return resourcedeployment.ReleaseSignature{}, err
	}
	for _, artifact := range manifest.Artifacts {
		path := filepath.Join(stage, artifact.Name)
		actual, err := stagedArtifactDigest(path)
		if err != nil {
			return resourcedeployment.ReleaseSignature{}, fmt.Errorf("hash staged artifact %s: %w", artifact.Name, err)
		}
		if actual != artifact.SHA256 {
			return resourcedeployment.ReleaseSignature{}, fmt.Errorf("staged artifact %s hash mismatch", artifact.Name)
		}
	}
	digest := sha256.Sum256(canonical)
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return resourcedeployment.ReleaseSignature{}, fmt.Errorf("sign release manifest: %w", err)
	}
	envelope := resourcedeployment.ReleaseSignature{SchemaVersion: "v1", KeyID: keyID(key), Algorithm: "rsa-pkcs1v15-sha256", Signature: base64.StdEncoding.EncodeToString(signature)}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return resourcedeployment.ReleaseSignature{}, err
	}
	path := filepath.Join(stage, "release-manifest.sig.json")
	flags := os.O_WRONLY | os.O_CREATE
	if overwrite {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}
	file, err := os.OpenFile(path, flags, tuning.PermFile)
	if err != nil {
		return resourcedeployment.ReleaseSignature{}, fmt.Errorf("create release signature: %w", err)
	}
	if _, err = file.Write(append(encoded, '\n')); err != nil {
		_ = file.Close()
		return resourcedeployment.ReleaseSignature{}, fmt.Errorf("write release signature: %w", err)
	}
	if err = file.Close(); err != nil {
		return resourcedeployment.ReleaseSignature{}, fmt.Errorf("close release signature: %w", err)
	}
	return envelope, nil
}

// SignChecksums authenticates the installer's SHA256SUMS with the release
// authority key, writing SHA256SUMS.sig beside it. The signature is base64 of
// the RSA-SHA256 signature over the manifest bytes, exactly as the release
// packager emits it and as the shell and PowerShell bootstrap shims verify it
// against install/vrooli-release.pub. The manifest is validated before signing,
// and the signature is proven against the published anchor before it is left in
// place, so a signature this authority publishes always verifies.
func (a *Authority) SignChecksums(root, stage string, overwrite bool) (string, error) {
	key, err := a.signingKey(root)
	if err != nil {
		return "", err
	}
	manifestPath := filepath.Join(stage, ChecksumManifestFile)
	if _, err := releaseinstall.LoadManifest(manifestPath); err != nil {
		return "", err
	}
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", fmt.Errorf("read staged %s: %w", ChecksumManifestFile, err)
	}
	digest := sha256.Sum256(manifest)
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign %s: %w", ChecksumManifestFile, err)
	}
	signaturePath := filepath.Join(stage, ChecksumSignatureFile)
	if err := writeStageFile(stage, ChecksumSignatureFile, []byte(base64.StdEncoding.EncodeToString(signature)), overwrite); err != nil {
		return "", err
	}
	// The installer's own verifier must accept the signature against the public
	// anchor; a signature that does not verify is removed rather than published.
	if err := releaseinstall.VerifyManifestSignature(manifestPath, signaturePath, filepath.Join(root, publicPath)); err != nil {
		_ = os.Remove(signaturePath)
		return "", fmt.Errorf("signed %s does not verify against install/vrooli-release.pub: %w", ChecksumManifestFile, err)
	}
	return keyID(key), nil
}

// Stage files of a package and of the list of apps.
const (
	ComponentEntryFile   = "entry.json"
	ComponentArchiveFile = "component.tar.gz"
	ComponentSignedFile  = "entry.signed.json"
	AppListFile          = "app-list.bin"
	AppListSignedFile    = "app-list.signed.json"
)

// ChecksumManifestFile and ChecksumSignatureFile name the installer's checksum
// manifest and its detached signature in a staged release. They are the same
// assets the bootstrap shims fetch and verify, so the names are owned by the
// installer and reused here.
const (
	ChecksumManifestFile  = releaseinstall.ManifestAsset
	ChecksumSignatureFile = releaseinstall.SignatureAsset
)

// SignComponent validates the exact package before signing its canonical
// metadata, for a component and for a whole app alike. The stage holds
// entry.json and component.tar.gz; the signed entry is written beside them.
func (a *Authority) SignComponent(root, stage string, overwrite bool) (component.SignedEntry, error) {
	key, err := a.signingKey(root)
	if err != nil {
		return component.SignedEntry{}, err
	}
	encoded, err := readStageFile(stage, ComponentEntryFile, 1<<20)
	if err != nil {
		return component.SignedEntry{}, err
	}
	var entry component.Entry
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&entry); err != nil {
		return component.SignedEntry{}, fmt.Errorf("decode component entry: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return component.SignedEntry{}, errors.New("component entry must contain exactly one JSON object")
	}
	if entry.Desktop != nil {
		if !entry.HasDesktopProof() {
			return component.SignedEntry{}, errors.New("desktop signature requires reviewed startup evidence")
		}
		if err := component.RequireStarted(stage, entry); err != nil {
			return component.SignedEntry{}, err
		}
	}
	canonical, err := entry.CanonicalBytes()
	if err != nil {
		return component.SignedEntry{}, fmt.Errorf("validate component entry: %w", err)
	}
	verify, err := os.MkdirTemp(stage, ".component-verify-")
	if err != nil {
		return component.SignedEntry{}, fmt.Errorf("create component verification directory: %w", err)
	}
	defer os.RemoveAll(verify)
	if err := entry.Unpack(context.Background(), filepath.Join(stage, ComponentArchiveFile), filepath.Join(verify, "tree")); err != nil {
		return component.SignedEntry{}, fmt.Errorf("component archive does not match its entry: %w", err)
	}
	// A fresh trial invalidates the previous pass before it starts. A trial
	// begun during a long verification also invalidates this review.
	if entry.Desktop != nil {
		if err := component.RequireStarted(stage, entry); err != nil {
			return component.SignedEntry{}, err
		}
	}
	signature, err := signPayload(key, canonical)
	if err != nil {
		return component.SignedEntry{}, fmt.Errorf("sign component entry: %w", err)
	}
	signed := component.SignedEntry{Entry: entry, Signature: signature}
	encoded, err = json.Marshal(signed)
	if err != nil {
		return component.SignedEntry{}, err
	}
	return signed, writeStageFile(stage, ComponentSignedFile, encoded, overwrite)
}

// SignAppList signs the public list of apps. The stage holds app-list.bin, the
// encoded list exactly as the website prepared it. The signature covers those
// bytes, so what is published is what was checked here.
func (a *Authority) SignAppList(root, stage string, overwrite bool) (*listv1.AppList, error) {
	key, err := a.signingKey(root)
	if err != nil {
		return nil, err
	}
	encoded, err := readStageFile(stage, AppListFile, offers.MaxListBytes)
	if err != nil {
		return nil, err
	}
	list, err := offers.Decode(encoded)
	if err != nil {
		return nil, err
	}
	signature, err := signPayload(key, offers.SigningBytes(encoded))
	if err != nil {
		return nil, fmt.Errorf("sign app list: %w", err)
	}
	signed, err := protojson.Marshal(&listv1.SignedAppList{List: encoded, Signature: &listv1.AppListSignature{
		SchemaVersion: signature.SchemaVersion, KeyId: signature.KeyID, Algorithm: signature.Algorithm, Signature: signature.Signature,
	}})
	if err != nil {
		return nil, err
	}
	return list, writeStageFile(stage, AppListSignedFile, signed, overwrite)
}

// signingKey returns the key only when computers would accept its signatures.
func (a *Authority) signingKey(root string) (*rsa.PrivateKey, error) {
	key, configured, err := a.privateKey()
	if err != nil {
		return nil, err
	}
	if !configured {
		return nil, errors.New("release authority is not initialized")
	}
	if !a.statusWithKey(root, key).TrustAnchorMatch {
		return nil, errors.New("managed release authority does not match install/vrooli-release.pub; initialize with an explicit trust-anchor replacement before signing")
	}
	return key, nil
}

func signPayload(key *rsa.PrivateKey, payload []byte) (resourcedeployment.ReleaseSignature, error) {
	digest := sha256.Sum256(payload)
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return resourcedeployment.ReleaseSignature{}, err
	}
	return resourcedeployment.ReleaseSignature{SchemaVersion: "v1", KeyID: keyID(key), Algorithm: "rsa-pkcs1v15-sha256", Signature: base64.StdEncoding.EncodeToString(signature)}, nil
}

func readStageFile(stage, name string, limit int64) ([]byte, error) {
	path := filepath.Join(stage, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("the stage needs a regular %s no larger than %d bytes", name, limit)
	}
	return os.ReadFile(path)
}

// writeStageFile puts a signed document in place in one step. Without overwrite
// an existing one stays and is an error.
func writeStageFile(stage, name string, content []byte, overwrite bool) error {
	path := filepath.Join(stage, name)
	temporary, err := os.CreateTemp(stage, "."+name+"-*")
	if err != nil {
		return fmt.Errorf("stage %s: %w", name, err)
	}
	defer os.Remove(temporary.Name())
	if err = temporary.Chmod(0o600); err == nil {
		_, err = temporary.Write(append(content, '\n'))
	}
	if err == nil {
		err = temporary.Sync()
	}
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if !overwrite {
		if err := os.Link(temporary.Name(), path); err != nil {
			return fmt.Errorf("create %s: %w", name, err)
		}
		return nil
	}
	if existing, err := os.Lstat(path); err == nil && !existing.Mode().IsRegular() {
		return fmt.Errorf("existing %s is not a regular file", name)
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect %s: %w", name, err)
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return fmt.Errorf("replace %s: %w", name, err)
	}
	return nil
}

func fileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func stagedArtifactDigest(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return binaryfetch.TreeDigest(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// AddEvidence copies a durable evidence file into a release stage and updates
// its canonical manifest. A prior signature is removed because the manifest
// bytes have changed; the caller must explicitly sign the completed stage.
func (a *Authority) AddEvidence(stage, source, name, role, osName, arch, provenance string) (resourcedeployment.ReleaseArtifact, error) {
	if !resourcedeployment.IsSafeArtifactName(name) || strings.TrimSpace(role) == "" || strings.TrimSpace(provenance) == "" {
		return resourcedeployment.ReleaseArtifact{}, errors.New("evidence requires a safe name, role, and provenance")
	}
	info, err := os.Stat(source)
	if err != nil {
		return resourcedeployment.ReleaseArtifact{}, fmt.Errorf("stat evidence source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return resourcedeployment.ReleaseArtifact{}, errors.New("evidence source must be a regular file")
	}
	manifest, err := resourcedeployment.LoadReleaseManifest(stage)
	if err != nil {
		return resourcedeployment.ReleaseArtifact{}, err
	}
	for _, artifact := range manifest.Artifacts {
		if artifact.Name == name {
			return resourcedeployment.ReleaseArtifact{}, fmt.Errorf("release manifest already contains %q", name)
		}
	}
	in, err := os.Open(source)
	if err != nil {
		return resourcedeployment.ReleaseArtifact{}, fmt.Errorf("open evidence source: %w", err)
	}
	defer in.Close()
	destination := filepath.Join(stage, name)
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, tuning.PermFile)
	if err != nil {
		return resourcedeployment.ReleaseArtifact{}, fmt.Errorf("create staged evidence: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(destination)
		return resourcedeployment.ReleaseArtifact{}, fmt.Errorf("copy staged evidence: %w", err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(destination)
		return resourcedeployment.ReleaseArtifact{}, fmt.Errorf("close staged evidence: %w", err)
	}
	data, err := os.ReadFile(destination)
	if err != nil {
		return resourcedeployment.ReleaseArtifact{}, err
	}
	sum := sha256.Sum256(data)
	artifact := resourcedeployment.ReleaseArtifact{Name: name, SHA256: hex.EncodeToString(sum[:]), Role: role, OS: osName, Arch: arch, UpstreamProvenance: provenance}
	manifest.Artifacts = append(manifest.Artifacts, artifact)
	sort.Slice(manifest.Artifacts, func(i, j int) bool { return manifest.Artifacts[i].Name < manifest.Artifacts[j].Name })
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		return resourcedeployment.ReleaseArtifact{}, err
	}
	if err := os.WriteFile(filepath.Join(stage, "release-manifest.json"), append(canonical, '\n'), tuning.PermFile); err != nil {
		return resourcedeployment.ReleaseArtifact{}, fmt.Errorf("write release manifest: %w", err)
	}
	if err := os.Remove(filepath.Join(stage, "release-manifest.sig.json")); err != nil && !os.IsNotExist(err) {
		return resourcedeployment.ReleaseArtifact{}, fmt.Errorf("remove stale release signature: %w", err)
	}
	return artifact, nil
}

func (a *Authority) privateKey() (*rsa.PrivateKey, bool, error) {
	// The key is consumed in process memory, never handed to a child process,
	// so it resolves directly rather than through environment injection.
	value, err := a.credentials.Resolve(a.identity, privateField)
	if errors.Is(err, credentialauthority.ErrUnconfigured) || (err == nil && strings.TrimSpace(value) == "") {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("load release authority key: %w", err)
	}
	block, _ := pem.Decode([]byte(value))
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, false, errors.New("stored release authority key is not PKCS#8 PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, false, fmt.Errorf("parse stored release authority key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok || key.N.BitLen() != 3072 {
		return nil, false, errors.New("stored release authority key must be RSA-3072")
	}
	return key, true, nil
}

func (a *Authority) statusWithKey(root string, key *rsa.PrivateKey) Status {
	anchor, err := os.ReadFile(filepath.Join(root, publicPath))
	return Status{Configured: true, TrustAnchorMatch: err == nil && strings.TrimSpace(string(anchor)) == strings.TrimSpace(string(publicPEM(key))), KeyID: keyID(key), Provider: "native-secure-store"}
}

func publicPEM(key *rsa.PrivateKey) []byte {
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		panic(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
}

func keyID(key *rsa.PrivateKey) string {
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	digest := sha256.Sum256(der)
	return "rsa3072-" + hex.EncodeToString(digest[:8])
}

func writeTrustAnchors(root string, public []byte, replace bool) error {
	path := filepath.Join(root, publicPath)
	current, err := os.ReadFile(path)
	if err == nil && strings.TrimSpace(string(current)) != strings.TrimSpace(string(public)) && !replace {
		return errors.New("release trust anchor already exists and does not match the managed key; rerun with explicit trust-anchor replacement")
	}
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read release trust anchor: %w", err)
	}
	shellPath := filepath.Join(root, "install", "install.sh")
	shell, err := os.ReadFile(shellPath)
	if err != nil {
		return fmt.Errorf("read shell installer trust anchor: %w", err)
	}
	updatedShell, err := replacePublicPEMBlock(string(shell), string(public))
	if err != nil {
		return fmt.Errorf("update shell installer trust anchor: %w", err)
	}
	modulus := base64.StdEncoding.EncodeToString(publicKeyFromPEM(public).N.Bytes())
	powershellPaths := []string{filepath.Join(root, "install", "install.ps1")}
	updates := map[string][]byte{path: public, shellPath: []byte(updatedShell)}
	for _, powershellPath := range powershellPaths {
		contents, readErr := os.ReadFile(powershellPath)
		if readErr != nil {
			return fmt.Errorf("read PowerShell installer trust anchor: %w", readErr)
		}
		updated, replaceErr := replacePowerShellModulus(string(contents), modulus)
		if replaceErr != nil {
			return fmt.Errorf("update PowerShell installer trust anchor: %w", replaceErr)
		}
		updates[powershellPath] = []byte(updated)
	}
	return writeAtomically(updates)
}

func publicKeyFromPEM(value []byte) *rsa.PublicKey {
	block, _ := pem.Decode(value)
	if block == nil {
		panic("release authority generated invalid public PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		panic(err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		panic("release authority generated non-RSA public key")
	}
	return key
}

func replacePublicPEMBlock(contents, replacement string) (string, error) {
	const begin = "-----BEGIN PUBLIC KEY-----"
	const end = "-----END PUBLIC KEY-----"
	start := strings.Index(contents, begin)
	if start < 0 {
		return "", errors.New("missing embedded release public key")
	}
	finish := strings.Index(contents[start:], end)
	if finish < 0 {
		return "", errors.New("unterminated embedded release public key")
	}
	finish += start + len(end)
	return contents[:start] + strings.TrimSpace(replacement) + contents[finish:], nil
}

func replacePowerShellModulus(contents, modulus string) (string, error) {
	const prefix = "$releasePublicModulus = '"
	start := strings.Index(contents, prefix)
	if start < 0 {
		return "", errors.New("missing RSA public modulus assignment")
	}
	start += len(prefix)
	end := strings.Index(contents[start:], "'")
	if end < 0 {
		return "", errors.New("unterminated RSA public modulus assignment")
	}
	end += start
	return contents[:start] + modulus + contents[end:], nil
}

func writeAtomically(updates map[string][]byte) error {
	for path, contents := range updates {
		if err := config.WriteOwnedFileAtomic(path, contents, tuning.PermFile); err != nil {
			return fmt.Errorf("publish release trust anchor %s: %w", path, err)
		}
	}
	return nil
}
