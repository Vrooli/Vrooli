package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	release "github.com/vrooli/vrooli/packages/resource-deployment"
)

type staticServiceAuthorization struct {
	value string
	err   error
}

func (s staticServiceAuthorization) Authorization(context.Context) (string, error) {
	return s.value, s.err
}

func TestScenarioToDesktopLPBSAuthorizationLimitsLegacyFallbackToUnissuedPrincipal(t *testing.T) {
	legacy := "synthetic-legacy-token"
	unissued := fmt.Errorf("wrapped not-issued: %w; %w", servicetoken.ErrNotIssued, credentialauthority.ErrUnconfigured)
	reads := 0
	header, err := resolveScenarioToDesktopLPBSAuthorizationLazy(context.Background(), staticServiceAuthorization{err: unissued}, func() string {
		reads++
		return legacy
	})
	if err != nil || header != "Bearer "+legacy {
		t.Fatalf("unissued fallback header=%q err=%v", header, err)
	}
	if reads != 1 {
		t.Fatalf("unissued fallback reads=%d, want exactly one", reads)
	}
	reads = 0
	header, err = resolveScenarioToDesktopLPBSAuthorizationLazy(context.Background(), staticServiceAuthorization{value: "Bearer scoped-token"}, func() string {
		reads++
		return legacy
	})
	if err != nil || header != "Bearer scoped-token" || reads != 0 {
		t.Fatalf("scoped path header=%q err=%v legacy_reads=%d", header, err, reads)
	}

	for _, failure := range []error{
		servicetoken.Kind(servicetoken.ErrExchangeFailed, errors.New("exchange unavailable")),
		servicetoken.ErrIdentityMismatch,
		credentialauthority.ErrProviderAbsent,
	} {
		header, err = resolveScenarioToDesktopLPBSAuthorizationLazy(context.Background(), staticServiceAuthorization{err: failure}, func() string {
			reads++
			return legacy
		})
		if err == nil || header != "" || strings.Contains(err.Error(), legacy) || reads != 0 {
			t.Fatalf("failure %v downgraded or leaked: header=%q err=%v", failure, header, err)
		}
	}
}

// staticResolver returns a BaseURLResolver that always returns the given URL.
func staticResolver(baseURL string) BaseURLResolver {
	return func(_ context.Context) (string, error) {
		return baseURL, nil
	}
}

// newTestClient creates an LPBSClient pointed at an httptest.Server.
func newTestClient(server *httptest.Server) *LPBSClient {
	return NewLPBSClientWithResolver(
		staticResolver(server.URL),
		server.Client(),
		"test-service-token",
	)
}

func TestListRemoteProfiles(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/api/v1/admin/remote-profiles" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-service-token" {
			t.Errorf("unexpected auth: %s", auth)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]RemoteProfile{
			{ID: 1, Tag: "prod", APIBase: "https://prod.example.com/api/v1", Status: "active"},
			{ID: 2, Tag: "staging", APIBase: "https://staging.example.com/api/v1", Status: "active"},
		})
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	profiles, err := client.ListRemoteProfiles(context.Background())
	if err != nil {
		t.Fatalf("ListRemoteProfiles: %v", err)
	}
	if len(profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(profiles))
	}
	if profiles[0].Tag != "prod" {
		t.Errorf("expected tag 'prod', got %q", profiles[0].Tag)
	}
}

func TestLoadMonetizationManifestDefaultsEntitlement(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(root, "scenarios", "paid-app", ".vrooli", "monetization.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, []byte(`{"version":2,"bundle_key":"business_suite","app_key":"paid-app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := LoadMonetizationManifest("", "paid-app")
	if err != nil {
		t.Fatal(err)
	}
	if manifest == nil || manifest.AppKey != "paid-app" || manifest.RequiresEntitlement == nil || !*manifest.RequiresEntitlement {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
}

func TestLoadMonetizationManifestRejectsMalformedDeclaration(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(root, "scenarios", "paid-app", ".vrooli", "monetization.json")
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, []byte(`{"version":1,"bundle_key":"business_suite","app_key":"paid-app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMonetizationManifest(root, "paid-app"); err == nil {
		t.Fatal("malformed monetization declaration unexpectedly accepted")
	}
}

func TestListRemoteProfilesWrappedResponse(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/api/v1/admin/remote-profiles" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-service-token" {
			t.Errorf("unexpected auth: %s", auth)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"profiles":[{"id":1,"tag":"prod","api_base":"https://prod.example.com/api/v1","status":"active"}]}`))
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	profiles, err := client.ListRemoteProfiles(context.Background())
	if err != nil {
		t.Fatalf("ListRemoteProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profiles))
	}
	if profiles[0].Tag != "prod" {
		t.Errorf("expected tag 'prod', got %q", profiles[0].Tag)
	}
}

func TestTestRemoteProfile(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode([]RemoteProfile{
				{ID: 42, Tag: "prod", APIBase: "https://prod.example.com/api/v1"},
			})
		case r.URL.Path == "/api/v1/admin/remote-profiles/42/test" && r.Method == "POST":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	err := client.TestRemoteProfile(context.Background(), "prod")
	if err != nil {
		t.Fatalf("TestRemoteProfile: %v", err)
	}
}

func TestTestRemoteProfileNotFound(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]RemoteProfile{})
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	err := client.TestRemoteProfile(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for missing profile")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' in error, got: %v", err)
	}
}

