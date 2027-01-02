package readiness

import (
	"reflect"
	"testing"
)

func TestIdenticalArtifactAllowsIndependentReviewBindings(t *testing.T) {
	repo := openRepository(t)
	for _, binding := range []struct {
		candidate, destination string
		epoch                  uint64
	}{
		{"", "", 0},
		{"candidate-1", "server-a", 1},
		{"candidate-1", "server-b", 1},
		{"candidate-1", "server-a", 2},
		{"candidate-2", "server-a", 1},
	} {
		review := testReview()
		review.Identity.CandidateID = binding.candidate
		review.Identity.DestinationRevisionID = binding.destination
		review.Identity.AuthorizationEpoch = binding.epoch
		retry := review
		if reused, err := repo.CreateOrGet(t.Context(), &review); err != nil || reused {
			t.Fatalf("create %+v: reused=%t, err=%v", binding, reused, err)
		}
		if reused, err := repo.CreateOrGet(t.Context(), &retry); err != nil || !reused || retry.Key != review.Key || !reflect.DeepEqual(retry.Identity, review.Identity) {
			t.Fatalf("retry %+v: reused=%t, review=%+v, err=%v", binding, reused, retry, err)
		}
	}
}
