package programs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
)

const (
	maxFailureCohorts = 5
	maxFailureSamples = 1
)

var ErrInvalidFailureCohortRequest = errors.New("invalid failure cohort request")

// FailureCohortFilter bounds a read over the existing programs and invocation
// stores. Caller IDs are used only as grouping keys and never leave this query.
type FailureCohortFilter struct {
	Since           time.Time
	Until           time.Time
	IncludeOperator bool
	Limit           int32
}

type failureCohortKey struct {
	shape      string
	provenance programsv1.Provenance
	callerID   string
}

type failureCohortRow struct {
	key   failureCohortKey
	count int64
	first string
	last  string
}

// MineFailureCohort uses one explicit service-clock window for the denominator
// and the top shape/caller groups. The legacy no-window MineFailures behavior
// remains available to existing callers.
func (s *Service) MineFailureCohort(ctx context.Context, req *programsv1.MineFailuresRequest) (*programsv1.MineFailuresResponse, error) {
	if s == nil || s.repo == nil || req == nil {
		return nil, errors.New("failure cohort repository unavailable")
	}
	now := s.clock().UTC()
	var since, until time.Time
	if strings.TrimSpace(req.GetSince()) != "" || strings.TrimSpace(req.GetUntil()) != "" {
		if strings.TrimSpace(req.GetSince()) == "" || strings.TrimSpace(req.GetUntil()) == "" || req.GetWindowDays() != 0 {
			return nil, fmt.Errorf("%w: supply both since and until, or a window_days value", ErrInvalidFailureCohortRequest)
		}
		var err error
		since, err = time.Parse(time.RFC3339Nano, req.GetSince())
		if err != nil {
			return nil, fmt.Errorf("%w: invalid since timestamp: %v", ErrInvalidFailureCohortRequest, err)
		}
		until, err = time.Parse(time.RFC3339Nano, req.GetUntil())
		if err != nil {
			return nil, fmt.Errorf("%w: invalid until timestamp: %v", ErrInvalidFailureCohortRequest, err)
		}
	} else {
		days := req.GetWindowDays()
		if days < 1 || days > 90 {
			return nil, fmt.Errorf("%w: window_days must be between 1 and 90", ErrInvalidFailureCohortRequest)
		}
		until = now
		since = until.Add(-time.Duration(days) * 24 * time.Hour)
	}
	if !since.Before(until) || until.After(now) {
		return nil, fmt.Errorf("%w: require since < until and until not in the future", ErrInvalidFailureCohortRequest)
	}
	if until.Sub(since) > 90*24*time.Hour {
		return nil, fmt.Errorf("%w: window cannot exceed 90 days", ErrInvalidFailureCohortRequest)
	}
	limit := req.GetTopLimit()
	if limit == 0 {
		limit = maxFailureCohorts
	}
	if limit < 1 || limit > maxFailureCohorts {
		return nil, fmt.Errorf("%w: top_limit must be between 1 and 5", ErrInvalidFailureCohortRequest)
	}
	return s.repo.MineFailureCohort(ctx, FailureCohortFilter{Since: since.UTC(), Until: until.UTC(), IncludeOperator: req.GetIncludeOperator(), Limit: limit})
}

