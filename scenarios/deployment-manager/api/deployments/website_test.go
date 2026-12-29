package deployments

import (
	"context"
	"deployment-manager/releases"
	"encoding/json"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPromoteChannelUsesCurrentRevisionAndCompleteArtifactSet(t *testing.T) {
	var promotion map[string]interface{}
	digest := "sha256:" + strings.Repeat("b", 64)
	previous := "sha256:" + strings.Repeat("c", 64)
	receipt := `{"windows_predecessor_digest":"` + previous + `","windows_package_digest":"` + digest + `","app_key":"desktop","variant_key":"default","revision":8,"predecessor_revision":7,"artifact_ids":{"windows":41,"linux":42},"release_id":"release-1","artifact_manifest_digest":"sha256:manifest","candidate_id":"candidate-1","destination_revision_id":"destination-1","authorization_epoch":7,"readiness_review_key":"review-1"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode([]ramp.RemoteProfile{{ID: 5, Tag: "prod"}})
		case r.URL.Path == "/api/v1/admin/remote-profiles/5/proxy" && r.Method == http.MethodPost:
			var envelope map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&envelope)
			path, _ := envelope["path"].(string)
			switch {
			case path == "/admin/download-channels/head":
				params, _ := envelope["query"].(map[string]any)
				if params["app_key"] != "desktop" || params["variant_key"] != "default" {
					t.Errorf("wrong channel query: %v", params)
				}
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

	client := &HTTPLPBSReleaseClient{baseURL: server.URL, serviceSecret: "test", httpClient: server.Client()}
	err := client.PromoteChannel(context.Background(), &Promotion{
		WindowsPredecessorDigest: previous, WindowsPackageDigest: digest, RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", CandidateID: "candidate-1",
		DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, []PipelineDeployArtifact{{ArtifactID: 41, Platform: "windows"}, {ArtifactID: 42, Platform: "linux"}})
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
		"windows_predecessor_digest": previous,
		"windows_package_digest":     digest,
		"release_id":                 "release-1",
		"artifact_manifest_digest":   "sha256:manifest",
		"candidate_id":               "candidate-1",
		"destination_revision_id":    "destination-1",
		"authorization_epoch":        float64(7),
		"readiness_review_key":       "review-1",
	} {
		if promotion[key] != want {
			t.Fatalf("promotion[%q] = %#v, want %#v", key, promotion[key], want)
		}
	}
	receipt = strings.Replace(receipt, `"candidate_id":"candidate-1"`, `"candidate_id":"candidate-other"`, 1)
	if err := client.PromoteChannel(context.Background(), &Promotion{
		WindowsPredecessorDigest: previous, WindowsPackageDigest: digest, RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", CandidateID: "candidate-1",
		DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, []PipelineDeployArtifact{{ArtifactID: 41, Platform: "windows"}, {ArtifactID: 42, Platform: "linux"}}); err == nil || !strings.Contains(err.Error(), "release identity") {
		t.Fatalf("mismatched channel promotion receipt was accepted: %v", err)
	}
}

func TestPromoteChannelProjectsArchitectureQualifiedTargets(t *testing.T) {
	var promotion map[string]interface{}
	receipt := `{"app_key":"desktop","variant_key":"default","revision":8,"predecessor_revision":7,"artifact_ids":{"linux":42},"release_id":"release-1","artifact_manifest_digest":"sha256:manifest","candidate_id":"candidate-1","destination_revision_id":"destination-1","authorization_epoch":7,"readiness_review_key":"review-1"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/admin/remote-profiles" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode([]ramp.RemoteProfile{{ID: 5, Tag: "prod"}})
		case r.URL.Path == "/api/v1/admin/remote-profiles/5/proxy" && r.Method == http.MethodPost:
			var envelope map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&envelope)
			path, _ := envelope["path"].(string)
			switch {
			case path == "/admin/download-channels/head":
				params, _ := envelope["query"].(map[string]any)
				if params["app_key"] != "desktop" || params["variant_key"] != "default" {
					t.Errorf("wrong channel query: %v", params)
				}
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

	client := &HTTPLPBSReleaseClient{baseURL: server.URL, serviceSecret: "test", httpClient: server.Client()}
	if err := client.PromoteChannel(context.Background(), &Promotion{
		RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", CandidateID: "candidate-1",
		DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, []PipelineDeployArtifact{{ArtifactID: 42, Platform: "linux-x64"}}); err != nil {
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
	if err := client.PromoteChannel(context.Background(), &Promotion{
		RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", CandidateID: "candidate-1",
		DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
	}, []PipelineDeployArtifact{{ArtifactID: 51, Platform: "darwin-x64"}, {ArtifactID: 52, Platform: "darwin-arm64"}}); err == nil || !strings.Contains(err.Error(), "one architecture per platform") {
		t.Fatalf("expected one-architecture-per-platform refusal, got %v", err)
	}
}

func TestPromotionRefusesStaleRevisionAfterLostReply(t *testing.T) {
	var committed atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			json.NewEncoder(w).Encode([]ramp.RemoteProfile{{ID: 5, Tag: "test"}})
			return
		}
		var envelope struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
			t.Error(err)
			return
		}
		switch envelope.Path {
		case "/admin/download-channels/head":
			json.NewEncoder(w).Encode(ChannelHead{AppKey: "hidden", VariantKey: "default", Revision: committed.Load()})
		case "/admin/download-channels/promote":
			committed.Add(1)
			// Simulate the server committing before the connection breaks.
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
		default:
			t.Errorf("unexpected route %q", envelope.Path)
		}
	}))
	defer server.Close()
	client := &HTTPLPBSReleaseClient{baseURL: server.URL, serviceSecret: "test", httpClient: server.Client()}
	revision := int64(0)
	req := &Promotion{RemoteProfile: "test", AppKey: "hidden", ReleaseID: "release", ArtifactManifestDigest: "digest", CandidateID: "candidate", DestinationRevisionID: "site", ReadinessReviewKey: "review", AuthorizationEpoch: 1, ExpectedRevision: &revision}
	artifacts := []PipelineDeployArtifact{{Platform: "linux-x64", ArtifactID: 51}}
	if err := client.PromoteChannel(context.Background(), req, artifacts); err == nil {
		t.Fatal("accepted lost reply")
	}
	if err := client.PromoteChannel(context.Background(), req, artifacts); err == nil || !strings.Contains(err.Error(), "revision changed") {
		t.Fatal(err)
	}
	if committed.Load() != 1 {
		t.Fatal("duplicated a committed promotion")
	}
}

