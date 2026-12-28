package releases

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deployment-manager/cli/cmdutil"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type typedOperationService struct {
	releasesconnect.UnimplementedReleasesServiceHandler
	verifyDeep     *bool
	recoverRequest *releasesv1.RecoverReleaseRequest
}

func typedReleaseView() *releasesv1.ReleaseView {
	return &releasesv1.ReleaseView{ReleaseId: "r1", ProfileId: "p1", GitCommitHash: "abc", ReleaseVersion: "1.0.0", Channel: "stable", Status: "published"}
}

func (typedOperationService) List(context.Context, *connect.Request[releasesv1.ListReleasesRequest]) (*connect.Response[releasesv1.ListReleasesResponse], error) {
	return connect.NewResponse(&releasesv1.ListReleasesResponse{Releases: []*releasesv1.ReleaseView{typedReleaseView()}}), nil
}

func (typedOperationService) Get(context.Context, *connect.Request[releasesv1.GetReleaseRequest]) (*connect.Response[releasesv1.GetReleaseResponse], error) {
	return connect.NewResponse(&releasesv1.GetReleaseResponse{Release: typedReleaseView()}), nil
}

func (typedOperationService) Dossier(context.Context, *connect.Request[releasesv1.GetReleaseDossierRequest]) (*connect.Response[releasesv1.GetReleaseDossierResponse], error) {
	return connect.NewResponse(&releasesv1.GetReleaseDossierResponse{Dossier: &releasesv1.ReleaseDossier{
		SchemaVersion: 1,
		Release:       typedReleaseView(),
		Health:        &releasesv1.ReleaseHealth{ReleaseId: "r1", Status: "healthy"},
	}}), nil
}

func (typedOperationService) Start(context.Context, *connect.Request[releasesv1.StartReleaseRequest]) (*connect.Response[releasesv1.StartReleaseResponse], error) {
	return connect.NewResponse(&releasesv1.StartReleaseResponse{OperationId: "release-op-typed-start", ReleaseId: "r1", Status: "queued"}), nil
}

func (s typedOperationService) Reverify(_ context.Context, request *connect.Request[releasesv1.ReverifyReleaseRequest]) (*connect.Response[releasesv1.ReverifyReleaseResponse], error) {
	if s.verifyDeep != nil {
		*s.verifyDeep = request.Msg.GetDeep()
	}
	return connect.NewResponse(&releasesv1.ReverifyReleaseResponse{Release: typedReleaseView()}), nil
}

func (typedOperationService) Reconcile(context.Context, *connect.Request[releasesv1.ReconcileReleaseRequest]) (*connect.Response[releasesv1.ReconcileReleaseResponse], error) {
	return connect.NewResponse(&releasesv1.ReconcileReleaseResponse{Release: typedReleaseView()}), nil
}

func (s typedOperationService) Recover(_ context.Context, request *connect.Request[releasesv1.RecoverReleaseRequest]) (*connect.Response[releasesv1.RecoverReleaseResponse], error) {
	if s.recoverRequest != nil {
		*s.recoverRequest = *request.Msg
	}
	receipt := &releasesv1.RecoveryReceipt{
		ReleaseId: "r1", CandidateId: "candidate-1", DestinationRevisionId: "destination-1", DeploymentId: "deployment-1",
		Action: request.Msg.Action, Outcome: "preview", Health: "unknown", DryRun: request.Msg.DryRun, PreviewRef: "preview-1",
	}
	if !receipt.DryRun {
		receipt.Outcome, receipt.Health = "rolled_back", "healthy"
		receipt.ExternalReceipt, receipt.ObservedAt = "owner-receipt-1", timestamppb.New(time.Unix(1, 0).UTC())
	}
	return connect.NewResponse(&releasesv1.RecoverReleaseResponse{ReleaseId: "r1", DryRun: receipt.DryRun, Receipt: receipt}), nil
}

