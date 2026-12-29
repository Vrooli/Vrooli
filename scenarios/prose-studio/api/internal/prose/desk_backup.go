package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"prose-studio/internal/models"
)

// A portable copy contains writing, its history and notes. References to
// services, sessions, executable jobs and customer identities never travel.
type record map[string]any
type LibraryCopy struct {
	Intake  *DeskNewPiece         `json:"intake,omitempty"`
	Format  string                `json:"format"`
	Tables  map[string][]record   `json:"library"`
	Corpora []models.BackupCorpus `json:"corpora"`
}

const libraryFormat = "prose-studio/library/1"

// Both SQL identifiers and the keys permitted in a file come from this list.
type libraryTable struct{ name, columns string }

var sections = []libraryTable{
	{"projects", "id,title,artwork,format,pinned,archived,unfiled,generation,updated_at"},
	{"pieces", "id,project_id,position,cut,generation,head_id,title,format,text,words,version,updated_at,brief,voice,situation,source,reviewed_id,reviewed_generation,review_note"},
	{"versions", "id,piece_id,title,format,text,label,actor,created_at,parent_id,restore_id,version,brief,voice,situation,source"},
	{"notes", "id,piece_id,revision_id,text,quote,created_at,resolved,peer_id,reason"},
	{"requests", "id,piece_id,base_id,created_at,status,payload"},
}

func ExportLibrary(ctx context.Context, tx *sql.Tx) (LibraryCopy, error) {
	data := LibraryCopy{Format: libraryFormat, Tables: map[string][]record{}}
	for _, section := range sections {
		entries, err := section.exportRows(ctx, tx)
		if err != nil {
			return data, err
		}
		data.Tables[section.name] = entries
	}
	intake, err := deskIntake(ctx, tx)
	if err != nil {
		return data, err
	}
	if len(intake.Draft) > 0 {
		if err = json.Unmarshal(intake.Draft, &data.Intake); err != nil {
			return data, err
		}
		if data.Intake != nil {
			data.Intake.RunID = ""
			data.Intake.Version = 0
		}
	}
	data.Corpora, err = models.ExportCorpora(tx)
	return data, err
}

var invalidCopy = errors.New("invalid library copy")

func RestoreLibrary(ctx context.Context, tx *sql.Tx, data LibraryCopy) error {
	if data.Format != libraryFormat || len(data.Tables) != len(sections) || data.Corpora == nil {
		return invalidCopy
	}
	refs, err := indexCopy(data.Tables)
	if err != nil {
		return err
	}
	for _, table := range sections {
		if err := table.restore(ctx, tx, data.Tables[table.name], refs); err != nil {
			return err
		}
	}
	if err := restoreIntake(ctx, tx, data); err != nil {
		return err
	}
	return models.RestoreCorpora(tx, data.Corpora)
}

