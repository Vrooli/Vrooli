package delivery

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	release "github.com/vrooli/vrooli/packages/resource-deployment"
	internal "landing-page-business-suite-api/internal/delivery"
)

func componentPublishFixture(t *testing.T) component.SignedEntry {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	archive := []byte("component archive")
	digest := sha256.Sum256(archive)
	entry := component.Entry{
		SchemaVersion: 1, ID: "sample-component", Owner: "sample-component", Version: "1.2.3",
		OS: "linux", Arch: "amd64", HostRange: ">=0.1.0 <1.0.0", StateClass: "stateless",
		License: "MIT", ArtifactURL: "https://example.test/api/v1/components?id=sample-component",
		SHA256: fmt.Sprintf("%x", digest), TreeSHA256: strings.Repeat("a", 64), Size: int64(len(archive)),
		Provides: []component.Feature{{ID: "sample-feature", Service: "sample-component--api", Port: "api"}},
		Manifest: json.RawMessage(`{"app":{"scenario":"sample-component","version":"1.2.3"},"services":[{"id":"sample-component--api","ports":{"requested":[{"name":"api"}]},"health":{"type":"tcp","port_name":"api"},"readiness":{"type":"health_success"}}]}`),
	}
	canonical, err := entry.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	digestBytes := sha256.Sum256(canonical)
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digestBytes[:])
	if err != nil {
		t.Fatal(err)
	}
	return component.SignedEntry{Entry: entry, Signature: release.ReleaseSignature{SchemaVersion: "v1", KeyID: "fixture", Algorithm: "rsa-pkcs1v15-sha256", Signature: base64.StdEncoding.EncodeToString(signature)}}
}

func TestRegisterComponentRequiresExactCommittedArtifact(t *testing.T) {
	signed := componentPublishFixture(t)
	assetWrites := 0
	deps := ComponentRegistrationDependencies{
		BundleKey:  func() string { return "bundle" },
		DecodeJSON: decodeComponentJSON,
		WriteError: writeComponentError,
		WriteData:  func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) },
		GetArtifact: func(context.Context, string, int64) (*internal.Artifact, error) {
			return &internal.Artifact{ID: 8, BundleKey: "bundle", AppKey: signed.Entry.ID, Platform: "linux", Metadata: map[string]interface{}{"architecture": "amd64"}, ReleaseVersion: signed.Entry.Version, SHA256: strings.Repeat("b", 64), SizeBytes: signed.Entry.Size, ContentType: "application/gzip"}, nil
		},
		UpsertAsset:    func(context.Context, internal.Asset) (*internal.Asset, error) { assetWrites++; return nil, nil },
		SaveAppRelease: func(context.Context, string, int64, component.SignedEntry) error { assetWrites++; return nil },
	}
	body, _ := json.Marshal(map[string]any{"artifact_id": 8, "platform": "linux", "entry": signed})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/admin/download-components/register", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	RegisterComponent(deps)(response, request)
	if response.Code != http.StatusConflict || assetWrites != 0 {
		t.Fatalf("status=%d writes=%d response=%s", response.Code, assetWrites, response.Body.String())
	}
}

func TestComponentArtifactSelectorMatchesAllReleaseDimensions(t *testing.T) {
	entry := componentPublishFixture(t)
	for _, tc := range []struct {
		id, os, arch string
		want         bool
	}{
		{"sample-component", "", "", true},
		{"sample-component", "linux", "amd64", true},
		{"sample-component", "linux", "arm64", false},
		{"sample-component", "darwin", "amd64", false},
		{"other", "linux", "amd64", false},
	} {
		if got := matchesComponentSelector(entry, tc.id, tc.os, tc.arch); got != tc.want {
			t.Errorf("selector (%q,%q,%q) = %t, want %t", tc.id, tc.os, tc.arch, got, tc.want)
		}
	}
}

func TestRegisterComponentStoresSignedEntryWithoutSigning(t *testing.T) {
	signed := componentPublishFixture(t)
	digest := signed.Entry.SHA256
	assetWrites := 0
	deps := ComponentRegistrationDependencies{
		BundleKey: func() string { return "bundle" }, DecodeJSON: decodeComponentJSON, WriteError: writeComponentError,
		WriteData: func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) },
		GetArtifact: func(_ context.Context, bundle string, id int64) (*internal.Artifact, error) {
			return &internal.Artifact{ID: id, BundleKey: bundle, AppKey: signed.Entry.ID, Platform: "linux", Metadata: map[string]interface{}{"architecture": "amd64"}, ReleaseVersion: signed.Entry.Version, SHA256: digest, SizeBytes: signed.Entry.Size, ContentType: "application/gzip"}, nil
		},
		UpsertAsset: func(_ context.Context, asset internal.Asset) (*internal.Asset, error) {
			assetWrites++
			if asset.RequiresEntitlement || asset.Metadata["kind"] != "component" || asset.VariantKey != "component-linux-amd64" {
				t.Fatalf("unsafe component asset: %#v", asset)
			}
			if _, ok := asset.Metadata["component"].(component.SignedEntry); !ok {
				t.Fatalf("signed entry not stored: %#v", asset.Metadata)
			}
			return &asset, nil
		},
		SaveAppRelease: func(context.Context, string, int64, component.SignedEntry) error {
			t.Fatal("a component was stored as an app")
			return nil
		},
	}
	body, _ := json.Marshal(map[string]any{"artifact_id": 8, "platform": "linux-x64", "entry": signed})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/admin/download-components/register", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	RegisterComponent(deps)(response, request)
	if response.Code != http.StatusOK || assetWrites != 1 || !strings.Contains(response.Body.String(), `"artifact_id":8`) {
		t.Fatalf("status=%d writes=%d response=%s", response.Code, assetWrites, response.Body.String())
	}
}

func decodeComponentJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return false
	}
	return true
}

func writeComponentError(w http.ResponseWriter, status int, message, kind string) {
	http.Error(w, kind+":"+message, status)
}
