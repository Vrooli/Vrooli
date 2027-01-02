package deployments

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"deployment-manager/releases"
)

func TestCommitGateCannotSubstituteForWindowsDeliveryReview(t *testing.T) {
	approvedAt := time.Now().UTC()
	review := releases.ReadinessApproval{
		CandidateID: "c", ArtifactDigest: "package", ProfileID: "profile", CandidateCommit: "commit", Targets: []string{"win-x64"},
		Status: "approved", ApprovedAt: &approvedAt, AuthorizationEpoch: 1, DestinationRevisionID: "site", EvidenceSetDigest: "proof",
	}
	template := ReleaseGateStatus{Ready: true, CandidateID: "c", ArtifactManifestDigest: "package", ProfileID: "profile", GitCommitHash: "commit",
		Targets: []TargetGateStatus{{Target: RequiredTarget{Ramp: "scenario-to-desktop", OS: "windows", DeliveryTargetID: "win-x64"}}}}
	assert := func(repo *SQLApprovalsRepository, want bool) {
		t.Helper()
		gate := template
		repo.checkCurrentWindowsReview(t.Context(), &gate)
		if gate.Ready != want {
			t.Fatal(gate)
		}
	}
	repo := &SQLApprovalsRepository{}
	assert(repo, false)
	repo.WithCurrentReview(func(context.Context, string, string) (*releases.ReadinessApproval, error) { return &review, nil })
	assert(repo, true)
	review.CandidateID = "other"
	assert(repo, false)
	review.CandidateID = "c"
	review.Status = "superseded"
	assert(repo, false)
	repo.WithCurrentReview(func(context.Context, string, string) (*releases.ReadinessApproval, error) {
		return nil, fmt.Errorf("stale delivery measurement")
	})
	assert(repo, false)
	template.Targets[0].Target.OS = "linux"
	assert(repo, true)
}

func TestWindowsDeliveryReadsOnlyTheNamedRedactedMatrix(t *testing.T) {
	var called int
	r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request or credential")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/validation/matrices/run-ab":
			http.Redirect(w, r, "/other", http.StatusFound)
		case "/api/v1/validation/matrices/run-ac":
			fmt.Fprint(w, `{"run_id":"run-ab"}`)
		case "/api/v1/validation/matrices/run-ad":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `{"run_id":"run-ad"}`)
		default:
			t.Errorf("unexpected matrix read: %q", r.URL.Path)
		}
	}))
	defer r.Close()
	client := &DesktopPackagerClient{baseURL: r.URL, httpClient: r.Client()}
	for _, id := range []string{"", "../run-ab", "run-ab?q=1", "run-ab", "run-ac", "run-ad"} {
		if _, err := client.ReadDesktopMatrix(t.Context(), id); err == nil {
			t.Fatal("accepted unauthoritative matrix", id)
		}
	}
	if called != 3 {
		t.Fatal(called)
	}
}
