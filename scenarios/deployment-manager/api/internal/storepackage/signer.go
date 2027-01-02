package storepackage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Signer struct {
	Fingerprint string `json:"fingerprint"`
	Revision    int64  `json:"revision"`
	Updated     string `json:"updated_at,omitempty"`
}

var ErrFingerprint = errors.New("Enter a SHA-256 fingerprint of the public certificate or key.")

func (s Store) VerifyLinuxProfile(ctx context.Context, t Target) error {
	if t.Shop != "linux" || !t.validProfile() {
		return ErrTarget
	}
	return s.verifyProfile(ctx, t)
}

func (s Store) Signer(ctx context.Context, t Target) (Signer, error) {
	if err := s.verifyScope(ctx, t); err != nil {
		return Signer{}, err
	}
	var rec Signer
	err := s.DB.QueryRowContext(ctx, `SELECT fingerprint, revision, updated_at FROM store_signers WHERE app=? AND profile=? AND shop=?`, t.App, t.Profile, t.Shop).Scan(&rec.Fingerprint, &rec.Revision, &rec.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Signer{}, nil
	}
	return rec, err
}

// Keep an empty row when clearing a selection so a stale editor cannot
// reintroduce an identity that was removed.
func (s Store) SetSigner(ctx context.Context, t Target, actor string, expected int64, fingerprint string) (Signer, error) {
	if actor == "" || expected < 0 || (fingerprint != "" && !digestPattern.MatchString(fingerprint)) {
		return Signer{}, ErrFingerprint
	}
	if err := s.verifyScope(ctx, t); err != nil {
		return Signer{}, err
	}
	rec := Signer{Fingerprint: fingerprint, Revision: expected + 1, Updated: time.Now().UTC().Format(time.RFC3339)}
	result, err := s.DB.ExecContext(ctx, `INSERT INTO store_signers(app,profile,shop,revision,fingerprint,actor,updated_at)
 SELECT scenario,id,?,?,?,?,? FROM profiles WHERE id=? AND scenario=?
 AND ?=coalesce((SELECT revision FROM store_signers WHERE app=? AND profile=? AND shop=?),0)
 ON CONFLICT(app,profile,shop) DO UPDATE SET revision=excluded.revision,fingerprint=excluded.fingerprint,actor=excluded.actor,updated_at=excluded.updated_at`, t.Shop, rec.Revision, fingerprint, actor, rec.Updated, t.Profile, t.App, expected, t.App, t.Profile, t.Shop)
	if err != nil {
		return Signer{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Signer{}, err
	}
	if n != 1 {
		return Signer{}, ErrRevision
	}
	return rec, nil
}
