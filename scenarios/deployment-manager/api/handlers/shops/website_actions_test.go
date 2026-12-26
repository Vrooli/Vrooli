package shops

import (
	"slices"
	"testing"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func TestWebsiteActionsRespectPublicationAndReviewState(t *testing.T) {
	for _, tc := range []struct {
		name string
		view View
		want []string
	}{
		{"unresolved receipt", View{State: "not_sure", Profile: "p", Version: "1", Digest: "d"}, []string{"check", "status", "observe"}},
		{"unconfirmed release", View{State: "open"}, []string{"check"}},
		{"published", View{State: "open", ReleaseID: "r"}, []string{"check", "halt", "withdraw"}},
		{"paused and approved", View{State: "halted", ReleaseID: "r", ApprovalID: "a"}, []string{"check", "open", "withdraw"}},
		{"missing paperwork", View{State: "closed", ApprovalID: "a", Parts: []ramp.Part{{What: "Missing papers"}}}, []string{"check"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			websiteActions(&tc.view)
			if !slices.Equal(tc.view.Actions, tc.want) {
				t.Fatalf("got %v, want %v", tc.view.Actions, tc.want)
			}
		})
	}
}
