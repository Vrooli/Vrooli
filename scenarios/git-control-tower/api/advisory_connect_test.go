package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	domainadvisory "git-control-tower/internal/advisory"
	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/stagedmessages"
	testdb "github.com/vrooli/api-core/databasetest"
	advisoryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func TestAdvisoryConnectDraftValidatesAndReturnsDraft(t *testing.T) {
	subject := domainadvisory.ChangeSubject{
		RepositoryID: "repo", Kind: domainadvisory.SubjectCurrent,
		Scope:          domainadvisory.Scope{Paths: []string{"api/a.go"}, SelectionDigest: "sha256:selection"},
		SnapshotDigest: "sha256:snapshot",
	}
	digest, err := subject.Digest()
	if err != nil {
		t.Fatal(err)
	}
	server := advisoryConnectServer{}
	response, err := server.Draft(context.Background(), connect.NewRequest(&advisoryv1.DraftRequest{
		Kind:     "summary",
		Subject:  &advisoryv1.ChangeSubject{RepositoryId: "repo", Kind: string(domainadvisory.SubjectCurrent), Scope: &advisoryv1.SubjectScope{Paths: []string{"api/a.go"}, SelectionDigest: "sha256:selection"}, SnapshotDigest: "sha256:snapshot"},
		Evidence: &advisoryv1.EvidenceBundle{OperationId: "op-1", SubjectDigest: digest, Status: "partial", Claims: []*advisoryv1.Claim{{Text: "Adds recovery", EvidenceRefs: []string{"hunk:1"}}}, Unknowns: []string{"deployment timing"}, Coverage: &advisoryv1.Coverage{IncludedFiles: 1, OmittedFiles: 1, Omissions: []*advisoryv1.Omission{{Path: "asset.bin", Reason: "binary"}}}},
	}))
	if err != nil {
		t.Fatalf("Draft() error = %v", err)
	}
	got := response.Msg
	if got.Status != "partial" || got.Kind != "summary" || got.SubjectDigest != digest || got.Title != "Adds recovery" {
		t.Fatalf("unexpected draft response: %+v", got)
	}
	if len(got.EvidenceRefs) != 1 || got.EvidenceRefs[0] != "hunk:1" || len(got.Unknowns) != 1 || got.Coverage.GetOmittedFiles() != 1 || len(got.Coverage.GetOmissions()) != 1 {
		t.Fatalf("draft evidence was not preserved: %+v", got)
	}
}

func TestAdvisoryConnectGetStagedMessageMetricsUsesDurableOwner(t *testing.T) {
	store, err := reviewjobs.New(testdb.OpenSQLiteMemory(t))
	if err != nil {
		t.Fatal(err)
	}
	server := advisoryConnectServer{server: &Server{stagedMessages: stagedmessages.New(store, nil, nil, nil)}}
	response, err := server.GetStagedMessageMetrics(context.Background(), connect.NewRequest(&advisoryv1.GetStagedMessageMetricsRequest{}))
	if err != nil {
		t.Fatalf("GetStagedMessageMetrics returned error: %v", err)
	}
	if response.Msg.GetObservedAt() == "" || response.Msg.GetJobs() != 0 || response.Msg.FailureRate != nil || response.Msg.GetStuckThresholdSeconds() != int64((5*time.Minute).Seconds()) || response.Msg.GetActiveQueueAgeP50Millis() != 0 || response.Msg.ActiveQueueAgeP50Millis != nil || response.Msg.QueueToStageP95Millis != nil {
		t.Fatalf("unexpected empty durable metrics: %+v", response.Msg)
	}
}

