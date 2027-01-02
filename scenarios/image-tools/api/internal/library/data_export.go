package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type dataExportRunCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	CreatedAt string `json:"created_at"`
	ID        string `json:"id"`
}

type dataExportItemCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	RunID     string `json:"run_id"`
	AssetID   string `json:"asset_id"`
}

type dataExportRecordCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	RunID     string `json:"run_id"`
	Sequence  int64  `json:"sequence"`
}

func (r *SQLRepository) CreatePhotoDataExport(ctx context.Context, owner, libraryID string) (PhotoDataExportRun, error) {
	return withLibraryTx(ctx, r, owner, libraryID, func(tx *sql.Tx) (PhotoDataExportRun, error) {
		runID := uuid.NewString()
		configuration, err := buildPortableConfiguration(ctx, NewSQLRepository(tx), owner, libraryID)
		if err != nil {
			return PhotoDataExportRun{}, err
		}
		configurationJSON, err := json.Marshal(configuration)
		if err != nil {
			return PhotoDataExportRun{}, fmt.Errorf("photo library: encode data export configuration: %w", err)
		}
		if err = requireChange(tx.ExecContext(ctx, `INSERT INTO photo_data_export_run(
 id,library_id,format_version,status,library_name,timezone,total_count,catalog_snapshot_version,record_count,configuration_json,created_at)
 SELECT ?,id,1,'snapshot_ready',name,timezone,0,1,0,?,? FROM photo_library WHERE id=? AND owner_key=?`, runID, string(configurationJSON), time.Now().UTC().Format(timestampFormat), libraryID, owner)); err != nil {
			return PhotoDataExportRun{}, err
		}
		count, err := changedRows(tx.ExecContext(ctx, `INSERT INTO photo_data_export_item(
run_id,library_id,asset_id,expected_sha256,size_bytes,media_kind,media_type,format,width,height,orientation,metadata_json,capture_time_utc,imported_at,relative_path,lifecycle_state,private)
SELECT ?,a.library_id,a.id,a.sha256,a.size_bytes,a.media_kind,a.media_type,a.format,a.width,a.height,a.exif_orientation,a.metadata_json,COALESCE(json_extract(a.metadata_json,'$.capture_time_utc'),''),a.imported_at,
COALESCE((SELECT MIN(loc.relative_path) FROM photo_asset_location loc WHERE loc.library_id=a.library_id AND loc.asset_id=a.id),''),a.lifecycle_state,MAX(a.private,photo_cover(a.facts_json,a.private))
FROM photo_asset a WHERE a.library_id=? ORDER BY a.id`, runID, libraryID))
		if err != nil {
			return PhotoDataExportRun{}, err
		}
		recordCount, err := snapshotPhotoDataExportRecords(ctx, tx, runID, libraryID)
		if err != nil {
			return PhotoDataExportRun{}, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE photo_data_export_run SET total_count=?,record_count=? WHERE id=?`, count, recordCount, runID); err != nil {
			return PhotoDataExportRun{}, err
		}
		if err = recordLibraryAudit(ctx, tx, libraryID, "photo_data_export_snapshot_created", runID, "", count, "catalog_v1"); err != nil {
			return PhotoDataExportRun{}, err
		}
		return NewSQLRepository(tx).GetPhotoDataExport(ctx, owner, libraryID, runID)
	})
}

// snapshotPhotoDataExportRecords copies relationships into run-owned rows. The
// caller holds the same SQLite transaction that created the run and asset
// inventory, so subsequent edits cannot change this export's catalog view.
func snapshotPhotoDataExportRecords(ctx context.Context, tx *sql.Tx, runID, libraryID string) (int64, error) {
	statements := []string{
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'location',json_object(
  'folder_label',f.label,'folder_archived',json(CASE WHEN f.removed_at IS NULL THEN 'false' ELSE 'true' END),
  'relative_path',loc.relative_path,'source_modified_at',loc.source_modified_at,'imported_at',loc.imported_at)
FROM photo_data_export_item i JOIN photo_asset_location loc ON loc.library_id=i.library_id AND loc.asset_id=i.asset_id
JOIN photo_source_folder f ON f.id=loc.source_folder_id AND f.library_id=loc.library_id
WHERE i.run_id=? ORDER BY i.asset_id,f.label,loc.relative_path`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'tag',json_object(
  'label',t.label,'normalized_label',t.normalized_label,'assignment_source',at.assignment_source,'confidence',at.confidence,
  'model_id',at.model_id,'review_state',at.review_state,'created_at',at.created_at,'removed_at',at.removed_at)
FROM photo_data_export_item i JOIN photo_asset_tag at ON at.library_id=i.library_id AND at.asset_id=i.asset_id
JOIN photo_tag t ON t.id=at.tag_id AND t.library_id=at.library_id
WHERE i.run_id=? ORDER BY i.asset_id,t.normalized_label,at.assignment_source`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'tag',json_object(
  'label',e.label,'normalized_label',e.normalized_label,'assignment_source',e.source_assignment_source,'confidence',e.source_confidence,
  'model_id',e.source_model_id,'review_state',e.source_review_state,'created_at',e.source_created_at,'removed_at',NULLIF(e.source_removed_at,''),
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_tag_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id,e.normalized_label,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'review',json_object(
  'rating',COALESCE(rv.rating,0),'favorite',json(CASE WHEN COALESCE(rv.favorite,0)=1 THEN 'true' ELSE 'false' END),'review_state',COALESCE(rv.review_state,'unreviewed'),
  'note',COALESCE(rv.note,''),'updated_at',COALESCE(rv.updated_at,''))
FROM photo_data_export_item i LEFT JOIN photo_asset_review rv ON rv.library_id=i.library_id AND rv.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'asset_state_evidence',json_object(
  'media_kind',i.media_kind,'media_type',i.media_type,'format',i.format,'width',i.width,'height',i.height,'orientation',i.orientation,
  'metadata',json(i.metadata_json),'capture_time_utc',i.capture_time_utc,'imported_at',i.imported_at,'lifecycle_state',CASE i.lifecycle_state WHEN 'trashed' THEN 'trash' ELSE i.lifecycle_state END)
FROM photo_data_export_item i WHERE i.run_id=? ORDER BY i.asset_id`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'asset_state_evidence',json_object(
  'media_kind',e.source_media_kind,'media_type',e.source_media_type,'format',e.source_format,'width',e.source_width,'height',e.source_height,'orientation',e.source_orientation,
  'metadata',json(e.source_metadata_json),'capture_time_utc',e.source_capture_time_utc,'imported_at',e.source_imported_at,'lifecycle_state',e.source_lifecycle_state,
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_asset_state_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'category_suggestion',json_object(
  'category',cs.category,'evidence_labels',json(cs.evidence_labels_json),'confidence',cs.confidence,
  'model_id',cs.model_id,'model_version',cs.model_version,'artifact_identity_status',cs.artifact_identity_status,
  'artifact_id',cs.artifact_id,'artifact_revision',cs.artifact_revision,'artifact_digest_kind',cs.artifact_digest_kind,
  'artifact_digest',cs.artifact_digest,'review_state',cs.review_state,'created_at',cs.created_at)
FROM photo_data_export_item i JOIN photo_category_suggestion cs ON cs.library_id=i.library_id AND cs.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id,cs.category,cs.created_at,cs.id`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'category_suggestion',json_object(
  'category',e.category,'evidence_labels',json(e.evidence_labels_json),'confidence',e.source_confidence,
  'model_id',e.source_model_id,'model_version',e.source_model_version,'artifact_identity_status',e.source_artifact_identity_claim,
  'artifact_id',e.source_artifact_id,'artifact_revision',e.source_artifact_revision,'artifact_digest_kind',e.source_artifact_digest_kind,
  'artifact_digest',e.source_artifact_digest,'review_state',e.source_review_state,'created_at',e.source_created_at,
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_category_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id,e.category,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'category_override',json_object(
  'override_set',json('true'),'categories',json(co.categories_json),'updated_at',co.updated_at)
FROM photo_data_export_item i JOIN photo_asset_category_override co ON co.library_id=i.library_id AND co.asset_id=i.asset_id
WHERE i.run_id=? ORDER BY i.asset_id`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'subject',json_object(
  'kind',s.kind,'label',s.label,'normalized_label',s.normalized_label,'assigned_at',asub.created_at)
FROM photo_data_export_item i JOIN photo_asset_subject asub ON asub.library_id=i.library_id AND asub.asset_id=i.asset_id
JOIN photo_subject s ON s.id=asub.subject_id AND s.library_id=asub.library_id
WHERE i.run_id=? ORDER BY i.asset_id,s.kind,s.normalized_label`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'face_region',json_object(
  'index',fd.face_index,'x',fd.x,'y',fd.y,'width',fd.width,'height',fd.height,'confidence',fd.confidence,
  'detector_id',fd.detector_id,'detector_revision',fd.detector_revision,'created_at',fd.created_at,
  'subject_kind',COALESCE(s.kind,''),'subject_label',COALESCE(s.label,''),'subject_normalized_label',COALESCE(s.normalized_label,''))
FROM photo_data_export_item i JOIN photo_face_detection fd ON fd.library_id=i.library_id AND fd.asset_id=i.asset_id
LEFT JOIN photo_face_subject fs ON fs.library_id=fd.library_id AND fs.asset_id=fd.asset_id AND fs.face_id=fd.id
LEFT JOIN photo_subject s ON s.id=fs.subject_id AND s.library_id=fs.library_id
WHERE i.run_id=? ORDER BY i.asset_id,fd.face_index`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'pet_region',json_object(
  'index',pd.detection_index,'x',pd.x,'y',pd.y,'width',pd.width,'height',pd.height,'label',pd.label,'confidence',pd.confidence,
  'model_id',pd.model_id,'model_version',pd.model_version,'created_at',pd.created_at,
  'subject_kind',COALESCE(s.kind,''),'subject_label',COALESCE(s.label,''),'subject_normalized_label',COALESCE(s.normalized_label,''))
FROM photo_data_export_item i JOIN photo_pet_detection pd ON pd.library_id=i.library_id AND pd.asset_id=i.asset_id
LEFT JOIN photo_pet_detection_subject ps ON ps.library_id=pd.library_id AND ps.asset_id=pd.asset_id AND ps.detection_id=pd.id
LEFT JOIN photo_subject s ON s.id=ps.subject_id AND s.library_id=ps.library_id
WHERE i.run_id=? ORDER BY i.asset_id,pd.detection_index`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'face_region',json_object(
  'index',e.source_index,'x',e.x,'y',e.y,'width',e.width,'height',e.height,'confidence',e.source_confidence,
  'detector_id',e.source_detector_id,'detector_revision',e.source_detector_revision,'created_at',e.source_created_at,
  'subject_kind',e.source_subject_kind,'subject_label',e.source_subject_label,'subject_normalized_label',e.source_subject_normalized_label,
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_region_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id AND e.region_kind='face'
WHERE i.run_id=? ORDER BY i.asset_id,e.source_index,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'pet_region',json_object(
  'index',e.source_index,'x',e.x,'y',e.y,'width',e.width,'height',e.height,'label',e.source_label,'confidence',e.source_confidence,
  'model_id',e.source_model_id,'model_version',e.source_model_version,'created_at',e.source_created_at,
  'subject_kind',e.source_subject_kind,'subject_label',e.source_subject_label,'subject_normalized_label',e.source_subject_normalized_label,
  'source_evidence_package_fingerprint',e.source_package_fingerprint,'source_evidence_record_sequence',e.source_record_sequence)
FROM photo_data_export_item i JOIN photo_imported_region_evidence e ON e.library_id=i.library_id AND e.asset_id=i.asset_id AND e.region_kind='pet'
WHERE i.run_id=? ORDER BY i.asset_id,e.source_index,e.imported_at,e.source_package_fingerprint,e.source_record_sequence`,
		`INSERT INTO photo_data_export_record(run_id,library_id,asset_key,record_kind,payload_json)
SELECT ?,i.library_id,'sha256:'||i.expected_sha256,'album',json_object('label',al.label,'normalized_label',al.label_key,'added_at',aa.added_at)
FROM photo_data_export_item i JOIN photo_album_asset aa ON aa.library_id=i.library_id AND aa.asset_id=i.asset_id
JOIN photo_album al ON al.id=aa.album_id AND al.library_id=aa.library_id
WHERE i.run_id=? ORDER BY i.asset_id,al.label_key`,
	}
	var total int64
	for _, statement := range statements {
		result, err := tx.ExecContext(ctx, statement, runID, runID)
		if err != nil {
			return 0, fmt.Errorf("photo library: snapshot export relationships: %w", err)
		}
		count, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		total += count
	}
	return total, nil
}

func (r *SQLRepository) GetPhotoDataExportConfiguration(ctx context.Context, owner, libraryID, runID string) (json.RawMessage, error) {
	var configuration string
	var snapshotVersion int
	err := r.db.QueryRowContext(ctx, `SELECT r.configuration_json,r.catalog_snapshot_version
FROM photo_data_export_run r JOIN photo_library l ON l.id=r.library_id
WHERE l.owner_key=? AND r.library_id=? AND r.id=?`, owner, libraryID, runID).Scan(&configuration, &snapshotVersion)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if snapshotVersion != 1 || configuration == "" || !json.Valid([]byte(configuration)) {
		return nil, ErrDataExportSnapshotUnavailable
	}
	return json.RawMessage(configuration), nil
}

// The v1 transfer wire format accepts up to 2 KiB of decoded JSON.
// Bound the encoded cursor before the shared decoder allocates.
const maxTransferCursor = (2048*8 + 5) / 6

const exportRuns = `SELECT r.id,r.library_id,r.format_version,r.catalog_snapshot_version,
 r.record_count,r.status,r.library_name,r.timezone,r.total_count,r.created_at
 FROM photo_data_export_run r JOIN photo_library l ON l.id=r.library_id
 WHERE l.owner_key=? AND r.library_id=?`

func readExportRun(row rowScanner) (PhotoDataExportRun, error) {
	var run PhotoDataExportRun
	var created string
	err := row.Scan(&run.ID, &run.LibraryID, &run.FormatVersion, &run.CatalogSnapshotVersion, &run.RecordCount, &run.Status, &run.LibraryName, &run.Timezone, &run.Total, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return run, ErrNotFound
	}
	if err != nil {
		return run, err
	}
	run.CreatedAt, err = time.Parse(timestampFormat, created)
	return run, err
}

func (r *SQLRepository) GetPhotoDataExport(ctx context.Context, owner, library, id string) (PhotoDataExportRun, error) {
	return readExportRun(r.db.QueryRowContext(ctx, exportRuns+" AND r.id=?", owner, library, id))
}

func (r *SQLRepository) ListPhotoDataExports(ctx context.Context, owner, library string, limit int, raw string) ([]PhotoDataExportRun, string, error) {
	if limit < 1 || limit > maxPageSize {
		return nil, "", ErrInvalid
	}
	var pos dataExportRunCursor
	query, args := exportRuns, []any{owner, library}
	if raw != "" {
		if !readCatalogCursor(raw, maxTransferCursor, &pos) || pos.Version != 1 || pos.LibraryID != library || pos.ID == "" || !validFolderTimestamp(pos.CreatedAt) {
			return nil, "", ErrInvalidCursor
		}
		query += " AND (r.created_at,r.id)<(?,?)"
		args = append(args, pos.CreatedAt, pos.ID)
	}
	cursor := func(last PhotoDataExportRun) string {
		return encodeCatalogCursor(dataExportRunCursor{Version: 1, LibraryID: library, CreatedAt: last.CreatedAt.Format(timestampFormat), ID: last.ID})
	}
	return libraryPage(ctx, r.db, limit, maxPageSize, readExportRun, cursor, query+" ORDER BY r.created_at DESC,r.id DESC", args...)
}

func readExportRecord(row rowScanner) (PhotoDataExportRecord, error) {
	var record PhotoDataExportRecord
	var payload []byte
	if err := row.Scan(&record.sequence, &record.AssetKey, &record.Kind, &payload); err != nil {
		return record, err
	}
	if !json.Valid(payload) {
		return record, ErrConfigurationExportInconsistent
	}
	record.Payload = payload
	return record, nil
}

func (r *SQLRepository) ListPhotoDataExportRecords(ctx context.Context, owner, library, id string, limit int, raw string) ([]PhotoDataExportRecord, string, error) {
	if err := r.requireExportPage(ctx, owner, library, id, limit, true); err != nil {
		return nil, "", err
	}
	var pos dataExportRecordCursor
	if raw != "" && (!readCatalogCursor(raw, maxTransferCursor, &pos) || pos.Version != 1 || pos.LibraryID != library || pos.RunID != id || pos.Sequence < 1) {
		return nil, "", ErrInvalidCursor
	}
	cursor := func(last PhotoDataExportRecord) string {
		return encodeCatalogCursor(dataExportRecordCursor{Version: 1, LibraryID: library, RunID: id, Sequence: last.sequence})
	}
	return libraryPage(ctx, r.db, limit, maxPageSize, readExportRecord, cursor, `SELECT rec.sequence,rec.asset_key,rec.record_kind,rec.payload_json
 FROM photo_data_export_record rec JOIN photo_data_export_run r ON r.id=rec.run_id AND r.library_id=rec.library_id
 JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=? AND r.id=? AND rec.sequence>?
 ORDER BY rec.sequence`, owner, library, id, pos.Sequence)
}

func (r *SQLRepository) requireExportPage(ctx context.Context, owner, library, id string, limit int, relationships bool) error {
	if limit < 1 || limit > maxPageSize {
		return ErrInvalid
	}
	run, err := r.GetPhotoDataExport(ctx, owner, library, id)
	if err != nil {
		return err
	}
	if relationships && run.CatalogSnapshotVersion != 1 {
		return ErrDataExportSnapshotUnavailable
	}
	return nil
}

const exportItems = `SELECT i.asset_id,i.expected_sha256,i.size_bytes,i.media_kind,i.media_type,i.format,
 i.width,i.height,i.orientation,i.metadata_json,i.capture_time_utc,i.imported_at,i.relative_path,i.lifecycle_state,i.private
 FROM photo_data_export_item i JOIN photo_data_export_run r ON r.id=i.run_id AND r.library_id=i.library_id
 JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=? AND r.id=?`

func readExportItem(row rowScanner) (PhotoDataExportItem, error) {
	var item PhotoDataExportItem
	var metadata []byte
	var imported string
	err := row.Scan(&item.AssetID, &item.ExpectedSHA256, &item.SizeBytes, &item.MediaKind, &item.MediaType, &item.Format, &item.Width,
		&item.Height, &item.Orientation, &metadata, &item.CaptureTimeUTC, &imported, &item.RelativePath, &item.LifecycleState, &item.Private)
	if errors.Is(err, sql.ErrNoRows) {
		return item, ErrNotFound
	}
	if err != nil {
		return item, err
	}
	item.MetadataJSON = metadata
	item.ImportedAt, err = time.Parse(timestampFormat, imported)
	return item, err
}

func (r *SQLRepository) GetPhotoDataExportItem(ctx context.Context, owner, library, id, asset string) (PhotoDataExportItem, error) {
	return readExportItem(r.db.QueryRowContext(ctx, exportItems+" AND i.asset_id=?", owner, library, id, asset))
}

func (r *SQLRepository) ListPhotoDataExportItems(ctx context.Context, owner, library, id string, limit int, raw string) ([]PhotoDataExportItem, string, error) {
	if err := r.requireExportPage(ctx, owner, library, id, limit, false); err != nil {
		return nil, "", err
	}
	var pos dataExportItemCursor
	if raw != "" && (!readCatalogCursor(raw, maxTransferCursor, &pos) || pos.Version != 1 || pos.LibraryID != library || pos.RunID != id || pos.AssetID == "") {
		return nil, "", ErrInvalidCursor
	}
	cursor := func(last PhotoDataExportItem) string {
		return encodeCatalogCursor(dataExportItemCursor{Version: 1, LibraryID: library, RunID: id, AssetID: last.AssetID})
	}
	return libraryPage(ctx, r.db, limit, maxPageSize, readExportItem, cursor, exportItems+" AND i.asset_id>? ORDER BY i.asset_id", owner, library, id, pos.AssetID)
}

func (r *SQLRepository) DeletePhotoDataExport(ctx context.Context, owner, libraryID, runID string) error {
	return r.writeLibrary(ctx, owner, libraryID, func(tx *sql.Tx) error {
		n, err := changedRows(tx.ExecContext(ctx, "DELETE FROM photo_data_export_run WHERE id=? AND library_id=?", runID, libraryID))
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return recordLibraryAudit(ctx, tx, libraryID, "photo_data_export_snapshot_deleted", runID, "", 0, "metadata_only")
	})
}
