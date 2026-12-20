package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// GetWork sorts descending. Never infer lineage across named options or pages.
func revisionBase(w Work, label, requested string) (string, error) {
	nums, suffix := parseVersionLabel(label)
	for _, v := range w.Versions {
		if requested != "" {
			if v.Label == requested {
				return requested, nil
			}
			continue
		}
		prior, tail := parseVersionLabel(v.Label)
		if nums != nil && suffix == "" && prior != nil && tail == "" && compareVersionNums(nums, prior) > 0 {
			return v.Label, nil
		}
	}
	if requested != "" {
		return "", fmt.Errorf("unknown prior label %q on %s", requested, w.ID)
	}
	return "", nil
}

func carryOpen(ctx context.Context, tx *sql.Tx, workID, base, id string) error {
	if base == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO findings(version_id,id,seq,severity,facet,title,detail,evidence,fix,skill,state,created_at,carried_from,check_key)
 SELECT ?,f.id,f.seq,f.severity,f.facet,f.title,f.detail,f.evidence,f.fix,f.skill,'open',?,?,f.check_key
 FROM findings f JOIN versions v ON v.id=f.version_id WHERE v.work_id=? AND v.label=? AND f.state='open'`, id, nowISO(), base, workID, base)
	return err
}

// A missing observation cannot close a finding. Static inspection has a different
// coverage boundary and cannot certify a browser result.
func (s *Studio) recordCapture(ctx context.Context, id, hash string, payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var report struct {
		Engine string
		At     string `json:"captured_at"`
		Checks []Check
	}
	if err = json.Unmarshal(raw, &report); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `INSERT INTO captures(version_id,captured_at,engine,payload_json) SELECT id,?,?,? FROM versions WHERE id=? AND COALESCE(source_hash,'')=?`, report.At, report.Engine, string(raw), id, hash)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("snapshot changed during capture, retry")
	}
	if report.Engine != "static" {
		for _, c := range report.Checks {
			if err := observeCheck(ctx, tx, id, report.At, c); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE works SET updated_at=? WHERE id=(SELECT work_id FROM versions WHERE id=?)`, nowISO(), id); err != nil {
		return err
	}
	return tx.Commit()
}

func observeCheck(ctx context.Context, tx *sql.Tx, id, at string, c Check) error {
	key := strings.TrimSpace(c.Label)
	if key == "" {
		return nil
	}
	evidence := at + " · " + c.Status + " · " + c.Note
	severity := "medium"
	switch c.Status {
	case "pass":
		_, err := tx.ExecContext(ctx, `UPDATE findings SET state='resolved',resolved_at=?,evidence=? WHERE version_id=? AND check_key=? AND state='open'`, at, evidence, id, key)
		return err
	case "bad", "fail":
		severity = "high"
	case "warn":
	default:
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO findings(version_id,id,seq,severity,facet,title,evidence,state,created_at,check_key)
 VALUES(?,?,(SELECT COALESCE(MAX(seq),0)+1 FROM findings WHERE version_id=?),?,'Capture',?,?,'open',?,?)
 ON CONFLICT(version_id,id) DO UPDATE SET severity=excluded.severity,evidence=excluded.evidence,state='open',resolved_at=NULL
 WHERE findings.check_key=excluded.check_key AND findings.state!='dismissed'`, id, "check-"+slugify(key), id, severity, key, evidence, at, key)
	return err
}
