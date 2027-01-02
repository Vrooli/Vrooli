package delivery

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/vrooli/api-core/desktopupdate"
	"go.yaml.in/yaml/v3"
	internal "landing-page-business-suite-api/internal/delivery"
)

type windowsOfferStub struct {
	updateArtifactStub
	artifact *internal.Artifact
	asset    *internal.Asset
	content  string
}

func (s windowsOfferStub) GetAssetByVariant(string, string, string, string) (*internal.Asset, error) {
	return s.asset, nil
}
func (s windowsOfferStub) GetArtifact(context.Context, string, int64) (*internal.Artifact, error) {
	return s.artifact, nil
}
func (s windowsOfferStub) GetCurrentArtifactByFilename(context.Context, string, string, string, string) (*internal.Artifact, error) {
	return s.artifact, nil
}
func (s windowsOfferStub) HeadArtifact(context.Context, string, internal.Artifact) error { return nil }
func (s windowsOfferStub) ReadArtifact(context.Context, string, internal.Artifact) (io.ReadCloser, int64, string, error) {
	return io.NopCloser(strings.NewReader(s.content)), int64(len(s.content)), "", nil
}
func (s windowsOfferStub) PresignGetArtifact(context.Context, string, internal.Artifact) (string, error) {
	return "https://fixture.invalid/installer", nil
}

