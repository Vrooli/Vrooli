package storepackage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

type IOSIdentity struct {
	Name    string `json:"app_name"`
	Team    string `json:"team_id"`
	Bundle  string `json:"bundle_id"`
	Version string `json:"version_name"`
	Code    string `json:"version_code"`
}

type IOSPlan struct {
	IOSIdentity
	Source         string `json:"source_sha256"`
	Icon           string `json:"icon_sha256"`
	Signer         string `json:"fingerprint"`
	SignerRevision int64  `json:"signer_revision"`
}

type IOSReceipt struct {
	SHA256  string    `json:"sha256"`
	Path    string    `json:"path"`
	Bytes   int64     `json:"bytes"`
	Created time.Time `json:"created_at"`
}

type IOSExport struct {
	Plan    IOSPlan     `json:"plan"`
	State   string      `json:"state"`
	Receipt *IOSReceipt `json:"receipt,omitempty"`
}

var ErrReview = errors.New("Review the current app and signing settings before exporting.")

func (s Store) ReviewIOS(ctx context.Context, t Target, actor string, plan IOSPlan) (string, error) {
	id := uuid.NewString()
	data, err := json.Marshal(plan)
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	_, err = s.DB.ExecContext(ctx, `DELETE FROM ios_exports WHERE state='review' AND reviewed_at<?`, now-600)
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO ios_exports(id,app,profile,actor,reviewed_at,plan,state) VALUES(?,?,?,?,?,?,'review')`, id, t.App, t.Profile, actor, now, string(data))
	return id, err
}

// A replay, expired review, different operator or second simultaneous export
// cannot start a signing job. An interrupted host leaves an uncertain record.
func (s Store) ClaimIOS(ctx context.Context, t Target, actor, id string) (IOSPlan, error) {
	now := time.Now().Unix()
	var raw string
	err := s.DB.QueryRowContext(ctx, `UPDATE ios_exports SET state='running',started_at=?
 WHERE id=? AND app=? AND profile=? AND actor=? AND state='review' AND reviewed_at>=?
 AND NOT EXISTS (SELECT 1 FROM ios_exports WHERE app=? AND state='running' AND started_at>=?)
 RETURNING plan`, now, id, t.App, t.Profile, actor, now-600, t.App, now-180).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return IOSPlan{}, ErrReview
	}
	if err != nil {
		return IOSPlan{}, err
	}
	var plan IOSPlan
	err = json.Unmarshal([]byte(raw), &plan)
	return plan, err
}

func (s Store) FinishIOS(ctx context.Context, id string, receipt *IOSReceipt) error {
	state := "unknown"
	var raw any
	if receipt != nil {
		data, err := json.Marshal(receipt)
		if err != nil {
			return err
		}
		raw = string(data)
		state = "verified"
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE ios_exports SET state=?,receipt=? WHERE id=? AND state='running'`, state, raw, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrReview
	}
	return nil
}

func (s Store) LatestIOS(ctx context.Context, t Target) (*IOSExport, error) {
	var raw string
	var rec sql.NullString
	var started int64
	var result IOSExport
	err := s.DB.QueryRowContext(ctx, `SELECT plan,state,receipt,started_at FROM ios_exports WHERE app=? AND profile=? AND state!='review' ORDER BY started_at DESC,rowid DESC LIMIT 1`, t.App, t.Profile).Scan(&raw, &result.State, &rec, &started)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal([]byte(raw), &result.Plan); err != nil {
		return nil, err
	}
	if result.State == "running" && started < time.Now().Unix()-180 {
		result.State = "unknown"
	}
	if rec.Valid {
		err = json.Unmarshal([]byte(rec.String), &result.Receipt)
	}
	return &result, err
}
