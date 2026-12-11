package delivery

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	internal "landing-page-business-suite-api/internal/delivery"
)

type linuxProofAssets struct{}

func (linuxProofAssets) GetAssetByVariant(b, app, platform, variant string) (*internal.Asset, error) {
	if b != "bundle" || app != "audio-tools" || platform != "linux" || variant != "default" {
		return nil, internal.ErrAssetNotFound
	}
	id := int64(99)
	return &internal.Asset{ArtifactID: &id, Platform: platform}, nil
}

type linuxProofArtifacts struct {
	updateArtifactStub
	artifact internal.Artifact
}

func (fixture linuxProofArtifacts) GetArtifact(_ context.Context, bundle string, id int64) (*internal.Artifact, error) {
	if bundle != fixture.artifact.BundleKey || id != fixture.artifact.ID {
		return nil, internal.ErrAssetNotFound
	}
	return &fixture.artifact, nil
}

func TestLinuxAppImageProofUsesCurrentAuthorizedUpdateArtifact(t *testing.T) {
	var committed internal.CommitArtifactRequest
	if proofFixture := os.Getenv("AT6_PAN_COMMIT_FIXTURE"); proofFixture != "" {
		bytes, err := os.ReadFile(proofFixture)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(bytes, &committed); err != nil {
			t.Fatal(err)
		}
	} else {
		signature := "-----BEGIN PGP SIGNATURE-----\nfixture\n-----END PGP SIGNATURE-----\n"
		sum := sha512.Sum512([]byte(signature))
		signatureSHA := hex.EncodeToString(sum[:])
		committed = internal.CommitArtifactRequest{AppKey: "audio-tools", Platform: "linux-x64",
			ReleaseID: "fixture", OriginalFilename: "Pan.AppImage", ReleaseVersion: "0.0.1", SHA512: strings.Repeat("a", 128)}
		metadata, err := json.Marshal(map[string]any{
			"schema_version": "vrooli.linux-update-metadata.v1", "platform": "linux", "version": committed.ReleaseVersion,
			"channel": "stable", "artifacts": []map[string]string{{
				"artifact": committed.OriginalFilename, "signature": committed.OriginalFilename + ".asc",
				"platform": "linux", "architecture": "x64", "sha512": committed.SHA512, "signature_sha512": signatureSHA,
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		committed.Metadata = map[string]any{"linux_appimage_proof": map[string]any{
			"signature_digest": "sha512:" + signatureSHA, "signer_ref": "release-authority",
			"signature_armor": signature, "linux_metadata": string(metadata),
		}}
	}
	artifact := internal.Artifact{ID: 99, BundleKey: "bundle", AppKey: committed.AppKey, Platform: "linux",
		ReleaseID: committed.ReleaseID, ReleaseVersion: committed.ReleaseVersion, OriginalFilename: committed.OriginalFilename,
		SHA512: committed.SHA512, Metadata: committed.Metadata,
	}
	record := artifact.Metadata["linux_appimage_proof"].(map[string]any)
	run := func(app, channel, file, token string) *httptest.ResponseRecorder {
		t.Helper()
		deps := updateTestDependencies(map[string]string{"app_key": app, "channel": channel, "file": file},
			func(w http.ResponseWriter, status int, _, _ string) { w.WriteHeader(status) })
		h := RequireUpdateAPIKey(deps, updateAppStub{app: &internal.App{UpdateAPIKey: "fixture-key"}})(
			UpdateFile(deps, linuxProofAssets{}, linuxProofArtifacts{artifact: artifact}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Update-Key", token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for _, file := range []struct{ name, key, contentType string }{
		{linuxUpdateMetadataFile, "linux_metadata", "application/json"},
		{committed.OriginalFilename + ".asc", "signature_armor", "application/pgp-signature"},
	} {
		response := run("audio-tools", "stable", file.name, "fixture-key")
		if response.Code != 200 || response.Body.String() != record[file.key] || response.Header().Get("Content-Type") != file.contentType {
			t.Fatalf("wrong scoped proof for %s: status %d", file.name, response.Code)
		}
		if output := os.Getenv("AT6_PAN_UPDATER_RECEIPTS"); output != "" {
			if err := os.WriteFile(output+"/"+file.name, response.Body.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, example := range []struct {
		app, channel, file, token string
		code                      int
	}{
		{"audio-tools", "stable", linuxUpdateMetadataFile, "", 403},
		{"other-app", "stable", linuxUpdateMetadataFile, "fixture-key", 404},
		{"audio-tools", "beta", linuxUpdateMetadataFile, "fixture-key", 404},
		{"audio-tools", "stable", "other.AppImage.asc", "fixture-key", 404},
	} {
		response := run(example.app, example.channel, example.file, example.token)
		if response.Code != example.code || response.Body.Len() != 0 {
			t.Fatalf("unexpected proof access: %v -> %d", example, response.Code)
		}
	}
	record["signature_armor"] = record["signature_armor"].(string) + "tampered"
	if code := run("audio-tools", "stable", linuxUpdateMetadataFile, "fixture-key").Code; code != 404 {
		t.Fatalf("inconsistent stored proof response: %d", code)
	}
}
