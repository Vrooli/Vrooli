package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deployment-manager/releases"

	"github.com/vrooli/api-core/receiptsigning"
)

// Intercept only reads of an already admitted, successful owner operation.
// A second attempt must use the same saved operation identity.
type signedPublicationTransport struct {
	t                              *testing.T
	operationID                    string
	receipt, evidence, publication []byte
	publicationStatus              int
	receiptReads, publicationReads int
	loseFirstReply                 bool
}

func (tr *signedPublicationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	const prefix = "/api/v1/deployments/dep-pub/"
	if req.Method != http.MethodGet || !strings.HasPrefix(req.URL.Path, prefix) {
		tr.t.Fatalf("unexpected owner request %s %s", req.Method, req.URL)
	}
	part := strings.TrimPrefix(req.URL.Path, prefix)
	if (part == "receipt" || part == "publication") && req.URL.Query().Get("operation_id") != tr.operationID {
		tr.t.Fatalf("unscoped operation read %s", req.URL)
	}
	if (part == "receipt" || part == "evidence") && req.URL.Query().Get("release_digest") != strings.Repeat("a", 64) {
		tr.t.Fatalf("unscoped release read %s", req.URL)
	}
	return tr.reply(part)
}

func (tr *signedPublicationTransport) reply(part string) (*http.Response, error) {
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "application/json")
	switch part {
	case "receipt":
		tr.receiptReads++
		if tr.loseFirstReply && tr.receiptReads == 1 {
			return nil, errors.New("lost signed receipt")
		}
		rec.Write(tr.receipt)
	case "evidence":
		rec.Write(tr.evidence)
	case "publication":
		tr.publicationReads++
		rec.WriteHeader(tr.publicationStatus)
		rec.Write(tr.publication)
	case "health/observation":
		body := healthyObservationJSON("dep-pub", "sha256:"+strings.Repeat("b", 64), time.Now().UTC())
		rec.WriteString(strings.ReplaceAll(body, "host:203.0.113.10", "machine:dep-pub"))
	default:
		tr.t.Fatalf("unexpected owner endpoint %s", part)
	}
	return rec.Result(), nil
}

type signedPublicationClient struct {
	*HTTPCloudHealthClient
	operationID string
}

func (c *signedPublicationClient) DeployCloud(ctx context.Context, req *CloudDeploymentRequest) (*CloudDeploymentReceipt, error) {
	run := cloudDeploymentRun{client: c.HTTPCloudHealthClient, request: req, deploymentID: "dep-pub", operationID: c.operationID}
	if req.ExistingOperationID != "" && req.ExistingOperationID != run.operationID {
		return nil, errors.New("saved operation changed")
	}
	return run.verify(ctx)
}