func TestStagedMessageMetricsProtoPreservesSupportedQueuePercentiles(t *testing.T) {
	ageP50, ageP95 := int64(12), int64(38)
	stageP50, stageP95 := int64(4), int64(21)
	got := stagedMessageMetricsToProto(stagedmessages.OperationalMetrics{
		ActiveQueueAgeCount: 20, ActiveQueueAgeP50MS: &ageP50, ActiveQueueAgeP95MS: &ageP95,
		QueueToStageCount: 20, QueueToStageP50MS: &stageP50, QueueToStageP95MS: &stageP95,
	})
	if got.GetActiveQueueAgeCount() != 20 || got.GetActiveQueueAgeP50Millis() != ageP50 || got.GetActiveQueueAgeP95Millis() != ageP95 || got.ActiveQueueAgeP99Millis != nil {
		t.Fatalf("active queue age percentile projection = %+v", got)
	}
	if got.GetQueueToStageCount() != 20 || got.GetQueueToStageP50Millis() != stageP50 || got.GetQueueToStageP95Millis() != stageP95 || got.QueueToStageP99Millis != nil {
		t.Fatalf("queue-to-stage percentile projection = %+v", got)
	}
	jobP50, jobP95 := int64(7), int64(25)
	terminalP50, terminalP95 := int64(11), int64(42)
	got = stagedMessageMetricsToProto(stagedmessages.OperationalMetrics{
		TerminalDurationSamples: 20, TerminalDurationUnknown: 2, TerminalDurationCapped: true,
		TerminalDurationP50MS: &terminalP50, TerminalDurationP95MS: &terminalP95,
		QueueToAttachedJobCount: 20, QueueToAttachedJobUnknown: 2, QueueToAttachedJobCapped: true,
		QueueToAttachedJobP50MS: &jobP50, QueueToAttachedJobP95MS: &jobP95,
	})
	if got.GetTerminalDurationSampleCount() != 20 || got.GetTerminalDurationUnknownCount() != 2 || !got.GetTerminalDurationSamplesCapped() || got.GetTerminalDurationP50Millis() != terminalP50 || got.GetTerminalDurationP95Millis() != terminalP95 || got.TerminalDurationP99Millis != nil {
		t.Fatalf("terminal duration percentile projection = %+v", got)
	}
	if got.GetQueueToAttachedJobCount() != 20 || got.GetQueueToAttachedJobUnknownCount() != 2 || !got.GetQueueToAttachedJobSamplesCapped() || got.GetQueueToAttachedJobP50Millis() != jobP50 || got.GetQueueToAttachedJobP95Millis() != jobP95 || got.QueueToAttachedJobP99Millis != nil {
		t.Fatalf("queue-to-attached-job percentile projection = %+v", got)
	}
}

func TestStagedMessageMetricsProtoProjectsProviderStartCallCoverage(t *testing.T) {
	p50, p95 := int64(125), int64(450)
	got := stagedMessageMetricsToProto(stagedmessages.OperationalMetrics{
		ProviderStartCallSampleCount: 18, ProviderStartCallUnknown: 2, ProviderStartCallPending: 1,
		ProviderStartCallCapped: true, ProviderStartCallP50MS: &p50, ProviderStartCallP95MS: &p95,
	})
	if got.GetProviderStartCallSampleCount() != 18 || got.GetProviderStartCallUnknownCount() != 2 || got.GetProviderStartCallPendingCount() != 1 || !got.GetProviderStartCallSamplesCapped() {
		t.Fatalf("provider-start coverage projection = %+v", got)
	}
	if got.GetProviderStartCallP50Millis() != 125 || got.GetProviderStartCallP95Millis() != 450 || got.ProviderStartCallP99Millis != nil {
		t.Fatalf("provider-start percentile projection = %+v", got)
	}
}

func TestStagedMessageMetricsProtoProjectsUsageAndRetryCoverage(t *testing.T) {
	retryRate, ambiguousRate := 0.5, 0.25
	got := stagedMessageMetricsToProto(stagedmessages.OperationalMetrics{
		TokensUsedTotal: 120, TokenUsageKnownJobs: 3, TokenUsageUnknownJobs: 2,
		ChargeMicroUSDTotal: 450, ChargeKnownJobs: 3, ChargeUnknownJobs: 2,
		ExecutionStartKnownJobs: 4, ExecutionStartUnknownJobs: 1,
		RetryAttempts: 2, RetryEligibleJobs: 4, RetriedEligibleJobs: 2, RetryRate: &retryRate,
		RetryLineageKnownJobs: 4, RetryLineageUnknownJobs: 1,
		AmbiguousOutcomeJobs: 1, AmbiguousOutcomeRate: &ambiguousRate,
	})
	if got.GetTokensUsedTotal() != 120 || got.GetTokenUsageKnownJobs() != 3 || got.GetTokenUsageUnknownJobs() != 2 ||
		got.GetChargeMicroUsdTotal() != 450 || got.GetChargeKnownJobs() != 3 || got.GetChargeUnknownJobs() != 2 ||
		got.GetExecutionStartKnownJobs() != 4 || got.GetExecutionStartUnknownJobs() != 1 {
		t.Fatalf("receipt coverage projection = %+v", got)
	}
	if got.GetRetryAttempts() != 2 || got.GetRetryEligibleJobs() != 4 || got.GetRetriedEligibleJobs() != 2 || got.RetryRate == nil || got.GetRetryRate() != retryRate ||
		got.GetRetryLineageKnownJobs() != 4 || got.GetRetryLineageUnknownJobs() != 1 || got.GetAmbiguousOutcomeJobs() != 1 || got.AmbiguousOutcomeRate == nil || got.GetAmbiguousOutcomeRate() != ambiguousRate {
		t.Fatalf("retry/ambiguity projection = %+v", got)
	}
}

