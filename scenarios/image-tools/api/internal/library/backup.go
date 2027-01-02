package library

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"strings"

	"image-tools/internal/storage"
)

// A backup is a portable record of authored data, not a database dump.
// Permissions, policy switches, jobs, biometric observations, search indexes
// and transient model caches are deliberately outside this format. The SQL,
// columns and dependency order are always defined here, never by the archive.
const archiveCatalog = "catalog-v1.jsonl"

const pictures = "SELECT id FROM step_picture WHERE owner_key=?2 AND ((kind='tool' AND photo_id='') OR photo_id IN (SELECT id FROM photo_asset WHERE library_id=?1))"
const revisions = "SELECT id FROM step_revision WHERE picture_id IN (" + pictures + ")"
const picks = "owner_key=?2 AND revision_id IN (" + revisions + ")"

type archiveTable struct{ name, fields, where string }

var backupTables = []archiveTable{
	{"photo_source_folder", "id library_id label settings_json created_at updated_at removed_at", ""},
	{"photo_album", "id library_id label label_key created_at updated_at", ""},
	{"photo_subject", "id library_id kind label normalized_label created_at", ""},
	{"photo_tag", "id library_id label normalized_label created_at", ""},
	{"photo_saved_search", "id library_id label label_key query_text sort_order subject_id review_filters_json structural_filters_json created_at updated_at", ""},
	{"photo_asset", "id library_id sha256 media_kind media_type format width height exif_orientation size_bytes blob_ref metadata_json lifecycle_state trashed_at imported_at original_path replaces_asset_id private facts_json", ""},
	{"photo_asset_location", "id library_id source_folder_id asset_id relative_path source_modified_at imported_at", ""},
	{"photo_asset_review", "library_id asset_id rating favorite review_state note updated_at", ""},
	{"photo_album_asset", "album_id library_id asset_id added_at", ""},
	{"photo_asset_subject", "library_id asset_id subject_id assignment_source created_at", ""},
	// Preserve the chosen photo. Region geometry never leaves the catalog.
	{"photo_subject_cover", "library_id asset_id subject_id", ""},
	{"photo_asset_tag", "library_id asset_id tag_id assignment_source confidence model_id review_state created_at removed_at", ""},
	{"photo_asset_category_override", "library_id asset_id categories_json updated_at", ""},
	{"step_picture", "id owner_key photo_id kind head updated_at", "id IN (" + pictures + ")"},
	{"step_revision", "id picture_id parent_id definition created_at", "id IN (" + revisions + ")"},
	{"step_run", "revision_id status result_ref", "revision_id IN (" + revisions + ")"},
	{"step_result", "owner_key recipe ref job_id model seed created_at cover", "owner_key=?2 AND recipe IN (SELECT recipe FROM step_pick WHERE " + picks + ")"},
	{"step_pick", "revision_id step_id owner_key recipe", picks},
	{"step_alias", "picture_id owner_key name archived", "owner_key=?2 AND picture_id IN (" + pictures + ")"},
	{"step_binding", "revision_id choices", "revision_id IN (" + revisions + ")"},
	{"step_annotation", "revision_id value", "revision_id IN (" + revisions + ")"},
}

type archiveSpec struct {
	cols   []string
	insert string
}

var archiveSpecs = func() map[string]archiveSpec {
	out := map[string]archiveSpec{}
	for _, table := range backupTables {
		cols := strings.Fields(table.fields)
		out[table.name] = archiveSpec{cols, "INSERT INTO " + table.name + "(" + strings.Join(cols, ",") + ") VALUES (?" + strings.Repeat(",?", len(cols)-1) + ")"}
	}
	return out
}()

type archiveRow struct {
	Table  string         `json:"table"`
	Fields map[string]any `json:"fields"`
}

func (s archiveRow) text(key string) string {
	value, _ := s.Fields[key].(string)
	return value
}

type referenceMapper func(string) (string, error)

func (s archiveRow) references(restoreLibrary string, mapRef referenceMapper) error {
	switch s.Table {
	case "photo_asset":
		return mapRef.field(s.Fields, "blob_ref")
	case "step_result":
		return mapRef.field(s.Fields, "ref")
	case "step_run":
		return mapRef.field(s.Fields, "result_ref")
	case "step_revision":
		return s.remap("definition", restoreLibrary, mapRef)
	case "step_binding":
		return s.remap("choices", restoreLibrary, mapRef)
	}
	return nil
}

func (mapRef referenceMapper) field(fields map[string]any, key string) error {
	ref, ok := fields[key].(string)
	if !ok {
		return ErrInvalid
	}
	if ref == "" {
		return nil
	}
	mapped, err := mapRef(ref)
	if err == nil {
		fields[key] = mapped
	}
	return err
}

