package research

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
)

func TestPeerReviewsKeepARXP30076ReplayWithinItsEvidenceKind(t *testing.T) {
	service, clock, _, claimInput := claimFixture(t)
	ctx := t.Context()
	claimInput.Scope = "Unit-parameter counterexample, expected-bracket classification, and winding correction."
	claim, err := service.RecordReviewedClaim(ctx, claimInput)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := service.RecordResearchReplay(ctx, ResearchReplayInput{
		ClaimID: claim.ID, Kind: ReplayFormalProof, Outcome: ReplayPassed, Reporter: "local replay",
		Checker: "generic Lean checker", CheckerVersion: "pinned profile", CheckerSHA256: digest("checker"),
		CheckedScope:   "The a=1 counterexample and finite winding algebra.",
		CoverageLimits: "The integrated entropy theorem, global classification, and sharp circular bound use analytic manuscript proofs.",
		ReplayCommand:  "./replay.sh", CheckedAt: clock.Now(), Artifacts: []ReplayArtifact{
			{Role: ReplayInputArtifact, Locator: "ExpectedBracket.lean", SHA256: digest("Lean input")},
			{Role: ReplayReportArtifact, Locator: "replay.log", SHA256: digest("replay report")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	formal := PeerReviewInput{
		PeerReviewRevision: PeerReviewRevision{ClaimID: claim.ID, TargetSHA256: digest("Problem 3.12"), DraftSHA256: digest("paper draft")},
		Author:             "author-run", Reviewer: "Lean reviewer-run", EvidenceKind: PeerReviewFormalProof,
		ReviewedScope: replay.Input.CheckedScope, CoverageLimits: replay.Input.CoverageLimits,
		Verdict: PeerReviewAccepted, ReplayID: replay.ID,
	}
	assertPeerReviewDispositions(t, service, formal.PeerReviewRevision)
	formalReview := recordPeerReviewForTest(t, service, formal)
	assertPeerReviewDispositions(t, service, formal.PeerReviewRevision,
		PeerReviewDisposition{EvidenceKind: PeerReviewFormalProof, Verdict: PeerReviewAccepted})
	wrongKind := formal
	wrongKind.EvidenceKind = PeerReviewSimulation
	if _, err := service.RecordPeerReview(ctx, wrongKind); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("a formal replay was attached as simulation evidence: %v", err)
	}
	failed := replay.Input
	failed.Outcome = ReplayFailed
	failedReplay, err := service.RecordResearchReplay(ctx, failed)
	if err != nil {
		t.Fatal(err)
	}
	unpassed := formal
	unpassed.ReplayID = failedReplay.ID
	if _, err := service.RecordPeerReview(ctx, unpassed); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("a failed replay supported an accepted review: %v", err)
	}
	otherInput := claimInput
	otherInput.Subproblem = "Problem 3.17"
	otherClaim, err := service.RecordReviewedClaim(ctx, otherInput)
	if err != nil {
		t.Fatal(err)
	}
	wrongClaim := formal
	wrongClaim.ClaimID = otherClaim.ID
	if _, err := service.RecordPeerReview(ctx, wrongClaim); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a replay for a different claim was accepted: %v", err)
	}

	manuscript := formal
	manuscript.Reviewer = "manuscript reviewer-run"
	manuscript.EvidenceKind = PeerReviewManuscript
	manuscript.ReviewedScope = "The draft's correspondence between analytic and machine-checked results."
	manuscript.Verdict = PeerReviewChangesRequired
	manuscript.Findings = []PeerReviewFinding{{
		Kind: PeerReviewCoverage, Resolution: PeerReviewFindingOpen,
		Description: "The draft labels the entire problem machine-checked. The Lean replay checked only the unit-parameter counterexample and finite algebra.",
	}}
	manuscriptReview := recordPeerReviewForTest(t, service, manuscript)
	assertPeerReviewDispositions(t, service, manuscript.PeerReviewRevision,
		PeerReviewDisposition{EvidenceKind: PeerReviewManuscript, Verdict: PeerReviewChangesRequired},
		PeerReviewDisposition{EvidenceKind: PeerReviewFormalProof, Verdict: PeerReviewAccepted})

	newDraft := manuscript
	newDraft.DraftSHA256 = digest("paper draft with corrected coverage")
	newDraft.Verdict = PeerReviewAccepted
	newDraft.Findings = nil
	assertPeerReviewDispositions(t, service, newDraft.PeerReviewRevision)
	newTarget := newDraft.PeerReviewRevision
	newTarget.TargetSHA256 = digest("different theorem")
	assertPeerReviewDispositions(t, service, newTarget)
	newDraft.SupersedesReviewID = manuscriptReview.ID
	if _, err := service.RecordPeerReview(ctx, newDraft); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("revision could supersede a distinct revision's history: %v", err)
	}
	newDraft.SupersedesReviewID = ""
	newReview := recordPeerReviewForTest(t, service, newDraft)
	assertPeerReviewDispositions(t, service, newDraft.PeerReviewRevision,
		PeerReviewDisposition{EvidenceKind: PeerReviewManuscript, Verdict: PeerReviewAccepted})
	assertPeerReviewDispositions(t, service, newTarget)
	assertPeerReviewDispositions(t, service, manuscript.PeerReviewRevision,
		PeerReviewDisposition{EvidenceKind: PeerReviewManuscript, Verdict: PeerReviewChangesRequired},
		PeerReviewDisposition{EvidenceKind: PeerReviewFormalProof, Verdict: PeerReviewAccepted})

	page, err := service.GetPeerReviews(ctx, PeerReviewRevision{ClaimID: claim.ID}, "")
	if err != nil || !reflect.DeepEqual(page.Claim, claim) || len(page.Dispositions) != 0 || len(page.Reviews) != 3 {
		t.Fatalf("unexpected review history: %#v, %v", page, err)
	}
	for _, original := range []PeerReview{formalReview, manuscriptReview, newReview} {
		if !slices.ContainsFunc(page.Reviews, func(r PeerReview) bool { return reflect.DeepEqual(r, original) }) {
			t.Fatalf("historical review lost: %#v", original)
		}
	}
}

