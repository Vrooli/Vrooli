package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// Both a comparison and an upload must accept a replay of the same batch
// without changing the identity or progress of any existing item.
type manifestEntry struct {
	SourceFolderLocation
	Disposition string `json:"disposition"`
	OutcomeCode string `json:"outcome_code"`
}

type manifestBatch []manifestEntry

func validFileDigest(sha string) bool { return len(sha) == 64 && isLowerHex(sha) }

func (b manifestBatch) encode() (string, error) {
	if len(b) == 0 || len(b) > maxImportCheckpointCandidates {
		return "", ErrInvalid
	}
	seen := make(map[string]bool, len(b))
	for _, item := range b {
		path := item.RelativePath
		if !canonicalFolderPath(path) || seen[path] || (item.SHA256 != "" && !validFileDigest(item.SHA256)) {
			return "", ErrInvalid
		}
		seen[path] = true
	}
	data, err := json.Marshal(b)
	return string(data), err
}

func uploadBatch(candidates []ImportCandidate, maxBytes int64, normalize bool) (string, error) {
	batch := make(manifestBatch, len(candidates))
	for i, c := range candidates {
		if c.SizeBytes <= 0 || c.SizeBytes > maxBytes {
			return "", ErrInvalid
		}
		if normalize {
			path, err := NormalizeRelativePath(c.RelativePath)
			if err != nil {
				return "", ErrInvalid
			}
			c.RelativePath = path
		}
		batch[i] = manifestEntry{
			SourceFolderLocation: SourceFolderLocation{RelativePath: c.RelativePath, SizeBytes: c.SizeBytes, SourceModifiedAt: folderTimestamp(c.SourceModifiedAt), SHA256: c.SHA256},
			Disposition:          "importable",
		}
	}
	return batch.encode()
}

// Keep one bounded array as a single SQLite parameter. This lets the database
// check an entire manifest slice in one statement against the indexed paths.
const incomingFiles = `WITH incoming AS (
 SELECT key ordinal,value->>'relative_path' path,value->>'size_bytes' size,coalesce(value->>'source_modified_at','') modified,
        value->>'sha256' digest,value->>'disposition' disposition,value->>'outcome_code' code
 FROM json_each(?)
) `

func appendManifest(ctx context.Context, tx *sql.Tx, lib, run, batch, stamp string, count int) error {
	n, err := changedRows(tx.ExecContext(ctx, incomingFiles+`
INSERT INTO photo_ingest_item(run_id,library_id,relative_path,size_bytes,source_modified_at,sha256,disposition,outcome_code,created_at,updated_at)
SELECT ?,?,path,size,modified,digest,disposition,code,?,? FROM incoming WHERE true
ON CONFLICT(run_id,relative_path) DO UPDATE SET relative_path=excluded.relative_path
WHERE library_id=excluded.library_id AND size_bytes=excluded.size_bytes AND source_modified_at=excluded.source_modified_at
  AND sha256=excluded.sha256 AND disposition=excluded.disposition AND outcome_code=excluded.outcome_code`, batch, run, lib, stamp, stamp))
	if err == nil && n != count {
		return ErrInvalid
	}
	return err
}

func (r *SQLRepository) AppendImportRunCandidates(ctx context.Context, owner, lib, run, token string, candidates []ImportCandidate) error {
	batch, err := uploadBatch(candidates, maxImportManifestFileBytes, false)
	if err != nil {
		return err
	}
	return r.writeUpload(ctx, owner, lib, run, token, "preparing", func(tx *sql.Tx, stamp string) error {
		return appendManifest(ctx, tx, lib, run, batch, stamp, len(candidates))
	})
}

// The total catches added or removed files even when a reselected folder
// must be verified over multiple requests.
func (r *SQLRepository) VerifyImportRunCandidates(ctx context.Context, owner, lib, run string, total int, candidates []ImportCandidate) error {
	if strings.TrimSpace(owner) == "" || lib == "" || run == "" || total < 1 {
		return ErrInvalid
	}
	batch, err := uploadBatch(candidates, maxImportManifestFileBytes, false)
	if err != nil {
		return err
	}
	var matched int
	err = r.db.QueryRowContext(ctx, incomingFiles+`
-- Keep the bounded slice outside the indexed (run_id,relative_path) lookup.
SELECT COUNT(*) FROM incoming f
CROSS JOIN photo_ingest_item i ON i.relative_path=f.path AND i.size_bytes=f.size AND i.source_modified_at=f.modified AND i.sha256=f.digest
JOIN photo_ingest r ON r.kind='upload' AND r.id=i.run_id AND r.library_id=i.library_id
JOIN photo_library l ON l.id=r.library_id
WHERE r.id=? AND l.id=? AND l.owner_key=? AND
 (SELECT COUNT(*) FROM photo_ingest_item WHERE run_id=?)=?`, batch, run, lib, owner, run, total).Scan(&matched)
	if err == nil && matched != len(candidates) {
		return ErrInvalid
	}
	return err
}

func (r *SQLRepository) ListImportRunItems(ctx context.Context, owner, lib, run string, limit int, cursor string) ([]ImportRunItem, string, error) {
	if strings.TrimSpace(owner) == "" || lib == "" || run == "" {
		return nil, "", ErrInvalid
	}
	if err := requireUpload(ctx, r.db, owner, lib, run); err != nil {
		return nil, "", err
	}
	anchor, err := readPathCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	return libraryPage(ctx, r.db, limit, 50, scanUploadItem, func(i ImportRunItem) string { return pathCursor(i.RelativePath) }, `
SELECT i.relative_path,i.size_bytes,i.state,i.outcome_code,i.error_text,
 COALESCE(t.asset_id,''),COALESCE(a.blob_ref,''),COALESCE(t.state,'not_requested'),COALESCE(t.error_text,''),i.updated_at
FROM photo_ingest_item i JOIN photo_library l ON l.id=i.library_id
LEFT JOIN photo_import_category_task t ON t.run_id=i.run_id AND t.library_id=i.library_id AND t.relative_path=i.relative_path
LEFT JOIN photo_asset a ON a.id=t.asset_id AND a.library_id=t.library_id
WHERE i.run_id=? AND i.library_id=? AND l.owner_key=? AND i.relative_path>? ORDER BY i.relative_path`, run, lib, owner, anchor)
}

func scanUploadItem(row rowScanner) (item ImportRunItem, err error) {
	var stamp string
	err = row.Scan(&item.RelativePath, &item.SizeBytes, &item.State, &item.OutcomeCode, &item.Error, &item.AssetID, &item.BlobRef, &item.CategoryState, &item.CategoryError, &stamp)
	if err == nil {
		item.UpdatedAt, err = time.Parse(timestampFormat, stamp)
	}
	return
}
