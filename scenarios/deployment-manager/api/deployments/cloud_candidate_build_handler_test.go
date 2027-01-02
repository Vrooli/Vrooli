package deployments

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/authz"
	"github.com/vrooli/api-core/identity"
)

type candidateBuilderFake struct {
	request CloudImmutableCandidateBuildRequest
	calls   int
	value   CloudImmutableCandidate
	err     error
}

func (f *candidateBuilderFake) BuildCandidateRelease(_ context.Context, request CloudImmutableCandidateBuildRequest) (CloudImmutableCandidate, error) {
	f.calls++
	f.request = request
	return f.value, f.err
}

func TestCloudCandidateBuildRequiresWriteAndBindsExactSource(t *testing.T) {
	builder := &candidateBuilderFake{value: CloudImmutableCandidate{
		ScenarioID: "lpbs", SourceSnapshot: "pinned-git-commit", ReleaseDigest: "sha256:release", SourceCommit: "0123456789abcdef", Complete: true, GOOS: "linux", GOARCH: "amd64",
	}}
	h := NewCloudCandidateBuildHandler(builder, func(*http.Request) error { return errors.New("denied") })
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cloud/candidates/build", strings.NewReader(`{"source_commit":"0123456789abcdef","scenario_id":"lpbs","goos":"linux","goarch":"amd64"}`))
	response := httptest.NewRecorder()
	h.Build(response, req)
	if response.Code != http.StatusForbidden || builder.calls != 0 {
		t.Fatalf("denied build status=%d calls=%d", response.Code, builder.calls)
	}

	h = NewCloudCandidateBuildHandler(builder, nil)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/cloud/candidates/build", strings.NewReader(`{"source_commit":"0123456789abcdef","scenario_id":"lpbs","goos":"linux","goarch":"amd64"}`))
	response = httptest.NewRecorder()
	h.Build(response, req)
	if response.Code != http.StatusOK || builder.calls != 1 || builder.request.SourceCommit != "0123456789abcdef" || builder.request.ScenarioID != "lpbs" || builder.request.GOOS != "linux" || builder.request.GOARCH != "amd64" || !strings.Contains(response.Body.String(), "sha256:release") {
		t.Fatalf("pinned build status=%d calls=%d request=%+v body=%s", response.Code, builder.calls, builder.request, response.Body.String())
	}
}

func TestCloudCandidateBuildAllowsReviewedDelegationButNotServiceIdentity(t *testing.T) {
	builder := &candidateBuilderFake{value: CloudImmutableCandidate{
		ScenarioID: "lpbs", SourceSnapshot: "pinned-git-commit", ReleaseDigest: "sha256:release", SourceCommit: "0123456789abcdef", Complete: true, GOOS: "linux", GOARCH: "amd64",
	}}
	h := NewCloudCandidateBuildHandler(builder, func(r *http.Request) error {
		return authz.RequireWrite(r.Context())
	})
	body := `{"source_commit":"0123456789abcdef","scenario_id":"lpbs","goos":"linux","goarch":"amd64"}`
	for _, actor := range []identity.Principal{
		{Kind: identity.ActorService, Subject: "service:deployment-manager", Verified: true, Scopes: []string{authz.WriteCapability}},
		{Kind: identity.ActorAgent, Subject: "run-1", Owner: "operator", Verified: true, Scopes: []string{authz.WriteCapability}, Grant: &identity.OperationGrant{ID: "grant", Approver: "operator", Operations: []string{"deployment.manage"}, Targets: []string{"deployment-manager:*"}, ExpiresAt: time.Now().Add(time.Minute)}},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/cloud/candidates/build", strings.NewReader(body))
		req = req.WithContext(identity.WithPrincipal(req.Context(), actor))
		response := httptest.NewRecorder()
		h.Build(response, req)
		if actor.Kind == identity.ActorService && (response.Code != http.StatusForbidden || builder.calls != 0) {
			t.Fatalf("actor %s build status=%d calls=%d", actor.Kind, response.Code, builder.calls)
		}
		if actor.Kind == identity.ActorAgent && (response.Code != http.StatusOK || builder.calls != 1) {
			t.Fatalf("delegated actor %s build status=%d calls=%d body=%s", actor.Kind, response.Code, builder.calls, response.Body.String())
		}
	}
	operator := identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{authz.WriteCapability}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cloud/candidates/build", strings.NewReader(body))
	req = req.WithContext(identity.WithPrincipal(req.Context(), operator))
	response := httptest.NewRecorder()
	h.Build(response, req)
	if response.Code != http.StatusOK || builder.calls != 2 {
		t.Fatalf("independent human build status=%d calls=%d body=%s", response.Code, builder.calls, response.Body.String())
	}
}

func TestCloudCandidateBuildRejectsMalformedOrMismatchedRequest(t *testing.T) {
	builder := &candidateBuilderFake{value: CloudImmutableCandidate{ReleaseDigest: "sha256:other", SourceCommit: "different", Complete: true, GOOS: "linux", GOARCH: "amd64"}}
	h := NewCloudCandidateBuildHandler(builder, nil)
	for _, body := range []string{
		`{"source_commit":"abc","scenario_id":"lpbs","goos":"linux","goarch":"amd64","bundle_path":"/tmp/guess"}`,
		`{"source_commit":"","scenario_id":"lpbs","goos":"linux","goarch":"amd64"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/cloud/candidates/build", strings.NewReader(body))
		response := httptest.NewRecorder()
		h.Build(response, req)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("malformed request status=%d body=%s", response.Code, response.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cloud/candidates/build", strings.NewReader(`{"source_commit":"abc","scenario_id":"lpbs","goos":"linux","goarch":"amd64"}`))
	response := httptest.NewRecorder()
	h.Build(response, req)
	if response.Code != http.StatusBadGateway || builder.calls != 1 {
		t.Fatalf("mismatched response status=%d calls=%d body=%s", response.Code, builder.calls, response.Body.String())
	}
}

func TestCloudBuildRefusesAnotherAppOrWorkspaceAtTheSameCommit(t *testing.T) {
	for _, item := range []CloudImmutableCandidate{
		{ScenarioID: "other", SourceSnapshot: "pinned-git-commit"},
		{ScenarioID: "web-console", SourceSnapshot: "working-tree"},
	} {
		item.SourceCommit = "one-commit"
		item.Complete = true
		item.ReleaseDigest = strings.Repeat("a", 64)
		item.GOOS = "linux"
		item.GOARCH = "amd64"
		handler := NewCloudCandidateBuildHandler(&candidateBuilderFake{value: item}, nil)
		rr := httptest.NewRecorder()
		handler.Build(rr, httptest.NewRequest(http.MethodPost, "/api/v1/cloud/candidates/build", strings.NewReader(`{"source_commit":"one-commit","scenario_id":"web-console","goos":"linux","goarch":"amd64"}`)))
		if rr.Code != http.StatusBadGateway {
			t.Fatalf("accepted different app or source snapshot: %d", rr.Code)
		}
	}
}