func (typedOperationService) RegisterCandidate(context.Context, *connect.Request[releasesv1.RegisterCandidateRequest]) (*connect.Response[releasesv1.RegisterCandidateResponse], error) {
	return connect.NewResponse(&releasesv1.RegisterCandidateResponse{Candidate: &releasesv1.CandidateRecord{CandidateId: "candidate-1", ArtifactManifestDigest: "sha256:manifest"}}), nil
}

func (typedOperationService) RegisterDestinationRevision(context.Context, *connect.Request[releasesv1.RegisterDestinationRevisionRequest]) (*connect.Response[releasesv1.RegisterDestinationRevisionResponse], error) {
	return connect.NewResponse(&releasesv1.RegisterDestinationRevisionResponse{Destination: &releasesv1.DestinationRevisionRecord{DestinationRevisionId: "destination-1"}}), nil
}

func (typedOperationService) GetOperation(context.Context, *connect.Request[releasesv1.GetReleaseOperationRequest]) (*connect.Response[releasesv1.GetReleaseOperationResponse], error) {
	return connect.NewResponse(&releasesv1.GetReleaseOperationResponse{Operation: &releasesv1.ReleaseOperation{
		OperationId: "release-op-typed",
		ReleaseId:   "r1",
		Status:      releasesv1.ReleaseOperationStatus_RELEASE_OPERATION_STATUS_AMBIGUOUS,
		ActiveStage: "reconcile",
		Error:       "owner uncertain",
		CreatedAt:   timestamppb.New(time.Unix(1, 0).UTC()),
		UpdatedAt:   timestamppb.New(time.Unix(2, 0).UTC()),
	}}), nil
}

func TestRegisterCommandsRequireFile(t *testing.T) {

	if err := runRelease(t, nil, []string{"register-candidate"}); err == nil || !strings.Contains(err.Error(), "missing required flag --file") {
		t.Fatalf("expected --file required error, got %v", err)
	}
	if err := runRelease(t, nil, []string{"register-destination"}); err == nil || !strings.Contains(err.Error(), "missing required flag --file") {
		t.Fatalf("expected --file required error, got %v", err)
	}
}

func TestRegisterCandidateUsesTypedService(t *testing.T) {
	_, handler := releasesconnect.NewReleasesServiceHandler(typedOperationService{})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := releasesconnect.NewReleasesServiceClient(srv.Client(), srv.URL)

	path := filepath.Join(t.TempDir(), "candidate.json")
	document := `{"source_revision":"abc","profile_revision":"p1","dependency_lock_digest":"sha256:lock","policy_digest":"sha256:policy","artifacts":[{"target":{"id":"linux-x64","platform":"linux","os":"linux","architecture":"amd64","format":"appimage"},"immutable_ref":"s3://bucket/artifact","digest":"sha256:artifact","size_bytes":1,"signature_digest":"sig","signer_ref":"vrooli"}]}`
	if err := os.WriteFile(path, []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdutil.SetGlobalFormat("text")
	defer cmdutil.SetGlobalFormat("json")
	out := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"register-candidate", "--file", path}); err != nil {
			t.Fatalf("register-candidate: %v", err)
		}
	})
	for _, expected := range []string{"candidate-1", "sha256:manifest"} {
		if !strings.Contains(out, expected) {
			t.Fatalf("expected %q in register-candidate output, got: %s", expected, out)
		}
	}
}

func TestRegisterDestinationUsesTypedService(t *testing.T) {
	_, handler := releasesconnect.NewReleasesServiceHandler(typedOperationService{})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := releasesconnect.NewReleasesServiceClient(srv.Client(), srv.URL)

	path := filepath.Join(t.TempDir(), "destination.json")
	document := `{"kind":"lpbs-channel","destination_id":"prod","configuration_digest":"sha256:config","channel":"stable","destination_revision_id":"destination-stable-1"}`
	if err := os.WriteFile(path, []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdutil.SetGlobalFormat("text")
	defer cmdutil.SetGlobalFormat("json")
	out := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"register-destination", "--file", path}); err != nil {
			t.Fatalf("register-destination: %v", err)
		}
	})
	if !strings.Contains(out, "destination-1") {
		t.Fatalf("expected destination id in output, got: %s", out)
	}
}

