package workspace

import (
	"context"
	"net/http/httptest"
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
	s, m := fixture(t)
	const path = "/brands/river"
	const proposal = `{"id":"river","name":"River","ver":1,"st":"approved","approvedIcon":"one"}`
	request(t, m, "PUT", "/settings", `{"second":true}`, 200)
	request(t, m, "PUT", path, proposal, 409)
	r := httptest.NewRequest("POST", "/", strings.NewReader(proposal))
	r.SetPathValue("id", "river")
	require.NoError(t, s.review(guideReviewer{})(httptest.NewRecorder(), r))
	request(t, m, "PUT", path, strings.Replace(proposal, "one", "two", 1), 409)
	request(t, m, "PUT", path, proposal, 200)
	require.Contains(t, request(t, m, "GET", path+"/versions/1", "", 200), "Check the name.")
}
