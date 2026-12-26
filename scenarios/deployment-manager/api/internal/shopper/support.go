package shopper

import (
	"context"
	"database/sql"
	"encoding/json"

	"deployment-manager/shared"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// SupportWalks lists up to ten recent failures for a picker. Explicit links
// have no age limit. Use one snapshot so a retry cannot change which walk is
// newest halfway through reading a set of links.
func (s *Service) SupportWalks(ctx context.Context, app, shop string, ids []string) ([]shared.SupportWalk, error) {
	out := []shared.SupportWalk{}
	if ids != nil && len(ids) == 0 {
		return out, nil
	}
	rows, err := s.supportRows(ctx, app, shop, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanSupportWalk(rows, app, shop)
		if err != nil {
			return nil, err
		}
		if item == nil {
			continue
		}
		out = append(out, *item)
		if ids == nil && len(out) == 10 {
			break
		}
	}
	return out, rows.Err()
}

func (s *Service) supportRows(ctx context.Context, app, shop string, ids []string) (*sql.Rows, error) {
	query := `SELECT w.id,w.version,w.digest,w.platform,w.result,
 COALESCE(p.step,''),COALESCE(p.task_id,''),n.id,n.version,n.digest,n.result
 FROM shopper_walks w
 LEFT JOIN shopper_repairs p ON p.walk_id=w.id
 JOIN shopper_walks n ON n.seq=(SELECT MAX(seq) FROM shopper_walks
 WHERE app=w.app AND shop=w.shop AND platform=w.platform)
 WHERE w.app=? AND w.shop=?
 AND CASE WHEN json_valid(CAST(w.result AS TEXT))
 THEN json_extract(CAST(w.result AS TEXT),'$.disposition') END='failed'`
	args := []any{app, shop}
	if ids != nil {
		encoded, err := json.Marshal(ids)
		if err != nil {
			return nil, err
		}
		query += " AND w.id IN (SELECT value FROM json_each(?))"
		args = append(args, string(encoded))
	}
	return s.db.QueryContext(ctx, query+" ORDER BY w.seq DESC", args...)
}

func scanSupportWalk(rows *sql.Rows, app, shop string) (*shared.SupportWalk, error) {
	item := shared.SupportWalk{Shop: shop, State: "unchecked"}
	var raw, latest []byte
	var taskStep, taskID, id, version, digest string
	if err := rows.Scan(&item.WalkID, &item.Version, &item.Digest, &item.Platform, &raw, &taskStep, &taskID, &id, &version, &digest, &latest); err != nil {
		return nil, err
	}
	original, err := decodeWalk(raw, item.WalkID, app, shop, item.Platform, item.Version, item.Digest)
	if err != nil {
		return nil, nil
	}
	step := failedStep(original)
	if step == nil {
		return nil, nil
	}
	item.Step = step.ID
	if taskStep == step.ID {
		item.TaskID = taskID
	}
	if id == item.WalkID {
		item.State = "failed"
	} else if next, err := decodeWalk(latest, id, app, shop, item.Platform, version, digest); err == nil {
		item.LatestWalkID, item.LatestVersion, item.LatestDigest = id, version, digest
		item.State = supportState(original, next, step)
	}
	return &item, nil
}

func supportState(original, next *ramp.JourneyResult, step *ramp.JourneyStep) string {
	if !next.CreatedAt.After(original.CompletedAt) || next.Walk.BootID == original.Walk.BootID {
		return "unchecked"
	}
	failure := failedStep(next)
	if next.Disposition != ramp.DispositionPass && (failure == nil || failure.ID != step.ID) {
		return "unchecked"
	}
	if !sameCheck(original, next, step.ID) {
		return "unchecked"
	}
	if next.Disposition == ramp.DispositionPass {
		return "passed"
	}
	return "failed"
}

// Compare only the path that led to the original failure. Later steps
// were not necessarily exercised on that first walk.
func sameCheck(original, next *ramp.JourneyResult, through string) bool {
	for i, prior := range original.Steps {
		current := next.Steps[i]
		if current.ID != prior.ID || current.Action != prior.Action || current.ExpectedState != prior.ExpectedState {
			return false
		}
		if prior.ID == through {
			return true
		}
	}
	return false
}
