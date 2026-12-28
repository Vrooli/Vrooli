package server

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	handler "deployment-manager/handlers/readiness"
	store "deployment-manager/internal/readiness"
	"deployment-manager/readiness"
	"github.com/gorilla/mux"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness/readinessv1connect"
)

// Isolated evidence for two profiles of the same app. Only one should appear.
func mountSetupReviews(t *testing.T, router *mux.Router, db *sql.DB) {
	t.Helper()
	repo := store.NewSQLRepository(db, "sqlite")
	path, h := rpc.NewReadinessServiceHandler(handler.NewConnectHandler(nil, repo, nil))
	router.PathPrefix(path).Handler(h)
	for _, profile := range []string{"profile-web-console-desktop", "other-profile"} {
		review := readiness.Review{Identity: readiness.ReviewIdentity{
			Scenario: "web-console", ProfileID: profile, CandidateCommit: strings.Repeat("71c3", 10),
			ArtifactDigest: "sha256:" + strings.Repeat("ea", 32), Targets: []string{"linux"}, Channel: "stable", PolicyVersion: readiness.DefaultChecklist().Version,
		}}
		if _, err := repo.CreateOrGet(t.Context(), &review); err != nil {
			t.Fatal(err)
		}
		proof := func(id, source string, state readiness.SignalStatus, detail string) readiness.EvidenceItem {
			return readiness.EvidenceItem{ReviewKey: review.Key, CriterionID: id, Status: state, Applicability: "applicable", Producer: source, ProducerVersion: "1", CandidateCommit: review.Identity.CandidateCommit, ArtifactDigest: review.Identity.ArtifactDigest, Target: "linux", Environment: "private", PolicyVersion: review.Identity.PolicyVersion, ObservedAt: time.Now().UTC(), Reference: source + "/runs/385", Detail: detail}
		}
		evidence := []readiness.EvidenceItem{
			proof("subscription-sign-in", "swarm-manager", readiness.SignalUnknown, "independent human review is pending"),
			proof("suite-state-known", "test-genie", readiness.SignalPassed, ""),
			proof("dependencies-governed", "scenario-dependency-analyzer", readiness.SignalPassed, ""),
			proof("platform-delivery-proven", "scenario-to-desktop", readiness.SignalUnavailable, "Install this build on a second computer and check for a warning."),
		}
		findings := []readiness.ReviewFinding{{ReviewKey: review.Key, CriterionID: "platform-delivery-proven", Status: "unavailable", Severity: "error", Message: evidence[3].Detail}}
		if err := repo.ReplaceEvaluation(t.Context(), review, evidence, findings, readiness.ReviewBlocked); err != nil {
			t.Fatal(err)
		}
	}
}