func (r *sqliteRepository) MineFailureCohort(ctx context.Context, filter FailureCohortFilter) (*programsv1.MineFailuresResponse, error) {
	if !filter.Since.Before(filter.Until) {
		return nil, errors.New("invalid failure cohort window")
	}
	start, end := filter.Since.UTC().Format(time.RFC3339Nano), filter.Until.UTC().Format(time.RFC3339Nano)
	realClause := `provenance = '1'`
	otherClause := `provenance NOT IN ('1','2','3')`
	if filter.IncludeOperator {
		realClause += ` OR provenance = '2'`
	} else {
		otherClause = `provenance NOT IN ('1','3')`
	}
	// All rows used for the denominator are within the same half-open window.
	var realRuns, denominator, failedRuns, ambiguousRuns, testRuns, testFailures, otherRuns, unsettled int64
	err := r.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(CASE WHEN (`+realClause+`) THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN (`+realClause+`) AND status IN ('succeeded','failed') THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN (`+realClause+`) AND status = 'failed' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN (`+realClause+`) AND (provenance = '2' OR caller_identity_verified != 1 OR caller_run_id = '') THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN provenance = '3' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN provenance = '3' AND status = 'failed' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN `+otherClause+` THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN (`+realClause+`) AND status NOT IN ('succeeded','failed') THEN 1 ELSE 0 END),0)
		FROM programs WHERE created_at >= ? AND created_at < ?`, start, end).Scan(&realRuns, &denominator, &failedRuns, &ambiguousRuns, &testRuns, &testFailures, &otherRuns, &unsettled)
	if err != nil {
		return nil, fmt.Errorf("read failure cohort denominator: %w", err)
	}
	response := &programsv1.MineFailuresResponse{
		WindowStart: start, WindowEnd: end, WindowRunCount: realRuns,
		RunDenominator: denominator, FailedRunCount: failedRuns,
		AmbiguousIdentityRunCount: ambiguousRuns, TestRunsExcluded: testRuns,
		TestFailuresExcluded: testFailures, OtherProvenanceRunsExcluded: otherRuns,
		UnsettledRunCount: unsettled,
	}
	limit := filter.Limit
	if limit == 0 {
		limit = maxFailureCohorts
	}
	if limit < 1 || limit > maxFailureCohorts {
		return nil, errors.New("top cohort limit must be between one and five")
	}
	classExpr := `CASE WHEN failure_shape = '' THEN 'unclassified' ELSE failure_shape END`
	classWhere := `created_at >= ? AND created_at < ? AND status = 'failed' AND (` + realClause + `)`
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT `+classExpr+`) FROM programs WHERE `+classWhere, start, end).Scan(&response.TotalFailureClasses); err != nil {
		return nil, fmt.Errorf("count failure classes: %w", err)
	}
	outerClassExpr := `CASE WHEN p.failure_shape = '' THEN 'unclassified' ELSE p.failure_shape END`
	classSQL := `SELECT ` + outerClassExpr + `, COUNT(*), MIN(p.created_at), MAX(p.created_at),
		(SELECT cause.failure_cause FROM programs cause
		 WHERE cause.created_at >= ? AND cause.created_at < ? AND cause.status = 'failed'
		 AND (` + strings.ReplaceAll(realClause, "provenance", "cause.provenance") + `)
		 AND (CASE WHEN cause.failure_shape = '' THEN 'unclassified' ELSE cause.failure_shape END) = ` + outerClassExpr + `
		 GROUP BY cause.failure_cause ORDER BY COUNT(*) DESC, cause.failure_cause ASC LIMIT 1)
		FROM programs p WHERE p.created_at >= ? AND p.created_at < ? AND p.status = 'failed'
		AND (` + strings.ReplaceAll(realClause, "provenance", "p.provenance") + `)
		GROUP BY ` + outerClassExpr + ` ORDER BY COUNT(*) DESC, 1 ASC LIMIT ?`
	classRows, err := r.db.QueryContext(ctx, classSQL, start, end, start, end, limit)
	if err != nil {
		return nil, fmt.Errorf("read top failure classes: %w", err)
	}
	for classRows.Next() {
		item := &programsv1.FailureClassSummary{}
		var cause string
		if err := classRows.Scan(&item.Shape, &item.Count, &item.FirstSeen, &item.LastSeen, &cause); err != nil {
			classRows.Close()
			return nil, fmt.Errorf("scan top failure class: %w", err)
		}
		if value, ok := programsv1.FailureCause_value[cause]; ok {
			item.DominantFailureCause = programsv1.FailureCause(value)
		}
		item.EffectReceiptStatus = "unknown_no_domain_owner_receipt_joined"
		item.RetryRecoveryStatus = "unknown_no_linked_retry_or_recovery_record"
		response.TopClasses = append(response.TopClasses, item)
	}
	if err := classRows.Err(); err != nil {
		classRows.Close()
		return nil, fmt.Errorf("iterate top failure classes: %w", err)
	}
	classRows.Close()
	response.ClassTruncated = response.TotalFailureClasses > int64(len(response.TopClasses))

	callerExpr := `CASE WHEN p.provenance = '1' AND p.caller_identity_verified = 1 AND p.caller_run_id <> '' THEN p.caller_run_id ELSE '' END`
	shapeExpr := `CASE WHEN p.failure_shape = '' THEN 'unclassified' ELSE p.failure_shape END`
	groupWhere := `p.created_at >= ? AND p.created_at < ? AND p.status = 'failed' AND (` + strings.ReplaceAll(realClause, "provenance", "p.provenance") + `)`
	groupArgs := []any{start, end}
	groupCountSQL := `SELECT COUNT(*) FROM (SELECT 1 FROM programs p WHERE ` + groupWhere + ` GROUP BY ` + shapeExpr + `, p.provenance, ` + callerExpr + `)`
	if err := r.db.QueryRowContext(ctx, groupCountSQL, groupArgs...).Scan(&response.TotalFailureGroups); err != nil {
		return nil, fmt.Errorf("count failure cohort groups: %w", err)
	}
	groupSQL := `SELECT ` + shapeExpr + `, p.provenance, ` + callerExpr + `, COUNT(*), MIN(p.created_at), MAX(p.created_at)
		FROM programs p WHERE ` + groupWhere + `
		GROUP BY ` + shapeExpr + `, p.provenance, ` + callerExpr + `
		ORDER BY COUNT(*) DESC, 1 ASC, 2 ASC, 3 ASC LIMIT ?`
	groupArgs = append(groupArgs, limit)
	rows, err := r.db.QueryContext(ctx, groupSQL, groupArgs...)
	if err != nil {
		return nil, fmt.Errorf("read top failure cohort groups: %w", err)
	}
	groups := make([]failureCohortRow, 0, limit)
	for rows.Next() {
		var item failureCohortRow
		var provRaw string
		if err := rows.Scan(&item.key.shape, &provRaw, &item.key.callerID, &item.count, &item.first, &item.last); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan failure cohort group: %w", err)
		}
		prov, parseErr := strconv.Atoi(provRaw)
		if parseErr != nil {
			rows.Close()
			return nil, fmt.Errorf("parse failure cohort provenance: %w", parseErr)
		}
		item.key.provenance = programsv1.Provenance(prov)
		groups = append(groups, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate failure cohort groups: %w", err)
	}
	rows.Close()
	response.Truncated = response.TotalFailureGroups > int64(len(groups))
	response.Count = int64(len(groups))

	callerRefs := make(map[string]string)
	callerIDs := make([]string, 0, len(groups))
	for _, group := range groups {
		if group.key.callerID != "" {
			if _, ok := callerRefs[group.key.callerID]; !ok {
				callerRefs[group.key.callerID] = ""
				callerIDs = append(callerIDs, group.key.callerID)
			}
		}
	}
	sort.Strings(callerIDs)
	for i, callerID := range callerIDs {
		callerRefs[callerID] = fmt.Sprintf("verified-caller-%02d", i+1)
	}
	for _, group := range groups {
		shape, err := r.failureCohortDetail(ctx, filter, group)
		if err != nil {
			return nil, err
		}
		if group.key.callerID == "" {
			shape.CallerRef = "ambiguous"
		} else {
			shape.CallerRef = callerRefs[group.key.callerID]
			shape.CallerIdentityVerified = true
		}
		response.Shapes = append(response.Shapes, shape)
	}
	return response, nil
}

