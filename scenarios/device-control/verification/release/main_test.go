package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// Only the test binary may synthesize a signature. No persistence, network
// signer, signing configuration, or production role is available here.
func TestPortableClientRehearsal(t *testing.T) {
	dir := os.Getenv("VROOLI_VERIFICATION_CLIENT_REHEARSAL")
	if dir == "" {
		t.Skip("run verification-qualify with a composed archive")
	}
	if !filepath.IsAbs(dir) {
		t.Fatal("supply an absolute rehearsal directory")
	}
	id := os.Getenv("VROOLI_VERIFICATION_CLIENT_TARGET")
	if id == "" {
		id = nativeTarget()
	}
	platform, err := lookupTarget(id)
	if err != nil {
		t.Fatal(err)
	}
	m, err := platform.prepareManifest(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	onDisk, err := regular(filepath.Join(dir, manifestName), 8192)
	if err != nil || !bytes.Equal(onDisk, m) {
		t.Fatal("refusing to sign anything except the exact rehearsal manifest")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	raw := signRehearsal(t, key, m)
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pub := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	path := filepath.Join(filepath.Dir(dir), "rehearsal-public.pem")
	if err := exclusive(path, pub); err != nil {
		t.Fatal(err)
	}
	if err := exclusive(filepath.Join(dir, signatureName), raw); err != nil {
		t.Fatal(err)
	}
	blob, err := regular(filepath.Join(dir, archiveName), maxArchive)
	if err != nil {
		t.Fatal(err)
	}
	hash := digest(blob)
	tmp := t.TempDir()
	out := filepath.Join(tmp, "verified.tar.gz")
	trust := authority{platform, path, testKeyID, true}
	if err := trust.verify(dir, hash, out); err != nil {
		t.Fatal(err)
	}
	verified, err := os.ReadFile(out)
	if err != nil || !bytes.Equal(blob, verified) {
		t.Fatal("verified snapshot changed")
	}
	other := targets[0]
	if platform == other {
		other = targets[1]
	}
	swapped := authority{other, path, testKeyID, true}
	if swapped.verify(dir, hash, filepath.Join(tmp, "wrong-platform")) == nil {
		t.Fatal("accepted a signed client on another platform")
	}
	if id != nativeTarget() && trust.manage(dir, hash, filepath.Join(tmp, "plugin"), "", false) == nil {
		t.Fatal("installed a foreign client")
	}
	t.Log("refused target substitution", platform, "as", other)
	if prior := os.Getenv("VROOLI_VERIFICATION_CLIENT_PREVIOUS"); prior != "" && platform.String() == nativeTarget() {
		checkUpgrade(t, dir, hash, prior, key, trust)
	}
	refuse := func(label, dir, key, id, sha string, test bool) {
		t.Helper()
		o := filepath.Join(tmp, "refused")
		if (authority{platform, key, id, test}).verify(dir, sha, o) == nil {
			t.Fatalf("accepted %s", label)
		}
		if _, err := os.Lstat(o); !os.IsNotExist(err) {
			t.Fatal("partial archive on refusal")
		}
		t.Log("refused", label)
	}
	refuse("rehearsal with release policy", dir, path, testKeyID, hash, false)
	refuse("unapproved build", dir, path, testKeyID, digest([]byte("other")), true)
	if trust.verify(dir, hash, out) == nil {
		t.Fatal("overwrote existing output")
	}
	copyDir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(copyDir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(manifestName, m)
	write(archiveName, blob)
	write(signatureName, raw)
	write("untrusted.pem", pub)
	refuse("bundle-supplied key", copyDir, filepath.Join(copyDir, "untrusted.pem"), testKeyID, hash, true)
	write(signatureName, bytes.Replace(raw, []byte(testKeyID), []byte("release"), 1))
	refuse("relabeled synthetic key", copyDir, path, "release", hash, false)
	write(signatureName, raw)
	write(manifestName, append(m, ' '))
	refuse("changed manifest", copyDir, path, testKeyID, hash, true)
	write(manifestName, m)
	blob[len(blob)/2] ^= 1
	write(archiveName, blob)
	refuse("changed package", copyDir, path, testKeyID, hash, true)
	t.Logf("isolated signature verified for %s, key retained only in test memory", hash)
}

func signRehearsal(t *testing.T, key *rsa.PrivateKey, m []byte) []byte {
	t.Helper()
	sum := sha256.Sum256(m)
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	envelope := deployment.ReleaseSignature{SchemaVersion: "v1", KeyID: testKeyID, Algorithm: "rsa-pkcs1v15-sha256", Signature: base64.StdEncoding.EncodeToString(sig)}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Exercise a real upgrade between two approved builds under this one
// ephemeral key. Never rewrite or execute the supplied prior archive.
func checkUpgrade(t *testing.T, dir, hash, prior string, key *rsa.PrivateKey, a authority) {
	t.Helper()
	old, err := regular(prior, maxArchive)
	if err != nil || !filepath.IsAbs(prior) || digest(old) == hash {
		t.Fatal("select a distinct prior client archive by absolute path")
	}
	manifest, _, err := a.manifestFor(old, true)
	if err != nil {
		t.Fatal(err)
	}
	previous := t.TempDir()
	for name, b := range map[string][]byte{manifestName: manifest, signatureName: signRehearsal(t, key, manifest), archiveName: old} {
		if err := exclusive(filepath.Join(previous, name), b); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(t.TempDir(), "client upgrade")
	if err := a.manage(previous, digest(old), dest, "", false); err != nil {
		t.Fatal(err)
	}
	if a.manage(dir, hash, dest, "", false) == nil || a.manage(dir, hash, dest, dir, false) == nil {
		t.Fatal("replaced prior bytes without their exact verified receipt")
	}
	if err := a.manage(dir, hash, dest, previous, false); err != nil {
		t.Fatal(err)
	}
	if a.manage(previous, digest(old), dest, "", true) == nil {
		t.Fatal("used prior release to uninstall the new one")
	}
	if err := a.manage(dir, hash, dest, "", true); err != nil {
		t.Fatal(err)
	}
	t.Logf("verified upgrade from %s to %s, denied stale uninstall", digest(old), hash)
}
