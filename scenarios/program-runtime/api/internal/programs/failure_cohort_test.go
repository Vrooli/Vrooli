package programs

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
)

func newFailureCohortDB(t *testing.T) *sql.DB {
	t.Helper()
	d := newProgramsTestDB(t)
	_, err := d.ExecContext(context.Background(), `CREATE TABLE binding_invocations (
		invocation_id TEXT PRIMARY KEY, binding_id TEXT NOT NULL, target_scenario TEXT NOT NULL,
		session_id TEXT NOT NULL, program_id TEXT NOT NULL, provenance TEXT NOT NULL,
		outcome TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', latency_ms INTEGER NOT NULL DEFAULT 0,
		usage_input_tokens INTEGER NOT NULL DEFAULT 0, usage_output_tokens INTEGER NOT NULL DEFAULT 0,
		usage_cost_micros INTEGER NOT NULL DEFAULT 0, served_by_provider TEXT NOT NULL DEFAULT '',
		served_by_model TEXT NOT NULL DEFAULT '', origin TEXT NOT NULL DEFAULT 'organic',
		invocation_class TEXT NOT NULL DEFAULT 'success', occurred_at TEXT NOT NULL)`)
	require.NoError(t, err)
	return d
}

func saveCohortProgram(t *testing.T, repo Repository, id, created string, provenance programsv1.Provenance, status programsv1.ProgramStatus, shape string, callerID string, verified bool) {
	t.Helper()
	cause := programsv1.FailureCause_FAILURE_CAUSE_UNSPECIFIED
	if status == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
		cause = programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED
	}
	completed := ""
	if status == programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED || status == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
		completed = created
	}
	program := &programsv1.Program{
		Id: id, SessionId: "session", Source: "private source payload",
		Provenance: provenance, Status: status, CreatedAt: created, CompletedAt: completed,
		FailureShape: shape, FailureCause: cause, FailureDetail: "private failure payload",
		CallerRunId: callerID, CallerAgentProfile: "private-profile", CallerSkillId: "private-skill",
		CallerHarness: "private-harness", CallerIdentityVerified: verified,
	}
	require.NoError(t, repo.Save(context.Background(), program))
}