func (r *sqliteRepository) failureCohortDetail(ctx context.Context, filter FailureCohortFilter, group failureCohortRow) (*programsv1.FailureShape, error) {
	start, end := filter.Since.UTC().Format(time.RFC3339Nano), filter.Until.UTC().Format(time.RFC3339Nano)
	prov := strconv.Itoa(int(group.key.provenance))
	callerExpr := `CASE WHEN p.provenance = '1' AND p.caller_identity_verified = 1 AND p.caller_run_id <> '' THEN p.caller_run_id ELSE '' END`
	callerFilter := callerExpr + ` = ?`
	if group.key.callerID != "" {
		callerFilter = `p.provenance = '1' AND p.caller_identity_verified = 1 AND p.caller_run_id = ?`
	}
	base := `p.created_at >= ? AND p.created_at < ? AND p.provenance = ? AND ` + callerFilter
	args := []any{start, end, prov, group.key.callerID}
	shape := &programsv1.FailureShape{Shape: group.key.shape, Count: group.count, FirstSeen: group.first, LastSeen: group.last, Provenance: group.key.provenance}
	var terminalCount, failedCount int64
	err := r.db.QueryRowContext(ctx, `SELECT
		SUM(CASE WHEN p.status IN ('succeeded','failed') THEN 1 ELSE 0 END),
		SUM(CASE WHEN p.status = 'failed' THEN 1 ELSE 0 END)
		FROM programs p WHERE `+base, args...).Scan(&terminalCount, &failedCount)
	if err != nil {
		return nil, fmt.Errorf("read caller denominator: %w", err)
	}
	shape.CallerRunCount = terminalCount
	shape.CallerFailedRunCount = failedCount
	if terminalCount > 0 {
		shape.ShapeFailureRate = float64(group.count) / float64(terminalCount)
		shape.CallerFailureRate = float64(failedCount) / float64(terminalCount)
	}
	var cause string
	err = r.db.QueryRowContext(ctx, `SELECT p.failure_cause FROM programs p
		WHERE `+base+` AND p.status = 'failed' AND (CASE WHEN p.failure_shape = '' THEN 'unclassified' ELSE p.failure_shape END) = ?
		GROUP BY p.failure_cause ORDER BY COUNT(*) DESC, p.failure_cause ASC LIMIT 1`, append(args, group.key.shape)...).Scan(&cause)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read failure cause: %w", err)
	}
	if value, ok := programsv1.FailureCause_value[cause]; ok {
		shape.FailureCause = programsv1.FailureCause(value)
	}
	invArgs := []any{start, end, prov, group.key.callerID, group.key.shape}
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(b.invocation_id),
		SUM(CASE WHEN b.outcome = 'success' THEN 1 ELSE 0 END),
		SUM(CASE WHEN b.outcome = 'refused' THEN 1 ELSE 0 END),
		SUM(CASE WHEN b.outcome = 'failed' THEN 1 ELSE 0 END),
		COUNT(DISTINCT CASE WHEN b.invocation_id IS NULL THEN p.id END)
		FROM programs p LEFT JOIN binding_invocations b ON b.program_id = p.id
		WHERE p.created_at >= ? AND p.created_at < ? AND p.provenance = ? AND `+callerFilter+`
		AND p.status = 'failed' AND (CASE WHEN p.failure_shape = '' THEN 'unclassified' ELSE p.failure_shape END) = ?`, invArgs...).Scan(&shape.BindingInvocationCount, &shape.BindingSuccessCount, &shape.BindingRefusedCount, &shape.BindingFailedCount, &shape.FailedProgramsWithoutBindingInvocation)
	if err != nil {
		return nil, fmt.Errorf("read binding invocation outcomes: %w", err)
	}
	shape.BindingInvocationCoverage = "recorded_rows_only"
	shape.EffectReceiptStatus = "unknown_no_domain_owner_receipt_joined"
	shape.RetryRecoveryStatus = "unknown_no_linked_retry_or_recovery_record"

	sampleRows, err := r.db.QueryContext(ctx, `SELECT p.id, p.created_at, p.completed_at, p.status, p.failure_cause
		FROM programs p WHERE p.created_at >= ? AND p.created_at < ? AND p.provenance = ? AND `+callerFilter+`
		AND p.status = 'failed' AND (CASE WHEN p.failure_shape = '' THEN 'unclassified' ELSE p.failure_shape END) = ?
		ORDER BY p.created_at DESC, p.id DESC LIMIT ?`, append(append(invArgs[:0:0], start, end, prov, group.key.callerID, group.key.shape), maxFailureSamples)...)
	if err != nil {
		return nil, fmt.Errorf("read bounded failure samples: %w", err)
	}
	defer sampleRows.Close()
	for sampleRows.Next() {
		var sample programsv1.FailureSample
		var statusRaw, causeRaw string
		if err := sampleRows.Scan(&sample.ProgramId, &sample.CreatedAt, &sample.CompletedAt, &statusRaw, &causeRaw); err != nil {
			return nil, fmt.Errorf("scan bounded failure sample: %w", err)
		}
		sample.Status = parseStatus(statusRaw)
		if value, ok := programsv1.FailureCause_value[causeRaw]; ok {
			sample.FailureCause = programsv1.FailureCause(value)
		}
		shape.Samples = append(shape.Samples, &sample)
	}
	if err := sampleRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate bounded failure samples: %w", err)
	}
	if len(shape.Samples) > 0 {
		shape.SampleProgramId = shape.Samples[0].GetProgramId()
	}
	return shape, nil
}

func (r *memoryRepository) MineFailureCohort(_ context.Context, filter FailureCohortFilter) (*programsv1.MineFailuresResponse, error) {
	if !filter.Since.Before(filter.Until) {
		return nil, errors.New("invalid failure cohort window")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	response := &programsv1.MineFailuresResponse{WindowStart: filter.Since.UTC().Format(time.RFC3339Nano), WindowEnd: filter.Until.UTC().Format(time.RFC3339Nano)}
	real := func(p *programsv1.Program) bool {
		return p.GetProvenance() == programsv1.Provenance_PROVENANCE_AGENT || (filter.IncludeOperator && p.GetProvenance() == programsv1.Provenance_PROVENANCE_OPERATOR)
	}
	groups := map[failureCohortKey][]*programsv1.Program{}
	callerTotals := map[string][2]int64{}
	classGroups := map[string][]*programsv1.Program{}
	for _, p := range r.programs {
		created := p.GetCreatedAt()
		if created < response.WindowStart || created >= response.WindowEnd {
			continue
		}
		if p.GetProvenance() == programsv1.Provenance_PROVENANCE_TEST {
			response.TestRunsExcluded++
			if p.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
				response.TestFailuresExcluded++
			}
			continue
		}
		if !real(p) {
			response.OtherProvenanceRunsExcluded++
			continue
		}
		response.WindowRunCount++
		callerID := ""
		if p.GetProvenance() == programsv1.Provenance_PROVENANCE_AGENT && p.GetCallerIdentityVerified() && p.GetCallerRunId() != "" {
			callerID = p.GetCallerRunId()
		} else {
			response.AmbiguousIdentityRunCount++
		}
		if p.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED || p.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
			response.RunDenominator++
		}
		if p.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
			response.FailedRunCount++
		}
		if p.GetStatus() != programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED && p.GetStatus() != programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
			response.UnsettledRunCount++
		}
		key := failureCohortKey{shape: p.GetFailureShape(), provenance: p.GetProvenance(), callerID: callerID}
		if key.shape == "" {
			key.shape = "unclassified"
		}
		totals := callerTotals[callerKeyString(key.provenance, callerID)]
		if p.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED || p.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
			totals[0]++
		}
		if p.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
			totals[1]++
			groups[key] = append(groups[key], clone(p))
			classGroups[key.shape] = append(classGroups[key.shape], clone(p))
		}
		callerTotals[callerKeyString(key.provenance, callerID)] = totals
	}
	keys := make([]failureCohortKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	response.TotalFailureGroups = int64(len(keys))
	sort.Slice(keys, func(i, j int) bool {
		if len(groups[keys[i]]) != len(groups[keys[j]]) {
			return len(groups[keys[i]]) > len(groups[keys[j]])
		}
		if keys[i].shape != keys[j].shape {
			return keys[i].shape < keys[j].shape
		}
		if keys[i].provenance != keys[j].provenance {
			return keys[i].provenance < keys[j].provenance
		}
		return keys[i].callerID < keys[j].callerID
	})
	limit := filter.Limit
	if limit <= 0 {
		limit = maxFailureCohorts
	}
	if limit > maxFailureCohorts {
		return nil, errors.New("top cohort limit exceeds five")
	}
	classNames := make([]string, 0, len(classGroups))
	for className := range classGroups {
		classNames = append(classNames, className)
	}
	sort.Slice(classNames, func(i, j int) bool {
		if len(classGroups[classNames[i]]) != len(classGroups[classNames[j]]) {
			return len(classGroups[classNames[i]]) > len(classGroups[classNames[j]])
		}
		return classNames[i] < classNames[j]
	})
	response.TotalFailureClasses = int64(len(classNames))
	response.ClassTruncated = len(classNames) > int(limit)
	if len(classNames) > int(limit) {
		classNames = classNames[:limit]
	}
	for _, className := range classNames {
		items := classGroups[className]
		item := &programsv1.FailureClassSummary{Shape: className, Count: int64(len(items)),
			EffectReceiptStatus: "unknown_no_domain_owner_receipt_joined", RetryRecoveryStatus: "unknown_no_linked_retry_or_recovery_record"}
		causes := map[programsv1.FailureCause]int{}
		for _, p := range items {
			created := p.GetCreatedAt()
			if item.FirstSeen == "" || created < item.FirstSeen {
				item.FirstSeen = created
			}
			if created > item.LastSeen {
				item.LastSeen = created
			}
			causes[p.GetFailureCause()]++
		}
		bestCount := 0
		for cause, count := range causes {
			if count > bestCount || (count == bestCount && count > 0 && (item.DominantFailureCause == programsv1.FailureCause_FAILURE_CAUSE_UNSPECIFIED || cause < item.DominantFailureCause)) {
				item.DominantFailureCause = cause
				bestCount = count
			}
		}
		response.TopClasses = append(response.TopClasses, item)
	}
	response.Truncated = len(keys) > int(limit)
	if len(keys) > int(limit) {
		keys = keys[:limit]
	}
	verifiedIDs := make(map[string]struct{})
	for _, key := range keys {
		if key.callerID != "" {
			verifiedIDs[key.callerID] = struct{}{}
		}
	}
	refs := make(map[string]string, len(verifiedIDs))
	ordered := make([]string, 0, len(verifiedIDs))
	for id := range verifiedIDs {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	for i, id := range ordered {
		refs[id] = fmt.Sprintf("verified-caller-%02d", i+1)
	}
	for _, key := range keys {
		items := groups[key]
		totals := callerTotals[callerKeyString(key.provenance, key.callerID)]
		shape := &programsv1.FailureShape{Shape: key.shape, Count: int64(len(items)), Provenance: key.provenance,
			CallerIdentityVerified: key.callerID != "", CallerRunCount: totals[0], CallerFailedRunCount: totals[1],
			BindingInvocationCoverage: "unavailable_in_memory_repository",
			EffectReceiptStatus:       "unknown_no_domain_owner_receipt_joined", RetryRecoveryStatus: "unknown_no_linked_retry_or_recovery_record"}
		if key.callerID == "" {
			shape.CallerRef = "ambiguous"
		} else {
			shape.CallerRef = refs[key.callerID]
		}
		if shape.CallerRunCount > 0 {
			shape.ShapeFailureRate = float64(shape.Count) / float64(shape.CallerRunCount)
			shape.CallerFailureRate = float64(shape.CallerFailedRunCount) / float64(shape.CallerRunCount)
		}
		itemsSorted := append([]*programsv1.Program(nil), items...)
		sort.Slice(itemsSorted, func(i, j int) bool {
			if itemsSorted[i].GetCreatedAt() != itemsSorted[j].GetCreatedAt() {
				return itemsSorted[i].GetCreatedAt() > itemsSorted[j].GetCreatedAt()
			}
			return itemsSorted[i].GetId() > itemsSorted[j].GetId()
		})
		shape.FirstSeen, shape.LastSeen = itemsSorted[len(itemsSorted)-1].GetCreatedAt(), itemsSorted[0].GetCreatedAt()
		causeCounts := map[programsv1.FailureCause]int{}
		for _, p := range items {
			causeCounts[p.GetFailureCause()]++
		}
		bestCauseCount := 0
		for cause, count := range causeCounts {
			if count > bestCauseCount || (count == bestCauseCount && count > 0 && (shape.FailureCause == programsv1.FailureCause_FAILURE_CAUSE_UNSPECIFIED || cause < shape.FailureCause)) {
				shape.FailureCause = cause
				bestCauseCount = count
			}
		}
		for _, p := range itemsSorted[:min(len(itemsSorted), maxFailureSamples)] {
			shape.Samples = append(shape.Samples, &programsv1.FailureSample{ProgramId: p.GetId(), CreatedAt: p.GetCreatedAt(), CompletedAt: p.GetCompletedAt(), Status: p.GetStatus(), FailureCause: p.GetFailureCause()})
		}
		if len(shape.Samples) > 0 {
			shape.SampleProgramId = shape.Samples[0].GetProgramId()
		}
		response.Shapes = append(response.Shapes, shape)
	}
	response.Count = int64(len(response.Shapes))
	return response, nil
}

func callerKeyString(provenance programsv1.Provenance, callerID string) string {
	return fmt.Sprintf("%d:%s", provenance, callerID)
}