func signedPublicationJSON(t *testing.T, value any) []byte {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func signedPublicationReply(t *testing.T, r CloudDeploymentReceipt, id string) *signedPublicationTransport {
	t.Helper()
	canonical, err := r.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	sig, err := receiptsigning.NewDevelopmentSigner().Sign(t.Context(), receiptsigning.PurposeCloudEvidenceReceipt, canonical)
	if err != nil {
		t.Fatal(err)
	}
	r.Signature = signedPublicationJSON(t, sig)
	tr := &signedPublicationTransport{
		t: t, operationID: id, receipt: signedPublicationJSON(t, map[string]any{"receipt": r}),
		evidence: signedPublicationJSON(t, map[string]any{"evidence": r.Evidence}), publicationStatus: http.StatusNotFound,
	}
	if r.Publication != nil {
		tr.publicationStatus = http.StatusOK
		tr.publication = signedPublicationJSON(t, map[string]any{"publication": r.Publication})
	}
	return tr
}

func consumeSignedPublication(t *testing.T, orch *Orchestrator, req releases.DeployRequest, journeys *targetVerificationClientFake, tr *signedPublicationTransport, want string) {
	t.Helper()
	orch.cloudClient = &signedPublicationClient{operationID: tr.operationID, HTTPCloudHealthClient: &HTTPCloudHealthClient{
		baseURL: "http://127.0.0.1:4444", httpClient: &http.Client{Transport: tr},
		receiptVerifier: receiptsigning.NewDevelopmentSigner(), receiptVerificationStrict: true,
	}}
	if tr.loseFirstReply {
		checkLostSignedReply(t, orch, req, journeys, tr)
	}
	result, err := orch.RunDeploy(t.Context(), req)
	if err != nil || result == nil || result.Status != want {
		t.Fatalf("status want %s, got %+v, err=%v", want, result, err)
	}
	if want == releases.StatusPublished && (journeys.waitCalls != 1 || tr.publicationReads != 1) {
		t.Fatalf("publication reads=%d journeys=%d", tr.publicationReads, journeys.waitCalls)
	}
	if want != releases.StatusPublished {
		assertUnverifiedOperation(t, orch, req, journeys, tr)
	}
}

func checkLostSignedReply(t *testing.T, orch *Orchestrator, req releases.DeployRequest, journeys *targetVerificationClientFake, tr *signedPublicationTransport) {
	t.Helper()
	result, err := orch.RunDeploy(t.Context(), req)
	if err != nil || result == nil || result.Status != releases.StatusAmbiguous || journeys.waitCalls != 0 || tr.publicationReads != 0 {
		t.Fatalf("lost receipt advanced release %+v, err=%v", result, err)
	}
	assertUnverifiedOperation(t, orch, req, journeys, tr)
	// ResumeCloudOperation prepares this same release under its lease
	// before dispatching RunDeploy a second time.
	if err := orch.releasesRepo.UpdateStatus(t.Context(), req.ReleaseID, releases.StatusPending); err != nil {
		t.Fatal(err)
	}
}

func assertUnverifiedOperation(t *testing.T, orch *Orchestrator, req releases.DeployRequest, journeys *targetVerificationClientFake, tr *signedPublicationTransport) {
	t.Helper()
	if journeys.waitCalls != 0 {
		t.Fatal("unverified operation advanced to journeys")
	}
	repo := orch.releasesRepo.(*releases.SQLRepository)
	step, err := repo.GetCloudStep(t.Context(), req.OperationID)
	if err != nil || step == nil || step.State != "reconciliation_required" || len(step.Receipt) != 0 || step.OwnerOperationID != tr.operationID || step.DeploymentID != "dep-pub" {
		t.Fatalf("lost operation identity %+v, err=%v", step, err)
	}
}

func TestSignedPublicationRequiresExactOwnerOperation(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*CloudDeploymentReceipt)
	}{
		{"first", func(r *CloudDeploymentReceipt) { r.Publication = nil }},
		{"update", func(r *CloudDeploymentReceipt) { r.Publication = nil }},
		{"governed", nil},
		{"missing-operation", func(r *CloudDeploymentReceipt) { r.OperationID = "" }},
		{"previous-operation", func(r *CloudDeploymentReceipt) { r.OperationID = "prior" }},
		{"previous-publication", func(r *CloudDeploymentReceipt) { r.Publication.OperationID = "prior" }},
		{"other-deployment", func(r *CloudDeploymentReceipt) { r.Publication.DeploymentID = "other" }},
		{"other-target", func(r *CloudDeploymentReceipt) { r.Publication.TargetKey = "machine:other" }},
		{"other-release", func(r *CloudDeploymentReceipt) { r.Publication.ReleaseDigest = strings.Repeat("f", 64) }},
		{"empty-publication", nil},
		{"unavailable", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, repo := publicationLedger(t)
			orch, journeys, req := cloudPublicationFixture(t, repo, tc.name, "dep-pub", tc.name == "first")
			r := orch.cloudClient.(*publicationOwner).receipt
			id := r.OperationID
			if tc.edit != nil {
				tc.edit(&r)
			}
			tr := signedPublicationReply(t, r, id)
			want := releases.StatusAmbiguous
			switch tc.name {
			case "empty-publication":
				tr.publication = []byte(`{}`)
			case "unavailable":
				tr.publicationStatus = http.StatusServiceUnavailable
			case "first", "update":
				tr.loseFirstReply = true
				want = releases.StatusPublished
			case "governed":
				want = releases.StatusPublished
			}
			consumeSignedPublication(t, orch, req, journeys, tr, want)
		})
	}
}