func TestPeerReviewRetainsEquivalentWOW268PriorWorkUntilResolved(t *testing.T) {
	service, clock, _, claimInput := claimFixture(t)
	ctx := t.Context()
	claimInput.Subproblem = "WOW II 268"
	claimInput.Statement = "The floor of one plus the mean center-pair distance is at most the total domination number."
	claimInput.PriorWork[1].Outcome = PriorDirectMatch
	claimInput.PriorWork[1].Notes = "Three earlier Lean proofs match the floor, finite connected graphs, and the zero convention."
	claim, err := service.RecordReviewedClaim(ctx, claimInput)
	if err != nil {
		t.Fatal(err)
	}
	input := PeerReviewInput{
		PeerReviewRevision: PeerReviewRevision{ClaimID: claim.ID, TargetSHA256: digest("WOW 268 target"), DraftSHA256: digest("WOW 268 manuscript")},
		Author:             "Author Run", Reviewer: " author   RUN ", EvidenceKind: PeerReviewManuscript,
		ReviewedScope: "The manuscript's attribution for WOW II 268.", CoverageLimits: "Exact theorem comparison for the known candidates.",
		Verdict: PeerReviewAccepted,
	}
	if _, err := service.RecordPeerReview(ctx, input); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("self review with normalized matching identity was accepted: %v", err)
	}
	input.Reviewer = "priority reviewer"
	input.Findings = []PeerReviewFinding{{
		Kind: PeerReviewPriorWork, Resolution: PeerReviewFindingOpen,
		Description: "Clarify whether the attribution treats the earlier rational-average and integer-division Lean results as equivalent.",
	}}
	if _, err := service.RecordPeerReview(ctx, input); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("accepted review hid an open priority finding: %v", err)
	}
	input.Verdict = PeerReviewChangesRequired
	initial := recordPeerReviewForTest(t, service, input)
	clock.Advance(time.Second)
	if retry := recordPeerReviewForTest(t, service, input); !reflect.DeepEqual(retry, initial) {
		t.Fatalf("retry changed the initial record: %#v", retry)
	}
	secondOpinion := input
	secondOpinion.Reviewer = "second reviewer"
	secondOpinion.Verdict = PeerReviewAccepted
	secondOpinion.Findings = nil
	recordPeerReviewForTest(t, service, secondOpinion)
	assertPeerReviewDispositions(t, service, input.PeerReviewRevision,
		PeerReviewDisposition{EvidenceKind: PeerReviewManuscript, Verdict: PeerReviewChangesRequired})

	resolution := secondOpinion
	resolution.SupersedesReviewID = initial.ID
	if _, err := service.RecordPeerReview(ctx, resolution); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("different reviewer could close another review: %v", err)
	}
	resolution.Reviewer = input.Reviewer
	if _, err := service.RecordPeerReview(ctx, resolution); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("finding could be dropped during supersession: %v", err)
	}
	resolution.Findings = slices.Clone(input.Findings)
	resolution.Findings[0].Resolution = PeerReviewFindingResolved
	if _, err := service.RecordPeerReview(ctx, resolution); !errors.Is(err, ErrInvalid) {
		t.Fatalf("finding could be resolved without a reason: %v", err)
	}
	resolution.Findings[0].ResolutionNotes = "The pinned draft already cites Blair and the integer-division proof. Their theorem hypotheses and floor expressions agree with the local target. The contribution is a worked example."
	accepted := recordPeerReviewForTest(t, service, resolution)
	if retry := recordPeerReviewForTest(t, service, resolution); !reflect.DeepEqual(retry, accepted) {
		t.Fatalf("retry created a second successor: %#v", retry)
	}
	conflicting := resolution
	conflicting.CoverageLimits += " Changed."
	if _, err := service.RecordPeerReview(ctx, conflicting); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("supersession branched: %v", err)
	}
	page := assertPeerReviewDispositions(t, service, input.PeerReviewRevision,
		PeerReviewDisposition{EvidenceKind: PeerReviewManuscript, Verdict: PeerReviewAccepted})
	priorIndex := slices.IndexFunc(page.Reviews, func(r PeerReview) bool { return r.ID == initial.ID })
	initial.Current = false
	if priorIndex < 0 || !reflect.DeepEqual(page.Reviews[priorIndex], initial) {
		t.Fatalf("historical finding or recorded timestamp was altered: %#v", page.Reviews)
	}
}