func TestWindowsUpdateChecksPromotedPayloadAndInstaller(t *testing.T) {
	body := "unexecutable fixture"
	outer := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	raw := sha512.Sum512([]byte(body))
	download := fmt.Sprintf("%x", raw)
	encoded := base64.StdEncoding.EncodeToString(raw[:])
	size := int64(len(body))
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	pkg := desktopupdate.WindowsPackage{TargetID: "win-x64", SourceCommit: strings.Repeat("a", 40), Version: "1.2.3", ObjectID: "retained-id",
		SignerRef: "authenticode:" + strings.Repeat("A", 40), SignatureDigest: "sha512:" + strings.Repeat("f", 128),
		InventoryDigest: sha("1"), Installer: "sha256:" + outer, InstallerBytes: size, Executable: sha("2"), Uninstaller: sha("3"), Payload: sha("4"), Files: 2, Bytes: 100}
	digest, err := pkg.Digest()
	if err != nil {
		t.Fatal(err)
	}
	metadata := map[string]any{"requires_entitlement": false, desktopupdate.WindowsMetadata: pkg, desktopupdate.WindowsDigest: digest,
		"target_id": pkg.TargetID, "platform": "windows", "architecture": "amd64", "bundle_key": "bundle", "app_key": "desktop", "release_id": "test-release", "release_version": pkg.Version,
		"channel": "stable", "sha256": outer, "sha512": download, "candidate_id": "test-candidate", "authorization_epoch": 1, "artifact_manifest_digest": "test-manifest",
		"destination_revision_id": "test-destination", "readiness_review_key": "test-review"}
	a := &internal.Artifact{ID: 9, BundleKey: "bundle", AppKey: "desktop", ReleaseID: "test-release", ReleaseVersion: pkg.Version, GitCommitHash: pkg.SourceCommit, OriginalFilename: "desktop.exe",
		Platform: "windows", SizeBytes: size, SHA256: outer, SHA512: download, Metadata: maps.Clone(metadata)}
	current := &internal.Asset{BundleKey: "bundle", AppKey: "desktop", ArtifactID: &a.ID, ReleaseVersion: pkg.Version, Platform: "windows", VariantKey: "default", Checksum: outer, Metadata: maps.Clone(metadata)}
	stub := windowsOfferStub{artifact: a, asset: current, content: body}
	request := func(file, platform, expected string) *httptest.ResponseRecorder {
		deps := updateTestDependencies(map[string]string{"app_key": "desktop", "channel": "stable", "file": file}, func(w http.ResponseWriter, status int, msg, _ string) { http.Error(w, msg, status) })
		deps.WriteData = func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
		rec := httptest.NewRecorder()
		route := UpdateFile(deps, stub, stub)
		path := "/"
		if file == "verify" {
			route = VerifyUpdate(deps, stub, stub)
			path += "?deep=true&channel=stable&platform=" + url.QueryEscape(platform) + "&expected_version=" + pkg.Version + "&expected_sha512=" + download + "&expected_windows_package_digest=" + url.QueryEscape(expected)
		}
		route.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	manifest := request("latest.yml", "", "")
	var parsed struct {
		SHA512 string         `yaml:"sha512"`
		Vrooli map[string]any `yaml:"vrooli"`
	}
	if err := yaml.Unmarshal(manifest.Body.Bytes(), &parsed); err != nil || manifest.Code != 200 || parsed.SHA512 != encoded ||
		parsed.Vrooli["artifactRef"] != "sha512:"+encoded || parsed.Vrooli["targetId"] != pkg.TargetID || parsed.Vrooli["candidateId"] != "test-candidate" ||
		strings.Contains(manifest.Body.String(), "authenticode:") || strings.Contains(manifest.Body.String(), pkg.ObjectID) {
		t.Fatalf("release manifest: %s, %v", manifest.Body.String(), err)
	}
	inv, ok := parsed.Vrooli["inventory"].(map[string]any)
	if !ok || len(inv) != 8 || inv["payload"] != pkg.Payload || inv["download"] != parsed.Vrooli["artifactRef"] || inv["installer"] != pkg.Installer {
		t.Fatalf("identity projection %v", inv)
	}
	if r := request("desktop.exe", "", ""); r.Code != 302 {
		t.Fatal("approved download refused", r.Code)
	}
	if r := request("verify", pkg.TargetID, digest); r.Code != 200 || !strings.Contains(r.Body.String(), `"match":true`) || !strings.Contains(r.Body.String(), digest) {
		t.Fatalf("deep verification %d %s", r.Code, r.Body.String())
	}
	for _, target := range []string{"linux-x64", "windows-amd64", "windows-arm64"} {
		if r := request("verify", target, digest); r.Code != 409 {
			t.Fatal("wrong target accepted", target)
		}
	}
	if r := request("verify", pkg.TargetID, sha("f")); r.Code != 409 {
		t.Fatal("wrong package accepted")
	}
	stub.content = "different bytes"
	if r := request("verify", pkg.TargetID, digest); r.Code != 200 || !strings.Contains(r.Body.String(), `"match":false`) {
		t.Fatal("replaced bytes verified", r.Body.String())
	}
	stub.content = body
	altered := pkg
	altered.Payload = sha("9")
	for key, value := range map[string]any{"requires_entitlement": true, desktopupdate.WindowsMetadata: altered, "authorization_epoch": 2, "target_id": "windows-x64", "candidate_id": "different", "architecture": "arm64", "sha256": sha("b"), "channel": "preview"} {
		a.Metadata = maps.Clone(metadata)
		a.Metadata[key] = value
		for _, file := range []string{"latest.yml", "desktop.exe", "verify"} {
			if r := request(file, pkg.TargetID, digest); r.Code != 409 {
				t.Errorf("accepted changed %s in %s (%d)", key, file, r.Code)
			}
		}
	}

	t.Run("paid offer cannot become an anonymous download", func(t *testing.T) {
		paid := pkg
		paid.Distribution = desktopupdate.Distribution{Version: 2, BundleKey: a.BundleKey, AppKey: a.AppKey, RequiresEntitlement: true}
		paidID, err := paid.Digest()
		if err != nil {
			t.Fatal(err)
		}
		a.Metadata = maps.Clone(metadata)
		a.Metadata[desktopupdate.WindowsMetadata] = paid
		a.Metadata[desktopupdate.WindowsDigest] = paidID
		a.Metadata["requires_entitlement"] = true
		current.Metadata = maps.Clone(a.Metadata)
		if _, err := a.WindowsOffer(current, "bundle", "desktop", "stable", "windows"); err == nil {
			t.Fatal("paid package accepted on unguarded channel")
		}
		current.RequiresEntitlement = true
		if _, err := a.WindowsOffer(current, "bundle", "desktop", "stable", "windows"); err != nil {
			t.Fatal(err)
		}
		a.Metadata["requires_entitlement"] = false
		current.Metadata["requires_entitlement"] = false
		if _, err := a.WindowsOffer(current, "bundle", "desktop", "stable", "windows"); err == nil {
			t.Fatal("both copies of mutable entitlement metadata overrode the reviewed package")
		}
		paid.Distribution.AppKey = "other"
		changed, err := paid.Digest()
		if err != nil {
			t.Fatal(err)
		}
		a.Metadata[desktopupdate.WindowsMetadata] = paid
		a.Metadata[desktopupdate.WindowsDigest] = changed
		a.Metadata["requires_entitlement"] = true
		if _, err := a.WindowsPackage(); err == nil {
			t.Fatal("paid package moved to another app")
		}
	})
}
