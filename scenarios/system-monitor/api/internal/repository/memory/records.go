package memory

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/reports"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

func (r *MemoryRepository) CreateInvestigation(ctx context.Context, investigation *models.Investigation) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.investigations[investigation.ID] = cloneInvestigation(investigation)
	return nil
}

func (r *MemoryRepository) GetInvestigation(ctx context.Context, id string) (*models.Investigation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if inv, exists := r.investigations[id]; exists {
		return cloneInvestigation(inv), nil
	}
	return nil, fmt.Errorf("investigation %s: %w", id, repository.ErrNotFound)
}

func (r *MemoryRepository) UpdateInvestigation(ctx context.Context, investigation *models.Investigation) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.investigations[investigation.ID] = cloneInvestigation(investigation)
	return nil
}

func (r *MemoryRepository) ListInvestigations(ctx context.Context, filter repository.InvestigationFilter) ([]*models.Investigation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var results []*models.Investigation
	for _, inv := range r.investigations {
		if filter.Status != "" && inv.Status != filter.Status {
			continue
		}
		results = append(results, cloneInvestigation(inv))
	}

	return results, nil
}

func (r *MemoryRepository) GetLatestInvestigation(ctx context.Context) (*models.Investigation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var latest *models.Investigation
	var latestTime time.Time

	for _, inv := range r.investigations {
		if inv.StartTime.After(latestTime) {
			latest = cloneInvestigation(inv)
			latestTime = inv.StartTime
		}
	}

	if latest == nil {
		return nil, fmt.Errorf("no investigations: %w", repository.ErrNotFound)
	}

	return latest, nil
}

func cloneInvestigation(investigation *models.Investigation) *models.Investigation {
	if investigation == nil {
		return nil
	}
	clone := *investigation
	if investigation.EndTime != nil {
		end := *investigation.EndTime
		clone.EndTime = &end
	}
	clone.Steps = append([]models.InvestigationStep(nil), investigation.Steps...)
	for i := range clone.Steps {
		if investigation.Steps[i].EndTime != nil {
			end := *investigation.Steps[i].EndTime
			clone.Steps[i].EndTime = &end
		}
	}
	if investigation.Details != nil {
		clone.Details = make(map[string]interface{}, len(investigation.Details))
		for key, value := range investigation.Details {
			clone.Details[key] = value
		}
	}
	return &clone
}

func (r *MemoryRepository) SaveInvestigationStep(ctx context.Context, investigationID string, step *models.InvestigationStep) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if inv, exists := r.investigations[investigationID]; exists {
		inv.Steps = append(inv.Steps, *step)
		return nil
	}

	return fmt.Errorf("investigation %s: %w", investigationID, repository.ErrNotFound)
}

// ReportRepository implementation

func (r *MemoryRepository) CreateReport(ctx context.Context, report *models.Report) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.reports[report.ID] = report
	return nil
}

func (r *MemoryRepository) GetReport(ctx context.Context, id string) (*models.Report, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if report, exists := r.reports[id]; exists {
		return report, nil
	}
	return nil, fmt.Errorf("report %s: %w", id, repository.ErrNotFound)
}

func (r *MemoryRepository) ListReports(ctx context.Context, filter repository.ReportFilter) ([]*models.Report, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var results []*models.Report
	for _, report := range r.reports {
		if filter.Type != "" && report.Type != filter.Type {
			continue
		}
		results = append(results, report)
	}

	return results, nil
}

func (r *MemoryRepository) SaveDetailedReport(ctx context.Context, report *models.DetailedSystemReport) error {
	// Convert to basic report for storage
	basicReport := &models.Report{
		ID:          report.ReportID,
		Type:        report.ReportType,
		GeneratedAt: report.GeneratedAt,
		TimeRange:   report.TimeRange,
		Data:        map[string]interface{}{"detailed": report},
	}

	return r.CreateReport(ctx, basicReport)
}

func (r *MemoryRepository) GetDetailedReport(ctx context.Context, id string) (*models.DetailedSystemReport, error) {
	report, err := r.GetReport(ctx, id)
	if err != nil {
		return nil, err
	}

	if detailed, ok := report.Data["detailed"].(*models.DetailedSystemReport); ok {
		return detailed, nil
	}

	return nil, fmt.Errorf("detailed report: %w", repository.ErrNotFound)
}

func (r *MemoryRepository) SaveEnhancedReport(ctx context.Context, report *models.EnhancedSystemReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.enhancedReports[report.ReportID] = report
	return nil
}

func (r *MemoryRepository) GetEnhancedReport(ctx context.Context, id string) (*models.EnhancedSystemReport, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if report, exists := r.enhancedReports[id]; exists {
		return report, nil
	}

	return nil, fmt.Errorf("enhanced report: %w", repository.ErrNotFound)
}

