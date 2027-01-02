package main

import (
	"context"
	"slices"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/shared"

	"google.golang.org/protobuf/types/known/timestamppb"

	"git-control-tower/internal/policygate"
	"git-control-tower/internal/proposals"
	"git-control-tower/internal/trailers"

	proposalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/proposals"
)

func (s *Server) proposalProto(ctx context.Context, repo proposals.Repo, view proposals.View) *proposalsv1.Proposal {
	if view.ID == "" {
		return nil
	}
	message := &proposalsv1.ProposalMessage{Subject: view.Message.Subject, Body: view.Message.Body, Rendered: view.Message.Rendered, OperatorEdited: view.Message.OperatorEdited, Trailers: s.trailerProto(ctx, repo, view.Message.Trailers)}
	proposal := &proposalsv1.Proposal{
		Id: view.ID, RepositoryId: view.RepositoryID, RepositoryName: repo.DisplayName, RepositoryPath: repo.Directory, State: stateProto(view.State), Revision: int32(view.Revision),
		CreatedBy: actorProto(view.CreatedBy), BaseHead: view.BaseHead, Branch: view.Branch,
		Work:    &proposalsv1.ProposalWork{EffortRef: view.Work.EffortRef, EffortRevision: view.Work.EffortRevision, Epoch: view.Work.Epoch, RunIds: view.Work.RunIDs, Plans: view.Work.Plans},
		Message: message, ProposalDigest: view.Digest, CommitOid: view.CommitOID, SupersededBy: view.SupersededBy, Captured: proposals.Captured(view.Proposal),
		Evidence: &proposalsv1.ProposalEvidence{AnchorId: view.Evidence.AnchorID, EpochFile: view.Evidence.EpochFile, AcceptedLineSha256: view.Evidence.AcceptedLineSHA256, GateReceipts: view.Evidence.GateReceipts, MetricBefore: view.Evidence.MetricBefore, MetricAfter: view.Evidence.MetricAfter},
		Issues:   issuesProto(view.Issues), CreatedAt: timestamppb.New(view.CreatedAt), UpdatedAt: timestamppb.New(view.UpdatedAt),
		Freshness: &proposalsv1.ProposalFreshness{
			State: freshnessProto(view.Freshness.State), DriftedPaths: view.Freshness.Drifted, BaseChangedPaths: view.Freshness.BaseChanged,
			ForeignStagedPaths: view.Freshness.ForeignStaged, CurrentHead: view.Freshness.CurrentHead, Detail: view.Freshness.Detail,
			CheckedAt: timestamppb.New(view.Freshness.CheckedAt),
		},
		Review: reviewProjectionProto(ctx, view),
	}
	if values, err := s.proposalService.AvailableRevisions(ctx, repo, view.ID); err == nil {
		for _, value := range values {
			proposal.RetainedRevisions = append(proposal.RetainedRevisions, int32(value))
		}
	}
	if view.CommittedAt != nil {
		proposal.CommittedAt = timestamppb.New(*view.CommittedAt)
	}
	for _, file := range view.Files {
		converted := &proposalsv1.ProposalFile{Path: file.Path, Kind: kindProto(file.Kind), Sha256: file.SHA256, BlobId: file.BlobID, Deleted: file.Deleted, Source: file.Source, Mode: file.Mode, BaseMode: file.BaseMode, BaseBlobId: file.BaseBlobID}
		for _, flag := range file.Flags {
			converted.Flags = append(converted.Flags, &proposalsv1.ProposalFlag{Code: flag.Code, Detail: flag.Detail})
		}
		if current, ok := view.Freshness.CurrentBlobs[file.Path]; ok {
			converted.CurrentBlobId, converted.Drifted = current, current != file.ContentID() || slices.Contains(view.Freshness.Drifted, file.Path)
		}
		proposal.Files = append(proposal.Files, converted)
	}
	for _, exclusion := range view.Excluded {
		proposal.Excluded = append(proposal.Excluded, &proposalsv1.ProposalExclusion{Path: exclusion.Path, Reason: exclusion.Reason, Detail: exclusion.Detail})
	}
	for _, event := range view.Events {
		proposal.Events = append(proposal.Events, &proposalsv1.ProposalEvent{Action: event.Action, Actor: actorProto(event.Actor), Revision: int32(event.Revision), Detail: event.Detail, Timestamp: timestamppb.New(event.Timestamp)})
	}
	for _, fold := range view.Folds {
		proposal.Folds = append(proposal.Folds, &proposalsv1.ProposalFold{Id: fold.ID, Revision: int32(fold.Revision), EffortRef: fold.EffortRef, Epoch: fold.Epoch, Subject: fold.Subject, Reason: fold.Reason, Paths: fold.Paths, Evidence: &proposalsv1.ProposalEvidence{AnchorId: fold.Evidence.AnchorID, EpochFile: fold.Evidence.EpochFile, GateReceipts: fold.Evidence.GateReceipts, MetricBefore: fold.Evidence.MetricBefore, MetricAfter: fold.Evidence.MetricAfter, AcceptedLineSha256: fold.Evidence.AcceptedLineSHA256}})
	}
	return proposal
}

