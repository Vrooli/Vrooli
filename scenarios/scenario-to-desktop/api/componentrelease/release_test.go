package componentrelease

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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	release "github.com/vrooli/vrooli/packages/resource-deployment"
	"scenario-to-desktop-api/deploy"
)

type fixtureSigner struct {
	key   *rsa.PrivateKey
	calls int
	fail  bool
}

func (s *fixtureSigner) SignComponent(_ context.Context, stage string) error {
	s.calls++
	if s.fail {
		return fmt.Errorf("fixture signing failure")
	}
	raw, err := os.ReadFile(filepath.Join(stage, "entry.json"))
	if err != nil {
		return err
	}
	var entry component.Entry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return err
	}
	canonical, err := entry.CanonicalBytes()
	if err != nil {
		return err
	}
	digest := sha256.Sum256(canonical)
	signature, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, digest[:])
	if err != nil {
		return err
	}
	signed := component.SignedEntry{Entry: entry, Signature: release.ReleaseSignature{SchemaVersion: "v1", KeyID: "fixture", Algorithm: "rsa-pkcs1v15-sha256", Signature: base64.StdEncoding.EncodeToString(signature)}}
	encoded, err := json.Marshal(signed)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stage, "entry.signed.json"), encoded, 0o600)
}

type fixturePublisher struct {
	calls  int
	entry  component.SignedEntry
	digest string
}

func (p *fixturePublisher) PublishComponent(_ context.Context, req deploy.ComponentPublishRequest) (*deploy.ComponentPublishResult, error) {
	p.calls++
	p.entry = req.Entry
	f, err := os.Open(req.ArchivePath)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	_, err = io.Copy(hash, f)
	_ = f.Close()
	if err != nil {
		return nil, err
	}
	p.digest = hex.EncodeToString(hash.Sum(nil))
	return &deploy.ComponentPublishResult{ArtifactID: 41, SHA256: p.digest, Size: req.Entry.Entry.Size}, nil
}

func TestPublishPackagesSignsVerifiesAndReusesStableStage(t *testing.T) {
	owner := t.TempDir()
	if err := os.MkdirAll(filepath.Join(owner, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(owner, "bin", "server"), []byte("component executable"), 0o700); err != nil {
		t.Fatal(err)
	}
	bundleJSON := `{"schema_version":"desktop.v0.1","target":"linux-amd64","app":{"scenario":"sample-component","version":"1.2.3"},"services":[{"id":"api","binaries":{"linux-amd64":{"path":"bin/server"}},"ports":{"requested":[{"name":"api"}]},"health":{"type":"tcp","port_name":"api"},"readiness":{"type":"health_success"}}]}`
	if err := os.WriteFile(filepath.Join(owner, "bundle.json"), []byte(bundleJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
	anchor := filepath.Join(t.TempDir(), "vrooli-release.pub")
	if err := os.WriteFile(anchor, publicPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	stage, err := os.MkdirTemp(t.TempDir(), "component-stage-")
	if err != nil {
		t.Fatal(err)
	}
	signer := &fixtureSigner{key: key}
	publisher := &fixturePublisher{}
	request := Request{
		OwnerBundleDir: owner, StageDir: stage, CatalogURL: "http://127.0.0.1:8080/api/v1/components",
		TrustAnchor: anchor, RemoteProfile: "fixture", Platform: "linux-x64",
		Entry: component.Entry{SchemaVersion: 1, ID: "sample-component", Owner: "sample-component", Version: "1.2.3", OS: "linux", Arch: "amd64", HostRange: ">=0.1.0 <1.0.0", Provides: []component.Feature{{ID: "sample-feature", Service: "sample-component--api", Port: "api"}}, StateClass: "stateless", License: "MIT"},
	}
	first, err := Publish(context.Background(), signer, publisher, request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Publish(context.Background(), signer, publisher, request)
	if err != nil {
		t.Fatal(err)
	}
	if signer.calls != 1 || publisher.calls != 2 || first.SignedEntry.Entry.SHA256 != second.SignedEntry.Entry.SHA256 || publisher.digest != first.SignedEntry.Entry.SHA256 {
		t.Fatalf("retry did not reuse the identical signed stage: signer=%d publisher=%d first=%+v second=%+v", signer.calls, publisher.calls, first, second)
	}
	if first.SignedEntry.Entry.ArtifactURL != "http://127.0.0.1:8080/api/v1/components?arch=amd64&id=sample-component&os=linux" {
		t.Fatalf("signed artifact selector is not target-specific: %s", first.SignedEntry.Entry.ArtifactURL)
	}
	if err := first.SignedEntry.Verify(string(publicPEM)); err != nil {
		t.Fatalf("signed entry failed trust-anchor verification: %v", err)
	}
}

func TestPublishRejectsChangedSourceAgainstExistingStage(t *testing.T) {
	owner := t.TempDir()
	if err := os.MkdirAll(filepath.Join(owner, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(owner, "bin", "server"), []byte("original"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(owner, "bundle.json"), []byte(`{"app":{"scenario":"sample-component","version":"1.2.3"},"services":[{"id":"api","binaries":{"linux-amd64":{"path":"bin/server"}},"ports":{"requested":[{"name":"api"}]},"health":{"type":"tcp","port_name":"api"},"readiness":{"type":"health_success"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	publicDER, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
	anchor := filepath.Join(t.TempDir(), "anchor.pem")
	if err := os.WriteFile(anchor, publicPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	stage, _ := os.MkdirTemp(t.TempDir(), "stage-")
	signer, publisher := &fixtureSigner{key: key}, &fixturePublisher{}
	request := Request{OwnerBundleDir: owner, StageDir: stage, CatalogURL: "https://example.test/api/v1/components", TrustAnchor: anchor, RemoteProfile: "fixture", Platform: "linux-x64", Entry: component.Entry{SchemaVersion: 1, ID: "sample-component", Owner: "sample-component", Version: "1.2.3", OS: "linux", Arch: "amd64", HostRange: ">=0.1.0 <1.0.0", Provides: []component.Feature{{ID: "sample-feature", Service: "sample-component--api", Port: "api"}}, StateClass: "stateless", License: "MIT"}}
	if _, err := Publish(context.Background(), signer, publisher, request); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(owner, "bin", "server"), []byte("changed"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Publish(context.Background(), signer, publisher, request); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatalf("changed owner source reused a prior signed stage: %v", err)
	}
	if publisher.calls != 1 {
		t.Fatalf("changed source reached publisher %d times", publisher.calls)
	}
}
