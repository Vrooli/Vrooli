package demand

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// KeywordMetric is a numeric observation returned by a demand provider. Nil
// Value means the provider did not return this metric; it is never serialized
// as a measured zero. Provenance is attached to every observation.
type KeywordMetric struct {
	Keyword         string     `json:"keyword"`
	SeedKeyword     string     `json:"seed_keyword"`
	Name            string     `json:"name"`
	Value           *float64   `json:"value"`
	Unit            string     `json:"unit"`
	Provider        string     `json:"provider"`
	SourceURL       string     `json:"source_url"`
	Location        string     `json:"location,omitempty"`
	Language        string     `json:"language,omitempty"`
	PeriodStart     *time.Time `json:"period_start,omitempty"`
	PeriodEnd       *time.Time `json:"period_end,omitempty"`
	ObservedAt      time.Time  `json:"observed_at"`
	ProviderTaskID  string     `json:"provider_task_id,omitempty"`
	ProviderCostUSD *float64   `json:"provider_cost_usd"`
	CostNote        string     `json:"cost_note"`
}

// KeywordMetricSource is implemented by providers that return measured
// keyword demand. A result is not a demand score: comparisons and factor
// scoring require multiple compatible, persisted candidate rows.
type KeywordMetricSource interface {
	Measure(context.Context, Request) ([]KeywordMetric, error)
}

