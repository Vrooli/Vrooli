package browserextension

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testManifest(t *testing.T) (Manifest, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(der)
	digest := sha256.Sum256(der)
	var id strings.Builder
	const alphabet = "abcdefghijklmnop"
	for _, value := range digest[:16] {
		id.WriteByte(alphabet[value>>4])
		id.WriteByte(alphabet[value&0x0f])
	}
	return Manifest{
		ManifestVersion: 3, Name: "Fixture", Version: "1.2.3", Key: encoded,
		Permissions:         []string{"storage", "debugger"},
		OptionalPermissions: []string{"management"},
	}, id.String()
}

func TestManifestIdentityRoundTrip(t *testing.T) {
	manifest, wantID := testManifest(t)
	got, err := ExtensionIDFromManifest(manifest)
	if err != nil || got != wantID || len(got) != 32 {
		t.Fatalf("derived id = %q, err=%v, want %q", got, err, wantID)
	}
	if err := ValidateExtensionID(DeviceControlExtensionID); err != nil {
		t.Fatal(err)
	}
	if Origin("abc") != "chrome-extension://abc" {
		t.Fatal("unexpected origin")
	}
	if err := ValidateVersion("1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "1..2", "1.2.3.4.5", "a.b", "70000"} {
		if err := ValidateVersion(bad); err == nil {
			t.Fatalf("accepted invalid version %q", bad)
		}
	}
	cmp, err := CompareVersions("1.10", "1.9.1")
	if err != nil || cmp != 1 {
		t.Fatalf("compare = %d, err=%v", cmp, err)
	}
}

func TestSourceMetadataAndReleaseManifest(t *testing.T) {
	metadata, err := ParseSourceMetadata([]byte(`{"channel":"stable","protocol_versions":["2","1","1"],"capabilities":["b","a"],"store_urls":{"chrome":"https://chromewebstore.google.com/detail/example/abc"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if metadata.SchemaVersion != 1 || metadata.Channel != ChannelStable || strings.Join(metadata.ProtocolVersions, ",") != "1,2" || strings.Join(metadata.Capabilities, ",") != "a,b" {
		t.Fatalf("metadata = %#v", metadata)
	}
	_, wantID := testManifest(t)
	digestA := strings.Repeat("a", 64)
	digestB := strings.Repeat("b", 64)
	release, err := NewReleaseManifest(ArtifactMetadata{
		ExtensionID: wantID, Name: "Fixture", Version: "1.2.3",
		ArtifactSHA256: digestA, ManifestSHA256: digestB, ArtifactBytes: 123,
		Permissions: []string{"storage"}, OptionalPermissions: []string{"management"},
	}, metadata, map[string]string{"edge": "https://microsoftedge.microsoft.com/addons/detail/example/abc"})
	if err != nil {
		t.Fatal(err)
	}
	if release.ExtensionID != wantID || release.Version != "1.2.3" || release.StoreURLs["chrome"] == "" || release.StoreURLs["edge"] == "" {
		t.Fatalf("release = %#v", release)
	}
	release.ArtifactSHA256 = "not-a-digest"
	if err := ValidateReleaseManifest(release); err == nil {
		t.Fatal("accepted invalid release digest")
	}
	if _, err := ParseSourceMetadata([]byte(`{"channel":"nightly","protocol_versions":["1"]}`)); err == nil {
		t.Fatal("accepted unsupported channel")
	}
	if _, err := ParseSourceMetadata([]byte(`{"store_urls":{"chrome":"http://example.com"}}`)); err == nil {
		t.Fatal("accepted insecure store URL")
	}
}

func TestCompatibilityAssessment(t *testing.T) {
	requirement := CompatibilityRequirement{
		MinVersion: "1.2.0", RecommendedVersion: "1.3.0",
		ProtocolVersions: []string{"1"}, RequiredCapabilities: []string{"b"},
	}
	assessment, err := Assess(requirement, InstalledExtension{Version: "1.2.5", Capabilities: []string{"b"}})
	if err != nil || assessment.Status != CompatibilityUpdateRecommended {
		t.Fatalf("assessment = %#v, err=%v", assessment, err)
	}
	assessment, err = Assess(requirement, InstalledExtension{Version: "1.3.0", ProtocolVersions: []string{"2"}, Capabilities: []string{"b"}})
	if err != nil || assessment.Status != CompatibilityUpdateRequired {
		t.Fatalf("protocol assessment = %#v, err=%v", assessment, err)
	}
	assessment, err = Assess(requirement, InstalledExtension{Version: "1.3.0", Capabilities: []string{"a"}})
	if err != nil || assessment.Status != CompatibilityUpdateRequired || !strings.Contains(assessment.Reason, "b") {
		t.Fatalf("capability assessment = %#v, err=%v", assessment, err)
	}
	assessment, err = Assess(requirement, InstalledExtension{Version: "1.3.0", Capabilities: []string{"b"}})
	if err != nil || assessment.Status != CompatibilityCompatible {
		t.Fatalf("compatible assessment = %#v, err=%v", assessment, err)
	}
}

func TestInstallDescriptorAndPolicy(t *testing.T) {
	manifest, wantID := testManifest(t)
	dir := t.TempDir()
	manifestKey := map[string]any{
		"manifest_version": 3, "name": manifest.Name, "version": manifest.Version, "key": manifest.Key,
		"permissions": manifest.Permissions,
	}
	encodedManifest := mustJSON(t, manifestKey)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), encodedManifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, MetadataFileName), []byte(`{"schema_version":1,"channel":"stable","protocol_versions":["1"],"capabilities":["selected-tab-control"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	descriptor, err := DescribeDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if descriptor.ExtensionID != wantID || descriptor.Version != "1.2.3" || descriptor.Channel != ChannelStable || len(descriptor.Capabilities) != 1 {
		t.Fatalf("descriptor = %#v", descriptor)
	}
	found, err := FindInstallDirectory(filepath.Join(dir, "missing"), dir)
	if err != nil || found != dir {
		t.Fatalf("found = %q, err=%v", found, err)
	}
	policy, err := ForceInstallPolicy(wantID, ChromeStoreUpdateURL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(policy), `"installation_mode": "force_installed"`) || !strings.Contains(string(policy), `"update_url": "`+ChromeStoreUpdateURL+`"`) {
		t.Fatalf("policy = %s", policy)
	}
	if _, err := ForceInstallPolicy("bad", ChromeStoreUpdateURL); err == nil {
		t.Fatal("accepted invalid extension id")
	}
	if _, err := ForceInstallPolicy(wantID, "http://example.com/updates.xml"); err == nil {
		t.Fatal("accepted insecure update URL")
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := jsonMarshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func jsonMarshal(value any) ([]byte, error) {
	return json.MarshalIndent(value, "", "  ")
}