func (s archiveRow) remap(field, lib string, mapRef referenceMapper) error {
	var value any
	dec := json.NewDecoder(strings.NewReader(s.text(field)))
	dec.UseNumber()
	if dec.Decode(&value) != nil || value == nil || dec.Decode(new(any)) != io.EOF {
		return ErrInvalid
	}
	if err := mapRef.walk(value, lib); err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err == nil {
		s.Fields[field] = string(raw)
	}
	return err
}

func restoredRecipe(library, recipe string) string {
	return "restored/" + library + "/" + digestOf([]byte(recipe))
}

// The trash query follows these same JSON fields. A malformed reference
// must never bypass either identity mapping or the live reference check.
func (mapRef referenceMapper) walk(v any, lib string) error {
	switch fields := v.(type) {
	case []any:
		for _, child := range fields {
			if err := mapRef.walk(child, lib); err != nil {
				return err
			}
		}
	case map[string]any:
		for key := range fields {
			if err := mapRef.member(fields, key, lib); err != nil {
				return err
			}
		}
	}
	return nil
}

func (mapRef referenceMapper) member(fields map[string]any, key, lib string) error {
	switch {
	case key == "recipe" && lib != "":
		recipe, ok := fields[key].(string)
		if !ok {
			return ErrInvalid
		}
		if recipe != "" {
			fields[key] = restoredRecipe(lib, recipe)
		}
		return nil
	case key == "ref" || strings.HasSuffix(key, "_ref"):
		return mapRef.field(fields, key)
	default:
		return mapRef.walk(fields[key], lib)
	}
}

func (h *HTTPHandler) writeBackup(ctx context.Context, w io.Writer, owner, library string) error {
	// The read transaction lasts for the catalog only. Holding it while
	// streaming gigabytes of media would pin the WAL and block linked reads.
	archive := zip.NewWriter(w)
	catalog, err := archive.Create(archiveCatalog)
	if err != nil {
		return err
	}
	refs := map[string]string{}
	if err = h.repository.writeCatalog(ctx, json.NewEncoder(catalog), owner, library, refs); err != nil {
		return err
	}
	for key, expected := range refs {
		if err := h.writeMember(ctx, archive, key, expected); err != nil {
			return err
		}
	}
	// Only publish a complete central directory on success.
	return archive.Close()
}

func (h *HTTPHandler) writeMember(ctx context.Context, archive *zip.Writer, key, expected string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	src, _, err := h.blobs.Get(ctx, key)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(src, maxPhotoAssetBytes+1))
	src.Close()
	if err != nil {
		return err
	}
	sha := digestOf(raw)
	if len(raw) == 0 || len(raw) > maxPhotoAssetBytes || expected != "" && sha != expected {
		return ErrInvalid
	}
	entry, err := archive.CreateHeader(&zip.FileHeader{Name: "media/" + digestOf([]byte(key)) + "/" + sha, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = entry.Write(raw)
	return err
}

func (r *SQLRepository) writeCatalog(ctx context.Context, enc *json.Encoder, owner, library string, refs map[string]string) error {
	tx, err := r.db.(sqlTransactor).BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = requireLibraryOwner(ctx, tx, owner, library); err != nil {
		return err
	}
	for _, t := range backupTables {
		if err := t.export(ctx, tx, library, owner, enc, refs); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (t archiveTable) export(ctx context.Context, tx *sql.Tx, library, owner string, enc *json.Encoder, refs map[string]string) error {
	where, args := t.where, []any{library, owner}
	if where == "" {
		where = "library_id=?1"
		args = args[:1]
	}
	cols := archiveSpecs[t.name].cols
	rows, err := tx.QueryContext(ctx, "SELECT "+strings.Join(cols, ",")+" FROM "+t.name+" WHERE "+where, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	values, targets := make([]any, len(cols)), make([]any, len(cols))
	for i := range values {
		targets[i] = &values[i]
	}
	for rows.Next() {
		if err = rows.Scan(targets...); err != nil {
			return err
		}
		row := archiveRow{Table: t.name, Fields: make(map[string]any, len(cols))}
		for i, k := range cols {
			row.Fields[k] = values[i]
		}
		err = row.references("", row.collect(refs))
		if err != nil {
			return err
		}
		if err = enc.Encode(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (row archiveRow) collect(refs map[string]string) referenceMapper {
	return func(key string) (string, error) {
		if !storage.CanReadArtifact(key) {
			return "", ErrInvalid
		}
		if _, ok := refs[key]; !ok {
			refs[key] = row.text("sha256")
		}
		return key, nil
	}
}
