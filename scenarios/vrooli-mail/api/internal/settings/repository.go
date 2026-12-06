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
	_, err := s.DB.ExecContext(ctx, `INSERT INTO mail_settings(singleton,revision,allow_owner_agents_read,allow_owner_agents_draft) VALUES(1,1,?,?) ON CONFLICT(singleton) DO NOTHING`, s.Defaults.AllowOwnerAgentsRead, s.Defaults.AllowOwnerAgentsDraft)
	return err
}
func (s Store) Read(ctx context.Context) (Policy, error) {
	if s.DB == nil {
		return Policy{}, errors.New("Mail settings unavailable")
	}
	var p Policy
	err := s.DB.QueryRowContext(ctx, `SELECT revision,allow_owner_agents_read,allow_owner_agents_draft FROM mail_settings WHERE singleton=1`).Scan(&p.Revision, &p.AllowOwnerAgentsRead, &p.AllowOwnerAgentsDraft)
	if errors.Is(err, sql.ErrNoRows) {
		if err = s.initialize(ctx); err != nil {
			return Policy{}, err
		}
		err = s.DB.QueryRowContext(ctx, `SELECT revision,allow_owner_agents_read,allow_owner_agents_draft FROM mail_settings WHERE singleton=1`).Scan(&p.Revision, &p.AllowOwnerAgentsRead, &p.AllowOwnerAgentsDraft)
	}
	return p, err
}
func (s Store) Update(ctx context.Context, p Policy, expected int64) (Policy, error) {
	if s.DB == nil || expected < 1 {
		return Policy{}, ErrConflict
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE mail_settings SET revision=revision+1,allow_owner_agents_read=?,allow_owner_agents_draft=? WHERE singleton=1 AND revision=?`, p.AllowOwnerAgentsRead, p.AllowOwnerAgentsDraft, expected)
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