func (r *MemoryRepository) ListEnhancedReports(ctx context.Context) ([]*models.EnhancedSystemReport, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var reports []*models.EnhancedSystemReport
	for _, report := range r.enhancedReports {
		reports = append(reports, report)
	}

	return reports, nil
}

func (r *MemoryRepository) ScheduleRun(_ context.Context, run reports.ScheduleRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.scheduleRuns[run.RunID]; ok && old.Status != reports.ScheduleRunScheduled {
		return fmt.Errorf("schedule run %q is already %s", run.RunID, old.Status)
	}
	r.scheduleRuns[run.RunID] = run
	return nil
}

func (r *MemoryRepository) StartScheduleRun(_ context.Context, runID string, startedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, ok := r.scheduleRuns[runID]
	if !ok || run.Status != reports.ScheduleRunScheduled {
		return fmt.Errorf("schedule run %q is not scheduled", runID)
	}
	run.Status = reports.ScheduleRunRunning
	started := startedAt.UTC()
	run.StartedAt = &started
	run.UpdatedAt = started
	r.scheduleRuns[runID] = run
	return nil
}

func (r *MemoryRepository) FinishScheduleRun(_ context.Context, run reports.ScheduleRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.scheduleRuns[run.RunID]
	if !ok || current.Status != reports.ScheduleRunRunning {
		return fmt.Errorf("schedule run %q is not running", run.RunID)
	}
	current.Status = run.Status
	current.CompletedAt = run.CompletedAt
	current.ReportID = run.ReportID
	current.ReportWindowStart = run.ReportWindowStart
	current.ReportWindowEnd = run.ReportWindowEnd
	current.Error = run.Error
	current.UpdatedAt = run.UpdatedAt
	r.scheduleRuns[run.RunID] = current
	return nil
}

func (r *MemoryRepository) InterruptUnfinishedScheduleRuns(_ context.Context, before time.Time, currentInstance string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, run := range r.scheduleRuns {
		if !run.ScheduledAt.After(before) && run.SchedulerInstance != currentInstance && (run.Status == reports.ScheduleRunScheduled || run.Status == reports.ScheduleRunRunning) {
			now := before.UTC()
			run.Status = reports.ScheduleRunInterrupted
			run.CompletedAt = &now
			run.Error = "previous scheduler instance ended before recording an outcome"
			run.UpdatedAt = now
			r.scheduleRuns[id] = run
		}
	}
	return nil
}

func (r *MemoryRepository) ListScheduleRuns(_ context.Context, schedule string, limit int) ([]reports.ScheduleRun, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if limit <= 0 {
		limit = 20
	}
	items := make([]reports.ScheduleRun, 0, len(r.scheduleRuns))
	for _, run := range r.scheduleRuns {
		if schedule == "" || run.ScheduleName == schedule {
			items = append(items, run)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ScheduledAt.After(items[j].ScheduledAt) })
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// ThresholdRepository implementation

func (r *MemoryRepository) GetActiveThresholds(ctx context.Context) ([]*models.Threshold, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var results []*models.Threshold
	for _, threshold := range r.thresholds {
		if threshold.Enabled {
			results = append(results, threshold)
		}
	}

	// Return default thresholds if none configured
	if len(results) == 0 {
		results = repository.DefaultThresholds()
	}

	return results, nil
}

func (r *MemoryRepository) GetThreshold(ctx context.Context, metricName string) (*models.Threshold, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if threshold, exists := r.thresholds[metricName]; exists {
		return threshold, nil
	}
	return nil, fmt.Errorf("threshold %s: %w", metricName, repository.ErrNotFound)
}

func (r *MemoryRepository) SaveThreshold(ctx context.Context, threshold *models.Threshold) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.thresholds[threshold.MetricName] = threshold
	return nil
}

func (r *MemoryRepository) DeleteThreshold(ctx context.Context, metricName string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.thresholds, metricName)
	return nil
}

func (r *MemoryRepository) SaveThresholdViolation(ctx context.Context, violation *models.ThresholdViolation) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.violations = append(r.violations, *violation)

	// Keep only last 100 violations
	if len(r.violations) > 100 {
		r.violations = r.violations[len(r.violations)-100:]
	}

	return nil
}

func (r *MemoryRepository) GetThresholdViolations(ctx context.Context, timeRange repository.TimeRange) ([]*models.ThresholdViolation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var results []*models.ThresholdViolation
	for _, violation := range r.violations {
		if violation.Timestamp.After(timeRange.StartTime) && violation.Timestamp.Before(timeRange.EndTime) {
			v := violation // Create copy
			results = append(results, &v)
		}
	}

	return results, nil
}

// AlertRepository implementation