func reviewProjectionProto(ctx context.Context, view proposals.View) *proposalsv1.ProposalReviewProjection {
	principal, ok := policygate.PrincipalFromContext(ctx)
	actor := proposals.Actor{}
	if ok {
		actor = proposals.Actor{Kind: principal.Kind.String(), Verified: principal.Verified}
	}
	projection := view.Review
	if projection.SubjectRevision == 0 {
		projection = proposals.ProjectReview(proposals.EligibilityFacts{
			State: view.State, SubjectRevision: view.Revision, CurrentRevision: view.CurrentRevision,
			Captured: proposals.Captured(view.Proposal), StatusChecked: true, StatusError: true,
		})
	}
	response := &proposalsv1.ProposalReviewProjection{
		SubjectRevision:    int32(projection.SubjectRevision),
		CurrentRevision:    int32(projection.CurrentRevision),
		Historical:         projection.Historical,
		OperatorAuthorized: proposals.IsVerifiedOperator(actor),
	}
	if !response.OperatorAuthorized {
		response.AuthorityReason = "Only a verified operator can approve a proposal."
	}
	for _, blocker := range projection.Blockers {
		converted := &proposalsv1.ProposalReviewBlocker{
			Code: reviewBlockerProto(blocker.Code), Detail: blocker.Detail,
			Paths: blocker.Paths, RecoveryAction: reviewActionProto(blocker.RecoveryAction),
		}
		response.Blockers = append(response.Blockers, converted)
	}
	if !response.OperatorAuthorized {
		response.NextAction = proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_AUTHENTICATE_OPERATOR
		response.AvailableActions = []proposalsv1.ProposalReviewAction{response.NextAction}
		return response
	}
	for _, blocker := range projection.Blockers {
		action := reviewActionProto(blocker.RecoveryAction)
		if action == proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_UNSPECIFIED || slices.Contains(response.AvailableActions, action) {
			continue
		}
		response.AvailableActions = append(response.AvailableActions, action)
	}
	previewCanFollowAcknowledgment := true
	for _, blocker := range projection.Blockers {
		if blocker.Code != proposals.ReviewBlockerPriorWork {
			previewCanFollowAcknowledgment = false
			break
		}
	}
	if len(response.AvailableActions) == 0 {
		response.NextAction = proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_REVIEW_COMMIT_PREVIEW
	} else {
		response.NextAction = response.AvailableActions[0]
	}
	if previewCanFollowAcknowledgment {
		response.AvailableActions = append(response.AvailableActions, proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_REVIEW_COMMIT_PREVIEW)
	}
	return response
}

func reviewActionProto(action proposals.ReviewAction) proposalsv1.ProposalReviewAction {
	switch action {
	case proposals.ReviewActionCommitPreview:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_REVIEW_COMMIT_PREVIEW
	case proposals.ReviewActionAuthenticate:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_AUTHENTICATE_OPERATOR
	case proposals.ReviewActionReload:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_RELOAD_PROPOSAL
	case proposals.ReviewActionAdoptLatest:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_ADOPT_LATEST_FILES
	case proposals.ReviewActionAcknowledge:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_ACKNOWLEDGE_PRIOR_WORK
	case proposals.ReviewActionRefresh:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_REFRESH_PROPOSAL
	case proposals.ReviewActionReviewStaged:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_REVIEW_STAGED_CHANGES
	case proposals.ReviewActionCheckStatus:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_CHECK_STATUS
	case proposals.ReviewActionReturnCurrent:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_RETURN_CURRENT_REVIEW
	default:
		return proposalsv1.ProposalReviewAction_PROPOSAL_REVIEW_ACTION_UNSPECIFIED
	}
}

