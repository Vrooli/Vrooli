package sessionstore

import "context"

// ListArchiveInventory includes live rows to resolve ownership, recovery
// chains and catalog-only entries. Only project fields used by the archive
// and its eligibility checks. Recovery always reloads the full source row.
func (s *SQLStore) ListArchiveInventory(ctx context.Context, countOnly bool) (map[string]*Metadata, error) {
	query := `SELECT id,status,recovered_into,agent_type,agent_session_id,
 native_thread_id,provider_version,business_account_id,shell,cwd,last_rollout_path,
 display_label,archive_note,created_at,last_activity_at,orphaned_at,archived_at FROM sessions`
	if countOnly {
		query = `SELECT id,status,recovered_into,archived_at FROM sessions`
	}
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]*Metadata)
	var created, active, orphaned, archived string
	for rows.Next() {
		m := new(Metadata)
		if countOnly {
			if err := rows.Scan(&m.ID, &m.Status, &m.RecoveredInto, &archived); err != nil {
				return nil, err
			}
		} else {
			if err := rows.Scan(&m.ID, &m.Status, &m.RecoveredInto, &m.AgentType, &m.AgentSessionID,
				&m.NativeThreadID, &m.ProviderVersion, &m.BusinessAccountID, &m.Shell, &m.CWD, &m.LastRolloutPath,
				&m.DisplayLabel, &m.ArchiveNote, &created, &active, &orphaned, &archived); err != nil {
				return nil, err
			}
			if m.Status == "" {
				m.Status = StatusLive
			}
			if m.AgentType == "" {
				m.AgentType = AgentNone
			}
			m.Created = parseTimeOrZero(created)
			m.LastActivityAt = parseTimeOrZero(active)
			m.OrphanedAt = parseTimeOrZero(orphaned)
		}
		m.ArchivedAt = parseTimeOrZero(archived)
		result[m.ID] = m
	}
	return result, rows.Err()
}

func (s *InMemoryStore) ListArchiveInventory(ctx context.Context, countOnly bool) (map[string]*Metadata, error) {
	rows, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string]*Metadata, len(rows))
	for i := range rows {
		result[rows[i].ID] = &rows[i]
	}
	return result, nil
}
