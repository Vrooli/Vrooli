package library

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/google/uuid"
)

// Catalog IDs are global. A fresh installation keeps the original links.
// Alongside an existing catalog, translate IDs within one new namespace.
// Named UUIDs also handle forward references without retaining the entire
// archive or looking up every individual photo in the existing database.
type restoreIDs struct {
	namespace uuid.UUID
	aliases   map[string]string
}

func destinationIDs(ctx context.Context, tx *sql.Tx, lib string) (restoreIDs, error) {
	var shared bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM photo_library WHERE id<>?)
	    OR EXISTS(SELECT 1 FROM step_picture)`, lib).Scan(&shared)
	if err != nil || !shared {
		return restoreIDs{}, err
	}
	return restoreIDs{namespace: uuid.New(), aliases: map[string]string{}}, nil
}

var restoreRelations = map[string]string{
	"asset_id": "photo_asset", "replaces_asset_id": "photo_asset", "photo_id": "photo_asset",
	"album_id": "photo_album", "tag_id": "photo_tag", "subject_id": "photo_subject",
	"source_folder_id": "photo_source_folder", "picture_id": "step_picture",
	"head": "step_revision", "revision_id": "step_revision", "parent_id": "step_revision",
}

func (ids restoreIDs) key(table, id string) string {
	return uuid.NewSHA1(ids.namespace, []byte(table+"/"+id)).String()
}

func (ids restoreIDs) translate(ctx context.Context, tx *sql.Tx, s *restoreState, row archiveRow) error {
	if ids.namespace == uuid.Nil {
		return nil
	}
	for column, value := range row.Fields {
		table := restoreRelations[column]
		if column == "id" {
			table = row.Table
		}
		if id, ok := value.(string); table != "" && ok && id != "" {
			row.Fields[column] = ids.key(table, id)
		}
	}
	switch row.Table {
	case "photo_saved_search":
		return ids.document(row, "structural_filters_json", "")
	case "step_revision":
		return ids.document(row, "definition", "")
	case "step_alias":
		return ids.alias(ctx, tx, s.owner, row)
	case "step_annotation":
		if alias := ids.aliases[s.parents[row.text("revision_id")]]; alias != "" {
			return ids.document(row, "value", alias)
		}
	}
	return nil
}

// A saved tool's slug is unique across the owner's libraries. Keep both tools
// usable without changing the original slug or its history.
func (ids restoreIDs) alias(ctx context.Context, tx *sql.Tx, owner string, row archiveRow) error {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM step_alias WHERE owner_key=? AND name=? AND archived=0)`, owner, row.text("name")).Scan(&exists)
	if err != nil || !exists {
		return err
	}
	id := row.text("picture_id")
	if len(id) < 8 {
		return ErrInvalid
	}
	name := row.text("name") + "-" + id[:8]
	ids.aliases[id] = name
	row.Fields["name"] = name
	return nil
}

// Only translate the declared top-level keys. The rest of the document may
// contain user text, decimal parameters and step-local IDs.
func (ids restoreIDs) document(row archiveRow, field, alias string) error {
	var payload map[string]json.RawMessage
	if json.Unmarshal([]byte(row.text(field)), &payload) != nil || payload == nil {
		return ErrInvalid
	}
	put := func(key, value string) { payload[key], _ = json.Marshal(value) }
	var references []string
	switch field {
	case "definition":
		put("id", row.text("picture_id"))
		put("revision", row.text("id"))
		references = []string{"photo_id"}
	case "value":
		if payload["id"] != nil {
			put("id", alias)
		}
	case "structural_filters_json":
		references = []string{"album_id", "subject_id"}
	}
	for _, key := range references {
		if payload[key] == nil {
			continue
		}
		var id string
		if json.Unmarshal(payload[key], &id) != nil {
			return ErrInvalid
		}
		if id != "" {
			put(key, ids.key(restoreRelations[key], id))
		}
	}
	raw, err := json.Marshal(payload)
	row.Fields[field] = string(raw)
	return err
}
