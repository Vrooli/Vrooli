package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/internal/modules"
	store "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	"deployment-manager/internal/transport"
	"deployment-manager/readiness"
	"deployment-manager/releases"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type packageReviewFixture struct {
	ledger    *releases.SQLRepository
	reviews   *store.SQLRepository
	identity  readiness.ReviewIdentity
	intent    *releases.CandidateIntentRecord
	candidate *releases.CandidateRecord
	request   *validationv1.CreateEvidenceProductionRequest
}

func fixtureWindowsPackage() deliveryramp.CustodyPackage {
	return deliveryramp.CustodyPackage{
		ObjectID: "test-only", SourceReleaseDigest: strings.Repeat("a", 64), ArtifactDigest: "sha256:" + strings.Repeat("b", 64),
		Platform: "windows", Architecture: "x64", Format: "nsis", InstallationScopes: []string{"all-users", "current-user"}, SizeBytes: 1024,
		SignerRef: "authenticode:" + strings.Repeat("A", 40), SignatureDigest: "sha512:" + strings.Repeat("c", 128),
		PayloadDigest: "sha256:" + strings.Repeat("1", 64), InventoryDigest: "sha256:" + strings.Repeat("2", 64),
	}
}

// All records are synthetic and confined to this test's private SQLite DB.
// No key, real signing service or approval is involved.
func newPackageReview(t *testing.T, scenario string, pkg deliveryramp.CustodyPackage) packageReviewFixture {
	t.Helper()
	ctx := t.Context()
	db := testutil.OpenSQLite(t)
	if err := modules.Initialize(ctx, db); err != nil {
		t.Fatal(err)
	}
	ledger := releases.NewSQLRepository(db)
	site, err := ledger.RegisterDestinationRevision(ctx, releases.DestinationRevision{Kind: "lpbs", DestinationID: "test-site", ConfigurationDigest: "sha256:" + strings.Repeat("7", 64), Channel: "stable"})
	if err != nil {
		t.Fatal(err)
	}
	target, err := deliveryramp.DesktopRelease("win-x64", "nsis")
	if err != nil {
		t.Fatal(err)
	}
	policy := readiness.DefaultChecklist()
	policyDigest, err := readiness.PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := ledger.RegisterCandidateIntent(ctx, releases.CandidateIntent{
		Scenario: scenario, ProfileID: scenario + "/desktop", ProfileRevision: "profile-test", CandidateCommit: strings.Repeat("f", 40),
		ExpectedSignerRef: pkg.SignerRef, InstallationScopes: pkg.InstallationScopes, PolicyDigest: policyDigest,
		Targets: []releases.TargetIdentity{releases.TargetIdentity(target)}, Channel: site.Revision.Channel, PolicyVersion: int32(policy.Version),
		DestinationRevisionID: site.ID, AuthorizationEpoch: 1, SourceReleaseDigest: pkg.SourceReleaseDigest,
	})
	if err != nil {
		t.Fatal(err)
	}
	inputs := target.BuildInputs(pkg.SignerRef, pkg.InstallationScopes)
	for key, value := range map[string]string{
		"source.scenario": scenario, "source.release_digest": pkg.SourceReleaseDigest, "source.commit": intent.CandidateCommit, "source.bundle_sha256": strings.Repeat("d", 64),
		"desktop.version": "1.0.0", "desktop.monetization": "null", "desktop.license": "TEST", "desktop.notice_sha256": "sha256:" + strings.Repeat("e", 64),
		"windows.payload_sha256": pkg.PayloadDigest, "windows.inventory_sha256": pkg.InventoryDigest,
		"windows.executable_sha256": "sha256:" + strings.Repeat("3", 64), "windows.uninstaller_sha256": "sha256:" + strings.Repeat("4", 64),
		"windows.signed_binaries": "5", "windows.payload_files": "6", "windows.payload_bytes": "8192", "windows.signature_digest": pkg.SignatureDigest,
	} {
		inputs[key] = value
	}
	candidate, err := ledger.RegisterCandidate(ctx, releases.Candidate{
		SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, BuildInputs: inputs, DependencyLockDigest: "sha256:" + strings.Repeat("5", 64), PolicyDigest: intent.PolicyDigest,
		Artifacts: []releases.CandidateArtifact{{Target: intent.Targets[0], ImmutableRef: "s2d-custody:" + pkg.ObjectID, Digest: pkg.ArtifactDigest, SizeBytes: pkg.SizeBytes, SignatureDigest: pkg.SignatureDigest, SignerRef: pkg.SignerRef}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.BindCandidateIntent(ctx, intent.ID, candidate.ID); err != nil {
		t.Fatal(err)
	}
	id := readiness.ReviewIdentity{Scenario: scenario, ProfileID: intent.ProfileID, CandidateCommit: intent.CandidateCommit, ArtifactDigest: candidate.ArtifactManifestDigest, Targets: []string{target.ID}, Channel: intent.Channel, PolicyVersion: policy.Version, CandidateID: candidate.ID, DestinationRevisionID: site.ID, AuthorizationEpoch: intent.AuthorizationEpoch}
	return packageReviewFixture{ledger, store.NewSQLRepository(db, "sqlite"), id, intent, candidate, releases.CandidateQualificationRequest(candidate, intent)}
}

func (f packageReviewFixture) receipt(t *testing.T) *validationv1.ValidationReceipt {
	t.Helper()
	report, err := deliveryramp.WindowsPackageReport(deliveryramp.QualificationCoordinate(f.request.S2DCandidateArtifact))
	if err != nil {
		t.Fatal(err)
	}
	at := timestamppb.New(time.Now().UTC().Add(-time.Minute))
	scenario := f.intent.Scenario
	identity := &validationv1.SourceIdentity{Identity: "source-id", Commit: f.intent.CandidateCommit}
	return &validationv1.ValidationReceipt{
		ReceiptId: "retained", State: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, TerminalAt: at,
		ReleaseQualification: f.request.ReleaseQualification, S2DCandidateArtifact: f.request.S2DCandidateArtifact,
		AdmittedIdentity: identity, ObservedIdentity: identity,
		Children: []*validationv1.ChildOperation{{ChildId: "scenario:" + scenario + ":evidence:journey-qualification", OperationId: "run", Owner: "test-genie", State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED}},
		ProducedEvidenceSet: &scenariovalidationv1.RetainedEvidenceSet{ProducerReceiptId: "retained", RunId: "run", Producer: "journey-qualification", Target: scenario, CandidateIdentity: identity.Identity, CatalogDigest: "ac:sha256:" + strings.Repeat("6", 64),
			Artifacts: []*commonv1.EvidenceRef{{ArtifactId: "artifact-package", Kind: "generic.file", Producer: scenario, SizeBytes: int64(len(report)), Checksum: fmt.Sprintf("%x", sha256.Sum256(report)), CreatedAt: at}}},
	}
}

type packageOwnerDouble struct {
	expected   *validationv1.CreateEvidenceProductionRequest
	receipt    *validationv1.ValidationReceipt
	duringRead func()
}

func (s *packageOwnerDouble) CreateEvidenceProduction(_ context.Context, req *connect.Request[validationv1.CreateEvidenceProductionRequest]) (*connect.Response[validationv1.CreateEvidenceProductionResponse], error) {
	if !proto.Equal(req.Msg, s.expected) {
		return nil, errors.New("request diverged from the registered intent")
	}
	return connect.NewResponse(&validationv1.CreateEvidenceProductionResponse{Receipt: s.receipt}), nil
}
func (s *packageOwnerDouble) GetValidation(_ context.Context, req *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error) {
	if s.duringRead != nil {
		s.duringRead()
	}
	if req.Msg.GetReceiptId() != s.receipt.GetReceiptId() {
		return nil, errors.New("unknown receipt")
	}
	return connect.NewResponse(&validationv1.GetValidationResponse{Receipt: s.receipt}), nil
}
func (s *packageOwnerDouble) WaitValidation(_ context.Context, req *connect.Request[validationv1.WaitValidationRequest]) (*connect.Response[validationv1.WaitValidationResponse], error) {
	if req.Msg.GetReceiptId() != s.receipt.GetReceiptId() {
		return nil, errors.New("unknown receipt")
	}
	return connect.NewResponse(&validationv1.WaitValidationResponse{Receipt: s.receipt}), nil
}

func (f packageReviewFixture) observe(t *testing.T, receipt *validationv1.ValidationReceipt, status readiness.SignalStatus, at time.Time) {
	t.Helper()
	const criterion = deliveryramp.DesktopQualificationCriterion
	evidence := readiness.EvidenceItem{Producer: "test-genie", Status: status, ObservedAt: at, Reference: deliveryramp.QualificationReference(receipt.GetReceiptId(), receipt.GetProducedEvidenceSet().GetRunId())}
	if err := f.reviews.SaveObservation(t.Context(), readiness.EvidenceObservation{Identity: f.identity, CriterionID: criterion, ProducerBinding: deliveryramp.DesktopQualificationBinding, Evidence: evidence}); err != nil {
		t.Fatal(err)
	}
}

func (f packageReviewFixture) producer(owner *packageOwnerDouble) desktopQualificationProducer {
	return desktopQualificationProducer{reviews: f.reviews, candidates: f.ledger, intents: f.ledger, validateIntent: func(_ context.Context, i releases.CandidateIntent) error {
		if id, err := i.ID(); err != nil || id != f.intent.ID {
			return errors.New("different policy")
		}
		return nil
	}, reader: owner}
}

func TestDesktopReviewReopensTerminalEvidenceAndTiedFailureWins(t *testing.T) {
	f := newPackageReview(t, "field-notes", fixtureWindowsPackage())
	valid := f.receipt(t)
	owner := &packageOwnerDouble{expected: f.request, receipt: valid}
	reader := f.producer(owner)
	criterion := readiness.Item{ID: deliveryramp.DesktopQualificationCriterion}
	check := func() (readiness.EvidenceItem, error) { return reader.Collect(t.Context(), f.identity, criterion) }
	if _, err := check(); err == nil {
		t.Fatal("positive status without an observation")
	}
	at := valid.TerminalAt.AsTime()
	f.observe(t, valid, readiness.SignalPassed, at)
	if got, err := check(); err != nil || got.Status != readiness.SignalPassed {
		t.Fatalf("exact package %v %v", got, err)
	}
	for name, change := range map[string]func(*validationv1.ValidationReceipt){
		"aliased target": func(r *validationv1.ValidationReceipt) { r.S2DCandidateArtifact.Target = "windows-x64" },
		"destination":    func(r *validationv1.ValidationReceipt) { r.ReleaseQualification.DestinationRevisionId = "different" },
		"epoch":          func(r *validationv1.ValidationReceipt) { r.ReleaseQualification.AuthorizationEpoch++ },
		"payload": func(r *validationv1.ValidationReceipt) {
			r.S2DCandidateArtifact.PayloadDigest = "sha256:" + strings.Repeat("9", 64)
		},
		"inventory": func(r *validationv1.ValidationReceipt) {
			r.S2DCandidateArtifact.InventoryDigest = "sha256:" + strings.Repeat("9", 64)
		},
		"signature": func(r *validationv1.ValidationReceipt) {
			r.S2DCandidateArtifact.SignatureDigest = "sha512:" + strings.Repeat("9", 128)
		},
		"observation time": func(r *validationv1.ValidationReceipt) { r.TerminalAt = timestamppb.New(at.Add(time.Second)) },
		"renamed launch": func(r *validationv1.ValidationReceipt) {
			raw := []byte("{\"launch\":\"passed\"}\n")
			ref := r.ProducedEvidenceSet.Artifacts[0]
			ref.ArtifactId = "desktop-package.json"
			ref.SizeBytes = int64(len(raw))
			ref.Checksum = fmt.Sprintf("%x", sha256.Sum256(raw))
		},
	} {
		t.Run(name, func(t *testing.T) {
			owner.receipt = proto.Clone(valid).(*validationv1.ValidationReceipt)
			change(owner.receipt)
			if got, err := check(); err == nil || got.Status == readiness.SignalPassed {
				t.Fatal("stale or mismatched proof passed")
			}
		})
	}
	owner.receipt = valid
	original := reader.validateIntent
	reader.validateIntent = func(context.Context, releases.CandidateIntent) error { return errors.New("profile changed") }
	if _, err := check(); err == nil {
		t.Fatal("profile drift passed")
	}
	reader.validateIntent = original
	// The receiver is copied before Collect. A real validator reads current
	// policy, simulated below through a shared invalidation flag.
	changed := false
	reader.validateIntent = func(ctx context.Context, i releases.CandidateIntent) error {
		if changed {
			return errors.New("policy changed")
		}
		return original(ctx, i)
	}
	owner.duringRead = func() { changed = true }
	if _, err := check(); err == nil {
		t.Fatal("policy changed while reading")
	}
	reader.validateIntent = original
	owner.duringRead = func() { f.observe(t, valid, readiness.SignalFailed, at) }
	if _, err := check(); err == nil {
		t.Fatal("late failure during replay silently ignored")
	}
	owner.duringRead = nil
	f.observe(t, valid, readiness.SignalPassed, at)
	f.observe(t, valid, readiness.SignalPassed, at.Add(-time.Second))
	if got, err := check(); err != nil || got.Status != readiness.SignalFailed {
		t.Fatalf("replay displaced failure %v %v", got, err)
	}
}

func TestWindowsQualificationConnectUsesOneRetainedPackageForStartReadAndWait(t *testing.T) {
	f := newPackageReview(t, "field-notes", fixtureWindowsPackage())
	valid := f.receipt(t)
	for _, test := range []string{"current", "relabelled", "different publisher", "policy changed"} {
		t.Run(test, func(t *testing.T) {
			owner := &packageOwnerDouble{expected: f.request, receipt: proto.Clone(valid).(*validationv1.ValidationReceipt)}
			switch test {
			case "relabelled":
				owner.receipt.ProducedEvidenceSet.Artifacts[0].Checksum = strings.Repeat("0", 64)
			case "different publisher":
				owner.receipt.S2DCandidateArtifact.SignerRef = "authenticode:" + strings.Repeat("2", 40)
			}
			allow := func(context.Context) error { return nil }
			validator := f.producer(owner).validateIntent
			if test == "policy changed" {
				validator = func(context.Context, releases.CandidateIntent) error { return errors.New("retired profile") }
			}
			h := (&transport.Handler{}).WithReleaseIdentityRepository(f.ledger).WithCandidateQualificationClient(owner).WithReadAuthorization(allow).WithCandidateIntentAuthorization(allow).WithCandidateIntentValidator(validator)
			mux := http.NewServeMux()
			for _, route := range transport.Routes(h) {
				mux.Handle(route.Path, route.Handler)
			}
			server := httptest.NewServer(mux)
			defer server.Close()
			client := releasesconnect.NewReleasesServiceClient(server.Client(), server.URL)
			started, startErr := client.StartCandidateQualification(t.Context(), connect.NewRequest(&releasesv1.StartCandidateQualificationRequest{CandidateId: f.candidate.ID, CandidateIntentId: f.intent.ID}))
			read, readErr := client.GetCandidateQualification(t.Context(), connect.NewRequest(&releasesv1.GetCandidateQualificationRequest{ReceiptId: valid.ReceiptId}))
			wait, waitErr := client.WaitCandidateQualification(t.Context(), connect.NewRequest(&releasesv1.WaitCandidateQualificationRequest{ReceiptId: valid.ReceiptId, WaitId: "test-wait"}))
			if test != "current" {
				if startErr == nil || readErr == nil || waitErr == nil || started != nil || read != nil || wait != nil {
					t.Fatal("invalid qualification returned successful receipt")
				}
				return
			}
			if err := errors.Join(startErr, readErr, waitErr); err != nil {
				t.Fatal(err)
			}
			for _, receipt := range []*validationv1.ValidationReceipt{started.Msg.Receipt, read.Msg.Receipt, wait.Msg.Receipt} {
				if !proto.Equal(receipt, valid) {
					t.Fatal("receipt mismatch")
				}
			}
		})
	}
}
