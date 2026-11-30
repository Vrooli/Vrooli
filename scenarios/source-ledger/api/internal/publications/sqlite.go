package publications

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"source-ledger/internal/access"
	"source-ledger/internal/sourcepolicy"

	"github.com/vrooli/api-core/database"
)

type SQLiteRepository struct {
	db     *database.RoutedDB
	reader *database.RoutedReader
}

func NewSQLiteRepository(db *database.RoutedDB) *SQLiteRepository {
	return &SQLiteRepository{db: db, reader: db.Reader()}
}

type rowReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (r *SQLiteRepository) Request(ctx context.Context, scope, requestKey, fingerprint string) (Receipt, error) {
	return readRequest(ctx, r.reader, scope, requestKey, fingerprint)
}

func readRequest(ctx context.Context, db rowReader, scope, requestKey, fingerprint string) (Receipt, error) {
	var receipt Receipt
	var recorded, kind, changedAt string
	err := db.QueryRowContext(ctx, `SELECT publication_id,revision,request_sha256,kind,changed_at
FROM publication_events WHERE scope=? AND request_key=?`, scope, requestKey).
		Scan(&receipt.ID, &receipt.Revision, &recorded, &kind, &changedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, ErrNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	if recorded != fingerprint {
		return Receipt{}, ErrConflict
	}
	receipt.State, receipt.ArtifactVersion = Available, receipt.Revision
	if kind == "withdraw" {
		receipt.State, receipt.ArtifactVersion = Withdrawn, receipt.Revision-1
	}
	receipt.ChangedAt, err = time.Parse(time.RFC3339Nano, changedAt)
	return receipt, err
}

func (r *SQLiteRepository) Commit(ctx context.Context, ev event, artifact *Artifact) (Receipt, error) {
	kind := "publish"
	var sourceJSON []byte
	var err error
	if artifact == nil {
		kind = "withdraw"
	} else {
		sourceJSON, err = json.Marshal(artifact.Source)
		if err != nil {
			return Receipt{}, err
		}
	}
	actorJSON, err := json.Marshal(ev.Actor)
	if err != nil {
		return Receipt{}, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Receipt{}, err
	}
	defer tx.Rollback()

	accessRevision, trustRevision, authorized := access.AuthorizedRevision(ctx)
	// Acquire the writer and compare the revision in the same statement.
	// A concurrent retry can observe a receipt without appending another row.
	result, err := tx.ExecContext(ctx, `WITH latest AS (
  SELECT scope,revision,kind
  FROM publication_events WHERE publication_id=? ORDER BY revision DESC LIMIT 1
)
INSERT INTO publication_events
  (publication_id,revision,scope,request_key,request_sha256,kind,entry_id,actor_json,access_revision,admitted_trust_revision,reason,changed_at)
SELECT ?,?,?,?,?,?,?,?,?,?,?,?
WHERE NOT EXISTS (SELECT 1 FROM publication_events WHERE scope=? AND request_key=?)
  AND ((?=1 AND NOT EXISTS (SELECT 1 FROM latest))
    OR EXISTS (SELECT 1 FROM latest WHERE scope=? AND revision=? AND kind='publish'))`,
		ev.ID,
		ev.ID, ev.Revision, ev.Scope, ev.RequestKey, ev.Fingerprint, kind, ev.EntryID, string(actorJSON),
		accessRevision, trustRevision, ev.Reason, ev.ChangedAt.Format(time.RFC3339Nano),
		ev.Scope, ev.RequestKey, ev.Revision, ev.Scope, ev.Revision-1)
	if err != nil {
		return Receipt{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return Receipt{}, err
	}
	if count == 0 {
		return conflictOrReplay(ctx, tx, ev)
	}

	if err := access.CheckWriteRevision(ctx, tx, ev.Scope); err != nil {
		return Receipt{}, err
	}
	if artifact != nil {
		if authorized {
			current, err := sourcepolicy.Revision(ctx, tx, ev.Scope)
			if err != nil {
				return Receipt{}, err
			}
			if trustRevision != current {
				return Receipt{}, ErrConflict
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO publication_artifacts
(publication_id,revision,body,body_sha256,reuse_terms,rights_basis,source_json)
VALUES (?,?,?,?,?,?,?)`, ev.ID, ev.Revision, artifact.Body, artifact.BodySHA256, artifact.ReuseTerms, artifact.RightsBasis, string(sourceJSON)); err != nil {
			return Receipt{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, err
	}
	return ev.Receipt, nil
}

func conflictOrReplay(ctx context.Context, tx *sql.Tx, ev event) (Receipt, error) {
	receipt, err := readRequest(ctx, tx, ev.Scope, ev.RequestKey, ev.Fingerprint)
	if !errors.Is(err, ErrNotFound) {
		return receipt, err
	}
	if ev.Revision > 1 {
		var present int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM publication_events
WHERE publication_id=? AND revision=1 AND scope=?`, ev.ID, ev.Scope).Scan(&present)
		if errors.Is(err, sql.ErrNoRows) {
			return Receipt{}, ErrNotFound
		}
		if err != nil {
			return Receipt{}, err
		}
	}
	return Receipt{}, ErrConflict
}

const currentCTE = `WITH latest AS (
  SELECT publication_id,revision,scope,kind,entry_id,actor_json,changed_at
  FROM publication_events WHERE publication_id=? ORDER BY revision DESC LIMIT 1
), current AS (
  SELECT e.*, CASE
    WHEN e.kind='withdraw' THEN 'withdrawn'
    WHEN EXISTS (SELECT 1 FROM quarantined_source_entries q WHERE q.scope=e.scope AND q.entry_id=e.entry_id)
      OR NOT EXISTS (SELECT 1 FROM publication_artifacts a WHERE a.publication_id=e.publication_id AND a.revision=e.revision)
      THEN 'unavailable'
    ELSE 'available' END AS state
  FROM latest e
)
`

const receiptFields = `c.publication_id,c.revision,c.state,c.changed_at`

func (r *SQLiteRepository) Current(ctx context.Context, id string) (Current, error) {
	var current Current
	var artifact Artifact
	var changedAt, publisherJSON, sourceJSON string
	err := r.reader.QueryRowContext(ctx, currentCTE+`SELECT `+receiptFields+`,
COALESCE(a.body,''),COALESCE(a.body_sha256,''),COALESCE(a.reuse_terms,''),COALESCE(a.rights_basis,''),
CASE WHEN c.state='available' THEN c.actor_json ELSE '' END,COALESCE(a.source_json,'')
FROM current c LEFT JOIN publication_artifacts a
  ON c.state='available' AND a.publication_id=c.publication_id AND a.revision=c.revision`, id).
		Scan(&current.Receipt.ID, &current.Receipt.Revision, &current.Receipt.State, &changedAt,
			&artifact.Body, &artifact.BodySHA256, &artifact.ReuseTerms, &artifact.RightsBasis, &publisherJSON, &sourceJSON)
	if err := finishReceipt(&current.Receipt, changedAt, err); err != nil {
		return Current{}, err
	}
	if current.Receipt.State == Available {
		if err := json.Unmarshal([]byte(publisherJSON), &artifact.Publisher); err != nil {
			return Current{}, fmt.Errorf("decode publication actor: %w", err)
		}
		if err := json.Unmarshal([]byte(sourceJSON), &artifact.Source); err != nil {
			return Current{}, fmt.Errorf("decode publication source: %w", err)
		}
		current.Artifact = &artifact
	}
	return current, nil
}

func (r *SQLiteRepository) CurrentReceipt(ctx context.Context, id string) (Receipt, error) {
	var receipt Receipt
	var changedAt string
	err := r.reader.QueryRowContext(ctx, currentCTE+`SELECT `+receiptFields+` FROM current c`, id).
		Scan(&receipt.ID, &receipt.Revision, &receipt.State, &changedAt)
	if err := finishReceipt(&receipt, changedAt, err); err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}

func finishReceipt(receipt *Receipt, changedAt string, scanErr error) error {
	if errors.Is(scanErr, sql.ErrNoRows) {
		return ErrNotFound
	}
	if scanErr != nil {
		return scanErr
	}
	receipt.ArtifactVersion = receipt.Revision
	if receipt.State == Withdrawn {
		receipt.ArtifactVersion--
	}
	var err error
	receipt.ChangedAt, err = time.Parse(time.RFC3339Nano, changedAt)
	return err
}
