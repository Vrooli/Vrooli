package store

import (
	"context"
	"errors"
	"time"
)

// Baseline links a concept to an existing cut in a supporting review set.
// A link owns neither the bytes nor the set's imported verdicts.
type Baseline struct {
	VersionID string `json:"version_id"`
	Manifest  string `json:"manifest_path"`
	At        string `json:"at"`
	SHA256    string `json:"sha256"`
}

func (s *Store) LinkBaseline(ctx context.Context, concept, title, note string, b Baseline) error {
	at, err := time.Parse("2006-01-02", b.At)
	if err != nil || concept == "" || title == "" || len(b.SHA256) != 64 || b.Manifest == "" {
		return errors.New("expected concept ID, title, dated manifest and SHA-256")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := at.UTC().Format(time.RFC3339)
	// Seed a missing concept at the historical delivery date. Replays never edit
	// existing briefs, dates or cut order.
	_, err = tx.ExecContext(ctx, `INSERT INTO works(id,title,summary,category,lane,campaign,scope,purpose,created_at,updated_at)
 SELECT ?,?,?,w.category,w.lane,w.campaign,'project','concept',?,? FROM versions v JOIN works w ON v.work_id=w.id
 WHERE v.id=? AND v.sha256=? AND w.purpose='supporting' AND w.scope='project'
 ON CONFLICT(id) DO NOTHING`, concept, title, note, ts, ts, b.VersionID, b.SHA256)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO concept_baselines(concept_id,version_id,sha256,manifest_path,delivered_at)
 SELECT c.id,v.id,v.sha256,?,? FROM versions v JOIN works w ON v.work_id=w.id JOIN works c ON c.id=?
 WHERE v.id=? AND v.sha256=? AND w.purpose='supporting' AND w.scope='project' AND c.purpose='concept' AND c.scope='project'
 ON CONFLICT(version_id) DO UPDATE SET manifest_path=excluded.manifest_path, delivered_at=excluded.delivered_at
 WHERE concept_baselines.concept_id=excluded.concept_id AND concept_baselines.sha256=excluded.sha256`, b.Manifest, b.At, concept, b.VersionID, b.SHA256)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("baseline requires an exact supporting version, matching digest and unique concept")
	}
	return tx.Commit()
}

func (s *Store) appendBaselines(ctx context.Context, w *Work) error {
	rows, err := s.db.QueryContext(ctx, `SELECT version_id,manifest_path,delivered_at,sha256 FROM concept_baselines WHERE concept_id=? ORDER BY delivered_at DESC,version_id`, w.ID)
	if err != nil {
		return err
	}
	var links []Baseline
	for rows.Next() {
		var b Baseline
		if err := rows.Scan(&b.VersionID, &b.Manifest, &b.At, &b.SHA256); err != nil {
			rows.Close()
			return err
		}
		links = append(links, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, link := range links {
		v, err := s.GetVersion(ctx, link.VersionID)
		if err != nil {
			return err
		}
		if v.Sha256 != link.SHA256 {
			continue
		}
		v.Baseline = &link
		v.Role = "baseline"
		v.VersionLabel = link.At + " baseline"
		individual := v.Reviews[:0]
		for _, review := range v.Reviews {
			if review.Source != "catalog" && review.Reviewer != "catalog-import" {
				individual = append(individual, review)
			}
		}
		v.Reviews = individual
		w.Versions = append(w.Versions, v)
	}
	return nil
}
