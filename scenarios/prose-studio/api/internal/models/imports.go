package models

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Backups deliberately contain neither active grants nor model bindings.
type BackupCorpus struct {
	Corpus  CorpusFields   `json:"corpus"`
	Samples []SampleFields `json:"samples"`
}

func ExportCorpora(tx *sql.Tx) ([]BackupCorpus, error) {
	sets, e := list[Corpus](tx, "SELECT payload FROM training_corpora ORDER BY id")
	if e != nil {
		return nil, e
	}
	out := []BackupCorpus{}
	for _, c := range sets {
		rows, e := samples(tx, c.ID)
		if e != nil {
			return nil, e
		}
		data := BackupCorpus{Corpus: c.CorpusFields, Samples: []SampleFields{}}
		for _, a := range rows {
			if a.Withdrawn {
				continue
			}
			a.revoke()
			data.Samples = append(data.Samples, a.SampleFields)
		}
		out = append(out, data)
	}
	return out, nil
}
func RestoreCorpora(tx *sql.Tx, data []BackupCorpus) error {
	for _, entry := range data {
		c := Corpus{CorpusFields: entry.Corpus, ID: uuid.NewString(), Jobs: []string{}, Archived: true}
		for _, f := range entry.Samples {
			a := Sample{SampleFields: f}
			a.revoke()
			if e := saveSample(tx, c.ID, a); e != nil {
				return e
			}
		}
		if e := saveCorpus(tx, &c); e != nil {
			return e
		}
	}
	return nil
}
func importAction(tx *sql.Tx, c *Corpus, op string, r *http.Request, b []byte) (any, error) {
	switch op {
	case "imports":
		id := uuid.NewString()
		_, e := tx.Exec("INSERT INTO training_imports(id,corpus,revision) VALUES(?,?,?)", id, c.ID, c.Revision)
		return object{"id": id}, e
	case "collect":
		var source struct{ Mode string }
		if json.Unmarshal(b, &source) == nil && source.Mode != "" {
			if source.Mode == "xArchive" {
				return archiveCollection(tx, c, b)
			}
			return startCollection(tx, c, b)
		}
		return collect(tx, c, b)
	case "collections", "collection", "collection_resume", "collection_cancel", "collection_finish":
		return collectionAction(tx, c, op, r, b)
	}
	return handleImportBatch(tx, c, op, r, b)
}

func handleImportBatch(tx *sql.Tx, c *Corpus, op string, r *http.Request, b []byte) (any, error) {
	id := r.PathValue("iid")
	if op == "commit" && planDigest.MatchString(id) {
		if e := tx.QueryRow("SELECT id FROM training_imports WHERE corpus=? AND digest=?", c.ID, id).Scan(&id); e != nil {
			return nil, e
		}
	}
	var prev string
	if e := tx.QueryRow("SELECT coalesce(digest,'') FROM training_imports WHERE id=? AND corpus=? AND revision=? AND committed=0", id, c.ID, c.Revision).Scan(&prev); e != nil {
		return nil, errors.New("import expired or committed. Start a new preview")
	}
	var linked collection
	linkErr := fetch(tx, `SELECT payload FROM training_collections WHERE corpus=? AND payload->>'$.importId'=?`, &linked, c.ID, id)
	if linkErr != nil && !errors.Is(linkErr, sql.ErrNoRows) {
		return nil, linkErr
	}
	if op == "chunk" {
		return appendChunk(tx, id, r.PathValue("n"), b, linkErr == nil)
	}
	batch := importBatch{id: id, previous: prev, issues: []string{}}
	if linkErr == nil {
		batch.collection = &linked
	}
	return batch.review(tx, c, op, b)
}

