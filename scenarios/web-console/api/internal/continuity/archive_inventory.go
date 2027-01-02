package continuity

import "context"

// ListArchiveOnly returns evidence the session inventory cannot supply.
// The drawer sorts the combined result. There is no search-result limit
// and no reason to read summaries, aliases or rollout paths for this view.
func (s *SQLCatalogStore) ListArchiveOnly(ctx context.Context) ([]CatalogRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.session_id,c.agent_type,c.agent_session_id,
 c.current_title,c.cwd,c.created_at,c.last_activity_at,c.lifecycle_state
 FROM conversation_catalog c
 WHERE c.lifecycle_state<>? AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.id=c.session_id)`, StateDeleted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []CatalogRecord
	for rows.Next() {
		var r CatalogRecord
		var created, activity string
		if err := rows.Scan(&r.SessionID, &r.AgentType, &r.AgentSessionID, &r.CurrentTitle, &r.CWD, &created, &activity, &r.LifecycleState); err != nil {
			return nil, err
		}
		r.CreatedAt = parseCatalogTime(created)
		r.LastActivityAt = parseCatalogTime(activity)
		records = append(records, r)
	}
	return records, rows.Err()
}
