package firstjob

import (
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/firstjob"
)

func TestReviewMustBeBoundBeforeOfferingKeep(t *testing.T) {
	h := &connectHandler{service: &firstjob.Service{}}
	run := firstjob.Run{State: firstjob.Ready, Files: []firstjob.File{{Path: "sum.go"}}}
	legacy := h.wire(t.Context(), run)
	if legacy.CanKeep || !strings.Contains(legacy.NextAction, "older review") || len(legacy.Files) != 1 {
		t.Fatalf("older reviews should remain readable without a save action: %v", legacy)
	}
	run.PatchSHA256 = strings.Repeat("a", 64)
	if current := h.wire(t.Context(), run); !current.CanKeep || current.NextAction != "" {
		t.Fatalf("current review lost its decision: %v", current)
	}
	for _, err := range []error{firstjob.ErrReviewUnavailable, firstjob.ErrReviewChanged} {
		if code := connect.CodeOf(wireError(errors.Join(firstjob.ErrState, err))); code != connect.CodeAborted {
			t.Errorf("a new review must not wait for external approval: %v", code)
		}
	}
	if code := connect.CodeOf(wireError(errors.Join(firstjob.ErrState, firstjob.ErrAskThere))); code != connect.CodeFailedPrecondition {
		t.Errorf("a required external answer must still be recognized: %v", code)
	}
}