func reviewBlockerProto(code proposals.ReviewBlockerCode) proposalsv1.ProposalReviewBlockerCode {
	switch code {
	case proposals.ReviewBlockerClosed:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_CLOSED
	case proposals.ReviewBlockerHistorical:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_HISTORICAL_REVISION
	case proposals.ReviewBlockerStaleRevision:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_STALE_REVISION
	case proposals.ReviewBlockerLegacy:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_CAPTURE_UNAVAILABLE
	case proposals.ReviewBlockerPriorWork:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_PRIOR_WORK_ACKNOWLEDGMENT
	case proposals.ReviewBlockerBranchMissing:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_DESTINATION_BRANCH_REQUIRED
	case proposals.ReviewBlockerBranchChanged:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_BRANCH_CHANGED
	case proposals.ReviewBlockerStatusUnknown:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_STATUS_UNKNOWN
	case proposals.ReviewBlockerContentDrift:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_CONTENT_DRIFT
	case proposals.ReviewBlockerBaseMoved:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_BASE_MOVED
	case proposals.ReviewBlockerStagedDiff:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_STAGED_VERSION_DIFFERS
	case proposals.ReviewBlockerForeignStaged:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_FOREIGN_STAGED
	default:
		return proposalsv1.ProposalReviewBlockerCode_PROPOSAL_REVIEW_BLOCKER_UNSPECIFIED
	}
}

func anchorProto(anchor proposals.Anchor) *proposalsv1.Anchor {
	converted := &proposalsv1.Anchor{Id: anchor.ID, RepositoryId: anchor.RepositoryID, EffortRef: anchor.EffortRef, Epoch: anchor.Epoch, Scopes: anchor.Scopes, Head: anchor.Head, CreatedBy: actorProto(anchor.CreatedBy), CreatedAt: timestamppb.New(anchor.CreatedAt)}
	for _, file := range anchor.Files {
		converted.Files = append(converted.Files, &proposalsv1.AnchorFile{Path: file.Path, Sha256: file.SHA256, BlobId: file.BlobID, Deleted: file.Deleted, Mode: file.Mode})
	}
	return converted
}

func actorProto(actor proposals.Actor) *proposalsv1.Actor {
	return &proposalsv1.Actor{Subject: actor.Subject, Kind: actor.Kind, Verified: actor.Verified, RunId: actor.RunID}
}

func workFromProto(work *proposalsv1.ProposalWork) proposals.Work {
	if work == nil {
		return proposals.Work{}
	}
	return proposals.Work{EffortRef: work.GetEffortRef(), EffortRevision: work.GetEffortRevision(), Epoch: work.GetEpoch(), RunIDs: work.GetRunIds(), Plans: work.GetPlans()}
}

func evidenceFromProto(evidence *proposalsv1.ProposalEvidence) proposals.Evidence {
	if evidence == nil {
		return proposals.Evidence{}
	}
	return proposals.Evidence{EpochFile: evidence.GetEpochFile(), AcceptedLineSHA256: evidence.GetAcceptedLineSha256(), GateReceipts: evidence.GetGateReceipts(), MetricBefore: evidence.GetMetricBefore(), MetricAfter: evidence.GetMetricAfter()}
}

func entriesFromProto(values []*sharedv1.ProposalTrailer) []trailers.Entry {
	entries := make([]trailers.Entry, 0, len(values))
	for _, value := range values {
		entries = append(entries, trailers.Entry{Key: value.GetKey(), Value: value.GetValue()})
	}
	return entries
}

func issuesProto(issues []trailers.Issue) []*proposalsv1.TrailerIssue {
	converted := make([]*proposalsv1.TrailerIssue, 0, len(issues))
	for _, issue := range issues {
		severity := proposalsv1.IssueSeverity_ISSUE_SEVERITY_WARNING
		if issue.Severity == trailers.SeverityError {
			severity = proposalsv1.IssueSeverity_ISSUE_SEVERITY_ERROR
		}
		converted = append(converted, &proposalsv1.TrailerIssue{Index: int32(issue.Index), Key: issue.Key, Code: issue.Code, Message: issue.Message, Severity: severity})
	}
	return converted
}