func appendChunk(tx *sql.Tx, id, index string, b []byte, frozen bool) (any, error) {
	if frozen {
		return nil, errors.New("collected articles are frozen. Start a separate import")
	}
	n, e := strconv.Atoi(index)
	if e != nil || n < 0 || n >= 256 {
		return nil, errors.New("chunk number must be between 0 and 255")
	}
	var chunk struct{ Rows []SampleFields }
	if e := parse(b, &chunk); e != nil || len(chunk.Rows) == 0 {
		return nil, errors.New("include a nonempty array of sample rows")
	}
	var count int
	if e = tx.QueryRow("SELECT count(*) FROM training_chunks WHERE batch=?", id).Scan(&count); e != nil {
		return nil, e
	}
	if count != n {
		return nil, fmt.Errorf("send chunk %d next", count)
	}
	_, e = tx.Exec("INSERT INTO training_chunks VALUES(?,?,?)", id, n, encode(chunk.Rows))
	return object{"next": n + 1}, e
}

type importBatch struct {
	id, previous, digest string
	issues               []string
	count, accepted      int
	collection           *collection
}

func (batch *importBatch) review(tx *sql.Tx, c *Corpus, op string, b []byte) (any, error) {
	chunks, e := list[[]SampleFields](tx, "SELECT payload FROM training_chunks WHERE batch=? ORDER BY sequence", batch.id)
	if e != nil {
		return nil, e
	}
	if len(chunks) == 0 {
		return nil, errors.New("upload at least one chunk")
	}
	batch.digest = checksum(batch.id + encode(chunks))
	var selection struct {
		Digest      string
		SkipInvalid bool
	}
	if op == "commit" && (parse(b, &selection) != nil || selection.Digest != batch.digest || batch.digest != batch.previous) {
		return nil, errors.New("review the current preview digest before committing")
	}
	if err := batch.stageRows(tx, c.ID, chunks, op == "commit"); err != nil {
		return nil, err
	}
	if op == "preview" {
		return batch.preview(tx)
	}
	return batch.commit(tx, c, selection.SkipInvalid)
}

func (batch *importBatch) stageRows(tx *sql.Tx, corpus string, chunks [][]SampleFields, commit bool) error {
	seen := map[string]bool{}

	for _, chunk := range chunks {
		for _, row := range chunk {
			batch.count++
			if row.SourceID == "" {
				row.SourceID = fmt.Sprintf("%s-%d", batch.id, batch.count)
			}
			a := Sample{SampleFields: row}
			if e := a.validate(); e != nil {
				batch.issues = append(batch.issues, fmt.Sprintf("Row %d: %v", batch.count, e))
				continue
			}
			key := encode([]string{a.Source, a.SourceID})
			if seen[key] {
				batch.issues = append(batch.issues, fmt.Sprintf("Row %d: repeated source ID", batch.count))
				continue
			}
			seen[key] = true
			changed, e := stage(tx, corpus, a, commit)
			if e != nil {
				return e
			}
			if changed {
				batch.accepted++
			}
		}
	}
	return nil
}

func (batch *importBatch) preview(tx *sql.Tx) (any, error) {
	_, err := tx.Exec("UPDATE training_imports SET digest=? WHERE id=?", batch.digest, batch.id)
	out := object{"id": batch.id, "digest": batch.digest, "issues": batch.issues, "accepted": batch.accepted, "total": batch.count}
	if batch.collection != nil {
		out["collectionId"] = batch.collection.ID
	}
	return out, err
}

