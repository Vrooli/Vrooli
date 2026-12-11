package research

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
)

func TestReviewedClaimPreservesSourceScopeAndDatedEvidence(t *testing.T) {
	service, clock, snapshot, input := claimFixture(t)
	ctx := t.Context()

	mismatched := input
	mismatched.CatalogReferenceURL = "https://example.org/different-paper"
	if _, err := service.RecordReviewedClaim(ctx, mismatched); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("unrelated catalog reference accepted: %v", err)
	}
	incomplete := input
	incomplete.PriorWork = input.PriorWork[:2]
	if _, err := service.RecordReviewedClaim(ctx, incomplete); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing primary-source review accepted: %v", err)
	}

	claim, err := service.RecordReviewedClaim(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	retry, err := service.RecordReviewedClaim(ctx, input)
	if err != nil || !reflect.DeepEqual(claim, retry) {
		t.Fatalf("same input did not return the original claim: %#v, %v", retry, err)
	}
	offline, replays, cursor, err := service.GetReviewedClaim(ctx, claim.ID, "")
	if err != nil || !reflect.DeepEqual(offline, claim) || len(replays) != 0 || cursor != "" {
		t.Fatalf("unexpected offline read: %#v, %#v, %q, %v", offline, replays, cursor, err)
	}

	input.Subproblem = "Problem 3.17"
	input.PriorWork = slices.Clone(input.PriorWork)
	input.PriorWork[1].Outcome = PriorDirectMatch
	input.PriorWork[1].Notes = "An exact published solution matches this different subproblem."
	other, err := service.RecordReviewedClaim(ctx, input)
	if err != nil || other.ID == claim.ID {
		t.Fatalf("different subproblem did not get a separate claim: %#v, %v", other, err)
	}
	claims, cursor, err := service.ListReviewedClaims(ctx, snapshot.ID, "")
	if err != nil || len(claims) != 2 || cursor != "" {
		t.Fatalf("expected both subproblems under the pinned snapshot: %#v, %q, %v", claims, cursor, err)
	}
	for _, saved := range claims {
		switch saved.ID {
		case claim.ID:
			if saved.Input.PriorWork[1].Outcome != PriorIncomplete {
				t.Fatalf("other subproblem's direct match changed the selected claim: %#v", saved)
			}
		case other.ID:
			if saved.Input.PriorWork[1].Outcome != PriorDirectMatch {
				t.Fatalf("direct prior-work match was lost: %#v", saved)
			}
		default:
			t.Fatalf("unexpected claim listed: %#v", saved)
		}
	}
	unchanged, err := service.GetCatalogSnapshot(ctx, snapshot.ID)
	if err != nil || !reflect.DeepEqual(snapshot, unchanged) {
		t.Fatalf("review changed the original publisher snapshot: %#v, %v", unchanged, err)
	}
}

