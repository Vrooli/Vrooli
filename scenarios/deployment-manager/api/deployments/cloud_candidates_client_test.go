package deployments

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	s2creleasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"
	s2creleasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases/releasesv1connect"
)

type candidateListService struct {
	s2creleasesconnect.ReleasesServiceHandler
	requests []*s2creleasesv1.ListReleasesRequest
	getCalls int
}

func (f *candidateListService) ListReleases(_ context.Context, request *connect.Request[s2creleasesv1.ListReleasesRequest]) (*connect.Response[s2creleasesv1.ListReleasesResponse], error) {
	f.requests = append(f.requests, request.Msg)
	return connect.NewResponse(&s2creleasesv1.ListReleasesResponse{
		SchemaVersion: "1",
		Releases: []*s2creleasesv1.ReleaseCandidate{{
			ReleaseDigest: "sha256:candidate", Complete: true, SourceCommit: "commit-a",
			BundleSha256: "sha256:bundle", Goos: "linux", Goarch: "amd64",
		}},
	}), nil
}

func (f *candidateListService) GetRelease(context.Context, *connect.Request[s2creleasesv1.GetReleaseRequest]) (*connect.Response[s2creleasesv1.GetReleaseResponse], error) {
	f.getCalls++
	return nil, connect.NewError(connect.CodeInternal, nil)
}

func TestListCleanCandidatesUsesOwnerFilterAndProjectionWithoutNPlusOne(t *testing.T) {
	service := &candidateListService{}
	path, handler := s2creleasesconnect.NewReleasesServiceHandler(service)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	client := &HTTPCloudHealthClient{baseURL: server.URL, httpClient: server.Client()}
	candidates, err := client.ListCleanCandidates(context.Background(), "commit-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].ReleaseDigest != "sha256:candidate" || candidates[0].BundleSHA256 != "sha256:bundle" {
		t.Fatalf("candidate projection = %+v", candidates)
	}
	if len(service.requests) != 1 || service.requests[0].GetSourceCommit() != "commit-a" || !service.requests[0].GetRequireCleanSource() {
		t.Fatalf("S2C request did not carry the source filter: %+v", service.requests)
	}
	if service.getCalls != 0 {
		t.Fatalf("ListCleanCandidates made %d per-candidate detail calls", service.getCalls)
	}
}

type cloudBuildOwner struct {
	s2creleasesconnect.ReleasesServiceHandler
	release        *s2creleasesv1.Release
	verifiedDigest string
}

func (o *cloudBuildOwner) BuildRelease(context.Context, *connect.Request[s2creleasesv1.BuildReleaseRequest]) (*connect.Response[s2creleasesv1.BuildReleaseResponse], error) {
	return connect.NewResponse(&s2creleasesv1.BuildReleaseResponse{SchemaVersion: "1", Release: o.release}), nil
}

func (o *cloudBuildOwner) VerifyRelease(context.Context, *connect.Request[s2creleasesv1.VerifyReleaseRequest]) (*connect.Response[s2creleasesv1.VerifyReleaseResponse], error) {
	return connect.NewResponse(&s2creleasesv1.VerifyReleaseResponse{SchemaVersion: "1", ReleaseDigest: o.verifiedDigest, Verified: true}), nil
}

func TestCloudBuildRequiresExactCleanSourcePlatformAndOwnerVerification(t *testing.T) {
	request := CloudImmutableCandidateBuildRequest{ScenarioID: "web-console", SourceCommit: "commit", GOOS: "linux", GOARCH: "amd64"}
	for _, change := range []string{"none", "dirty", "missing source", "missing platform", "different platform", "different verified digest"} {
		t.Run(change, func(t *testing.T) {
			owner := &cloudBuildOwner{
				release: &s2creleasesv1.Release{
					ReleaseDigest: "release", Complete: true,
					Inputs:   &s2creleasesv1.ReleaseInputs{ScenarioId: "web-console", Source: &s2creleasesv1.ReleaseSource{Commit: "commit", Snapshot: "pinned-git-commit"}},
					Manifest: &s2creleasesv1.ReleaseManifest{NativeCli: &s2creleasesv1.NativeCLI{Goos: "linux", Goarch: "amd64"}},
				},
				verifiedDigest: "release",
			}
			switch change {
			case "dirty":
				owner.release.Inputs.Source.Dirty = true
			case "missing source":
				owner.release.Inputs = nil
			case "missing platform":
				owner.release.Manifest = nil
			case "different platform":
				owner.release.Manifest.NativeCli.Goarch = "arm64"
			case "different verified digest":
				owner.verifiedDigest = "other"
			}
			_, handler := s2creleasesconnect.NewReleasesServiceHandler(owner)
			server := httptest.NewServer(handler)
			defer server.Close()
			candidate, err := NewHTTPCloudHealthClientAt(server.URL, nil).BuildCandidateRelease(t.Context(), request)
			if change == "none" {
				if err != nil || candidate.ReleaseDigest != "release" || candidate.ScenarioID != "web-console" {
					t.Fatalf("clean candidate = %+v, err=%v", candidate, err)
				}
			} else if err == nil || candidate.ReleaseDigest != "" {
				t.Fatalf("accepted %s: %+v", change, candidate)
			}
		})
	}
}