// Keep the identity fields reviewed by an acknowledger independent of
// later evaluator updates, matching a decoded database row.
func alertSnapshot(a *models.Alert) *models.Alert {
	result := *a
	result.Details = maps.Clone(a.Details)
	if a.AckedAt != nil {
		at := *a.AckedAt
		result.AckedAt = &at
	}
	if a.ResolvedAt != nil {
		at := *a.ResolvedAt
		result.ResolvedAt = &at
	}
	return &result
}

func (r *MemoryRepository) CreateAlert(ctx context.Context, alert *models.Alert) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.alerts[alert.ID] = alertSnapshot(alert)
	return nil
}

func (r *MemoryRepository) GetAlert(ctx context.Context, id string) (*models.Alert, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if alert, exists := r.alerts[id]; exists {
		return alertSnapshot(alert), nil
	}
	return nil, fmt.Errorf("alert %s: %w", id, repository.ErrNotFound)
}

func (r *MemoryRepository) UpdateAlert(ctx context.Context, alert *models.Alert) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	stored, ok := r.alerts[alert.ID]
	if !ok {
		return repository.ErrNotFound
	}
	updated := alertSnapshot(alert)
	if stored.AckedAt != nil {
		updated.AckedAt, updated.AckedBy = stored.AckedAt, stored.AckedBy
	}
	r.alerts[alert.ID] = updated
	return nil
}

func (r *MemoryRepository) ListAlerts(ctx context.Context, filter repository.AlertFilter) ([]*models.Alert, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var results []*models.Alert
	for _, alert := range r.alerts {
		if !filter.TimeRange.StartTime.IsZero() && alert.Timestamp.Before(filter.TimeRange.StartTime) {
			continue
		}
		if !filter.TimeRange.EndTime.IsZero() && !alert.Timestamp.Before(filter.TimeRange.EndTime) {
			continue
		}
		if filter.Type != "" && alert.Type != filter.Type {
			continue
		}
		if filter.Severity != "" && alert.Severity != filter.Severity {
			continue
		}
		if filter.MetricName != "" && alert.MetricName != filter.MetricName {
			continue
		}
		switch filter.Status {
		case "active":
			if alert.ResolvedAt != nil {
				continue
			}
		case "resolved":
			if alert.ResolvedAt == nil {
				continue
			}
		case "acknowledged":
			if alert.AckedAt == nil {
				continue
			}
		}
		results = append(results, alertSnapshot(alert))
	}
	sort.SliceStable(results, func(i, j int) bool {
		if filter.Status == "resolved" {
			if results[i].ResolvedAt.Equal(*results[j].ResolvedAt) {
				return results[i].ID > results[j].ID
			}
			return results[i].ResolvedAt.After(*results[j].ResolvedAt)
		}
		return results[i].Timestamp.After(results[j].Timestamp)
	})
	if filter.Offset > 0 {
		if filter.Offset >= len(results) {
			return nil, nil
		}
		results = results[filter.Offset:]
	}
	if filter.Limit > 0 && len(results) > filter.Limit {
		results = results[:filter.Limit]
	}
	return results, nil
}

func (r *MemoryRepository) AcknowledgeAlert(ctx context.Context, expected *models.Alert, ackedBy string) error {
	if expected == nil || ackedBy == "" {
		return repository.ErrAlertChanged
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	stored := r.alerts[expected.ID]
	if stored == nil {
		return repository.ErrNotFound
	}
	if stored.ResolvedAt != nil || stored.Type != expected.Type || stored.MetricName != expected.MetricName || !stored.Timestamp.Equal(expected.Timestamp) {
		return repository.ErrAlertChanged
	}
	for _, key := range []string{"owner_id", "owner", "rule_id"} {
		if !reflect.DeepEqual(stored.Details[key], expected.Details[key]) {
			return repository.ErrAlertChanged
		}
	}

	if stored.AckedAt != nil {
		if stored.AckedBy == ackedBy {
			return nil
		}
		return repository.ErrAlertChanged
	}
	now := time.Now().UTC()
	updated := *stored
	updated.AckedAt = &now
	updated.AckedBy = ackedBy
	r.alerts[expected.ID] = &updated
	return nil
}

func (r *MemoryRepository) ResolveAlert(ctx context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if alert, exists := r.alerts[id]; exists {
		now := time.Now()
		updated := *alert
		updated.ResolvedAt = &now
		r.alerts[id] = &updated
		return nil
	}

	return fmt.Errorf("alert %s: %w", id, repository.ErrNotFound)
}

func (r *MemoryRepository) GetActiveAlerts(ctx context.Context) ([]*models.Alert, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var results []*models.Alert
	for _, alert := range r.alerts {
		if alert.ResolvedAt == nil {
			results = append(results, alert)
		}
	}

	return results, nil
}