func TestAdvisoryConnectDraftRejectsMissingAndInvalidRequests(t *testing.T) {
	server := advisoryConnectServer{}
	for name, req := range map[string]*connect.Request[advisoryv1.DraftRequest]{
		"nil request":     nil,
		"nil message":     connect.NewRequest((*advisoryv1.DraftRequest)(nil)),
		"invalid subject": connect.NewRequest(&advisoryv1.DraftRequest{Kind: "summary"}),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := server.Draft(context.Background(), req)
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("Draft() error = %v, want InvalidArgument", err)
			}
		})
	}
}

func TestAdvisoryProtoConversionsPreserveNestedEvidenceAndIgnoreNilEntries(t *testing.T) {
	protoSubject := &advisoryv1.ChangeSubject{
		RepositoryId: "repo", Kind: string(domainadvisory.SubjectRange), BaseRevision: "base", HeadRevision: "head", ParentRevision: "parent", SnapshotDigest: "snapshot",
		Scope: &advisoryv1.SubjectScope{Paths: []string{"a", "b"}, SelectionDigest: "selection"},
		Host:  &advisoryv1.HostSubject{Provider: "forge", InstanceId: "instance", RepositoryId: "host-repo", ChangeNumber: "42"},
	}
	subject := advisorySubjectFromProto(protoSubject)
	if subject.RepositoryID != "repo" || subject.Kind != domainadvisory.SubjectRange || subject.BaseRevision != "base" || subject.HeadRevision != "head" || subject.ParentRevision != "parent" || subject.Scope.SelectionDigest != "selection" || len(subject.Scope.Paths) != 2 || subject.Host == nil || subject.Host.ChangeNumber != "42" {
		t.Fatalf("subject conversion lost fields: %+v", subject)
	}
	protoEvidence := &advisoryv1.EvidenceBundle{
		OperationId: "op", SubjectDigest: "digest", Status: "complete", Unknowns: []string{"unknown"}, Versions: map[string]string{"scanner": "1"},
		Claims:     []*advisoryv1.Claim{nil, {Text: "claim", EvidenceRefs: []string{"ref"}}},
		Coverage:   &advisoryv1.Coverage{IncludedFiles: 2, OmittedFiles: 1, Omissions: []*advisoryv1.Omission{nil, {Path: "x", Reason: "binary"}}},
		Validation: []*advisoryv1.ValidationRef{nil, {ExecutionId: "exec", Availability: "available", Verdict: "pass"}},
	}
	evidence := advisoryEvidenceFromProto(protoEvidence)
	if evidence.OperationID != "op" || evidence.Versions["scanner"] != "1" || len(evidence.Claims) != 1 || evidence.Claims[0].EvidenceRefs[0] != "ref" || len(evidence.Coverage.Omissions) != 1 || len(evidence.Validation) != 1 || evidence.Validation[0].ExecutionID != "exec" {
		t.Fatalf("evidence conversion lost fields or retained nil entries: %+v", evidence)
	}
	protoEvidence.Unknowns[0] = "changed"
	protoEvidence.Claims[1].EvidenceRefs[0] = "changed"
	if evidence.Unknowns[0] != "unknown" || evidence.Claims[0].EvidenceRefs[0] != "ref" {
		t.Fatal("conversion shared mutable repeated fields with protobuf input")
	}
	coverage := advisoryCoverageToProto(domainadvisory.Coverage{IncludedFiles: 3, OmittedFiles: 1, Omissions: []domainadvisory.Omission{{Path: "secret", Reason: "filtered"}}})
	if coverage.GetIncludedFiles() != 3 || len(coverage.GetOmissions()) != 1 || !strings.EqualFold(coverage.GetOmissions()[0].GetPath(), "secret") {
		t.Fatalf("coverage conversion = %+v", coverage)
	}
	if advisorySubjectFromProto(nil).RepositoryID != "" || advisoryEvidenceFromProto(nil).OperationID != "" {
		t.Fatal("nil protobuf values should convert to zero domain values")
	}
}