func TestWebsiteAudienceRejectsMixedDecisionsRegardlessOfOrder(t *testing.T) {
	files := []PipelineDeployArtifact{
		{ArtifactID: 1, Platform: "linux-x64", SHA512: "first", DestinationObject: "linux"},
		{ArtifactID: 2, Platform: "darwin-arm64", SHA512: "second", DestinationObject: "mac"},
	}
	digests := map[string]string{"linux-x64": "first", "darwin-arm64": "second"}
	o := new(Orchestrator)
	for _, restricted := range []string{"first", "second", "neither"} {
		o.WithWebsiteGate(func(_ context.Context, _ *releases.Release, _, _, digest, _ string) (ramp.ShopRequest, error) {
			audience := "everyone"
			if digest == restricted {
				audience = "first_ten"
			}
			return ramp.ShopRequest{Audience: audience}, nil
		})
		decision, err := o.websiteAudience(t.Context(), &releases.Release{}, "app", digests, files, &ChannelHead{ArtifactIDs: map[string]int64{"linux": 4, "mac": 5}, ArtifactVersions: map[string]string{"linux": "1", "mac": "1"}})
		if restricted == "neither" {
			if err != nil || decision.Audience != "everyone" {
				t.Fatalf("consistent decisions: %v, %v", decision, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "different audiences") {
			t.Fatalf("restricted %s: %v, %v", restricted, decision, err)
		}
	}
}

func TestWebsiteRecoveryRequiresDistinctPlatforms(t *testing.T) {
	head := ChannelHead{ArtifactIDs: map[string]int64{"linux": 1, "windows": 2}}
	release := &releases.Release{ID: "release", Platforms: []releases.ReleasePlatform{
		{Platform: "linux-x64", LPBSArtifactID: 1},
		{Platform: "linux-x64", LPBSArtifactID: 1},
	}}
	if err := head.verifyFiles(release, release.ID); err == nil {
		t.Fatal("duplicate Linux file masked missing Windows file")
	}
}

func TestWindowsPromotionRequiresApprovedPackageBeforeAnyCall(t *testing.T) {
	client := &HTTPLPBSReleaseClient{}
	promotion := &Promotion{RemoteProfile: "prod", AppKey: "desktop", Channel: "stable", ReleaseID: "release-1", ArtifactManifestDigest: "manifest",
		CandidateID: "candidate", DestinationRevisionID: "site", AuthorizationEpoch: 2, ReadinessReviewKey: "review"}
	for _, tc := range []struct{ target, digest string }{
		{"win-x64", ""}, {"win-x64", "sha256:" + strings.Repeat("a", 64)}, {"windows", "sha256:not-a-digest"}, {"linux-x64", "sha256:" + strings.Repeat("b", 64)},
	} {
		promotion.WindowsPackageDigest = tc.digest
		err := client.PromoteChannel(t.Context(), promotion, []PipelineDeployArtifact{{ArtifactID: 12, Platform: tc.target}})
		if err == nil || !strings.Contains(err.Error(), "Windows") {
			t.Fatal(tc, err)
		}
	}
}
