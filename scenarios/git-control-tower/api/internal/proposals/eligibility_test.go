package proposals

import (
	"context"
	"errors"
	"testing"
)

func TestEligibilityProjectionUsesWriteAdmissionPredicates(t *testing.T) {
	base := EligibilityFacts{
		State: StateOpen, SubjectRevision: 3, CurrentRevision: 3, Captured: true,
		Branch: "main", CurrentBranch: "main", StatusChecked: true, KeepLaterChanges: true,
	}
	for _, test := range []struct {
		name string
		edit func(*EligibilityFacts)
		want ReviewBlockerCode
	}{
		{name: "ready", want: ""},
		{name: "stale revision", edit: func(f *EligibilityFacts) { f.SubjectRevision = 2 }, want: ReviewBlockerStaleRevision},
		{name: "closed", edit: func(f *EligibilityFacts) { f.State = StateCommitted }, want: ReviewBlockerClosed},
		{name: "branch moved", edit: func(f *EligibilityFacts) { f.CurrentBranch = "other" }, want: ReviewBlockerBranchChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			facts := base
			if test.edit != nil {
				test.edit(&facts)
			}
			projection := ProjectReview(facts)
			blockers := EvaluateEligibility(facts)
			if len(blockers) == 0 {
				if test.want != "" || len(projection.Blockers) != 0 {
					t.Fatalf("projection=%#v blockers=%#v want no blocker", projection, blockers)
				}
				return
			}
			if blockers[0].Code != test.want || projection.Blockers[0].Code != test.want {
				t.Fatalf("write=%#v read=%#v want=%q", blockers, projection.Blockers, test.want)
			}
		})
	}
	if IsVerifiedOperator(Actor{Kind: "vrooli-agent", Verified: true}) || IsVerifiedOperator(Actor{Kind: "human"}) || !IsVerifiedOperator(humanActor) {
		t.Fatal("operator projection must require a verified human actor")
	}
}

func TestReadProjectionAndApplyAgreeAfterBaseChangesBetweenReadAndWrite(t *testing.T) {
	svc := testService(t)
	git := NewMemoryGit(map[string]string{"a.go": "a1", "elsewhere.go": "e1"})
	repo := repoFor(git)
	git.Write("a.go", "a2")
	created := createProposal(t, svc, repo, "a.go")
	before, err := svc.Get(context.Background(), repo, created.ID)
	if err != nil || len(before.Review.Blockers) != 1 || before.Review.Blockers[0].Code != ReviewBlockerPriorWork {
		t.Fatalf("read projection should preserve UI-local acknowledgment as a blocker: %#v err=%v", before.Review, err)
	}

	git.CommitOutside(map[string]string{"a.go": "a3"})
	current, err := svc.Get(context.Background(), repo, created.ID)
	if err != nil || !hasReviewBlocker(current.Review.Blockers, ReviewBlockerBaseMoved) {
		t.Fatalf("stale read projection=%#v err=%v", current.Review, err)
	}
	readAfterAcknowledgment := ProjectReview(EligibilityFacts{
		State: current.State, SubjectRevision: before.Revision, CurrentRevision: current.Revision,
		Captured: Captured(current.Proposal), PriorWorkPaths: UncertainPaths(current.Proposal),
		AcknowledgePriorWork: true, Branch: current.Branch, CurrentBranch: "main",
		StatusChecked: true, KeepLaterChanges: true, BaseChanged: current.Freshness.BaseChanged,
	})
	if len(readAfterAcknowledgment.Blockers) == 0 || readAfterAcknowledgment.Blockers[0].Code != ReviewBlockerBaseMoved {
		t.Fatalf("read projection after local acknowledgment=%#v", readAfterAcknowledgment)
	}
	head := git.head
	result, err := svc.Apply(humanApplyContext(OperationApply), repo, ApplyRequest{
		ID: created.ID, Revision: before.Revision, Actor: humanActor, AcknowledgePriorWork: true,
		KeepLaterChanges: true,
	}, git.CommitIndex)
	if err != nil || result.Refusal == nil || result.Refusal.Code != string(readAfterAcknowledgment.Blockers[0].Code) {
		t.Fatalf("write refusal=%#v err=%v; read blocker=%#v", result.Refusal, err, readAfterAcknowledgment.Blockers[0])
	}
	if git.head != head || len(git.stageCalls) != 0 {
		t.Fatal("a changed-between-read-and-write refusal touched the repository")
	}
}

func TestReadProjectionAndApplyAgreeForClosedAndStaleRevisions(t *testing.T) {
	for _, mode := range []string{"closed", "stale"} {
		t.Run(mode, func(t *testing.T) {
			svc := testService(t)
			git := NewMemoryGit(map[string]string{"a.go": "a1"})
			repo := repoFor(git)
			git.Write("a.go", "a2")
			created := createProposal(t, svc, repo, "a.go")
			var want ReviewBlockerCode
			if mode == "closed" {
				if _, err := svc.Close(context.Background(), repo, created.ID, created.Revision, "done", "", humanActor); err != nil {
					t.Fatal(err)
				}
				want = ReviewBlockerClosed
			} else {
				subject := "revised"
				if _, _, err := svc.Edit(context.Background(), repo, EditRequest{ID: created.ID, ExpectedRevision: created.Revision, Subject: &subject, Actor: humanActor}); err != nil {
					t.Fatal(err)
				}
				want = ReviewBlockerStaleRevision
			}
			view, err := svc.Get(context.Background(), repo, created.ID)
			if err != nil {
				t.Fatal(err)
			}
			facts := EligibilityFacts{
				State: view.State, SubjectRevision: created.Revision, CurrentRevision: view.Revision,
				Captured: Captured(view.Proposal), PriorWorkPaths: UncertainPaths(view.Proposal),
				AcknowledgePriorWork: true, Branch: view.Branch, CurrentBranch: "main",
				StatusChecked: true, KeepLaterChanges: true,
			}
			if mode == "closed" {
				facts.SubjectRevision = view.Revision
				facts.CurrentRevision = view.Revision
			}
			projection := ProjectReview(facts)
			if len(projection.Blockers) == 0 || projection.Blockers[0].Code != want {
				t.Fatalf("read projection=%#v want=%s", projection, want)
			}
			result, err := svc.Apply(humanApplyContext(OperationApply), repo, ApplyRequest{
				ID: created.ID, Revision: created.Revision, Actor: humanActor, AcknowledgePriorWork: true,
			}, git.CommitIndex)
			wantRefusal := refusalForBlocker(ReviewBlocker{Code: want})
			if err != nil || result.Refusal == nil || result.Refusal.Code != wantRefusal.Code {
				t.Fatalf("write refusal=%#v err=%v want=%s", result.Refusal, err, wantRefusal.Code)
			}
		})
	}
}

func hasReviewBlocker(blockers []ReviewBlocker, code ReviewBlockerCode) bool {
	for _, blocker := range blockers {
		if blocker.Code == code {
			return true
		}
	}
	return false
}

func TestApplyStillRequiresOperatorAuthorityBeforeEligibility(t *testing.T) {
	svc := testService(t)
	git := NewMemoryGit(map[string]string{"a.go": "a1"})
	repo := repoFor(git)
	git.Write("a.go", "a2")
	created := createProposal(t, svc, repo, "a.go")
	_, err := svc.Apply(agentContextWithIntent(), repo, ApplyRequest{ID: created.ID, Revision: created.Revision, Actor: agentActor}, git.CommitIndex)
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("agent apply err=%v, want ErrForbidden", err)
	}
	if len(git.stageCalls) != 0 {
		t.Fatal("unauthorized apply reached the writer")
	}
}
