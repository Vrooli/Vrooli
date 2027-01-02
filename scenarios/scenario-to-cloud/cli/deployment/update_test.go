package deployment

import (
	"io"
	"os"
	"strings"
	"testing"

	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	identityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/identity"
)

// The reviewed plan digest binds the candidate identity. A preview must print
// the candidate id it reviewed, or the documented two-command flow refuses
// with "the plan no longer matches" when only the generated id changed.
func TestUpdatePreviewPrintsTheCandidateIdentityToReuse(t *testing.T) {
	ref := &identityv1.DeploymentRef{Id: "dep-1", ScenarioId: "landing-page-business-suite", Environment: "production"}
	preview := &deploymentsv1.DeploymentUpdatePreview{
		SchemaVersion:   "1",
		DeploymentId:    "dep-1",
		CandidateId:     "cli-20270101T160201Z",
		PlanDigest:      "sha256:abc123",
		ChangeSummary:   "Deliver release artifact",
		DowntimeSummary: "60 seconds: maintenance strategy stops the workload before the new release starts",
	}

	out := captureStdout(t, func() { printUpdatePreview(ref, preview) })

	if !strings.Contains(out, "--candidate-id cli-20270101T160201Z") {
		t.Fatalf("preview must print the candidate id to reuse:\n%s", out)
	}
	if !strings.Contains(out, "--plan-digest sha256:abc123") {
		t.Fatalf("preview must print the reviewed plan digest:\n%s", out)
	}
}

func TestPlanDigestRefusalNamesTheCandidateIdentity(t *testing.T) {
	msg := planDigestRefusal("sha256:reviewed", "sha256:current", "cli-20270101T170000Z")

	for _, want := range []string{"sha256:reviewed", "sha256:current", "cli-20270101T170000Z", "--candidate-id"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("refusal must name %q, got %q", want, msg)
		}
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	original := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(r)
		done <- string(raw)
	}()
	fn()
	_ = w.Close()
	os.Stdout = original
	return <-done
}

// The record display printed "sha256:sha256:<hex>" because the owner already
// stores the serving bundle identity with its prefix.
func TestDeploymentRecordPrintsTheReleaseDigestOnce(t *testing.T) {
	record := &deploymentsv1.Deployment{
		Ref:          &identityv1.DeploymentRef{Id: "dep-1", ScenarioId: "landing-page-business-suite", Environment: "production"},
		Status:       "deployed",
		Fence:        245,
		BundleSha256: "sha256:11e811b1112ea382112691946203155ec7f08a813a26c0902f57d5076942c382",
		ProgressStep: "verify.readiness",
		ErrorMessage: "",
	}
	var out strings.Builder
	writeDeploymentRecord(&out, record)

	rendered := out.String()
	if strings.Contains(rendered, "sha256:sha256:") {
		t.Fatalf("release digest must carry exactly one prefix:\n%s", rendered)
	}
	if !strings.Contains(rendered, "release digest: sha256:11e811b1112ea382112691946203155ec7f08a813a26c0902f57d5076942c382") {
		t.Fatalf("release digest line missing:\n%s", rendered)
	}
}
