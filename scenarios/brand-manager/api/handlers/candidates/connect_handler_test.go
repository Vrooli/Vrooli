package candidates

import (
	"testing"

	"brand-manager/internal/assets"
	"brand-manager/internal/candidates"
	"connectrpc.com/connect"
	candsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/candidates"
)

func TestTranslateCandidateLifecycleRefusals(t *testing.T) {
	asset := NewConnectHandler(Deps{}).translate("candidates.ImportCandidate", assets.ErrInvalidAsset{Field: "brand_id", Reason: "brand not found"})
	if connect.CodeOf(asset) != connect.CodeInvalidArgument {
		t.Fatalf("bad asset: %v", asset)
	}
	invalid := NewConnectHandler(Deps{}).translate("candidates.PickCandidate", candidates.ErrInvalidStatusTransition{From: candidates.StatusRejected, To: candidates.StatusPicked})
	if code := connect.CodeOf(invalid); code != connect.CodeFailedPrecondition {
		t.Fatalf("invalid transition code = %s, want failed precondition", code)
	}
	conflict := NewConnectHandler(Deps{}).translate("candidates.PickCandidate", candidates.ErrStatusConflict{ID: "candidate-1", Expected: candidates.StatusProposed})
	if code := connect.CodeOf(conflict); code != connect.CodeAborted {
		t.Fatalf("status conflict code = %s, want aborted", code)
	}
}

func TestEmptyRequestsAreNotProviderFailures(t *testing.T) {
	h := NewConnectHandler(Deps{Service: candidates.NewService(nil, nil, nil, nil)})
	_, exploreErr := h.ExploreCandidates(t.Context(), connect.NewRequest(&candsv1.ExploreCandidatesRequest{}))
	_, importErr := h.ImportCandidate(t.Context(), connect.NewRequest(&candsv1.ImportCandidateRequest{}))
	for _, err := range []error{exploreErr, importErr} {
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("got %v, want missing brand error", err)
		}
	}
}