func TestMineFailureCohortUsesHalfOpenWindowVerifiedCallerAndTestExclusion(t *testing.T) {
	ctx := context.Background()
	d := newFailureCohortDB(t)
	repo := NewRepository(d)
	start := "2026-11-18T00:00:00Z"
	end := "2026-12-02T00:00:00Z"
	for _, call := range []struct {
		id, created   string
		provenance    programsv1.Provenance
		status        programsv1.ProgramStatus
		shape, caller string
		verified      bool
	}{
		{"a-success", start, programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, "", "caller-a-secret", true},
		{"a-fail-1", "2026-11-19T00:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "deadline_exceeded", "caller-a-secret", true},
		{"a-fail-2", "2026-11-20T00:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "deadline_exceeded", "caller-a-secret", true},
		{"a-fail-3", "2026-11-21T00:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "deadline_exceeded", "caller-a-secret", true},
		{"a-fail-4", "2026-11-22T00:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "deadline_exceeded", "caller-a-secret", true},
		{"b-success", "2026-11-19T01:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, "", "caller-b-secret", true},
		{"b-fail", "2026-11-20T01:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "remote_error", "caller-b-secret", true},
		{"u-success", "2026-11-19T02:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, "", "unverified-secret", false},
		{"u-fail", "2026-11-20T02:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "remote_error", "unverified-secret", false},
		{"c-fail", "2026-11-20T03:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "ambiguous_response", "caller-c-secret", true},
		{"d-fail", "2026-11-20T04:00:00Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "unknown_field", "caller-d-secret", true},
		{"op-fail", "2026-11-20T05:00:00Z", programsv1.Provenance_PROVENANCE_OPERATOR, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "runtime_interrupted", "operator-secret", true},
		{"test-success", "2026-11-20T06:00:00Z", programsv1.Provenance_PROVENANCE_TEST, programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, "", "", false},
		{"test-fail", "2026-11-20T07:00:00Z", programsv1.Provenance_PROVENANCE_TEST, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "fixture_failure", "", false},
		{"replay-fail", "2026-11-20T08:00:00Z", programsv1.Provenance_PROVENANCE_REPLAY, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "replay_failure", "", false},
		{"before-window", "2026-11-17T23:59:59.999999999Z", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "before_window", "caller-a-secret", true},
		{"at-exclusive-end", end, programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, "at_end", "caller-a-secret", true},
	} {
		saveCohortProgram(t, repo, call.id, call.created, call.provenance, call.status, call.shape, call.caller, call.verified)
	}
	for _, invocation := range []struct{ id, outcome, program string }{
		{"inv-a-success", "success", "a-fail-1"},
		{"inv-a-refused", "refused", "a-fail-1"},
	} {
		_, err := d.ExecContext(ctx, `INSERT INTO binding_invocations (invocation_id,binding_id,target_scenario,session_id,program_id,provenance,outcome,occurred_at) VALUES (?,?,?,?,?,?,?,?)`, invocation.id, "scenario/read", "demo", "session", invocation.program, "1", invocation.outcome, "2026-11-19T00:01:00Z")
		require.NoError(t, err)
	}
	result, err := repo.MineFailureCohort(ctx, FailureCohortFilter{Since: mustTime(t, start), Until: mustTime(t, end), IncludeOperator: true, Limit: 5})
	require.NoError(t, err)
	require.Equal(t, start, result.GetWindowStart())
	require.Equal(t, end, result.GetWindowEnd())
	require.EqualValues(t, 12, result.GetWindowRunCount())
	require.EqualValues(t, 12, result.GetRunDenominator())
	require.EqualValues(t, 9, result.GetFailedRunCount())
	require.EqualValues(t, 3, result.GetAmbiguousIdentityRunCount(), "unverified agent rows and operator rows stay ambiguous")
	require.EqualValues(t, 2, result.GetTestRunsExcluded())
	require.EqualValues(t, 1, result.GetTestFailuresExcluded())
	require.EqualValues(t, 1, result.GetOtherProvenanceRunsExcluded())
	require.EqualValues(t, 6, result.GetTotalFailureGroups())
	require.True(t, result.GetTruncated())
	require.Len(t, result.GetShapes(), 5)

	deadline := result.GetShapes()[0]
	require.Equal(t, "deadline_exceeded", deadline.GetShape())
	require.EqualValues(t, 4, deadline.GetCount())
	require.Equal(t, programsv1.Provenance_PROVENANCE_AGENT, deadline.GetProvenance())
	require.True(t, deadline.GetCallerIdentityVerified())
	require.Contains(t, deadline.GetCallerRef(), "verified-caller-")
	require.EqualValues(t, 5, deadline.GetCallerRunCount())
	require.EqualValues(t, 4, deadline.GetCallerFailedRunCount())
	require.InDelta(t, 0.8, deadline.GetShapeFailureRate(), 1e-9)
	require.InDelta(t, 0.8, deadline.GetCallerFailureRate(), 1e-9)
	require.Len(t, deadline.GetSamples(), 1)
	require.Equal(t, "a-fail-4", deadline.GetSamples()[0].GetProgramId(), "samples are bounded and newest first")
	require.Equal(t, programsv1.FailureCause_FAILURE_CAUSE_DEADLINE_EXCEEDED, deadline.GetFailureCause())
	require.EqualValues(t, 2, deadline.GetBindingInvocationCount())
	require.EqualValues(t, 1, deadline.GetBindingSuccessCount())
	require.EqualValues(t, 1, deadline.GetBindingRefusedCount())
	require.EqualValues(t, 0, deadline.GetBindingFailedCount())
	require.EqualValues(t, 3, deadline.GetFailedProgramsWithoutBindingInvocation())
	require.Equal(t, "unknown_no_domain_owner_receipt_joined", deadline.GetEffectReceiptStatus())
	require.Equal(t, "unknown_no_linked_retry_or_recovery_record", deadline.GetRetryRecoveryStatus())

	ambiguous := result.GetShapes()[2]
	require.Equal(t, "remote_error", ambiguous.GetShape())
	require.Equal(t, "ambiguous", ambiguous.GetCallerRef())
	require.False(t, ambiguous.GetCallerIdentityVerified())
	require.EqualValues(t, 2, ambiguous.GetCallerRunCount())
	require.EqualValues(t, 1, ambiguous.GetCallerFailedRunCount())

	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	for _, privateValue := range []string{"caller-a-secret", "caller-b-secret", "unverified-secret", "private source payload", "private failure payload", "private-profile", "private-skill", "private-harness"} {
		require.NotContains(t, string(encoded), privateValue)
	}
}

func TestMineFailureCohortRanksDistinctClassesAcrossCallersAndKeepsHalfOpenWindow(t *testing.T) {
	ctx := context.Background()
	d := newFailureCohortDB(t)
	repo := NewRepository(d)
	start, end := "2026-11-24T00:00:00Z", "2026-12-08T00:00:00Z"
	for _, call := range []struct {
		id, created, shape, caller string
		provenance                 programsv1.Provenance
		status                     programsv1.ProgramStatus
		verified                   bool
	}{
		{"alpha-a-start", start, "alpha", "caller-a", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"alpha-a-2", "2026-11-25T00:00:00Z", "alpha", "caller-a", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"alpha-b-1", "2026-11-26T00:00:00Z", "alpha", "caller-b", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"alpha-b-2", "2026-11-27T00:00:00Z", "alpha", "caller-b", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"beta-c-1", "2026-11-28T00:00:00Z", "beta", "caller-c", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"beta-c-2", "2026-11-29T00:00:00Z", "beta", "caller-c", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"beta-c-3", "2026-11-30T00:00:00Z", "beta", "caller-c", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"gamma-d", "2026-12-01T00:00:00Z", "gamma", "caller-d", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"end-exclusive", end, "alpha", "caller-a", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"before-window", "2026-11-23T23:59:59.999999999Z", "beta", "caller-c", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, true},
		{"unverified", "2026-12-02T00:00:00Z", "alpha", "private-caller", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, false},
		{"unsettled", "2026-12-03T00:00:00Z", "", "caller-e", programsv1.Provenance_PROVENANCE_AGENT, programsv1.ProgramStatus_PROGRAM_STATUS_RUNNING, true},
		{"test-excluded", "2026-12-04T00:00:00Z", "test-shape", "", programsv1.Provenance_PROVENANCE_TEST, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, false},
		{"replay-excluded", "2026-12-05T00:00:00Z", "replay-shape", "", programsv1.Provenance_PROVENANCE_REPLAY, programsv1.ProgramStatus_PROGRAM_STATUS_FAILED, false},
	} {
		saveCohortProgram(t, repo, call.id, call.created, call.provenance, call.status, call.shape, call.caller, call.verified)
	}
	result, err := repo.MineFailureCohort(ctx, FailureCohortFilter{Since: mustTime(t, start), Until: mustTime(t, end), Limit: 2})
	require.NoError(t, err)
	require.Equal(t, start, result.GetWindowStart())
	require.Equal(t, end, result.GetWindowEnd())
	require.EqualValues(t, 10, result.GetWindowRunCount(), "end-exclusive, before-window, test, and replay rows are excluded")
	require.EqualValues(t, 9, result.GetRunDenominator())
	require.EqualValues(t, 9, result.GetFailedRunCount())
	require.EqualValues(t, 1, result.GetUnsettledRunCount())
	require.EqualValues(t, 1, result.GetAmbiguousIdentityRunCount())
	require.EqualValues(t, 1, result.GetTestRunsExcluded())
	require.EqualValues(t, 1, result.GetOtherProvenanceRunsExcluded())
	require.EqualValues(t, 3, result.GetTotalFailureClasses())
	require.True(t, result.GetClassTruncated())
	require.Len(t, result.GetTopClasses(), 2)
	require.Equal(t, "alpha", result.GetTopClasses()[0].GetShape())
	require.EqualValues(t, 5, result.GetTopClasses()[0].GetCount(), "class ranking aggregates across caller groups")
	require.Equal(t, "unknown_no_domain_owner_receipt_joined", result.GetTopClasses()[0].GetEffectReceiptStatus())
	require.Equal(t, "unknown_no_linked_retry_or_recovery_record", result.GetTopClasses()[0].GetRetryRecoveryStatus())
	require.Equal(t, "beta", result.GetTopClasses()[1].GetShape())
	require.EqualValues(t, 3, result.GetTopClasses()[1].GetCount())
	require.EqualValues(t, 5, result.GetTotalFailureGroups())
	require.True(t, result.GetTruncated())
	require.Len(t, result.GetShapes(), 2)
	for _, group := range result.GetShapes() {
		require.NotContains(t, group.GetCallerRef(), "caller-a")
		require.NotContains(t, group.GetCallerRef(), "caller-b")
		require.NotContains(t, group.GetCallerRef(), "caller-c")
		require.NotContains(t, group.GetCallerRef(), "private-caller")
		require.NotEmpty(t, group.GetEffectReceiptStatus())
		require.NotEmpty(t, group.GetRetryRecoveryStatus())
	}
}

func TestMineFailureCohortWindowValidationAndDefaultEndpoint(t *testing.T) {
	d := newFailureCohortDB(t)
	fixed := time.Date(2026, 12, 2, 15, 20, 0, 123, time.UTC)
	s := NewService(Options{Store: d, Clock: func() time.Time { return fixed }})
	for _, req := range []*programsv1.MineFailuresRequest{
		{Since: "2026-11-20T00:00:00Z"},
		{Since: "2026-11-20T00:00:00Z", Until: "2026-11-21T00:00:00Z", WindowDays: 1},
		{Since: "bad", Until: "2026-11-21T00:00:00Z"},
		{Since: "2026-11-21T00:00:00Z", Until: "2026-11-20T00:00:00Z"},
		{WindowDays: 91},
		{WindowDays: 14, TopLimit: 6},
	} {
		_, err := s.MineFailureCohort(context.Background(), req)
		require.ErrorIs(t, err, ErrInvalidFailureCohortRequest)
	}
	result, err := s.MineFailureCohort(context.Background(), &programsv1.MineFailuresRequest{WindowDays: 14})
	require.NoError(t, err)
	require.Equal(t, fixed.Format(time.RFC3339Nano), result.GetWindowEnd())
	require.Equal(t, fixed.Add(-14*24*time.Hour).Format(time.RFC3339Nano), result.GetWindowStart())
}

func mustTime(t *testing.T, raw string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	require.NoError(t, err)
	return parsed
}
