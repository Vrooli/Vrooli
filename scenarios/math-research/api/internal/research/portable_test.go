package research

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
)

func TestReviewedProofExportsAndReplaysWithoutOriginalDatabase(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	service := newTestResearchService(t, fixtureProofChecker(), clock)
	problem, err := service.RegisterProblem(ctx, Problem{
		ID: "true", SourceURL: wowiiPage, Statement: "True.\r\n", Target: "def MathResearchTarget.Goal : Prop := True\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := service.CheckProof(ctx, problem.ID, "by trivial\n")
	if err != nil {
		t.Fatal(err)
	}
	status, err := service.GetProofStatus(ctx, problem.ID, receipt.ID)
	if err != nil || !reflect.DeepEqual(status.Receipt, receipt) || status.Review != nil || len(status.External) != 0 {
		t.Fatalf("expected a local verdict alone: %#v, %v", status, err)
	}
	if _, _, err := service.ExportProof(ctx, problem.ID, receipt.ID, ""); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("unreviewed proof exported: %v", err)
	}
	snapshot, err := newCatalogSnapshot(CatalogSource{
		Catalog: catalogWOWII, ExternalID: "268", PageURL: wowiiPage, DataURL: wowiiConjectures, Statement: "<p>True.</p>",
	}, clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.repo.InsertCatalogSnapshot(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	reviewInput := StatementReview{
		ProblemID: problem.ID, SourceSnapshotID: snapshot.ID, StatementSHA256: problem.StatementSHA256,
		TargetSHA256: problem.TargetSHA256, Reviewer: "Fixture Reviewer", Notes: "Exact correspondence confirmed.",
	}
	wrong := reviewInput
	wrong.TargetSHA256 = strings.Repeat("0", 64)
	if _, err := service.RecordStatementReview(ctx, wrong); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("review accepted a different target: %v", err)
	}
	review, err := service.RecordStatementReview(ctx, reviewInput)
	if err != nil || review.SourceSHA256 != snapshot.SHA256 {
		t.Fatalf("review failed to bind catalog contents: %#v, %v", review, err)
	}
	clock.Advance(time.Second)
	if again, err := service.RecordStatementReview(ctx, reviewInput); err != nil || again != review {
		t.Fatalf("review retry changed the record: %#v, %v", again, err)
	}
	conflicting := reviewInput
	conflicting.Notes = "Revised review"
	if _, err := service.RecordStatementReview(ctx, conflicting); !errors.Is(err, ErrConflict) {
		t.Fatalf("immutable review was changed: %v", err)
	}
	rejected, err := service.CheckProof(ctx, problem.ID, "by sorry\n")
	if err != nil || rejected.Verdict != "rejected" {
		t.Fatalf("negative control did not create a rejected receipt: %#v, %v", rejected, err)
	}
	if _, _, err := service.ExportProof(ctx, problem.ID, rejected.ID, ""); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("rejected proof exported: %v", err)
	}

	const destination = "fixture journal"
	if _, err := service.RecordProofProvenance(ctx, problem.ID, rejected.ID, destination, proofSubmitted, "submission"); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("rejected proof acquired provenance: %v", err)
	}
	if _, err := service.RecordProofProvenance(ctx, problem.ID, receipt.ID, destination, proofAccepted, "acceptance"); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("acceptance was recorded ahead of submission: %v", err)
	}
	submitted, err := service.RecordProofProvenance(ctx, problem.ID, receipt.ID, destination, proofSubmitted, "submission")
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	if retry, err := service.RecordProofProvenance(ctx, problem.ID, receipt.ID, destination, proofSubmitted, "submission"); err != nil || retry != submitted {
		t.Fatalf("provenance retry changed the record: %#v, %v", retry, err)
	}
	if _, err := service.RecordProofProvenance(ctx, problem.ID, receipt.ID, destination, proofSubmitted, "different"); !errors.Is(err, ErrConflict) {
		t.Fatalf("existing submission evidence changed: %v", err)
	}
	if _, err := service.RecordProofProvenance(ctx, problem.ID, receipt.ID, "different destination", proofAccepted, "acceptance"); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("other destination inherited submission: %v", err)
	}
	accepted, err := service.RecordProofProvenance(ctx, problem.ID, receipt.ID, destination, proofAccepted, "acceptance")
	if err != nil {
		t.Fatal(err)
	}
	status, err = service.GetProofStatus(ctx, problem.ID, receipt.ID)
	if err != nil || !reflect.DeepEqual(status.Receipt, receipt) || status.Review == nil || *status.Review != review ||
		!reflect.DeepEqual(status.External, []ProofProvenanceEvent{submitted, accepted}) {
		t.Fatalf("proof status mixed or lost evidence: %#v, %v", status, err)
	}

	bundle, hash, err := service.ExportProof(ctx, problem.ID, receipt.ID, "Export context")
	if err != nil || hash != digest(string(bundle)) {
		t.Fatalf("export failed: SHA-256 %q, %v", hash, err)
	}
	again, againHash, err := service.ExportProof(ctx, problem.ID, receipt.ID, "Export context")
	if err != nil || againHash != hash || !bytes.Equal(again, bundle) {
		t.Fatalf("identical evidence yielded a different bundle: SHA-256 %q, %v", againHash, err)
	}
	decoded, err := decodePortableProof(bundle)
	if err != nil || decoded.statement != problem.Statement || decoded.target != problem.Target || decoded.candidate != receipt.Candidate ||
		decoded.manifest.CatalogSnapshot == nil || decoded.manifest.CatalogSnapshot.SHA256 != snapshot.SHA256 ||
		!reflect.DeepEqual(decoded.manifest.ExternalProvenance, status.External) {
		t.Fatalf("bundle did not preserve proof inputs and evidence: %#v, %v", decoded, err)
	}
	fresh := newTestResearchService(t, fixtureProofChecker(), clock)
	replayed, err := fresh.ReplayExport(ctx, bundle)
	if err != nil || !reflect.DeepEqual(replayed, receipt) {
		t.Fatalf("fresh database replay failed: %#v, %v", replayed, err)
	}
	if _, err := fresh.GetProblem(ctx, problem.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("replay imported research state: %v", err)
	}
}