func testAPIClient(base string) *cliutil.APIClient {
	return cliutil.NewAPIClient(
		cliutil.NewHTTPClient(cliutil.HTTPClientOptions{BaseOptions: cliutil.APIBaseOptions{DefaultBase: base}}),
		func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: base} },
		func() string { return "" },
	)
}

func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	fn()
	_ = w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("read: %v", err)
	}
	_ = r.Close()
	return buf.String()
}

func TestListRequiresProfileID(t *testing.T) {
	if err := runRelease(t, nil, []string{"list"}); err == nil ||
		!strings.Contains(err.Error(), "profile_id") {
		t.Fatalf("expected profile ID required error, got %v", err)
	}
}

func TestHealthRendersReceiptBackedStanding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/releases/r1/health" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"status":"attention","publication_verified":false,"client_updates_healthy":false,"recovery_standing":"" ,"alerts":[{"code":"missing_publication_receipt","severity":"high","message":"receipt missing","next_action":"reconcile"}]}`)
	}))
	defer srv.Close()
	out := captureOutput(t, func() {
		if err := runGroup(t, testAPIClient(srv.URL), nil, []string{"health", "r1"}); err != nil {
			t.Fatalf("health: %v", err)
		}
	})
	if !strings.Contains(out, "attention") || !strings.Contains(out, "missing_publication_receipt") || !strings.Contains(out, "reconcile") {
		t.Fatalf("health output=%q", out)
	}
}

func TestStartRequiresFlags(t *testing.T) {

	if err := runRelease(t, nil, strings.Fields("start --commit abc --version 1 --artifact-digest sha256:file --candidate-id id --destination-revision-id dest --readiness-review-key key --authorization-epoch 1")); err == nil ||
		!strings.Contains(err.Error(), "profile_id") {
		t.Fatalf("expected profile ID required error, got %v", err)
	}
	if err := runRelease(t, nil, []string{"start", "p1"}); err == nil ||
		!strings.Contains(err.Error(), "missing required flag --commit") {
		t.Fatalf("expected commit required error, got %v", err)
	}
	if err := runRelease(t, nil, []string{"start", "p1", "--commit", "abc"}); err == nil ||
		!strings.Contains(err.Error(), "missing required flag --version") {
		t.Fatalf("expected version required error, got %v", err)
	}
	base := []string{"start", "p1", "--commit", "abc", "--version", "1.0.0"}
	for _, tc := range []struct {
		name string
		flag string
		want string
	}{
		{name: "artifact", flag: "--artifact-digest", want: "missing required flag --artifact-digest"},
		{name: "candidate", flag: "--candidate-id", want: "missing required flag --candidate-id"},
		{name: "destination", flag: "--destination-revision-id", want: "missing required flag --destination-revision-id"},
		{name: "review", flag: "--readiness-review-key", want: "missing required flag --readiness-review-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string(nil), base...)
			for _, required := range []string{"--artifact-digest sha256:artifact", "--candidate-id candidate-1", "--destination-revision-id destination-1", "--readiness-review-key review-1", "--authorization-epoch 1"} {
				if strings.HasPrefix(required, tc.flag+" ") {
					continue
				}
				args = append(args, strings.Fields(required)...)
			}
			if err := runRelease(t, nil, args); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %s, got %v", tc.want, err)
			}
		})
	}
	if err := runRelease(t, nil, append(base, "--artifact-digest", "sha256:artifact", "--candidate-id", "candidate-1", "--destination-revision-id", "destination-1", "--readiness-review-key", "review-1")); err == nil || !strings.Contains(err.Error(), "--authorization-epoch") {
		t.Fatalf("expected authorization epoch required error, got %v", err)
	}
}

