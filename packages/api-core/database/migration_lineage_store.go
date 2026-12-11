package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
	goosedatabase "github.com/pressly/goose/v3/database"
)

// migrationLineageStore extends Goose's history store with the exact digest
// of each migration. Goose calls Insert on the same transaction that runs a
// transactional SQL migration, so the version and its content identity commit
// together.
type migrationLineageStore struct {
	delegate     goosedatabase.Store
	dialect      goose.Dialect
	lineageTable string
	digests      map[int64]string
}

var _ goosedatabase.Store = migrationLineageStore{}

func (s migrationLineageStore) Tablename() string { return s.delegate.Tablename() }

func (s migrationLineageStore) CreateVersionTable(ctx context.Context, db goosedatabase.DBTxConn) error {
	return s.delegate.CreateVersionTable(ctx, db)
}

func (s migrationLineageStore) Insert(ctx context.Context, db goosedatabase.DBTxConn, req goosedatabase.InsertRequest) error {
	if err := s.delegate.Insert(ctx, db, req); err != nil {
		return err
	}
	if req.Version == 0 {
		return nil
	}
	digest := s.digests[req.Version]
	if digest == "" {
		return fmt.Errorf("migration version %d has no reviewed content digest", req.Version)
	}
	query, err := lineageInsertQuery(s.dialect, s.lineageTable)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, query, req.Version, digest)
	return err
}

func (s migrationLineageStore) Delete(ctx context.Context, db goosedatabase.DBTxConn, version int64) error {
	if err := s.delegate.Delete(ctx, db, version); err != nil {
		return err
	}
	query, err := lineageDeleteQuery(s.dialect, s.lineageTable)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, query, version)
	return err
}

func (s migrationLineageStore) GetMigration(ctx context.Context, db goosedatabase.DBTxConn, version int64) (*goosedatabase.GetMigrationResult, error) {
	return s.delegate.GetMigration(ctx, db, version)
}

func (s migrationLineageStore) GetLatestVersion(ctx context.Context, db goosedatabase.DBTxConn) (int64, error) {
	return s.delegate.GetLatestVersion(ctx, db)
}

func (s migrationLineageStore) ListMigrations(ctx context.Context, db goosedatabase.DBTxConn) ([]*goosedatabase.ListMigrationsResult, error) {
	return s.delegate.ListMigrations(ctx, db)
}

func migrationDigests(identity MigrationIdentity) map[int64]string {
	digests := make(map[int64]string, len(identity.Files))
	for _, file := range identity.Files {
		digests[file.Version] = file.Digest
	}
	return digests
}

func ensureMigrationLineageTable(ctx context.Context, db *sql.DB, dialect goose.Dialect, table string) error {
	if table == "" {
		return fmt.Errorf("lineage table is required")
	}
	if _, err := lineageInsertQuery(dialect, table); err != nil {
		return err
	}
	definition := " (version_id BIGINT PRIMARY KEY, migration_digest VARCHAR(80) NOT NULL)"
	var query string
	switch dialect {
	case goose.DialectPostgres, goose.DialectAuroraDSQL, goose.DialectSQLite3, goose.DialectMySQL, goose.DialectTiDB, goose.DialectRedshift:
		query = "CREATE TABLE IF NOT EXISTS " + table + definition
	case goose.DialectMSSQL:
		query = "IF OBJECT_ID(N'" + table + "', N'U') IS NULL CREATE TABLE " + table + definition
	default:
		return fmt.Errorf("migration content lineage does not support Goose dialect %q", dialect)
	}
	if _, err := db.ExecContext(ctx, query); err != nil {
		return err
	}
	return nil
}

func lineageInsertQuery(dialect goose.Dialect, table string) (string, error) {
	first, second, err := lineagePlaceholders(dialect)
	if err != nil {
		return "", err
	}
	return "INSERT INTO " + table + " (version_id, migration_digest) VALUES (" + first + ", " + second + ")", nil
}

func lineageDeleteQuery(dialect goose.Dialect, table string) (string, error) {
	first, _, err := lineagePlaceholders(dialect)
	if err != nil {
		return "", err
	}
	return "DELETE FROM " + table + " WHERE version_id = " + first, nil
}

func lineagePlaceholders(dialect goose.Dialect) (string, string, error) {
	switch dialect {
	case goose.DialectCustom, goose.DialectSQLite3, goose.DialectMySQL, goose.DialectTiDB:
		return "?", "?", nil
	case goose.DialectPostgres, goose.DialectAuroraDSQL, goose.DialectRedshift:
		return "$1", "$2", nil
	case goose.DialectMSSQL:
		return "@p1", "@p2", nil
	default:
		return "", "", fmt.Errorf("migration content lineage does not support Goose dialect %q", dialect)
	}
}
