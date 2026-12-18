package workbench

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"google.golang.org/protobuf/encoding/protojson"
)

// Link a reserved execution ID to the exact reviewed revision. The browser
// owner controls independently authorized access to the report and evidence.
type origin struct {
	ExecutionID string `json:"execution_id"`
	ProgramID   string `json:"program_id"`
	Version     int    `json:"version"`
}

func (s *service) claimBrowserRun(ctx context.Context, owner string, link origin, options *browserOptions, expires int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if ok, err := s.claimReview(ctx, tx, link.ExecutionID, expires); err != nil || !ok {
		return false, err
	}
	if ok, err := s.insertOrigin(ctx, tx, owner, link, options, expires); err != nil || !ok {
		return false, err
	}
	return true, tx.Commit()
}

func (s *service) claimReview(ctx context.Context, tx *sql.Tx, id string, expires int64) (bool, error) {
	// Purge removes all workbench links. A used approval must still be
	// unusable for its remaining lifetime, even if the request is retried.
	// Only a one-way marker survives until the next claim after expiry.
	if _, err := tx.ExecContext(ctx, "DELETE FROM workbench_claimed_reviews WHERE expires_at <= ?", s.now().UnixMilli()); err != nil {
		return false, err
	}
	fingerprint := sha256.Sum256([]byte(id))
	claim, err := tx.ExecContext(ctx, "INSERT INTO workbench_claimed_reviews(fingerprint,expires_at) VALUES(?,?) ON CONFLICT DO NOTHING", fingerprint[:], expires)
	if err != nil {
		return false, err
	}
	if n, err := claim.RowsAffected(); err != nil || n != 1 {
		return false, err
	}
	return true, nil
}

func (s *service) insertOrigin(ctx context.Context, tx *sql.Tx, owner string, link origin, options *browserOptions, expires int64) (bool, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO workbench_browser_origins(owner,execution_id,program_id,version)
      VALUES(?,?,?,?) ON CONFLICT(owner,execution_id) DO NOTHING`, owner, link.ExecutionID, link.ProgramID, link.Version)
	if err != nil {
		return false, err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	if options != nil && options.Validation != nil {
		raw, err := json.Marshal(checkReport{Plan: options.Validation.retained()})
		if err != nil {
			return false, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO workbench_browser_checks(owner,execution_id,status,report,expires_at) VALUES(?,?,'pending',?,?)`, owner, link.ExecutionID, string(raw), expires)
		if err != nil {
			return false, err
		}
	}
	if options != nil && options.After != nil {
		after := options.After
		_, err = tx.ExecContext(ctx, `INSERT INTO workbench_guest_checks(owner,execution_id,program_id,version,device_id,expires_at,status)
          VALUES(?,?,?,?,?,?,'pending')`, owner, link.ExecutionID, after.ProgramID, after.Version, after.DeviceID, expires)
		if err != nil {
			return false, err
		}
	}
	return true, nil
}

func (s *service) finishGuest(ctx context.Context, owner, executionID, status, runID string) error {
	save, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	result, err := s.db.ExecContext(save, `UPDATE workbench_guest_checks SET status=?, run_id=NULLIF(?,'')
       WHERE owner=? AND execution_id=? AND status='pending'`, status, runID, owner, executionID)
	if err == nil {
		if n, e := result.RowsAffected(); e == nil && n == 1 {
			return nil
		}
	}
	return problem{500, "unconfirmed", "The browser started but the Android result could not be linked. Check Runs before testing again."}
}

func (s *service) origins(r *http.Request, owner string) (any, error) {
	// A single report should not load the operator's entire execution history.
	// Project only author-supplied labels from the immutable reviewed revision.
	fields, filter := "NULL,NULL", ""
	now := s.now().UnixMilli()
	args := []any{now, now, owner}
	if ids, ok := r.URL.Query()["execution_id"]; ok {
		if len(ids) != 1 || uuid.Validate(ids[0]) != nil {
			return nil, invalid("Choose one browser execution.")
		}
		fields, filter = "p.definition,NULL", " AND o.execution_id=?"
		if s.browser != nil && s.browser.PrivateStudio(r) {
			fields = "p.definition,c.report"
		}
		args = append(args, ids[0])
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT o.execution_id, o.program_id, o.version, p.name,
 (SELECT max(version) FROM workbench_revisions WHERE owner=o.owner AND id=o.program_id),
 COALESCE(g.program_id,''),COALESCE(g.version,0),COALESCE(g.device_id,''),COALESCE(g.run_id,''),
 CASE WHEN g.status='pending' AND g.expires_at<=? THEN 'interrupted' ELSE COALESCE(g.status,'') END,
 CASE WHEN c.status='pending' AND c.expires_at<=? THEN 'not_evaluated' ELSE COALESCE(c.status,'') END, `+fields+`
 FROM workbench_browser_origins o JOIN workbench_revisions p ON p.owner=o.owner AND p.id=o.program_id AND p.version=o.version
 LEFT JOIN workbench_guest_checks g ON g.owner=o.owner AND g.execution_id=o.execution_id
 LEFT JOIN workbench_browser_checks c ON c.owner=o.owner AND c.execution_id=o.execution_id
 WHERE o.owner=? AND p.kind='browser'`+filter, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type continuation struct {
		guestCheck
		Status string `json:"status"`
		RunID  string `json:"run_id,omitempty"`
	}
	type resolved struct {
		After *continuation `json:"after,omitempty"`
		origin
		Name    string            `json:"name"`
		Latest  int               `json:"latest_version"`
		Quality string            `json:"quality,omitempty"`
		Checks  json.RawMessage   `json:"checks,omitempty"`
		Labels  map[string]string `json:"labels,omitempty"`
	}
	links := []resolved{}
	for rows.Next() {
		var item resolved
		var guest continuation
		var raw, checks []byte
		if err := rows.Scan(&item.ExecutionID, &item.ProgramID, &item.Version, &item.Name, &item.Latest, &guest.ProgramID, &guest.Version, &guest.DeviceID, &guest.RunID, &guest.Status, &item.Quality, &raw, &checks); err != nil {
			return nil, err
		}
		item.Checks = checks
		if guest.ProgramID != "" {
			item.After = &guest
		}
		if len(raw) > 0 {
			var def browser.WorkflowDefinitionV2
			if err := protojson.Unmarshal(raw, &def); err != nil {
				return nil, err
			}
			for _, node := range def.Nodes {
				label := strings.TrimSpace(node.GetAction().GetMetadata().GetLabel())
				if label == "" || len(label) > 256 || strings.Contains(label, "{{") {
					continue
				}
				if item.Labels == nil {
					item.Labels = make(map[string]string)
				}
				item.Labels[node.GetId()] = label
			}
		}
		links = append(links, item)
	}
	return map[string]any{"origins": links}, rows.Err()
}
