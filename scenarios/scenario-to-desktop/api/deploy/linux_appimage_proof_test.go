package deploy

import (
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestUploadGovernedPanAppImageCommitsBoundLinuxProof(t *testing.T) {
	dir := t.TempDir()
	filename := "Pan-0.0.1-x64.AppImage"
	image := []byte("fixture AppImage bytes")
	signature := []byte("-----BEGIN PGP SIGNATURE-----\nfixture\n-----END PGP SIGNATURE-----\n")
	if fixture := os.Getenv("AT6_PAN_FIXTURE_APPIMAGE"); fixture != "" {
		var err error
		filename = filepath.Base(fixture)
		image, err = os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		signature, err = os.ReadFile(fixture + ".asc")
		if err != nil {
			t.Fatal(err)
		}
	}
	artifactPath := filepath.Join(dir, filename)
	digest := func(body []byte) string { sum := sha512.Sum512(body); return hex.EncodeToString(sum[:]) }
	put := func(path string, body []byte) {
		t.Helper()
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(artifactPath, image)
	put(artifactPath+".asc", signature)
	row := linuxUpdateArtifact{Artifact: filename, Signature: filename + ".asc", Platform: "linux", Architecture: "x64", SHA512: digest(image), SignatureSHA: digest(signature)}
	metadata := linuxUpdateMetadata{Schema: "vrooli.linux-update-metadata.v1", Platform: "linux", Version: "0.0.1", Channel: "stable",
		Artifacts: []linuxUpdateArtifact{row, {Artifact: "different-build.AppImage"}}}
	sidecar, _ := json.Marshal(metadata)
	put(filepath.Join(dir, "linux-update-metadata.json"), sidecar)

	commits := make(chan map[string]any, 1)
	var puts atomic.Int32
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		puts.Add(1)
		hash := sha512.New()
		if r.Method != "PUT" {
			t.Errorf("upload method: %s", r.Method)
		}
		if _, err := io.Copy(hash, r.Body); err != nil || hex.EncodeToString(hash.Sum(nil)) != row.SHA512 {
			t.Error("uploaded bytes changed")
		}
	}))
	defer s3.Close()
	lpbs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode([]RemoteProfile{{ID: 5, Tag: "fixture"}})
			return
		}
		var envelope struct {
			Path string         `json:"path"`
			Body map[string]any `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
			t.Error(err)
			return
		}
		switch {
		case strings.HasSuffix(envelope.Path, "presign-upload"):
			_ = json.NewEncoder(w).Encode(presignResponse{UploadURL: s3.URL, Bucket: "fixture", ObjectKey: "exact"})
		case strings.HasSuffix(envelope.Path, "commit"):
			commits <- envelope.Body
			_, _ = w.Write([]byte(`{"id":99}`))
		default:
			t.Errorf("unexpected release operation %s", envelope.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer lpbs.Close()
	client := NewLPBSClientWithResolver(staticResolver(lpbs.URL), http.DefaultClient, "fixture-token")
	req := &UploadRequest{
		RemoteProfile: "fixture", AppKey: "audio-tools", Platform: "linux-x64", Channel: "stable", ReleaseVersion: "0.0.1", FilePath: artifactPath,
		ReleaseID: "fixture-release", ArtifactManifestDigest: "fixture-manifest", CandidateID: "fixture-candidate",
		ExpectedArtifactDigest: "sha512:" + row.SHA512,
		AppImageSignature:      &AppImageSignatureIdentity{Digest: "sha512:" + row.SignatureSHA, SignerRef: "fixture-release-signer"},
	}
	if _, err := client.UploadArtifact(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	committed := <-commits
	got := committed["metadata"].(map[string]any)["linux_appimage_proof"].(map[string]any)
	if got["signature_armor"] != string(signature) || got["signature_digest"] != req.AppImageSignature.Digest || got["signer_ref"] != req.AppImageSignature.SignerRef {
		t.Fatalf("commit lost checked detached proof: %+v", got)
	}
	var projected linuxUpdateMetadata
	if err := json.Unmarshal([]byte(got["linux_metadata"].(string)), &projected); err != nil || len(projected.Artifacts) != 1 || projected.Artifacts[0] != row {
		t.Fatalf("commit did not project only approved Linux record: %+v (%v)", projected, err)
	}
	if receipt := os.Getenv("AT6_PAN_COMMIT_FIXTURE"); receipt != "" {
		data, err := json.Marshal(committed)
		if err != nil {
			t.Fatal(err)
		}
		put(receipt, data)
	}
	req.AppImageSignature.Digest = "sha512:" + strings.Repeat("0", 128)
	if _, err := client.UploadArtifact(t.Context(), req); err == nil || !strings.Contains(err.Error(), "candidate artifact manifest") {
		t.Fatalf("wrong signature identity returned %v", err)
	}
	req.AppImageSignature = nil
	if _, err := client.UploadArtifact(t.Context(), req); err == nil || !strings.Contains(err.Error(), "requires the approved") {
		t.Fatalf("missing signature identity returned %v", err)
	}
	req.ExpectedArtifactDigest = "sha512:" + strings.Repeat("0", 128)
	if _, err := client.UploadArtifact(t.Context(), req); err == nil || !strings.Contains(err.Error(), "upload bytes") {
		t.Fatalf("replaced artifact returned %v", err)
	}
	if puts.Load() != 1 {
		t.Fatalf("unexpected data sent to object storage: %d uploads", puts.Load())
	}
}
