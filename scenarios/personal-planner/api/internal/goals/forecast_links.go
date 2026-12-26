package goals

import (
	"context"

	"github.com/vrooli/api-core/database"
)

// ForecastLink projects the work linked to an active goal, directly through
// work_items.goal_id or through one of its open milestones. The caller
// supplies the subject of the already routed workspace.
type ForecastLink struct {
	GoalID, Title, TargetDate, WorkItemID string
}

func ReadForecastLinks(ctx context.Context, db database.SQLExecutor, owner string) ([]ForecastLink, error) {
	if owner == "" {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT g.id,g.title,COALESCE(g.target_date,''),l.work_item_id
		FROM goal_owners o JOIN goals g ON g.id=o.goal_id
		JOIN milestones m ON m.goal_id=g.id JOIN milestone_work_links l ON l.milestone_id=m.id
		WHERE o.owner_subject=? AND g.status=? AND m.status=?
		UNION
		SELECT g.id,g.title,COALESCE(g.target_date,''),w.id
		FROM goal_owners o JOIN goals g ON g.id=o.goal_id JOIN work_items w ON w.goal_id=g.id
		WHERE o.owner_subject=? AND g.status=?
		ORDER BY 1,4`, owner, StatusActive, MilestoneOpen, owner, StatusActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var links []ForecastLink
	for rows.Next() {
		var link ForecastLink
		if err := rows.Scan(&link.GoalID, &link.Title, &link.TargetDate, &link.WorkItemID); err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, rows.Err()
}