func TestProxyRequest(t *testing.T) {
	var capturedBody map[string]interface{}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode([]RemoteProfile{
				{ID: 10, Tag: "prod"},
			})
		case r.URL.Path == "/api/v1/admin/remote-profiles/10/proxy" && r.Method == "POST":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &capturedBody)
			_, _ = w.Write([]byte(`{"result":"ok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	resp, err := client.ProxyRequest(context.Background(), "prod", "POST",
		"/admin/download-artifacts/presign-upload",
		map[string]string{"filename": "test.exe"})
	if err != nil {
		t.Fatalf("ProxyRequest: %v", err)
	}

	// Verify response
	var result map[string]string
	_ = json.Unmarshal(resp, &result)
	if result["result"] != "ok" {
		t.Errorf("unexpected response: %s", string(resp))
	}

	// Verify proxy payload structure
	if capturedBody["method"] != "POST" {
		t.Errorf("expected method POST, got %v", capturedBody["method"])
	}
	if capturedBody["path"] != "/admin/download-artifacts/presign-upload" {
		t.Errorf("unexpected path: %v", capturedBody["path"])
	}
	if capturedBody["body"] == nil {
		t.Error("expected body in proxy payload")
	}
}

func TestUploadArtifact(t *testing.T) {
	// Create a temp file to upload
	tmpDir := t.TempDir()
	artifactPath := filepath.Join(tmpDir, "test-app.exe")
	if err := os.WriteFile(artifactPath, []byte("fake-binary-content"), 0o644); err != nil {
		t.Fatalf("create temp file: %v", err)
	}

	// Track which S3 upload URL was used
	s3Server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" {
			t.Errorf("S3: expected PUT, got %s", r.Method)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "fake-binary-content" {
			t.Errorf("S3: unexpected body: %q", string(body))
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer s3Server.Close()

	var proxyCallCount int
	var commitMetadata, applyMetadata map[string]interface{}

	lpbsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode([]RemoteProfile{
				{ID: 5, Tag: "prod", APIBase: "https://prod.example.com/api/v1"},
			})
		case r.URL.Path == "/api/v1/admin/remote-profiles/5/proxy" && r.Method == "POST":
			proxyCallCount++
			body, _ := io.ReadAll(r.Body)
			var payload map[string]interface{}
			_ = json.Unmarshal(body, &payload)

			path, _ := payload["path"].(string)
			switch {
			case strings.Contains(path, "presign-upload"):
				_ = json.NewEncoder(w).Encode(presignResponse{
					UploadURL: s3Server.URL + "/bucket/object",
					Bucket:    "test-bucket",
					ObjectKey: "uploads/test-app.exe",
				})
			case strings.Contains(path, "commit"):
				if nested, ok := payload["body"].(map[string]interface{}); ok {
					commitMetadata, _ = nested["metadata"].(map[string]interface{})
				}
				_, _ = w.Write([]byte(`{"id":99}`))
			case strings.Contains(path, "apply"):
				if nested, ok := payload["body"].(map[string]interface{}); ok {
					applyMetadata, _ = nested["metadata"].(map[string]interface{})
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			default:
				t.Errorf("unexpected proxy path: %s", path)
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			t.Errorf("unexpected: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	lpbsServer := httptest.NewServer(lpbsHandler)
	defer lpbsServer.Close()

	// Use the LPBS server's client for admin requests, but need a custom HTTP client
	// that can reach both the LPBS server and S3 server
	client := NewLPBSClientWithResolver(
		staticResolver(lpbsServer.URL),
		http.DefaultClient,
		"test-token",
	)

	result, err := client.UploadArtifact(context.Background(), &UploadRequest{
		RemoteProfile:  "prod",
		AppKey:         "test-app",
		Platform:       "windows",
		FilePath:       artifactPath,
		ReleaseVersion: "1.0.0",
		ReleaseNotes:   "Initial release",
	})
	if err != nil {
		t.Fatalf("UploadArtifact: %v", err)
	}

	if result.ArtifactID != 99 {
		t.Errorf("expected artifact ID 99, got %d", result.ArtifactID)
	}
	if result.Platform != "windows" {
		t.Errorf("expected platform 'windows', got %q", result.Platform)
	}
	if result.DestinationObject != "s3://test-bucket/uploads/test-app.exe" {
		t.Errorf("expected immutable destination object, got %q", result.DestinationObject)
	}
	// 4 proxy calls: list profiles (for resolve) + presign + list profiles (for resolve) + commit + list profiles (for resolve) + apply
	// Actually: resolveProfileID calls ListRemoteProfiles each time, so:
	// presign: 1 list + 1 proxy = 2 admin requests
	// commit: 1 list + 1 proxy = 2 admin requests
	// apply: 1 list + 1 proxy = 2 admin requests
	// = 3 proxy calls to the proxy endpoint
	if proxyCallCount != 3 {
		t.Errorf("expected 3 proxy calls, got %d", proxyCallCount)
	}
	for name, metadata := range map[string]map[string]interface{}{"commit": commitMetadata, "apply": applyMetadata} {
		if metadata == nil {
			t.Fatalf("%s metadata was not forwarded", name)
		}
		if metadata["app_key"] != "test-app" || metadata["platform"] != "windows" || metadata["release_version"] != "1.0.0" {
			t.Errorf("%s metadata identity = %#v", name, metadata)
		}
		if metadata["sha256"] == "" || metadata["sha512"] == "" {
			t.Errorf("%s metadata missing checksums: %#v", name, metadata)
		}
	}
}

func TestPublishComponentUsesVerifiedUploadAndRegistrationSequence(t *testing.T) {
	archive := []byte("signed component archive")
	digest := sha256.Sum256(archive)
	archivePath := filepath.Join(t.TempDir(), "component.tar.gz")
	if err := os.WriteFile(archivePath, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	entry := component.Entry{
		SchemaVersion: 1, ID: "sample-component", Owner: "sample-component", Version: "1.2.3", OS: "linux", Arch: "amd64",
		HostRange: ">=0.1.0 <1.0.0", StateClass: "stateless", License: "MIT",
		ArtifactURL: "https://downloads.example.test/api/v1/components?id=sample-component",
		SHA256:      hex.EncodeToString(digest[:]), TreeSHA256: strings.Repeat("a", 64), Size: int64(len(archive)),
		Provides: []component.Feature{{ID: "sample-feature", Service: "sample-component--api", Port: "api"}},
		Manifest: json.RawMessage(`{"app":{"scenario":"sample-component","version":"1.2.3"},"services":[{"id":"sample-component--api","ports":{"requested":[{"name":"api"}]},"health":{"type":"tcp","port_name":"api"},"readiness":{"type":"health_success"}}]}`),
	}
	if _, err := entry.CanonicalBytes(); err != nil {
		t.Fatal(err)
	}
	signed := component.SignedEntry{Entry: entry, Signature: release.ReleaseSignature{SchemaVersion: "v1", KeyID: "fixture", Algorithm: "rsa-pkcs1v15-sha256", Signature: "fixture-signature"}}
	var steps []string
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		steps = append(steps, "put")
		got, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPut || string(got) != string(archive) {
			t.Errorf("unexpected upload %s %q", r.Method, got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer s3.Close()
	lpbs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/remote-profiles":
			_ = json.NewEncoder(w).Encode([]RemoteProfile{{ID: 5, Tag: "prod", APIBase: "https://prod.example.test"}})
		case "/api/v1/admin/remote-profiles/5/proxy":
			var outer struct {
				Path string          `json:"path"`
				Body json.RawMessage `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&outer); err != nil {
				t.Error(err)
			}
			var body map[string]any
			if len(outer.Body) > 0 {
				_ = json.Unmarshal(outer.Body, &body)
			}
			switch outer.Path {
			case "/admin/download-artifacts/presign-upload":
				steps = append(steps, "presign")
				if body["idempotency_key"] != entry.SHA256 {
					t.Errorf("presign idempotency key = %#v, want archive digest", body["idempotency_key"])
				}
				_ = json.NewEncoder(w).Encode(presignResponse{UploadURL: s3.URL, Bucket: "bucket", ObjectKey: "components/sample.tar.gz"})
			case "/admin/download-artifacts/commit":
				steps = append(steps, "commit")
				if body["sha256"] != entry.SHA256 || body["content_type"] != "application/gzip" {
					t.Errorf("commit payload = %#v", body)
				}
				_, _ = w.Write([]byte(`{"id":41}`))
			case "/admin/download-components/register":
				steps = append(steps, "register")
				if body["artifact_id"] != float64(41) {
					t.Errorf("register payload = %#v", body)
				}
				_, _ = w.Write([]byte(`{"artifact_id":41,"sha256":"` + entry.SHA256 + `","size":` + fmt.Sprint(entry.Size) + `}`))
			default:
				t.Errorf("unexpected remote proxy path %q", outer.Path)
				http.Error(w, "unexpected", http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer lpbs.Close()
	client := NewLPBSClientWithResolver(staticResolver(lpbs.URL), http.DefaultClient, "fixture")
	result, err := client.PublishComponent(context.Background(), ComponentPublishRequest{RemoteProfile: "prod", Entry: signed, ArchivePath: archivePath, Platform: "linux-x64"})
	if err != nil {
		t.Fatal(err)
	}
	if result.ArtifactID != 41 || result.SHA256 != entry.SHA256 || result.Size != entry.Size {
		t.Fatalf("result=%+v", result)
	}
	want := []string{"presign", "put", "commit", "register"}
	if strings.Join(steps, ",") != strings.Join(want, ",") {
		t.Fatalf("sequence=%v, want %v", steps, want)
	}

	if err := os.WriteFile(archivePath, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	steps = nil
	if _, err := client.PublishComponent(context.Background(), ComponentPublishRequest{RemoteProfile: "prod", Entry: signed, ArchivePath: archivePath, Platform: "linux-x64"}); err == nil || !strings.Contains(err.Error(), "size") && !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("tampered archive was accepted: %v", err)
	}
	if len(steps) != 0 {
		t.Fatalf("tampered archive caused network effects: %v", steps)
	}
}

func TestPresignedUploadDoesNotFollowRedirect(t *testing.T) {
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://redirect-target.invalid/collect", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	client := NewLPBSClientWithResolver(staticResolver("http://unused"), http.DefaultClient, "fixture")
	if err := client.uploadToS3(context.Background(), &presignResponse{UploadURL: redirect.URL}, strings.NewReader("capability"), "application/gzip"); err == nil || !strings.Contains(err.Error(), "status 307") {
		t.Fatalf("redirect response accepted or followed: %v", err)
	}
}

func TestPromoteChannelUsesCurrentRevisionAndCompleteArtifactSet(t *testing.T) {
	var promotion map[string]interface{}
	receipt := `{"app_key":"desktop","variant_key":"default","revision":8,"predecessor_revision":7,"artifact_ids":{"windows":41,"linux":42},"release_id":"release-1","artifact_manifest_digest":"sha256:manifest","candidate_id":"candidate-1","destination_revision_id":"destination-1","authorization_epoch":7,"readiness_review_key":"review-1"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode([]RemoteProfile{{ID: 5, Tag: "prod"}})
		case r.URL.Path == "/api/v1/admin/remote-profiles/5/proxy" && r.Method == http.MethodPost:
			var envelope map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&envelope)
			path, _ := envelope["path"].(string)
			switch {
			case strings.Contains(path, "/download-channels/head"):
				_, _ = w.Write([]byte(`{"revision":7}`))
			case strings.Contains(path, "/download-channels/promote"):
				promotion, _ = envelope["body"].(map[string]interface{})
				_, _ = w.Write([]byte(receipt))
			default:
				t.Fatalf("unexpected proxy path %q", path)
			}
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(server)
	err := client.PromoteChannel(context.Background(), &UploadRequest{
		RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", CandidateID: "candidate-1",
		DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, []UploadResult{{ArtifactID: 41, Platform: "windows"}, {ArtifactID: 42, Platform: "linux"}})
	if err != nil {
		t.Fatalf("PromoteChannel: %v", err)
	}
	if promotion["expected_revision"] != float64(7) {
		t.Fatalf("expected revision 7, got %#v", promotion["expected_revision"])
	}
	ids, ok := promotion["artifact_ids"].(map[string]interface{})
	if !ok || ids["windows"] != float64(41) || ids["linux"] != float64(42) {
		t.Fatalf("artifact set = %#v", promotion["artifact_ids"])
	}
	for key, want := range map[string]interface{}{
		"release_id":               "release-1",
		"artifact_manifest_digest": "sha256:manifest",
		"candidate_id":             "candidate-1",
		"destination_revision_id":  "destination-1",
		"authorization_epoch":      float64(7),
		"readiness_review_key":     "review-1",
	} {
		if promotion[key] != want {
			t.Fatalf("promotion[%q] = %#v, want %#v", key, promotion[key], want)
		}
	}
	receipt = strings.Replace(receipt, `"candidate_id":"candidate-1"`, `"candidate_id":"candidate-other"`, 1)
	if err := client.PromoteChannel(context.Background(), &UploadRequest{
		RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", CandidateID: "candidate-1",
		DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, []UploadResult{{ArtifactID: 41, Platform: "windows"}, {ArtifactID: 42, Platform: "linux"}}); err == nil || !strings.Contains(err.Error(), "release identity") {
		t.Fatalf("mismatched channel promotion receipt was accepted: %v", err)
	}
}

func TestPromoteChannelProjectsArchitectureQualifiedTargets(t *testing.T) {
	var promotion map[string]interface{}
	receipt := `{"app_key":"desktop","variant_key":"default","revision":8,"predecessor_revision":7,"artifact_ids":{"linux":42},"release_id":"release-1","artifact_manifest_digest":"sha256:manifest","candidate_id":"candidate-1","destination_revision_id":"destination-1","authorization_epoch":7,"readiness_review_key":"review-1"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode([]RemoteProfile{{ID: 5, Tag: "prod"}})
		case r.URL.Path == "/api/v1/admin/remote-profiles/5/proxy" && r.Method == http.MethodPost:
			var envelope map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&envelope)
			path, _ := envelope["path"].(string)
			switch {
			case strings.Contains(path, "/download-channels/head"):
				_, _ = w.Write([]byte(`{"revision":7}`))
			case strings.Contains(path, "/download-channels/promote"):
				promotion, _ = envelope["body"].(map[string]interface{})
				_, _ = w.Write([]byte(receipt))
			default:
				t.Fatalf("unexpected proxy path %q", path)
			}
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	client := newTestClient(server)
	if err := client.PromoteChannel(context.Background(), &UploadRequest{
		RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", CandidateID: "candidate-1",
		DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, []UploadResult{{ArtifactID: 42, Platform: "linux-x64"}}); err != nil {
		t.Fatalf("PromoteChannel with architecture-qualified target: %v", err)
	}
	if promotion == nil {
		t.Fatal("promotion request was not observed")
	}
	ids, ok := promotion["artifact_ids"].(map[string]interface{})
	if !ok || ids["linux"] != float64(42) {
		t.Fatalf("artifact set = %#v, want canonical linux key", promotion["artifact_ids"])
	}

	// Two architectures for one operating system cannot share a catalog
	// platform and must be refused before the promotion request is sent.
	if err := client.PromoteChannel(context.Background(), &UploadRequest{
		RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", CandidateID: "candidate-1",
		DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, []UploadResult{{ArtifactID: 51, Platform: "darwin-x64"}, {ArtifactID: 52, Platform: "darwin-arm64"}}); err == nil || !strings.Contains(err.Error(), "one architecture per platform") {
		t.Fatalf("expected one-architecture-per-platform refusal, got %v", err)
	}
}

func TestArtifactMetadataCarriesManifestPolicyAndBuiltChecksums(t *testing.T) {
	requiresEntitlement := true
	metadata := artifactMetadata(&UploadRequest{
		AppKey:         "browser-automation-studio",
		Platform:       "linux",
		ReleaseVersion: "2.4.0",
		ReleaseID:      "release-1", ArtifactManifestDigest: "sha256:manifest",
		CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, &MonetizationManifest{
		Version:             2,
		BundleKey:           "business_suite",
		AppKey:              "browser-automation-studio",
		RequiresEntitlement: &requiresEntitlement,
	}, "sha256", "sha512", true)

	for key, want := range map[string]interface{}{
		"bundle_key":               "business_suite",
		"app_key":                  "browser-automation-studio",
		"platform":                 "linux",
		"release_version":          "2.4.0",
		"sha256":                   "sha256",
		"sha512":                   "sha512",
		"requires_entitlement":     true,
		"manifest_version":         2,
		"release_id":               "release-1",
		"artifact_manifest_digest": "sha256:manifest",
		"candidate_id":             "candidate-1",
		"destination_revision_id":  "destination-1",
		"authorization_epoch":      uint64(7),
		"readiness_review_key":     "review-1",
	} {
		if metadata[key] != want {
			t.Errorf("metadata[%q] = %#v, want %#v", key, metadata[key], want)
		}
	}
}

func TestDeriveUpdateURL(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]RemoteProfile{
			{ID: 1, Tag: "prod", APIBase: "https://prod.example.com/api/v1"},
			{ID: 2, Tag: "staging", APIBase: "https://staging.example.com/api/v1/"},
		})
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)

	// Test prod
	url, err := client.DeriveUpdateURL(context.Background(), "prod", "my-app")
	if err != nil {
		t.Fatalf("DeriveUpdateURL: %v", err)
	}
	if url != "https://prod.example.com/api/v1/updates/my-app" {
		t.Errorf("unexpected URL: %s", url)
	}

	// Test staging (with trailing slash in APIBase)
	url, err = client.DeriveUpdateURL(context.Background(), "staging", "my-app")
	if err != nil {
		t.Fatalf("DeriveUpdateURL staging: %v", err)
	}
	if url != "https://staging.example.com/api/v1/updates/my-app" {
		t.Errorf("unexpected URL: %s", url)
	}

	// Test not found
	_, err = client.DeriveUpdateURL(context.Background(), "nonexistent", "my-app")
	if err == nil {
		t.Fatal("expected error for missing profile")
	}
}

func TestGetServiceAuthStatus(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/api/v1/usage/health" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"service_auth_configured":true,"service_auth_mode":"bearer"}`))
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	status, err := client.GetServiceAuthStatus(context.Background())
	if err != nil {
		t.Fatalf("GetServiceAuthStatus: %v", err)
	}
	if status == nil || !status.ServiceAuthConfigured {
		t.Fatalf("expected configured service auth, got %+v", status)
	}
	if status.ServiceAuthMode != "bearer" {
		t.Fatalf("expected mode bearer, got %q", status.ServiceAuthMode)
	}
}

func TestGetServiceAuthStatusDecodeError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"service_auth_configured":`))
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	_, err := client.GetServiceAuthStatus(context.Background())
	if err == nil {
		t.Fatal("expected decode error")
	}
	if !strings.Contains(err.Error(), "decode service auth status") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestInferContentType(t *testing.T) {
	tests := []struct {
		filename string
		expected string
	}{
		{"app.exe", "application/octet-stream"},
		{"app.msi", "application/octet-stream"},
		{"app.dmg", "application/x-apple-diskimage"},
		{"app.zip", "application/zip"},
		{"app.deb", "application/vnd.debian.binary-package"},
		{"app.rpm", "application/x-rpm"},
		{"app.AppImage", "application/octet-stream"},
		{"latest.yml", "text/yaml"},
		{"latest.yaml", "text/yaml"},
		{"unknown.bin", "application/octet-stream"},
	}
	for _, tc := range tests {
		got := inferContentType(tc.filename)
		if got != tc.expected {
			t.Errorf("inferContentType(%q) = %q, want %q", tc.filename, got, tc.expected)
		}
	}
}

func TestAdminRequestHTTPError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal error"))
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	_, err := client.ListRemoteProfiles(context.Background())
	if err == nil {
		t.Fatal("expected error for 500 response")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("expected status code in error, got: %v", err)
	}
}

func TestProxyRequestWithoutPayload(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == "GET":
			_ = json.NewEncoder(w).Encode([]RemoteProfile{
				{ID: 1, Tag: "prod"},
			})
		case r.URL.Path == "/api/v1/admin/remote-profiles/1/proxy" && r.Method == "POST":
			body, _ := io.ReadAll(r.Body)
			var payload map[string]interface{}
			_ = json.Unmarshal(body, &payload)
			// Without payload, body and headers should be absent
			if _, ok := payload["body"]; ok {
				t.Error("expected no body in proxy payload when payload is nil")
			}
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	client := newTestClient(server)
	resp, err := client.ProxyRequest(context.Background(), "prod", "GET", "/admin/some-endpoint", nil)
	if err != nil {
		t.Fatalf("ProxyRequest without payload: %v", err)
	}
	if !strings.Contains(string(resp), "ok") {
		t.Errorf("unexpected response: %s", string(resp))
	}
}
