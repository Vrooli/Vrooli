package main

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"

	domainadvisory "git-control-tower/internal/advisory"
	"git-control-tower/internal/stagedmessages"
	advisoryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	advisoryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory/advisory_v1connect"
)

var _ advisoryconnect.AdvisoryServiceHandler = (*advisoryConnectServer)(nil)

type advisoryConnectServer struct{ server *Server }

func (advisoryConnectServer) Draft(_ context.Context, req *connect.Request[advisoryv1.DraftRequest]) (*connect.Response[advisoryv1.DraftResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("draft request is required"))
	}

	response, err := buildAdvisoryDraft(advisoryDraftRequest{
		Kind:     req.Msg.GetKind(),
		Subject:  advisorySubjectFromProto(req.Msg.GetSubject()),
		Evidence: advisoryEvidenceFromProto(req.Msg.GetEvidence()),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	return connect.NewResponse(&advisoryv1.DraftResponse{
		Status:        response.Status,
		Kind:          response.Kind,
		SubjectDigest: response.SubjectDigest,
		Title:         response.Title,
		Body:          response.Body,
		Unknowns:      append([]string(nil), response.Unknowns...),
		Coverage:      advisoryCoverageToProto(response.Coverage),
		EvidenceRefs:  append([]string(nil), response.EvidenceRefs...),
	}), nil
}

func (s advisoryConnectServer) GetStagedMessageMetrics(ctx context.Context, _ *connect.Request[advisoryv1.GetStagedMessageMetricsRequest]) (*connect.Response[advisoryv1.StagedMessageMetrics], error) {
	if s.server.stagedMessages == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("staged-message metrics unavailable"))
	}
	metrics, err := s.server.stagedMessages.Metrics(ctx, time.Now(), 5*time.Minute)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to read staged-message metrics"))
	}
	return connect.NewResponse(stagedMessageMetricsToProto(metrics)), nil
}

func stagedMessageMetricsToProto(metrics stagedmessages.OperationalMetrics) *advisoryv1.StagedMessageMetrics {
	failuresByCode := make(map[string]int64, len(metrics.FailuresByCode))
	for code, count := range metrics.FailuresByCode {
		failuresByCode[code] = count
	}
	return &advisoryv1.StagedMessageMetrics{
		ObservedAt: metrics.ObservedAt.UTC().Format(time.RFC3339Nano),
		Jobs:       metrics.Jobs, TerminalJobs: metrics.TerminalJobs,
		AwaitingProviderJobs: metrics.AwaitingProviderJobs, FailedJobs: metrics.FailedJobs,
		FailureRate: metrics.FailureRate, FailuresByCode: failuresByCode,
		TerminalDurationCount: metrics.TerminalDurationCount, TerminalDurationMillisTotal: metrics.TerminalDurationMillis,
		TerminalDurationSampleCount: metrics.TerminalDurationSamples, TerminalDurationUnknownCount: metrics.TerminalDurationUnknown,
		TerminalDurationSamplesCapped: metrics.TerminalDurationCapped,
		TerminalDurationP50Millis:     metrics.TerminalDurationP50MS, TerminalDurationP95Millis: metrics.TerminalDurationP95MS,
		TerminalDurationP99Millis: metrics.TerminalDurationP99MS,
		ProvenZeroWorkRefusals:    metrics.ZeroWorkRefusals, DuplicateRetries: metrics.DuplicateRetries,
		TokensUsedTotal: metrics.TokensUsedTotal, TokenUsageKnownJobs: metrics.TokenUsageKnownJobs,
		TokenUsageUnknownJobs: metrics.TokenUsageUnknownJobs, ChargeMicroUsdTotal: metrics.ChargeMicroUSDTotal,
		ChargeKnownJobs: metrics.ChargeKnownJobs, ChargeUnknownJobs: metrics.ChargeUnknownJobs,
		ExecutionStartKnownJobs: metrics.ExecutionStartKnownJobs, ExecutionStartUnknownJobs: metrics.ExecutionStartUnknownJobs,
		AmbiguousOutcomeJobs: metrics.AmbiguousOutcomeJobs, JobsWithDuplicateRetries: metrics.JobsWithDuplicateRetries,
		RetryAttempts: metrics.RetryAttempts, RetryEligibleJobs: metrics.RetryEligibleJobs,
		RetriedEligibleJobs: metrics.RetriedEligibleJobs, RetryRate: metrics.RetryRate,
		RetryLineageKnownJobs: metrics.RetryLineageKnownJobs, RetryLineageUnknownJobs: metrics.RetryLineageUnknownJobs,
		AmbiguousOutcomeRate: metrics.AmbiguousOutcomeRate,
		StuckDispatch:        metrics.StuckDispatch, StuckReconciliation: metrics.StuckReconciliation,
		StuckThresholdSeconds: metrics.StuckThresholdSeconds,
		ActiveQueueAgeCount:   metrics.ActiveQueueAgeCount, ActiveQueueAgeUnknownCount: metrics.ActiveQueueAgeUnknown,
		ActiveQueueAgeP50Millis: metrics.ActiveQueueAgeP50MS, ActiveQueueAgeP95Millis: metrics.ActiveQueueAgeP95MS, ActiveQueueAgeP99Millis: metrics.ActiveQueueAgeP99MS,
		QueueToStageCount: metrics.QueueToStageCount, QueueToStageUnknownCount: metrics.QueueToStageUnknown,
		QueueToStageSamplesCapped: metrics.QueueToStageCapped,
		QueueToStageP50Millis:     metrics.QueueToStageP50MS, QueueToStageP95Millis: metrics.QueueToStageP95MS, QueueToStageP99Millis: metrics.QueueToStageP99MS,
		QueueToAttachedJobCount: metrics.QueueToAttachedJobCount, QueueToAttachedJobUnknownCount: metrics.QueueToAttachedJobUnknown,
		QueueToAttachedJobSamplesCapped: metrics.QueueToAttachedJobCapped,
		QueueToAttachedJobP50Millis:     metrics.QueueToAttachedJobP50MS, QueueToAttachedJobP95Millis: metrics.QueueToAttachedJobP95MS, QueueToAttachedJobP99Millis: metrics.QueueToAttachedJobP99MS,
		ProviderStartCallSampleCount: metrics.ProviderStartCallSampleCount, ProviderStartCallUnknownCount: metrics.ProviderStartCallUnknown,
		ProviderStartCallPendingCount: metrics.ProviderStartCallPending, ProviderStartCallSamplesCapped: metrics.ProviderStartCallCapped,
		ProviderStartCallP50Millis: metrics.ProviderStartCallP50MS, ProviderStartCallP95Millis: metrics.ProviderStartCallP95MS,
		ProviderStartCallP99Millis: metrics.ProviderStartCallP99MS,
	}
}