func (section libraryTable) exportRows(ctx context.Context, tx *sql.Tx) ([]record, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+section.columns+" FROM desk_"+section.name+" WHERE owner=? ORDER BY rowid", deskOwner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := strings.Split(section.columns, ",")
	entries := []record{}
	for rows.Next() {
		items := make([]any, len(cols))
		args := make([]any, len(cols))
		for i := range items {
			args[i] = &items[i]
		}
		if err = rows.Scan(args...); err != nil {
			return nil, err
		}
		entry := record{}
		for i, col := range cols {
			entry[col] = items[i]
		}
		if section.name == "requests" {
			if err = exportRequest(ctx, tx, entry); err != nil {
				return nil, err
			}
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func exportRequest(ctx context.Context, tx *sql.Tx, entry record) error {
	id, ok := entry["id"].(string)
	if !ok {
		return invalidCopy
	}
	q, err := readEditorial(ctx, tx, id)
	if err != nil {
		return err
	}
	q.Token, q.RunID, q.BaseText, q.Error = "", "", "", ""
	if q.Status != "" {
		entry["status"] = q.Status
	}
	raw, err := json.Marshal(q)
	entry["payload"] = string(raw)
	return err
}

type libraryRefs struct {
	ids          map[string]map[string]string
	versionOwner map[string]string
}

// Index every ID before importing any row. A head or parent can refer to a
// version later in the file, but references cannot cross piece boundaries.
func indexCopy(tables map[string][]record) (libraryRefs, error) {
	refs := libraryRefs{map[string]map[string]string{}, map[string]string{}}
	for _, section := range sections {
		rows := tables[section.name]
		if rows == nil {
			return refs, invalidCopy
		}
		index := map[string]string{}
		for _, row := range rows {
			id, _ := row["id"].(string)
			if id == "" || index[id] != "" {
				return refs, invalidCopy
			}
			index[id] = uuid.NewString()
			if section.name == "versions" {
				refs.versionOwner[id], _ = row["piece_id"].(string)
			}
		}
		refs.ids[section.name] = index
	}
	return refs, nil
}

func (table libraryTable) restore(ctx context.Context, tx *sql.Tx, rows []record, refs libraryRefs) error {
	cols := strings.Split(table.columns, ",")
	fields, values := "owner,"+table.columns, "?"+strings.Repeat(",?", len(cols))
	switch table.name {
	case "pieces", "versions", "requests":
		fields += ",run_id"
		values += ",''"
	}
	statement := "INSERT INTO desk_" + table.name + "(" + fields + ") VALUES(" + values + ")"
	for _, row := range rows {
		if len(row) != len(cols) {
			return invalidCopy
		}
		args := []any{deskOwner}
		for _, col := range cols {
			value, err := refs.value(table.name, row, col)
			if err != nil {
				return err
			}
			args = append(args, value)
		}
		if _, err := tx.ExecContext(ctx, statement, args...); err != nil {
			return err
		}
	}
	return nil
}

var numericLimits = map[string]int64{
	"generation": 1 << 40, "reviewed_generation": 1 << 40, "position": 1 << 40, "words": 1 << 40, "version": 1 << 40,
	"pinned": 1, "archived": 1, "unfiled": 1, "cut": 1, "resolved": 1,
}

func copyNumber(value any, limit int64) (int64, error) {
	num, ok := value.(json.Number)
	if !ok {
		return 0, invalidCopy
	}
	n, err := num.Int64()
	if err != nil || n < 0 || n > limit {
		return 0, invalidCopy
	}
	return n, nil
}

func restoredStatus(status string) string {
	switch status {
	case "pending", "queued", "running":
		return "saved"
	default:
		return status
	}
}

type copyReference struct {
	table    string
	required bool
}

var copyLinks = map[string]copyReference{
	"project_id": {"projects", true}, "piece_id": {"pieces", true}, "peer_id": {"pieces", false},
	"head_id": {"versions", true}, "reviewed_id": {"versions", false}, "revision_id": {"versions", false},
	"parent_id": {"versions", false}, "restore_id": {"versions", false}, "base_id": {"versions", true},
}

func (refs libraryRefs) value(table string, row record, key string) (any, error) {
	if limit, ok := numericLimits[key]; ok {
		return copyNumber(row[key], limit)
	}
	v, ok := row[key].(string)
	if !ok {
		return nil, invalidCopy
	}
	piece, _ := row["piece_id"].(string)
	if table == "pieces" {
		piece, _ = row["id"].(string)
	}
	switch key {
	case "id":
		return refs.ids[table][v], nil
	case "status":
		return restoredStatus(v), nil
	case "payload":
		return refs.request(row, piece, v)
	}
	if link, ok := copyLinks[key]; ok {
		return refs.resolve(link, piece, v)
	}
	return v, nil
}

func (refs libraryRefs) resolve(link copyReference, piece, v string) (string, error) {
	if v == "" && !link.required {
		return "", nil
	}
	mapped := refs.ids[link.table][v]
	if mapped == "" || (link.table == "versions" && refs.versionOwner[v] != piece) {
		return "", invalidCopy
	}
	return mapped, nil
}

func (refs libraryRefs) request(row record, piece, payload string) (string, error) {
	var q EditorialRequest
	if json.Unmarshal([]byte(payload), &q) != nil {
		return "", invalidCopy
	}
	id, _ := row["id"].(string)
	base, _ := row["base_id"].(string)
	status, _ := row["status"].(string)
	q.ID, q.PieceID, q.BaseID = refs.ids["requests"][id], refs.ids["pieces"][piece], refs.ids["versions"][base]
	q.Token, q.RunID, q.Status = "", "", restoredStatus(status)
	result, err := refs.resolve(copyReference{"versions", false}, piece, q.ResultID)
	if err != nil {
		return "", err
	}
	q.ResultID = result
	raw, err := json.Marshal(q)
	return string(raw), err
}

func restoreIntake(ctx context.Context, tx *sql.Tx, data LibraryCopy) error {
	if data.Intake != nil {
		draft := *data.Intake
		draft.RunID = ""
		draft.Version = 0
		if strings.TrimSpace(draft.Title) == "" {
			draft.Title = "Unfinished draft"
		}
		now := deskNow()
		id, err := createDeskProject(ctx, tx, DeskNewProject{Title: draft.Title, Format: draft.Format}, now, true)
		if err != nil {
			return err
		}
		if _, err = insertDeskPiece(ctx, tx, id, draft, 0, now); err != nil {
			return err
		}
	}
	return nil
}