func TestPeerReviewDispositionCoversAllExactRevisionPages(t *testing.T) {
	service, _, _, claimInput := claimFixture(t)
	ctx := t.Context()
	claim, err := service.RecordReviewedClaim(ctx, claimInput)
	if err != nil {
		t.Fatal(err)
	}
	input := PeerReviewInput{
		PeerReviewRevision: PeerReviewRevision{ClaimID: claim.ID, TargetSHA256: digest("target"), DraftSHA256: digest("draft")},
		Author:             "author", EvidenceKind: PeerReviewExactComputation, Verdict: PeerReviewAccepted,
		ReviewedScope: "Exact finite computation.", CoverageLimits: "One fixed problem instance.",
	}
	for i := range claimPageSize {
		input.Reviewer = fmt.Sprintf("reviewer-%d", i)
		recordPeerReviewForTest(t, service, input)
	}
	input.Reviewer = "inconclusive review"
	input.Verdict = PeerReviewInconclusive
	recordPeerReviewForTest(t, service, input)
	disposition := PeerReviewDisposition{EvidenceKind: PeerReviewExactComputation, Verdict: PeerReviewInconclusive}
	page := assertPeerReviewDispositions(t, service, input.PeerReviewRevision, disposition)
	if len(page.Reviews) != claimPageSize || page.NextAfterReviewID != page.Reviews[claimPageSize-1].ID {
		t.Fatalf("wrong pagination: %#v", page)
	}
	last, err := service.GetPeerReviews(ctx, input.PeerReviewRevision, page.NextAfterReviewID)
	if err != nil || len(last.Reviews) != 1 || last.NextAfterReviewID != "" || !slices.Equal(last.Dispositions, []PeerReviewDisposition{disposition}) {
		t.Fatalf("wrong final page or conflicting verdict: %#v, %v", last, err)
	}
	partialScope := input.PeerReviewRevision
	partialScope.DraftSHA256 = ""
	if _, err := service.GetPeerReviews(ctx, partialScope, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("read using partial pins was accepted: %v", err)
	}
}

func TestPeerReviewRecordsAndDispositionsSurviveSQLiteReopen(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC))
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "math-research.db"), storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	open := func() (*Service, *database.RoutedDB) {
		t.Helper()
		db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		if err := database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(Schema)); err != nil {
			t.Fatal(err)
		}
		return NewService(NewSQLiteRepository(db), nil, clock), db
	}
	service, db := open()
	_, claimInput := seedReviewedClaimFixture(t, service, clock.Now())
	claim, err := service.RecordReviewedClaim(ctx, claimInput)
	if err != nil {
		t.Fatal(err)
	}
	input := PeerReviewInput{
		PeerReviewRevision: PeerReviewRevision{ClaimID: claim.ID, TargetSHA256: digest("target"), DraftSHA256: digest("pinned draft")},
		Author:             "author", Reviewer: "reviewer", EvidenceKind: PeerReviewManuscript, Verdict: PeerReviewAccepted,
		ReviewedScope: "Exact manuscript claim.", CoverageLimits: "Only the specified statement and assumptions.",
	}
	saved := recordPeerReviewForTest(t, service, input)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	reopened, _ := open()
	page := assertPeerReviewDispositions(t, reopened, input.PeerReviewRevision,
		PeerReviewDisposition{EvidenceKind: PeerReviewManuscript, Verdict: PeerReviewAccepted})
	if len(page.Reviews) != 1 || !reflect.DeepEqual(saved, page.Reviews[0]) {
		t.Fatalf("unexpected review after SQLite reopen: %#v", page)
	}
	if retry := recordPeerReviewForTest(t, reopened, input); !reflect.DeepEqual(retry, saved) {
		t.Fatalf("retry after reopen changed the original receipt: %#v", retry)
	}
}

func recordPeerReviewForTest(t *testing.T, service *Service, input PeerReviewInput) PeerReview {
	t.Helper()
	review, err := service.RecordPeerReview(t.Context(), input)
	if err != nil || review.ID == "" || review.RecordedAt.IsZero() || !review.Current {
		t.Fatalf("record peer review: %#v, %v", review, err)
	}
	return review
}

func assertPeerReviewDispositions(t *testing.T, service *Service, revision PeerReviewRevision, want ...PeerReviewDisposition) PeerReviewPage {
	t.Helper()
	page, err := service.GetPeerReviews(t.Context(), revision, "")
	if err != nil || !slices.Equal(page.Dispositions, want) {
		t.Fatalf("revision dispositions = %#v, want %#v, err %v", page.Dispositions, want, err)
	}
	return page
}