func (s *SQLStore) RecordKeywordMetrics(ctx context.Context, researchID string, metrics []KeywordMetric) error {
	if len(metrics) == 0 {
		return nil
	}
	if s == nil || s.db == nil {
		return fmt.Errorf("demand store is unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, metric := range metrics {
		if err := insertKeywordMetric(ctx, tx, researchID, metric); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReserveDataForSEOTask atomically reserves one of the three previously
// approved tasks and its maximum list price before any provider POST occurs.
// Unknown POST outcomes remain charged against the cap and cannot be retried.
func (s *SQLStore) ReserveDataForSEOTask(ctx context.Context, in Request, kind string, submittedAt time.Time) (string, error) {
	if s == nil || s.db == nil {
		return "", fmt.Errorf("demand store is unavailable")
	}
	if kind != dataForSEOVolume && kind != dataForSEOIdeas {
		return "", fmt.Errorf("unsupported DataForSEO task kind")
	}
	line := strings.ToUpper(strings.TrimSpace(in.Line))
	query := strings.TrimSpace(in.Query)
	location := strings.TrimSpace(in.Location)
	language := strings.TrimSpace(in.Language)
	if (line != "O3" && line != "O14") || query == "" || location == "" || language == "" {
		return "", fmt.Errorf("target line, query, location, and language are required before reserving a provider task")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	var lockResult any
	if err := tx.QueryRowContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, dataForSEOGrantID).Scan(&lockResult); err != nil {
		return "", err
	}
	var count int
	var spent float64
	var volumeCount, ideasCount int
	var halted bool
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*), COALESCE(sum(GREATEST(estimated_cost_usd, COALESCE(provider_cost_usd,0))),0),
			count(*) FILTER (WHERE task_kind='search_volume'),
			count(*) FILTER (WHERE task_kind='keyword_ideas'),
			COALESCE(bool_or(state IN ('reserved','unknown') OR provider_cost_usd > $2),false)
		FROM demand_provider_tasks WHERE grant_id=$1`, dataForSEOGrantID, dataForSEOTaskCostUSD).Scan(&count, &spent, &volumeCount, &ideasCount, &halted); err != nil {
		return "", err
	}
	if err := ValidateNextDataForSEOTask(DataForSEOBudget{TaskCount: count, SpentUSD: spent, VolumeTasks: volumeCount, IdeasTasks: ideasCount, Halted: halted}, kind); err != nil {
		return "", err
	}
	var reservationID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO demand_provider_tasks (
			grant_id,provider,task_kind,target_line,target_name,keyword,target_location,language,
			period_start,period_end,state,submitted_at,estimated_cost_usd,cost_note
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'reserved',$11,$12,$13)
		RETURNING id::text`, dataForSEOGrantID, dataForSEOProvider, kind, line, strings.TrimSpace(in.Target), query, location, language,
		providerWindowStart(submittedAt), providerWindowEnd(submittedAt), submittedAt, dataForSEOTaskCostUSD,
		"Reserved under the existing operator trial grant; provider POST has not yet been sent.").Scan(&reservationID)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return reservationID, nil
}

func (s *SQLStore) CompleteDataForSEOTaskSubmission(ctx context.Context, reservationID string, ref DataForSEOTaskRef) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("demand store is unavailable")
	}
	if ref.ID == "" || ref.Kind == "" || ref.TargetLine == "" || ref.Keyword == "" || ref.Location == "" || ref.Language == "" {
		return fmt.Errorf("provider task reference is incomplete")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE demand_provider_tasks SET provider_task_id=$3,state='submitted',provider_cost_usd=$4,cost_note=$5 WHERE id=$1::uuid AND grant_id=$2 AND state='reserved' AND task_kind=$6 AND target_line=$7 AND keyword=$8 AND target_location=$9 AND language=$10 AND period_start=$11 AND period_end=$12`, reservationID, dataForSEOGrantID, ref.ID, ref.SubmissionCostUSD, "One Standard task submitted; provider-reported task cost is recorded. Local host allocation is unmeasured.", ref.Kind, ref.TargetLine, ref.Keyword, ref.Location, ref.Language, ref.PeriodStart, ref.PeriodEnd)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("trial reservation is missing or already resolved; do not repeat provider POST")
	}
	return nil
}

func (s *SQLStore) MarkDataForSEOTaskUnknown(ctx context.Context, reservationID, reason string, ref *DataForSEOTaskRef) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("demand store is unavailable")
	}
	var providerTaskID any
	var reportedCost any
	if ref != nil {
		providerTaskID = ref.ID
		reportedCost = ref.SubmissionCostUSD
	}
	result, err := s.db.ExecContext(ctx, `UPDATE demand_provider_tasks SET state='unknown',provider_task_id=COALESCE($3,provider_task_id),provider_cost_usd=COALESCE($4,provider_cost_usd),cost_note=$5 WHERE id=$1::uuid AND grant_id=$2 AND state='reserved'`, reservationID, dataForSEOGrantID, providerTaskID, reportedCost, "Provider POST outcome is not safe to continue; task slot and at least USD 0.06 reserved, no automatic retry. "+reason)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("trial reservation not found")
	}
	return nil
}

// PendingProviderTasks restores submitted task references after a process
// restart, so the owner can retrieve completed results without repeating the
// billed task submission.
func (s *SQLStore) PendingProviderTasks(ctx context.Context, line string, limit int) ([]DataForSEOTaskRef, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("demand store is unavailable")
	}
	line = strings.ToUpper(strings.TrimSpace(line))
	if line != "O3" && line != "O14" {
		return nil, fmt.Errorf("target line must be O3 or O14")
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT provider_task_id, task_kind, target_line, COALESCE(target_name,''), keyword,
			target_location, language, period_start, period_end, submitted_at, provider_cost_usd
		FROM demand_provider_tasks
		WHERE grant_id=$1 AND provider=$2 AND target_line=$3 AND state='submitted'
		ORDER BY submitted_at
		LIMIT $4`, dataForSEOGrantID, dataForSEOProvider, line, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []DataForSEOTaskRef
	for rows.Next() {
		var ref DataForSEOTaskRef
		var cost sql.NullFloat64
		if err := rows.Scan(&ref.ID, &ref.Kind, &ref.TargetLine, &ref.TargetName, &ref.Keyword, &ref.Location,
			&ref.Language, &ref.PeriodStart, &ref.PeriodEnd, &ref.SubmittedAt, &cost); err != nil {
			return nil, err
		}
		if cost.Valid {
			ref.SubmissionCostUSD = &cost.Float64
		}
		ref.PeriodStart = time.Date(ref.PeriodStart.Year(), ref.PeriodStart.Month(), ref.PeriodStart.Day(), 0, 0, 0, 0, time.UTC)
		ref.PeriodEnd = time.Date(ref.PeriodEnd.Year(), ref.PeriodEnd.Month(), ref.PeriodEnd.Day(), 0, 0, 0, 0, time.UTC)
		tasks = append(tasks, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tasks, nil
}

// RecordProviderTaskResults archives measurements and marks a submitted task
// retrieved in one transaction. It refuses unknown tasks to avoid orphaned
// observations with missing request provenance.
func (s *SQLStore) RecordProviderTaskResults(ctx context.Context, taskID string, metrics []KeywordMetric, retrievedAt time.Time) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("demand store is unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var ref DataForSEOTaskRef
	var persistedCost sql.NullFloat64
	err = tx.QueryRowContext(ctx, `SELECT provider_task_id,task_kind,target_line,COALESCE(target_name,''),keyword,target_location,language,period_start,period_end,submitted_at,provider_cost_usd FROM demand_provider_tasks WHERE grant_id=$1 AND provider=$2 AND provider_task_id=$3 AND state='submitted'`, dataForSEOGrantID, dataForSEOProvider, taskID).Scan(&ref.ID, &ref.Kind, &ref.TargetLine, &ref.TargetName, &ref.Keyword, &ref.Location, &ref.Language, &ref.PeriodStart, &ref.PeriodEnd, &ref.SubmittedAt, &persistedCost)
	if err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("provider task is unknown or already retrieved")
		}
		return err
	}
	if persistedCost.Valid {
		ref.SubmissionCostUSD = &persistedCost.Float64
	}
	if len(metrics) == 0 {
		_, err := tx.ExecContext(ctx, `UPDATE demand_provider_tasks SET state='no_result', retrieved_at=$4, cost_note=cost_note || ' Provider returned no numeric result; this is missing data, not zero demand.' WHERE grant_id=$1 AND provider=$2 AND provider_task_id=$3 AND state='submitted'`, dataForSEOGrantID, dataForSEOProvider, taskID, retrievedAt)
		if err != nil {
			return err
		}
		return tx.Commit()
	}
	var researchID string
	resultCost := metrics[0].ProviderCostUSD
	resultCostNote := metrics[0].CostNote
	if _, err := tx.ExecContext(ctx, `UPDATE demand_provider_tasks SET provider_cost_usd=$4, cost_note=$5 WHERE grant_id=$1 AND provider=$2 AND provider_task_id=$3`, dataForSEOGrantID, dataForSEOProvider, taskID, resultCost, resultCostNote); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO demand_research_runs (
			target_line,target_name,query,target_location,language,status,reason,source,source_status,provider_cost_usd,cost_note,observed_at
		)
		SELECT target_line,target_name,keyword,target_location,language,'partial',
			'Provider keyword measurement stored; one result alone does not establish demand intent or a score.',
			$4,'[{"name":"DataForSEO Google Ads","status":"available","reason":"Provider measurement is persisted with query, location, language, period, task, and cost."}]'::jsonb,
			provider_cost_usd,cost_note,$5
		FROM demand_provider_tasks WHERE grant_id=$1 AND provider=$2 AND provider_task_id=$3
		RETURNING id::text`, dataForSEOGrantID, dataForSEOProvider, taskID, dataForSEOProvider, retrievedAt).Scan(&researchID); err != nil {
		return err
	}
	for _, metric := range metrics {
		if metric.ProviderTaskID != taskID || metric.Provider != dataForSEOProvider || metric.SeedKeyword != ref.Keyword || metric.Keyword == "" || (ref.Kind == dataForSEOVolume && metric.Keyword != ref.Keyword) || metric.Location != ref.Location || metric.Language != ref.Language || metric.PeriodStart == nil || metric.PeriodEnd == nil || !sameDate(*metric.PeriodStart, ref.PeriodStart) || !sameDate(*metric.PeriodEnd, ref.PeriodEnd) {
			return fmt.Errorf("measurement provenance does not match persisted provider task scope")
		}
		if err := insertKeywordMetric(ctx, tx, researchID, metric); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE demand_provider_tasks SET state='retrieved', retrieved_at=$4 WHERE grant_id=$1 AND provider=$2 AND provider_task_id=$3 AND state='submitted'`, dataForSEOGrantID, dataForSEOProvider, taskID, retrievedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func sameDate(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func insertKeywordMetric(ctx context.Context, tx *sql.Tx, researchID string, metric KeywordMetric) error {
	metric.Keyword = strings.TrimSpace(metric.Keyword)
	metric.SeedKeyword = strings.TrimSpace(metric.SeedKeyword)
	metric.Name = strings.TrimSpace(metric.Name)
	metric.Provider = strings.TrimSpace(metric.Provider)
	if metric.Keyword == "" || metric.SeedKeyword == "" || metric.Name == "" || metric.Provider == "" || metric.ObservedAt.IsZero() {
		return fmt.Errorf("keyword metric requires keyword, seed keyword, name, provider, and observation time")
	}
	if metric.Value != nil && (*metric.Value < 0) {
		return fmt.Errorf("keyword metric %q cannot be negative", metric.Name)
	}
	if metric.SourceURL == "" {
		return fmt.Errorf("keyword metric %q requires a source URL", metric.Name)
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO demand_keyword_metrics (
			research_id, keyword, seed_keyword, metric_name, metric_value, unit, provider,
			source_url, target_location, language, period_start, period_end,
			observed_at, provider_task_id, provider_cost_usd, cost_note
		) VALUES ($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		researchID, metric.Keyword, metric.SeedKeyword, metric.Name, metric.Value, metric.Unit, metric.Provider,
		metric.SourceURL, metric.Location, metric.Language, metric.PeriodStart, metric.PeriodEnd,
		metric.ObservedAt, metric.ProviderTaskID, metric.ProviderCostUSD, metric.CostNote,
	)
	return err
}

func (s *SQLStore) listKeywordMetrics(ctx context.Context, researchID string) ([]KeywordMetric, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT keyword, seed_keyword, metric_name, metric_value, unit, provider, source_url,
			COALESCE(target_location,''), COALESCE(language,''), period_start, period_end,
			observed_at, COALESCE(provider_task_id,''), provider_cost_usd, cost_note
		FROM demand_keyword_metrics
		WHERE research_id = $1::uuid
		ORDER BY keyword, metric_name`, researchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []KeywordMetric
	for rows.Next() {
		var metric KeywordMetric
		var value, cost sql.NullFloat64
		var periodStart, periodEnd sql.NullTime
		if err := rows.Scan(&metric.Keyword, &metric.SeedKeyword, &metric.Name, &value, &metric.Unit, &metric.Provider, &metric.SourceURL,
			&metric.Location, &metric.Language, &periodStart, &periodEnd, &metric.ObservedAt,
			&metric.ProviderTaskID, &cost, &metric.CostNote); err != nil {
			return nil, err
		}
		if value.Valid {
			metric.Value = &value.Float64
		}
		if cost.Valid {
			metric.ProviderCostUSD = &cost.Float64
		}
		if periodStart.Valid {
			metric.PeriodStart = &periodStart.Time
		}
		if periodEnd.Valid {
			metric.PeriodEnd = &periodEnd.Time
		}
		result = append(result, metric)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// MarshalJSON catches accidental unsupported values before an archive/API
// response is emitted, while preserving null for missing measurements.
func (m KeywordMetric) MarshalJSON() ([]byte, error) {
	type wire KeywordMetric
	if m.Value != nil && (*m.Value < 0) {
		return nil, fmt.Errorf("keyword metric %q cannot be negative", m.Name)
	}
	return json.Marshal(wire(m))
}
