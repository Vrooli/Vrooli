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