func advisorySubjectFromProto(subject *advisoryv1.ChangeSubject) domainadvisory.ChangeSubject {
	if subject == nil {
		return domainadvisory.ChangeSubject{}
	}
	result := domainadvisory.ChangeSubject{
		RepositoryID:   subject.GetRepositoryId(),
		Kind:           domainadvisory.SubjectKind(subject.GetKind()),
		BaseRevision:   subject.GetBaseRevision(),
		HeadRevision:   subject.GetHeadRevision(),
		ParentRevision: subject.GetParentRevision(),
		SnapshotDigest: subject.GetSnapshotDigest(),
	}
	if scope := subject.GetScope(); scope != nil {
		result.Scope = domainadvisory.Scope{
			Paths:           append([]string(nil), scope.GetPaths()...),
			SelectionDigest: scope.GetSelectionDigest(),
		}
	}
	if host := subject.GetHost(); host != nil {
		result.Host = &domainadvisory.HostSubject{
			Provider:     host.GetProvider(),
			InstanceID:   host.GetInstanceId(),
			RepositoryID: host.GetRepositoryId(),
			ChangeNumber: host.GetChangeNumber(),
		}
	}
	return result
}

func advisoryEvidenceFromProto(evidence *advisoryv1.EvidenceBundle) domainadvisory.EvidenceBundle {
	if evidence == nil {
		return domainadvisory.EvidenceBundle{}
	}
	result := domainadvisory.EvidenceBundle{
		OperationID:   evidence.GetOperationId(),
		SubjectDigest: evidence.GetSubjectDigest(),
		Status:        evidence.GetStatus(),
		Unknowns:      append([]string(nil), evidence.GetUnknowns()...),
		Versions:      evidence.GetVersions(),
	}
	for _, claim := range evidence.GetClaims() {
		if claim == nil {
			continue
		}
		result.Claims = append(result.Claims, domainadvisory.Claim{
			Text:         claim.GetText(),
			EvidenceRefs: append([]string(nil), claim.GetEvidenceRefs()...),
		})
	}
	if coverage := evidence.GetCoverage(); coverage != nil {
		result.Coverage = domainadvisory.Coverage{
			IncludedFiles: int(coverage.GetIncludedFiles()),
			OmittedFiles:  int(coverage.GetOmittedFiles()),
		}
		for _, omission := range coverage.GetOmissions() {
			if omission == nil {
				continue
			}
			result.Coverage.Omissions = append(result.Coverage.Omissions, domainadvisory.Omission{Path: omission.GetPath(), Reason: omission.GetReason()})
		}
	}
	for _, validation := range evidence.GetValidation() {
		if validation == nil {
			continue
		}
		result.Validation = append(result.Validation, domainadvisory.ValidationRef{
			ExecutionID:  validation.GetExecutionId(),
			Availability: validation.GetAvailability(),
			Verdict:      validation.GetVerdict(),
		})
	}
	return result
}

func advisoryCoverageToProto(coverage domainadvisory.Coverage) *advisoryv1.Coverage {
	result := &advisoryv1.Coverage{
		IncludedFiles: int32(coverage.IncludedFiles),
		OmittedFiles:  int32(coverage.OmittedFiles),
	}
	for _, omission := range coverage.Omissions {
		result.Omissions = append(result.Omissions, &advisoryv1.Omission{Path: omission.Path, Reason: omission.Reason})
	}
	return result
}