func TestOperationUsesTypedConnectServiceWhenConfigured(t *testing.T) {
	_, handler := releasesconnect.NewReleasesServiceHandler(typedOperationService{})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := releasesconnect.NewReleasesServiceClient(srv.Client(), srv.URL)

	cmdutil.SetGlobalFormat("text")
	defer cmdutil.SetGlobalFormat("json")
	out := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"operation", "release-op-typed"}); err != nil {
			t.Fatalf("typed operation: %v", err)
		}
	})
	for _, expected := range []string{"Release operation release-op-typed status: ambiguous", "active phase: reconcile", "action: reconcile", "error: owner uncertain"} {
		if !strings.Contains(out, expected) {
			t.Fatalf("expected %q in typed operation output, got: %s", expected, out)
		}
	}
}

func TestStartUsesTypedConnectServiceWhenConfigured(t *testing.T) {
	_, handler := releasesconnect.NewReleasesServiceHandler(typedOperationService{})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := releasesconnect.NewReleasesServiceClient(srv.Client(), srv.URL)

	cmdutil.SetGlobalFormat("text")
	defer cmdutil.SetGlobalFormat("json")
	out := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"start", "p1", "--commit", "abc", "--version", "1.0.0", "--artifact-digest", "sha256:artifact", "--candidate-id", "candidate-1", "--destination-revision-id", "destination-1", "--readiness-review-key", "review-1", "--authorization-epoch", "1"}); err != nil {
			t.Fatalf("typed start: %v", err)
		}
	})
	for _, expected := range []string{"Release operation release-op-typed-start status: queued", "deployment-manager releases operation release-op-typed-start"} {
		if !strings.Contains(out, expected) {
			t.Fatalf("expected %q in typed start output, got: %s", expected, out)
		}
	}
}

func TestReadCommandsUseTypedConnectServiceWhenConfigured(t *testing.T) {
	_, handler := releasesconnect.NewReleasesServiceHandler(typedOperationService{})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := releasesconnect.NewReleasesServiceClient(srv.Client(), srv.URL)

	cmdutil.SetGlobalFormat("text")
	defer cmdutil.SetGlobalFormat("json")
	for _, tc := range []struct {
		args     []string
		expected []string
	}{
		{[]string{"list", "p1"}, []string{"r1", "published"}},
		{[]string{"get", "r1"}, []string{"Release: r1", "Status: published"}},
		{[]string{"dossier", "r1"}, []string{"Dossier: r1", "Health: healthy"}},
	} {
		out := captureOutput(t, func() {
			if err := runRelease(t, client, tc.args); err != nil {
				t.Fatalf("typed %s: %v", tc.args[0], err)
			}
		})
		for _, expected := range tc.expected {
			if !strings.Contains(out, expected) {
				t.Fatalf("typed %s expected %q in output, got: %s", tc.args[0], expected, out)
			}
		}
	}
}

func TestVerifyUsesTypedConnectServiceWhenConfigured(t *testing.T) {
	var deep bool
	_, handler := releasesconnect.NewReleasesServiceHandler(typedOperationService{verifyDeep: &deep})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := releasesconnect.NewReleasesServiceClient(srv.Client(), srv.URL)

	cmdutil.SetGlobalFormat("text")
	defer cmdutil.SetGlobalFormat("json")
	out := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"verify", "r1", "--deep"}); err != nil {
			t.Fatalf("typed verify: %v", err)
		}
	})
	if !deep {
		t.Fatal("typed verify did not preserve --deep")
	}
	for _, expected := range []string{"Release: r1", "Status: published", "Channel: stable"} {
		if !strings.Contains(out, expected) {
			t.Fatalf("expected %q in typed verify output, got: %s", expected, out)
		}
	}
}

