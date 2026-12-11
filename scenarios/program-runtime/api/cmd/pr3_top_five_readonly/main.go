package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
	internalprograms "program-runtime/internal/programs"
)

type safeShape struct {
	Shape                        string `json:"shape"`
	Count                        int64  `json:"count"`
	FirstSeen                    string `json:"first_seen"`
	LastSeen                     string `json:"last_seen"`
	CallerRef                    string `json:"caller_ref"`
	CallerIdentityVerified       bool   `json:"caller_identity_verified"`
	Provenance                   string `json:"provenance"`
	CallerRunCount               int64  `json:"caller_run_count"`
	CallerFailedRunCount         int64  `json:"caller_failed_run_count"`
	BindingInvocationCount       int64  `json:"binding_invocation_count"`
	BindingSuccessCount          int64  `json:"binding_success_count"`
	BindingRefusedCount          int64  `json:"binding_refused_count"`
	BindingFailedCount           int64  `json:"binding_failed_count"`
	FailedProgramsWithoutBinding int64  `json:"failed_programs_without_binding_invocation"`
	EffectReceiptStatus          string `json:"effect_receipt_status"`
	RetryRecoveryStatus          string `json:"retry_recovery_status"`
	BindingInvocationCoverage    string `json:"binding_invocation_coverage"`
}

type safeClass struct {
	Shape               string `json:"shape"`
	Count               int64  `json:"count"`
	FirstSeen           string `json:"first_seen"`
	LastSeen            string `json:"last_seen"`
	DominantCause       string `json:"dominant_failure_cause"`
	EffectReceiptStatus string `json:"effect_receipt_status"`
	RetryRecoveryStatus string `json:"retry_recovery_status"`
}

type report struct {
	MeasuredAt        string      `json:"measured_at"`
	OwnerPID          int         `json:"owner_pid"`
	DatabasePath      string      `json:"database_path"`
	ReadOnlyDSN       bool        `json:"read_only_dsn"`
	QueryOnlyPragma   int         `json:"query_only_pragma"`
	ReadTransaction   bool        `json:"consistent_read_transaction"`
	WindowStart       string      `json:"window_start"`
	WindowEnd         string      `json:"window_end"`
	TotalWindowRows   int64       `json:"total_window_rows"`
	SourceRows        int64       `json:"eligible_source_rows"`
	SourceFirstSeen   string      `json:"eligible_source_first_seen"`
	SourceLastSeen    string      `json:"eligible_source_last_seen"`
	WindowRunCount    int64       `json:"window_run_count"`
	RunDenominator    int64       `json:"run_denominator"`
	FailedRunCount    int64       `json:"failed_run_count"`
	UnsettledRunCount int64       `json:"unsettled_run_count"`
	AmbiguousIdentity int64       `json:"ambiguous_identity_run_count"`
	TestRunsExcluded  int64       `json:"test_runs_excluded"`
	TestFailures      int64       `json:"test_failures_excluded"`
	OtherProvenance   int64       `json:"other_provenance_runs_excluded"`
	TotalClasses      int64       `json:"total_failure_classes"`
	ClassTruncated    bool        `json:"class_truncated"`
	TopClasses        []safeClass `json:"top_classes"`
	TotalGroups       int64       `json:"total_failure_groups"`
	GroupsTruncated   bool        `json:"groups_truncated"`
	Groups            []safeShape `json:"detail_groups"`
}

type liveOwner struct {
	PID      int
	DBPath   string
	Env      map[string]string
	FDTarget string
}

type readOnlyTx struct{ *sql.Tx }

func (readOnlyTx) BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error) {
	return nil, errors.New("nested transactions are unavailable in the read-only cohort snapshot")
}

