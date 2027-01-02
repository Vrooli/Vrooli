package settings

import (
	"context"
	"database/sql"
	"errors"
)

var ErrConflict = errors.New("Mail settings changed; reload and try again")

type Repository interface {
	Read(context.Context) (Policy, error)
	Update(context.Context, Policy, int64) (Policy, error)
}

type DB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Store keeps installation policy in the scenario's routed database. Schema
// defaults seed only the first read, never overwrite an operator's change.
type Store struct {
	DB       DB
	Defaults Policy
}

func (s Store) initialize(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO mail_settings(singleton,revision,allow_owner_agents_read,allow_owner_agents_draft,read_expires_at_unix,draft_expires_at_unix,allow_owner_agents_read_codes,read_codes_expires_at_unix) VALUES(1,1,?,?,?,?,?,?) ON CONFLICT(singleton) DO NOTHING`, s.Defaults.AllowOwnerAgentsRead, s.Defaults.AllowOwnerAgentsDraft, s.Defaults.ReadExpiresAtUnix, s.Defaults.DraftExpiresAtUnix, s.Defaults.AllowOwnerAgentsReadCodes, s.Defaults.ReadCodesExpiresAtUnix)
	return err
}
func (s Store) Read(ctx context.Context) (Policy, error) {
	if s.DB == nil {
		return Policy{}, errors.New("Mail settings unavailable")
	}
	var p Policy
	err := s.DB.QueryRowContext(ctx, `SELECT revision,allow_owner_agents_read,allow_owner_agents_draft,read_expires_at_unix,draft_expires_at_unix,allow_owner_agents_read_codes,read_codes_expires_at_unix FROM mail_settings WHERE singleton=1`).Scan(&p.Revision, &p.AllowOwnerAgentsRead, &p.AllowOwnerAgentsDraft, &p.ReadExpiresAtUnix, &p.DraftExpiresAtUnix, &p.AllowOwnerAgentsReadCodes, &p.ReadCodesExpiresAtUnix)
	if errors.Is(err, sql.ErrNoRows) {
		if err = s.initialize(ctx); err != nil {
			return Policy{}, err
		}
		err = s.DB.QueryRowContext(ctx, `SELECT revision,allow_owner_agents_read,allow_owner_agents_draft,read_expires_at_unix,draft_expires_at_unix,allow_owner_agents_read_codes,read_codes_expires_at_unix FROM mail_settings WHERE singleton=1`).Scan(&p.Revision, &p.AllowOwnerAgentsRead, &p.AllowOwnerAgentsDraft, &p.ReadExpiresAtUnix, &p.DraftExpiresAtUnix, &p.AllowOwnerAgentsReadCodes, &p.ReadCodesExpiresAtUnix)
	}
	return p, err
}
func (s Store) Update(ctx context.Context, p Policy, expected int64) (Policy, error) {
	if s.DB == nil || expected < 1 {
		return Policy{}, ErrConflict
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE mail_settings SET revision=revision+1,allow_owner_agents_read=?,allow_owner_agents_draft=?,read_expires_at_unix=?,draft_expires_at_unix=?,allow_owner_agents_read_codes=?,read_codes_expires_at_unix=? WHERE singleton=1 AND revision=?`, p.AllowOwnerAgentsRead, p.AllowOwnerAgentsDraft, p.ReadExpiresAtUnix, p.DraftExpiresAtUnix, p.AllowOwnerAgentsReadCodes, p.ReadCodesExpiresAtUnix, expected)
	if err != nil {
		return Policy{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Policy{}, err
	}
	if n != 1 {
		return Policy{}, ErrConflict
	}
	p.Revision = expected + 1
	return p, nil
}