func TestRecoveryAndReconcileUseTypedConnectServiceWhenConfigured(t *testing.T) {
	var recoverRequest releasesv1.RecoverReleaseRequest
	_, handler := releasesconnect.NewReleasesServiceHandler(typedOperationService{recoverRequest: &recoverRequest})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := releasesconnect.NewReleasesServiceClient(srv.Client(), srv.URL)

	cmdutil.SetGlobalFormat("text")
	defer cmdutil.SetGlobalFormat("json")
	recoverOut := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"recover", "r1", "--review-key", "review-1", "--candidate-id", "candidate-1", "--destination-revision-id", "destination-1", "--action", "rollback", "--dry-run"}); err != nil {
			t.Fatalf("typed recover: %v", err)
		}
	})
	for _, expected := range []string{"Action: rollback", "Outcome: preview", "Preview reference: preview-1"} {
		if !strings.Contains(recoverOut, expected) {
			t.Fatalf("typed recover expected %q in output, got: %s", expected, recoverOut)
		}
	}
	jsonOut := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"recover", "r1", "--review-key", "review-1", "--candidate-id", "candidate-1", "--destination-revision-id", "destination-1", "--action", "rollback", "--confirmation", "rollback r1", "--preview-ref", "preview-1", "--json"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(jsonOut, "externalReceipt") || !strings.Contains(jsonOut, "destinationRevisionId") || !strings.Contains(jsonOut, "previewRef") {
		t.Fatal(jsonOut)
	}
	if recoverRequest.GetReleaseId() != "r1" || recoverRequest.GetReviewKey() != "review-1" || recoverRequest.GetCandidateId() != "candidate-1" || recoverRequest.GetDestinationRevisionId() != "destination-1" || recoverRequest.GetConfirmation() != "rollback r1" || recoverRequest.GetPreviewRef() != "preview-1" {
		t.Fatalf("typed recovery identity = %v", &recoverRequest)
	}
	reconcileOut := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"reconcile", "r1"}); err != nil {
			t.Fatalf("typed reconcile: %v", err)
		}
	})
	if !strings.Contains(reconcileOut, "Release: r1") || !strings.Contains(reconcileOut, "Status: published") {
		t.Fatalf("typed reconcile output = %s", reconcileOut)
	}
}

func TestRecoverRequiresExactFlags(t *testing.T) {
	if err := runRelease(t, nil, []string{"recover", "r1"}); err == nil || !strings.Contains(err.Error(), "review-key") {
		t.Fatalf("expected recovery identity error, got %v", err)
	}
}

func (typedOperationService) PrepareCloudDestination(_ context.Context, req *connect.Request[releasesv1.PrepareCloudDestinationRequest]) (*connect.Response[releasesv1.PrepareCloudDestinationResponse], error) {
	if req.Msg.ProfileId != "web-console/staging" || req.Msg.ExpectedProfileVersion != 2 || req.Msg.AcquireRegion != "nbg1" || req.Msg.Environment != "staging" {
		return nil, connect.NewError(connect.CodeInvalidArgument, nil)
	}
	return connect.NewResponse(&releasesv1.PrepareCloudDestinationResponse{Destination: &releasesv1.DestinationRevisionRecord{DestinationRevisionId: "cloud-destination-1"}}), nil
}
func TestCloudDestinationUsesTypedService(t *testing.T) {
	_, handler := releasesconnect.NewReleasesServiceHandler(typedOperationService{})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	client := releasesconnect.NewReleasesServiceClient(srv.Client(), srv.URL)
	out := captureOutput(t, func() {
		if err := runRelease(t, client, []string{"prepare-cloud-destination", "web-console/staging", "--expected-profile-version", "2", "--environment", "staging", "--acquire-region", "nbg1"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "cloud-destination-1") {
		t.Fatalf("expected saved destination, got %s", out)
	}
}
