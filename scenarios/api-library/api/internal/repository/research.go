package repository

import (
	"context"
	"fmt"

	"github.com/vrooli/api-core/database"
)

func (r Repository) CreateResearchRequest(ctx context.Context, id, capability string, requirements []byte) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO research_requests(id,capability,requirements,status) VALUES($1,$2,$3,'queued')`, id, capability, requirements)
	return err
}

func (r Repository) UpdateResearchStatus(ctx context.Context, id, status, message string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE research_requests SET status=$1,error_message=$2,updated_at=NOW() WHERE id=$3`, status, message, id)
	return err
}

func (r Repository) SaveResearchDiscovery(ctx context.Context, id, name, provider, description, docURL, category, noteID, note string) error {
	txdb, ok := r.db.(database.SQLTxExecutor)
	if !ok {
		return fmt.Errorf("database does not support research discovery transactions")
	}
	tx, err := txdb.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var actualID string
	err = tx.QueryRowContext(ctx, `INSERT INTO apis(id,name,provider,description,documentation_url,category,status,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,'active',NOW(),NOW()) ON CONFLICT(name,provider) DO UPDATE SET description=EXCLUDED.description,documentation_url=EXCLUDED.documentation_url,updated_at=NOW() RETURNING id`, id, name, provider, description, docURL, category).Scan(&actualID)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO notes(id,api_id,content,type,created_by,created_at) VALUES($1,$2,$3,'tip','research-assistant',NOW())`, noteID, actualID, note); err != nil {
		return err
	}
	return tx.Commit()
}