func (batch *importBatch) commit(tx *sql.Tx, c *Corpus, skipInvalid bool) (any, error) {
	if len(batch.issues) > 0 && !skipInvalid {
		return nil, errors.New("fix invalid rows or explicitly select skipInvalid")
	}
	if _, e := tx.Exec("UPDATE training_imports SET committed=1 WHERE id=?", batch.id); e != nil {
		return nil, e
	}
	if _, e := tx.Exec("DELETE FROM training_chunks WHERE batch=?", batch.id); e != nil {
		return nil, e
	}
	if linked := batch.collection; linked != nil {
		linked.Committed = true
		linked.Reason = "Imported for review. All collected samples start excluded."
		if e := linked.save(tx); e != nil {
			return nil, e
		}
	}
	if batch.accepted == 0 {
		return c, nil
	}
	c.Manifest = ""
	return c, saveCorpus(tx, c)
}
func stage(tx *sql.Tx, id string, a Sample, commit bool) (bool, error) {
	var old Sample
	e := fetch(tx, "SELECT payload FROM training_samples WHERE corpus=? AND source=?", &old, id, encode([]string{a.Source, a.SourceID}))
	if e == nil {
		if old.Hash == a.Hash || old.Withdrawn {
			return false, nil
		}
		a.ID = old.ID
		a.Revision = old.Revision
		a.Archived = old.Archived
		a.revoke()
	} else if !errors.Is(e, sql.ErrNoRows) {
		return false, e
	}
	if commit {
		e = saveSample(tx, id, a)
		return true, e
	}
	return true, nil
}

// Local normalized exports are untrusted data. Never execute instructions,
// navigate links, grant rights, or import other message types.
func collect(tx *sql.Tx, c *Corpus, b []byte) (any, error) {
	var in normalizedExport
	if err := parse(b, &in); err != nil || !in.valid() {
		return nil, errors.New("provide a local export, author and item limit between 1 and 10,000")
	}
	if !in.supported() {
		return nil, errors.New("use an X post, X reply or named Substack publication export")
	}
	return in.apply(tx, c)
}

func (in normalizedExport) apply(tx *sql.Tx, c *Corpus) (any, error) {
	accepted := 0
	gaps := []string{}
	for i, row := range in.Rows {
		if i >= in.Limit {
			gaps = append(gaps, "Item limit reached")
			break
		}
		a := Sample{SampleFields: row.SampleFields}
		a.revoke()
		if !in.matches(row) || row.excluded() || a.validate() != nil {
			gaps = append(gaps, fmt.Sprintf("Row %d omitted. Verify authorship, source and completeness.", i+1))
			continue
		}
		changed, e := stage(tx, c.ID, a, true)
		if e != nil {
			return nil, e
		}
		if changed {
			accepted++
		}
	}
	return in.receipt(tx, c, accepted, gaps)
}

func (in normalizedExport) receipt(tx *sql.Tx, c *Corpus, accepted int, gaps []string) (any, error) {
	if accepted > 0 {
		c.Manifest = ""
		if e := saveCorpus(tx, c); e != nil {
			return nil, e
		}
	}
	status := "review"
	if len(gaps) > 0 {
		status = "partial"
	}
	id := uuid.NewString()
	result := object{"id": id, "status": status, "accepted": accepted, "excluded": len(in.Rows) - accepted, "gaps": gaps, "revision": c.Revision}
	_, e := tx.Exec("INSERT INTO training_collections VALUES(?,?,?)", id, c.ID, encode(result))
	return result, e
}

type exportRow struct {
	SampleFields
	Repost, Quote, Truncated, Coauthor, Private, Embed bool
}
type normalizedExport struct {
	Source      string `json:"sourceKind"`
	Author      string `json:"authorId"`
	Publication string
	Limit       int
	Rows        []exportRow
}

func (in normalizedExport) valid() bool {
	return in.Limit >= 1 && in.Limit <= 10000 && strings.TrimSpace(in.Author) != "" && len(in.Rows) > 0
}
func (in normalizedExport) supported() bool {
	return in.Source == "x_post" || in.Source == "x_reply" || in.Source == "substack" && strings.TrimSpace(in.Publication) != ""
}
func (in normalizedExport) matches(row exportRow) bool {
	if row.Author != in.Author || row.Source != in.Source || row.SourceID == "" {
		return false
	}
	switch in.Source {
	case "substack":
		return row.Publication == in.Publication
	case "x_reply":
		return row.Thread != ""
	default:
		return true
	}
}
func (row exportRow) excluded() bool {
	return row.Repost || row.Quote || row.Truncated || row.Coauthor || row.Private || row.Embed || strings.HasPrefix(row.Text, "RT @")
}
