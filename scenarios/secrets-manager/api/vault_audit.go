package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (p *PasswordManager) recordAudit(ctx context.Context, event auditEvent) {
	event = prepareAudit(event)
	if p.memory {
		p.mu.Lock()
		key := event.WorkspaceID + "\x00" + event.EventKey
		if _, exists := p.auditKeys[key]; exists {
			p.mu.Unlock()
			return
		}
		p.auditKeys[key] = struct{}{}
		p.events = append(p.events, event)
		if len(p.events) > 200 {
			p.events = p.events[len(p.events)-200:]
		}
		p.mu.Unlock()
		return
	}
	_ = insertAudit(ctx, p.db, event)
}

func prepareAudit(event auditEvent) auditEvent {
	if event.ID == "" {
		event.ID = uuid.NewString()
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = time.Now().UTC()
	}
	// Store precisely the timestamp covered by the integrity hash, including on PostgreSQL.
	event.CreatedAt = event.CreatedAt.UTC().Truncate(time.Microsecond)
	event.Detail = RedactSensitiveText(event.Detail)
	if event.EventKey == "" {
		event.EventKey = event.ID
	}
	if event.CorrelationID == "" {
		event.CorrelationID = event.EventKey
	}
	event.IntegrityHash = auditIntegrityHash(event)
	event.IntegrityStatus = "verified"
	return event
}

func insertAudit(ctx context.Context, db sqlExecer, event auditEvent) error {
	_, err := db.ExecContext(ctx, `INSERT INTO pm_audit_events(id,workspace_id,actor_id,action,item_id,request_id,correlation_id,event_key,outcome,decision,destination,detail,integrity_hash,integrity_status,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) ON CONFLICT DO NOTHING`, event.ID, event.WorkspaceID, event.ActorID, event.Action, event.ItemID, event.RequestID, event.CorrelationID, event.EventKey, event.Outcome, event.Decision, event.Destination, event.Detail, event.IntegrityHash, event.IntegrityStatus, event.CreatedAt)
	return err
}

func auditIntegrityHash(event auditEvent) string {
	canonical := strings.Join([]string{event.ID, event.WorkspaceID, event.ActorID, event.Action, event.ItemID, event.RequestID, event.CorrelationID, event.EventKey, event.Outcome, event.Decision, event.Destination, event.Detail, event.CreatedAt.UTC().Format(time.RFC3339Nano)}, "\x00")
	digest := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(digest[:])
}

func verifyAuditIntegrity(event *auditEvent) {
	if event.IntegrityHash == "" {
		event.IntegrityStatus = "unknown"
		return
	}
	if subtle.ConstantTimeCompare([]byte(event.IntegrityHash), []byte(auditIntegrityHash(*event))) == 1 {
		event.IntegrityStatus = "verified"
		return
	}
	event.IntegrityStatus = "tampered"
}

func (p *PasswordManager) listAudit(ctx context.Context, workspace string) ([]auditEvent, error) {
	return p.auditPage(ctx, workspace, 1, 100)
}

func (p *PasswordManager) auditPage(ctx context.Context, workspace string, page, limit int) ([]auditEvent, error) {
	offset := (page - 1) * limit
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		result := make([]auditEvent, 0, len(p.events))
		for index := len(p.events) - 1; index >= 0; index-- {
			if p.events[index].WorkspaceID == workspace {
				event := p.events[index]
				verifyAuditIntegrity(&event)
				result = append(result, event)
			}
		}
		if offset >= len(result) {
			return []auditEvent{}, nil
		}
		result = result[offset:min(len(result), offset+limit)]
		return result, nil
	}
	rows, err := p.db.QueryContext(ctx, `SELECT id,workspace_id,actor_id,action,COALESCE(item_id,''),COALESCE(request_id,''),COALESCE(correlation_id,''),COALESCE(event_key,''),outcome,COALESCE(decision,''),COALESCE(destination,''),COALESCE(detail,''),COALESCE(integrity_hash,''),COALESCE(integrity_status,'unknown'),created_at FROM pm_audit_events WHERE workspace_id=$1 ORDER BY created_at DESC,id LIMIT $2 OFFSET $3`, workspace, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]auditEvent, 0)
	for rows.Next() {
		var event auditEvent
		var created string
		if err := rows.Scan(&event.ID, &event.WorkspaceID, &event.ActorID, &event.Action, &event.ItemID, &event.RequestID, &event.CorrelationID, &event.EventKey, &event.Outcome, &event.Decision, &event.Destination, &event.Detail, &event.IntegrityHash, &event.IntegrityStatus, &created); err != nil {
			return nil, err
		}
		event.CreatedAt = parseTime(created)
		verifyAuditIntegrity(&event)
		events = append(events, event)
	}
	return events, rows.Err()
}