func main() {
	if len(os.Args) != 3 {
		fatal("usage: pr3-top-five-readonly <since-rfc3339> <until-rfc3339>")
	}
	sinceRaw, untilRaw := os.Args[1], os.Args[2]
	since, err := time.Parse(time.RFC3339Nano, sinceRaw)
	if err != nil {
		fatal("invalid since: %v", err)
	}
	until, err := time.Parse(time.RFC3339Nano, untilRaw)
	if err != nil {
		fatal("invalid until: %v", err)
	}
	if !since.Before(until) || until.Sub(since) != 14*24*time.Hour {
		fatal("expected an exact half-open 14-day interval")
	}
	owner, err := findLiveOwner()
	if err != nil {
		fatal("find authoritative live Program Runtime database: %v", err)
	}
	dsn, err := storage.SQLiteLiveReadOnlyDSNAt(owner.DBPath)
	if err != nil {
		fatal("resolve read-only owner database: %v", err)
	}
	if !strings.Contains(dsn, "mode=ro") || !strings.Contains(dsn, "query_only(1)") {
		fatal("storage helper did not produce a query-only read-only DSN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		fatal("open owner database read-only: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var queryOnly int
	if err := db.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil || queryOnly != 1 {
		fatal("query_only pragma=%d err=%v", queryOnly, err)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		fatal("begin consistent read-only snapshot: %v", err)
	}
	defer tx.Rollback()
	repo := internalprograms.NewRepository(readOnlyTx{Tx: tx})
	response, err := repo.MineFailureCohort(ctx, internalprograms.FailureCohortFilter{Since: since, Until: until, Limit: 5})
	if err != nil {
		fatal("read exact owner failure cohort: %v", err)
	}
	if response.GetWindowStart() != since.UTC().Format(time.RFC3339Nano) || response.GetWindowEnd() != until.UTC().Format(time.RFC3339Nano) {
		fatal("owner response window does not match request: [%s,%s)", response.GetWindowStart(), response.GetWindowEnd())
	}
	if len(response.GetTopClasses()) != min(5, int(response.GetTotalFailureClasses())) {
		fatal("top class list is incomplete: returned=%d total=%d", len(response.GetTopClasses()), response.GetTotalFailureClasses())
	}
	if response.GetTotalFailureClasses() == 0 {
		fatal("the exact cohort has no failure classes to satisfy this target")
	}
	var totalWindowRows, sourceRows int64
	var sourceFirstSeen, sourceLastSeen sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM programs WHERE created_at >= ? AND created_at < ?`, response.GetWindowStart(), response.GetWindowEnd()).Scan(&totalWindowRows); err != nil {
		fatal("count all owner rows in exact window: %v", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), MIN(created_at), MAX(created_at) FROM programs WHERE created_at >= ? AND created_at < ? AND provenance = '1'`, response.GetWindowStart(), response.GetWindowEnd()).Scan(&sourceRows, &sourceFirstSeen, &sourceLastSeen); err != nil {
		fatal("read eligible owner source coverage: %v", err)
	}
	if sourceRows != response.GetWindowRunCount() {
		fatal("eligible source count %d disagrees with cohort count %d", sourceRows, response.GetWindowRunCount())
	}
	if totalWindowRows != response.GetWindowRunCount()+response.GetTestRunsExcluded()+response.GetOtherProvenanceRunsExcluded() {
		fatal("window provenance accounting is incomplete: total=%d eligible=%d tests=%d other=%d", totalWindowRows, response.GetWindowRunCount(), response.GetTestRunsExcluded(), response.GetOtherProvenanceRunsExcluded())
	}
	groups := make([]safeShape, 0, len(response.GetShapes()))
	for _, shape := range response.GetShapes() {
		if shape.GetEffectReceiptStatus() == "" || shape.GetRetryRecoveryStatus() == "" {
			fatal("owner receipt/recovery status missing for class %s", shape.GetShape())
		}
		groups = append(groups, safeShape{
			Shape: shape.GetShape(), Count: shape.GetCount(), FirstSeen: shape.GetFirstSeen(), LastSeen: shape.GetLastSeen(),
			CallerRef: shape.GetCallerRef(), CallerIdentityVerified: shape.GetCallerIdentityVerified(), Provenance: shape.GetProvenance().String(),
			CallerRunCount: shape.GetCallerRunCount(), CallerFailedRunCount: shape.GetCallerFailedRunCount(),
			BindingInvocationCount: shape.GetBindingInvocationCount(), BindingSuccessCount: shape.GetBindingSuccessCount(),
			BindingRefusedCount: shape.GetBindingRefusedCount(), BindingFailedCount: shape.GetBindingFailedCount(),
			FailedProgramsWithoutBinding: shape.GetFailedProgramsWithoutBindingInvocation(),
			EffectReceiptStatus:          shape.GetEffectReceiptStatus(), RetryRecoveryStatus: shape.GetRetryRecoveryStatus(),
			BindingInvocationCoverage: shape.GetBindingInvocationCoverage(),
		})
	}
	classes := make([]safeClass, 0, len(response.GetTopClasses()))
	classFailureTotal := int64(0)
	for _, class := range response.GetTopClasses() {
		if class.GetEffectReceiptStatus() == "" || class.GetRetryRecoveryStatus() == "" {
			fatal("class-level owner receipt/recovery status missing for %s", class.GetShape())
		}
		classes = append(classes, safeClass{
			Shape: class.GetShape(), Count: class.GetCount(), FirstSeen: class.GetFirstSeen(), LastSeen: class.GetLastSeen(),
			DominantCause: class.GetDominantFailureCause().String(), EffectReceiptStatus: class.GetEffectReceiptStatus(),
			RetryRecoveryStatus: class.GetRetryRecoveryStatus(),
		})
		classFailureTotal += class.GetCount()
	}
	if response.GetTotalFailureClasses() <= 5 && classFailureTotal != response.GetFailedRunCount() {
		fatal("complete class rows account for %d failures; owner denominator reports %d", classFailureTotal, response.GetFailedRunCount())
	}
	groupFailureTotal := int64(0)
	for _, group := range response.GetShapes() {
		groupFailureTotal += group.GetCount()
	}
	if response.GetTotalFailureGroups() <= 5 && groupFailureTotal != response.GetFailedRunCount() {
		fatal("complete detail groups account for %d failures; owner denominator reports %d", groupFailureTotal, response.GetFailedRunCount())
	}
	out := report{
		MeasuredAt: time.Now().UTC().Format(time.RFC3339Nano), OwnerPID: owner.PID, DatabasePath: owner.DBPath,
		ReadOnlyDSN: true, QueryOnlyPragma: queryOnly, ReadTransaction: true,
		WindowStart: response.GetWindowStart(), WindowEnd: response.GetWindowEnd(),
		TotalWindowRows: totalWindowRows, SourceRows: sourceRows,
		SourceFirstSeen: sourceFirstSeen.String, SourceLastSeen: sourceLastSeen.String,
		WindowRunCount: response.GetWindowRunCount(), RunDenominator: response.GetRunDenominator(),
		FailedRunCount: response.GetFailedRunCount(), UnsettledRunCount: response.GetUnsettledRunCount(),
		AmbiguousIdentity: response.GetAmbiguousIdentityRunCount(), TestRunsExcluded: response.GetTestRunsExcluded(),
		TestFailures: response.GetTestFailuresExcluded(), OtherProvenance: response.GetOtherProvenanceRunsExcluded(),
		TotalClasses: response.GetTotalFailureClasses(), ClassTruncated: response.GetClassTruncated(), TopClasses: classes,
		TotalGroups: response.GetTotalFailureGroups(), GroupsTruncated: response.GetTruncated(), Groups: groups,
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(out); err != nil {
		fatal("encode report: %v", err)
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
