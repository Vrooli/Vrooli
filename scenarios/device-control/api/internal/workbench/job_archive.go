package workbench

import "context"

// The former browser table is historical input for an explicit new review.
// No active flag, old parameters, due time or approval reaches a live job.
type archivedSchedule struct {
	ID         string `json:"id"`
	WorkflowID string `json:"workflow_id"`
	Name       string `json:"name"`
	Expression string `json:"expression"`
	Timezone   string `json:"timezone"`
}

func (s *service) archivedSchedules(ctx context.Context) ([]archivedSchedule, error) {
	var present bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='schedules')").Scan(&present); err != nil || !present {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,workflow_id,name,cron_expression,COALESCE(timezone,'UTC') FROM schedules ORDER BY name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []archivedSchedule
	for rows.Next() {
		var item archivedSchedule
		if err := rows.Scan(&item.ID, &item.WorkflowID, &item.Name, &item.Expression, &item.Timezone); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
