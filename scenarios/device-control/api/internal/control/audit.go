package control

import (
	"context"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/audit"
)

func (s *Service) addAuditAlias(canonicalID, aliasID string) {
	if s.db != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.auditAliases == nil {
		s.auditAliases = map[string]map[string]struct{}{}
	}
	if s.auditAliases[canonicalID] == nil {
		s.auditAliases[canonicalID] = map[string]struct{}{}
	}
	s.auditAliases[canonicalID][canonicalID] = struct{}{}
	s.auditAliases[canonicalID][aliasID] = struct{}{}
}

// ListAudit resolves merge aliases without rewriting historical receipts.
func (s *Service) ListAudit(ctx context.Context, sessionID, deviceID string) (audit.History, error) {
	var ids map[string]struct{}
	if deviceID != "" {
		var err error
		ids, err = s.auditIDs(ctx, strings.TrimSpace(deviceID))
		if err != nil {
			return audit.History{}, err
		}
	}
	return s.journal.List(ctx, sessionID, ids)
}
func (s *Service) auditIDs(ctx context.Context, deviceID string) (map[string]struct{}, error) {
	ids := map[string]struct{}{deviceID: {}}
	if s.db != nil {
		rows, err := s.db.QueryContext(ctx, `SELECT canonical_id, alias_id FROM device_control_identity_aliases WHERE canonical_id = ? OR alias_id = ?`, deviceID, deviceID)
		if err != nil {
			return nil, audit.ErrUnavailable
		}
		defer rows.Close()
		for rows.Next() {
			var canonical, alias string
			if err := rows.Scan(&canonical, &alias); err != nil {
				return nil, audit.ErrUnavailable
			}
			ids[canonical] = struct{}{}
			ids[alias] = struct{}{}
		}
		if rows.Err() != nil {
			return nil, audit.ErrUnavailable
		}
		return ids, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for canonical, aliases := range s.auditAliases {
		if canonical == deviceID {
			for alias := range aliases {
				ids[alias] = struct{}{}
			}
			continue
		}
		if _, ok := aliases[deviceID]; ok {
			ids[canonical] = struct{}{}
			for alias := range aliases {
				ids[alias] = struct{}{}
			}
		}
	}
	return ids, nil
}
