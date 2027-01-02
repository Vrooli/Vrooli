package workspace

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"brand-manager/internal/generation"
	"github.com/stretchr/testify/require"
)

type guideReviewer struct{}

func (guideReviewer) GenerateText(context.Context, generation.TextRequest) (generation.TextResponse, error) {
	return generation.TextResponse{Text: "Check the name."}, nil
}

func TestSecondReviewTiedToProposedApproval(t *testing.T) {
	_, m := fixture(t)
	const path = "/brands/river"
	const proposal = `{"id":"river","name":"River","ver":1,"st":"approved","approvedIcon":"one"}`
	request(t, m, "PUT", "/settings", `{"second":true}`, 200)
	request(t, m, "PUT", path, proposal, 409)
	request(t, m, "POST", path+"/review", proposal, 200)
	request(t, m, "PUT", path, strings.Replace(proposal, "one", "two", 1), 409)
	request(t, m, "PUT", path, proposal, 200)
	require.Contains(t, request(t, m, "GET", path+"/versions/1", "", 200), "Check the name.")
}

type snapshotReviewer struct{ t *testing.T }

func (m snapshotReviewer) GenerateText(ctx context.Context, req generation.TextRequest) (generation.TextResponse, error) {
	_, ok := ctx.Deadline()
	require.True(m.t, ok, "Unbounded reviews can block the editor indefinitely")
	// Avoid deadlocking a regression while exercising the same exclusion as a backup.
	if !writes.TryLock() {
		m.t.Fatal("A review waiting on the model blocks backups")
	}
	writes.Unlock()
	return guideReviewer{}.GenerateText(ctx, req)
}

func TestReviewDoesNotBlockSnapshotsWhileWaitingOnModel(t *testing.T) {
	_, mux := fixtureWithReviewer(t, snapshotReviewer{t})
	request(t, mux, "POST", "/brands/river/review", `{"id":"river","name":"River","ver":1}`, 200)
}

func TestEmptySavedReportRequiresFreshReview(t *testing.T) {
	s, mux := fixture(t)
	const proposal = `{"id":"river","name":"River","ver":1}`
	request(t, mux, "PUT", "/settings", `{"second":true}`, 200)
	request(t, mux, "POST", "/brands/river/review", proposal, 200)
	files, err := filepath.Glob(filepath.Join(s.root, "reviews", "river", "*.json"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.NoError(t, save(files[0], doc{"text": " "}, false))
	assertFailure(t, conditional(mux, "PUT", "/brands/river", proposal, "", ""), 409, "review_required", "second review")
	request(t, mux, "POST", "/brands/river/review", proposal, 200)
	request(t, mux, "PUT", "/brands/river", proposal, 200)
}
