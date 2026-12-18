package deployments

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type candidateReaderFake struct {
	commit string
	calls  int
	err    error
}

func (f *candidateReaderFake) ListCleanCandidates(_ context.Context, commit string) ([]CloudImmutableCandidate, error) {
	f.calls++
	f.commit = commit
	if f.err != nil {
		return nil, f.err
	}
	return []CloudImmutableCandidate{{ReleaseDigest: "sha256:release", SourceCommit: commit, Complete: true}}, nil
}

func TestCloudCandidatesRequiresCleanSourceCommitAndReadAuthorization(t *testing.T) {
	reader := &candidateReaderFake{}
	denied := NewCloudCandidatesHandler(reader, func(*http.Request) error { return errors.New("denied") })
	request := httptest.NewRequest("GET", "/api/v1/cloud/candidates?source_commit=abc", nil)
	response := httptest.NewRecorder()
	denied.List(response, request)
	if response.Code != 403 || reader.calls != 0 {
		t.Fatalf("denied request status=%d calls=%d", response.Code, reader.calls)
	}

	h := NewCloudCandidatesHandler(reader, nil)
	response = httptest.NewRecorder()
	h.List(response, httptest.NewRequest("GET", "/api/v1/cloud/candidates", nil))
	if response.Code != 400 || reader.calls != 0 {
		t.Fatalf("missing commit status=%d calls=%d", response.Code, reader.calls)
	}
	response = httptest.NewRecorder()
	h.List(response, request)
	if response.Code != 200 || reader.commit != "abc" || !strings.Contains(response.Body.String(), `"source_dirty":false`) || !strings.Contains(response.Body.String(), "sha256:release") {
		t.Fatalf("candidate response status=%d body=%s", response.Code, response.Body.String())
	}
}