func TestReviewedClaimRejectsUnpinnedOrOwnDirectMatch(t *testing.T) {
	service, _, _, input := claimFixture(t)
	ctx := t.Context()
	legacy, err := service.RecordReviewedClaim(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.PriorWork[1].Source = "palomar"
	input.PriorWork[1].SearchPacketSHA256 = digest("packet")
	input.PriorWork[1].CandidateID = digest("source+url")
	input.PriorWork[1].Attribution = "own_submission"
	input.PriorWork[1].Outcome = PriorDirectMatch
	if _, err := service.RecordReviewedClaim(ctx, input); !errors.Is(err, ErrInvalid) {
		t.Fatalf("own submission recorded as direct prior work: %v", err)
	}
	input.PriorWork[1].Attribution = "external"
	if _, err := service.RecordReviewedClaim(ctx, input); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unhashed external direct match recorded: %v", err)
	}
	input.PriorWork[1].EvidenceSHA256 = digest("exact public result bytes")
	saved, err := service.RecordReviewedClaim(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == legacy.ID || !reflect.DeepEqual(saved.Input.PriorWork, input.PriorWork) {
		t.Fatalf("provenance was omitted from the immutable claim: %#v", saved)
	}
	original, _, _, err := service.GetReviewedClaim(ctx, legacy.ID, "")
	if err != nil || !reflect.DeepEqual(original, legacy) {
		t.Fatalf("legacy record no longer reads unchanged: %#v, %v", original, err)
	}
}

func TestResearchReplayEvidenceRetainsCoverageAndPaginates(t *testing.T) {
	service, clock, snapshot, input := claimFixture(t)
	ctx := t.Context()
	claim, err := service.RecordReviewedClaim(ctx, input)
	if err != nil {
		t.Fatal(err)
	}

	replay := ResearchReplayInput{
		ClaimID: claim.ID, Kind: ReplaySimulation, Outcome: ReplayPassed,
		Reporter: "local replay", Checker: "simulator", CheckerVersion: "1.2.3",
		CheckerSHA256: digest("checker"), CheckedScope: "one run under the pinned seed",
		CoverageLimits: "finite-size reproduction only", ReplayCommand: "./replay",
		CheckedAt: clock.Now(), Artifacts: []ReplayArtifact{
			{Role: ReplayInputArtifact, Locator: "input.json", SHA256: digest("input")},
			{Role: ReplayReportArtifact, Locator: "replay.log", SHA256: digest("report")},
		},
	}
	missingReport := replay
	missingReport.Artifacts = replay.Artifacts[:1]
	if _, err := service.RecordResearchReplay(ctx, missingReport); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing report accepted: %v", err)
	}
	missingClaim := replay
	missingClaim.ClaimID = "unknown"
	if _, err := service.RecordResearchReplay(ctx, missingClaim); !errors.Is(err, ErrNotFound) {
		t.Fatalf("orphan replay accepted: %v", err)
	}
	first, err := service.RecordResearchReplay(ctx, replay)
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	retry, err := service.RecordResearchReplay(ctx, replay)
	if err != nil || !reflect.DeepEqual(first, retry) {
		t.Fatalf("same input did not return the original replay: %#v, %v", retry, err)
	}

	for i := range claimPageSize {
		input.Subproblem = fmt.Sprintf("additional question %d", i)
		if _, err := service.RecordReviewedClaim(ctx, input); err != nil {
			t.Fatal(err)
		}
		replay.Outcome = ReplayInconclusive
		replay.CheckedScope = input.Subproblem
		if _, err := service.RecordResearchReplay(ctx, replay); err != nil {
			t.Fatal(err)
		}
	}

	claims, claimCursor, err := service.ListReviewedClaims(ctx, snapshot.ID, "")
	if err != nil || len(claims) != claimPageSize || claimCursor != claims[len(claims)-1].ID {
		t.Fatalf("invalid first claim page: %d, %q, %v", len(claims), claimCursor, err)
	}
	lastClaimPage, claimCursor, err := service.ListReviewedClaims(ctx, snapshot.ID, claimCursor)
	if err != nil || len(lastClaimPage) != 1 || claimCursor != "" {
		t.Fatalf("invalid final claim page: %d, %q, %v", len(lastClaimPage), claimCursor, err)
	}

	savedClaim, replays, replayCursor, err := service.GetReviewedClaim(ctx, claim.ID, "")
	if err != nil || !reflect.DeepEqual(savedClaim, claim) || len(replays) != claimPageSize || replayCursor != replays[len(replays)-1].ID {
		t.Fatalf("invalid first replay page: %d, %q, %v", len(replays), replayCursor, err)
	}
	_, lastReplayPage, replayCursor, err := service.GetReviewedClaim(ctx, claim.ID, replayCursor)
	if err != nil || len(lastReplayPage) != 1 || replayCursor != "" {
		t.Fatalf("invalid final replay page: %d, %q, %v", len(lastReplayPage), replayCursor, err)
	}
	for _, item := range append(replays, lastReplayPage...) {
		if item.ID == first.ID {
			if !reflect.DeepEqual(item, first) {
				t.Fatalf("replay changed: %#v", item)
			}
			return
		}
	}
	t.Fatal("original replay not returned")
}

func claimFixture(t *testing.T) (*Service, *schedule.Fake, CatalogSnapshot, ReviewedClaimInput) {
	t.Helper()
	now := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	clock := schedule.NewFake(now)
	service := newTestResearchService(t, nil, clock)
	snapshot, input := seedReviewedClaimFixture(t, service, now)
	return service, clock, snapshot, input
}

func seedReviewedClaimFixture(t *testing.T, service *Service, now time.Time) (CatalogSnapshot, ReviewedClaimInput) {
	t.Helper()
	const source = "https://example.org/paper/v1"
	snapshot, err := newCatalogSnapshot(CatalogSource{
		Catalog: catalogUnsolvedScience, ExternalID: "ARXP-30076", Statement: "A broad catalog abstract.",
		PageURL: "https://example.org/catalog/ARXP-30076", References: []CatalogReference{{URL: source}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.repo.InsertCatalogSnapshot(t.Context(), snapshot); err != nil {
		t.Fatal(err)
	}
	input := ReviewedClaimInput{
		CatalogSnapshotID: snapshot.ID, CatalogReferenceURL: source,
		SourceLocator: source + "#problem-3.12", SourceVersion: "v1", SourceDocumentSHA256: digest("paper"),
		Subproblem: "Problem 3.12", Statement: "Decide the strengthened inequality.",
		Scope: "Unit-parameter counterexample.", OutOfScope: "Other source problems.", Reviewer: "reviewer",
		PriorWork: []PriorWorkObservation{
			{Kind: PriorActiveWork, Outcome: PriorNoMatch, ReferenceURL: "https://example.org/active", CheckedAt: now, Notes: "No same subproblem in the queried tracker."},
			{Kind: PriorPublishedResults, Outcome: PriorIncomplete, ReferenceURL: "https://example.org/search", CheckedAt: now, Notes: "One index responded, one timed out."},
			{Kind: PriorPrimaryReference, Outcome: PriorRelated, ReferenceURL: source, CheckedAt: now, Notes: "The preceding theorem gives a weaker bound."},
		},
	}
	return snapshot, input
}
