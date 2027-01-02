package main

import (
	"context"
	"testing"

	"github.com/vrooli/cli-core/cliutil"

	"git-control-tower/internal/policygate"
	"git-control-tower/internal/proposals"
	proposalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/proposals"
)

func TestReviewProjectionRequiresVerifiedOperatorForCommitPreview(t *testing.T) {
	view := proposals.View{
		Proposal:        proposals.Proposal{Revision: 4, State: proposals.StateOpen},
		CurrentRevision: 4,
		Review: proposals.ProjectReview(proposals.EligibilityFacts{
			State: proposals.StateOpen, SubjectRevision: 4, CurrentRevision: 4,
			Captured: true, Branch: "main", CurrentBranch: "main", StatusChecked: true,
			KeepLaterChanges: true,
		}),
	}

	unauthorized := reviewProjectionProto(context.Background(), view)
	if unauthorized.GetOperatorAuthorized() || unauthorized.GetNextAction() != proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_AUTHENTICATE_OPERATOR {
		t.Fatalf("unauthorized projection = %v", unauthorized)
	}
	if len(unauthorized.GetAvailableActions()) != 1 || unauthorized.GetAvailableActions()[0] != unauthorized.GetNextAction() {
		t.Fatalf("unauthorized actions = %v", unauthorized.GetAvailableActions())
	}

	verifiedHuman := policygate.WithPrincipal(context.Background(), policygate.Principal{
		Kind: cliutil.CallerKindHuman, Subject: "operator", Verified: true,
	})
	authorized := reviewProjectionProto(verifiedHuman, view)
	if !authorized.GetOperatorAuthorized() || authorized.GetNextAction() != proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_REVIEW_COMMIT_PREVIEW {
		t.Fatalf("verified operator projection = %v", authorized)
	}
	if len(authorized.GetAvailableActions()) != 1 || authorized.GetAvailableActions()[0] != authorized.GetNextAction() {
		t.Fatalf("verified operator actions = %v", authorized.GetAvailableActions())
	}
}

func TestReviewProjectionDoesNotOfferActionsForAnUnverifiedSubject(t *testing.T) {
	ctx := policygate.WithPrincipal(context.Background(), policygate.Principal{
		Kind: cliutil.CallerKindHuman, Subject: "operator", Verified: true,
	})
	proposal := proposals.Proposal{Revision: 3, State: proposals.StateOpen}
	stale := proposals.ProjectReview(proposals.EligibilityFacts{
		State: proposals.StateOpen, SubjectRevision: 3, CurrentRevision: 4,
		PriorWorkPaths: []string{"retained.go"}, ForeignStaged: []string{"other.go"},
	})
	response := reviewProjectionProto(ctx, proposals.View{Proposal: proposal, Review: stale})
	if actions := response.GetAvailableActions(); len(actions) != 1 ||
		actions[0] != proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_RELOAD_PROPOSAL {
		t.Fatalf("stale subject should only offer reload: %v", actions)
	}

	uninspected := reviewProjectionProto(ctx, proposals.View{Proposal: proposal, CurrentRevision: 3})
	for _, action := range uninspected.GetAvailableActions() {
		if action == proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_REVIEW_COMMIT_PREVIEW {
			t.Fatalf("uninspected subject offered commit preview: %v", uninspected)
		}
	}
}