func TestPortableReplayRejectsAlteredEvidence(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	service := newTestResearchService(t, fixtureProofChecker(), schedule.NewFake(now))
	problem, err := service.RegisterProblem(ctx, Problem{
		ID: "true", SourceURL: wowiiPage, Statement: "True.\n", Target: "def MathResearchTarget.Goal : Prop := True\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	review, err := service.RecordStatementReview(ctx, StatementReview{
		ProblemID: problem.ID, StatementSHA256: problem.StatementSHA256, TargetSHA256: problem.TargetSHA256,
		Reviewer: "Fixture Reviewer", Notes: "Exact correspondence confirmed.",
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := service.CheckProof(ctx, problem.ID, "by trivial\n")
	if err != nil {
		t.Fatal(err)
	}
	base := portableProof{
		statement: problem.Statement, target: problem.Target, candidate: receipt.Candidate,
		manifest: portableProofManifest{
			FormatVersion: portableProofVersion, ProblemID: problem.ID, SourceURL: problem.SourceURL,
			StatementSHA256: problem.StatementSHA256, RegisteredAt: problem.RegisteredAt, StatementReview: &review,
			Receipt: portableProofReceipt{Receipt: receipt.Receipt, ID: receipt.ID, ProblemID: receipt.ProblemID, CheckedAt: receipt.CheckedAt},
		},
	}
	for _, test := range []struct {
		name   string
		alter  func(*portableProof)
		wanted error
	}{
		{"proof bytes", func(p *portableProof) { p.candidate = "by sorry\n" }, ErrInvalid},
		{"checker pin", func(p *portableProof) { p.manifest.Receipt.CheckerSHA256 = strings.Repeat("c", 64) }, ErrPrecondition},
		{"axioms", func(p *portableProof) { p.manifest.Receipt.Axioms = nil }, ErrPrecondition},
		{"a different linked catalog", func(p *portableProof) {
			snapshot, err := newCatalogSnapshot(CatalogSource{
				Catalog: catalogLeftToSolve, ExternalID: "fixture", PageURL: leftToSolve + "p/fixture", Statement: "True.",
			}, now)
			if err != nil {
				t.Fatal(err)
			}
			p.manifest.CatalogSnapshot = &snapshot
			amended := review
			amended.SourceSnapshotID, amended.SourceSHA256 = snapshot.ID, snapshot.SHA256
			p.manifest.StatementReview = &amended
		}, ErrInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed := base
			test.alter(&changed)
			bundle, err := changed.encode()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.ReplayExport(ctx, bundle); !errors.Is(err, test.wanted) {
				t.Fatalf("replay rejected with %v, wanted %v", err, test.wanted)
			}
		})
	}
}