func stateProto(state proposals.State) proposalsv1.ProposalState {
	switch state {
	case proposals.StateOpen:
		return proposalsv1.ProposalState_PROPOSAL_STATE_OPEN
	case proposals.StateCommitted:
		return proposalsv1.ProposalState_PROPOSAL_STATE_COMMITTED
	case proposals.StateWithdrawn:
		return proposalsv1.ProposalState_PROPOSAL_STATE_WITHDRAWN
	case proposals.StateSuperseded:
		return proposalsv1.ProposalState_PROPOSAL_STATE_SUPERSEDED
	default:
		return proposalsv1.ProposalState_PROPOSAL_STATE_UNSPECIFIED
	}
}

func stateFromProto(state proposalsv1.ProposalState) proposals.State {
	switch state {
	case proposalsv1.ProposalState_PROPOSAL_STATE_OPEN:
		return proposals.StateOpen
	case proposalsv1.ProposalState_PROPOSAL_STATE_COMMITTED:
		return proposals.StateCommitted
	case proposalsv1.ProposalState_PROPOSAL_STATE_WITHDRAWN:
		return proposals.StateWithdrawn
	case proposalsv1.ProposalState_PROPOSAL_STATE_SUPERSEDED:
		return proposals.StateSuperseded
	default:
		return ""
	}
}

func kindProto(kind proposals.ChangeKind) proposalsv1.FileChangeKind {
	switch kind {
	case proposals.KindAdded:
		return proposalsv1.FileChangeKind_FILE_CHANGE_KIND_ADDED
	case proposals.KindModified:
		return proposalsv1.FileChangeKind_FILE_CHANGE_KIND_MODIFIED
	case proposals.KindDeleted:
		return proposalsv1.FileChangeKind_FILE_CHANGE_KIND_DELETED
	default:
		return proposalsv1.FileChangeKind_FILE_CHANGE_KIND_UNSPECIFIED
	}
}

func freshnessProto(state string) proposalsv1.FreshnessState {
	switch state {
	case proposals.FreshnessFresh:
		return proposalsv1.FreshnessState_FRESHNESS_STATE_FRESH
	case proposals.FreshnessDrifted:
		return proposalsv1.FreshnessState_FRESHNESS_STATE_DRIFTED
	case proposals.FreshnessBaseMoved:
		return proposalsv1.FreshnessState_FRESHNESS_STATE_BASE_MOVED
	case proposals.FreshnessUnknown:
		return proposalsv1.FreshnessState_FRESHNESS_STATE_UNKNOWN
	case proposals.FreshnessNotApplicable:
		return proposalsv1.FreshnessState_FRESHNESS_STATE_NOT_APPLICABLE
	default:
		return proposalsv1.FreshnessState_FRESHNESS_STATE_UNSPECIFIED
	}
}

func resolutionProto(status trailers.ResolutionStatus) sharedv1.TrailerResolution {
	switch status {
	case trailers.Resolved:
		return sharedv1.TrailerResolution_TRAILER_RESOLUTION_RESOLVED
	case trailers.Ambiguous:
		return sharedv1.TrailerResolution_TRAILER_RESOLUTION_AMBIGUOUS
	case trailers.Inaccessible:
		return sharedv1.TrailerResolution_TRAILER_RESOLUTION_INACCESSIBLE
	case trailers.Deleted:
		return sharedv1.TrailerResolution_TRAILER_RESOLUTION_DELETED
	case trailers.Legacy:
		return sharedv1.TrailerResolution_TRAILER_RESOLUTION_LEGACY
	case trailers.NotApplicable:
		return sharedv1.TrailerResolution_TRAILER_RESOLUTION_NOT_APPLICABLE
	default:
		return sharedv1.TrailerResolution_TRAILER_RESOLUTION_UNRESOLVED
	}
}

// trailerProto is shared by proposal and historical commit review.
func (s *Server) trailerProto(ctx context.Context, repo proposals.Repo, entries []trailers.Entry) []*sharedv1.ProposalTrailer {
	var resolver trailers.Resolver
	if s.proposalService != nil {
		resolver = s.proposalService.Resolver(repo)
	}
	refs := boundedTrailerReferences(ctx, entries, resolver)
	result := make([]*sharedv1.ProposalTrailer, 0, len(refs))
	index := 0
	for _, entry := range entries {
		if entry.Key == "" {
			continue
		}
		value := &sharedv1.ProposalTrailer{Key: entry.Key, Value: entry.Value, Kind: trailers.KindOf(entry.Key, entry.Value), Known: entry.Supported}
		if index < len(refs) {
			value.Resolution, value.Detail = resolutionProto(refs[index].Status), refs[index].Detail
			index++
		}
		result = append(result, value)
	}
	return result
}
