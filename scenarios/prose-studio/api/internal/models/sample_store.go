package models

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

func (s trainingStore) apply(tx *sql.Tx, c *Corpus, op string, r *http.Request, b []byte) (any, error) {
	switch op {
	case "corpora", "samples", "export":
		return listCatalog(tx, c, op, r)
	case "show":
		return c, nil
	case "create", "update", "archive", "restore":
		return updateCorpus(tx, c, op, b)
	case "sample", "add", "edit", "remove", "recover", "withdraw":
		return changeSample(tx, c, op, r.PathValue("sid"), b)
	case "bulk":
		return bulkUsage(tx, c, b)
	case "check", "build":
		return s.buildSnapshot(tx, c, op, r)
	default:
		return importAction(tx, c, op, r, b)
	}
}

func catalogFilter(c *Corpus, op string, q url.Values) (string, []any) {
	from := " FROM training_corpora WHERE 1=1"
	args := []any{}
	if op != "corpora" {
		from = " FROM training_samples WHERE corpus=?"
		args = append(args, c.ID)
	}
	if q.Get("archived") != "true" {
		from += " AND json_extract(payload,'$.archived')=?"
		args = append(args, q.Get("archived") == "only")
	}
	if use := q.Get("use"); op != "corpora" && use != "" {
		from += " AND json_extract(payload,'$.use')=?"
		args = append(args, use)
	}
	if term := q.Get("q"); term != "" {
		if op == "corpora" {
			from += " AND instr(lower(json_extract(payload,'$.name')),lower(?))>0"
		} else {
			from += " AND instr(lower(json_extract(payload,'$.title')||' '||json_extract(payload,'$.text')),lower(?))>0"
		}
		args = append(args, term)
	}
	return from, args
}

func listCatalog(tx *sql.Tx, c *Corpus, op string, r *http.Request) (any, error) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	from, args := catalogFilter(c, op, q)
	count := c.Total
	if op == "corpora" || q.Get("q") != "" || q.Get("archived") != "" || q.Get("use") != "" {
		if e := tx.QueryRow("SELECT count(*)"+from, args...).Scan(&count); e != nil {
			return nil, e
		}
	}
	projection := catalogProjection(op, q)
	items, e := list[json.RawMessage](tx, "SELECT "+projection+from+" ORDER BY json_extract(payload,'$.updatedAt') DESC,id LIMIT ? OFFSET ?", append(args, limit, offset)...)
	return object{"items": items, "total": count, "revision": c.Revision}, e
}

func updateCorpus(tx *sql.Tx, c *Corpus, op string, b []byte) (any, error) {
	switch op {
	case "create", "update":
		if op == "create" {
			c.ID = uuid.NewString()
			if e := tx.QueryRow("SELECT count(*)%6 FROM training_corpora").Scan(&c.Art); e != nil {
				return nil, e
			}
			c.Jobs = []string{}
		}
		if e := parse(b, &c.CorpusFields); e != nil {
			return nil, e
		}
	case "archive", "restore":
		c.Archived = op == "archive"
	}
	return c, saveCorpus(tx, c)
}

func withdrawSample(tx *sql.Tx, c *Corpus, a *Sample) error {
	if e := revokeSnapshots(tx, c.ID); e != nil {
		return e
	}
	if _, e := tx.Exec("UPDATE training_bindings SET job='',receipt='' WHERE job IN (SELECT j.id FROM training_jobs j JOIN training_snapshots s ON s.manifest=j.manifest WHERE s.corpus=?)", c.ID); e != nil {
		return e
	}
	a.Withdrawn = true
	a.revoke()
	if _, e := tx.Exec("UPDATE training_snapshots SET revoked=1 WHERE corpus=?", c.ID); e != nil {
		return e
	}
	return nil
}

func (a *Sample) edit(b []byte, existing bool) error {
	old := a.SampleFields
	if e := parse(b, &a.SampleFields); e != nil {
		return e
	}
	if existing && (old.Text != a.Text || old.Author != a.Author || old.SourceID != a.SourceID || old.Source != a.Source || old.Publication != a.Publication) {
		a.revoke()
	}
	return nil
}

func changeSample(tx *sql.Tx, c *Corpus, op, sid string, b []byte) (any, error) {
	var a Sample
	if sid != "" {
		if e := fetch(tx, "SELECT payload FROM training_samples WHERE corpus=? AND id=?", &a, c.ID, sid); e != nil {
			return nil, e
		}
	}
	var err error
	switch op {
	case "sample":
		return a, nil
	case "withdraw":
		err = withdrawSample(tx, c, &a)
	case "recover", "remove":
		a.Archived = op == "remove"
	default:
		err = a.edit(b, sid != "")
	}
	if err != nil {
		return nil, err
	}
	if err = saveSample(tx, c.ID, a); err != nil {
		return nil, err
	}
	c.Manifest = ""
	return c, saveCorpus(tx, c)
}

func bulkUsage(tx *sql.Tx, c *Corpus, b []byte) (any, error) {
	var batch struct {
		IDs []string
		Use string
	}
	if e := parse(b, &batch); e != nil || len(batch.IDs) == 0 || len(batch.IDs) > 10000 {
		return nil, errors.New("select 1–10,000 samples")
	}
	for _, id := range batch.IDs {
		var a Sample
		if e := fetch(tx, "SELECT payload FROM training_samples WHERE corpus=? AND id=?", &a, c.ID, id); e != nil {
			return nil, e
		}
		a.Use = batch.Use
		if e := saveSample(tx, c.ID, a); e != nil {
			return nil, e
		}
	}
	c.Manifest = ""
	return c, saveCorpus(tx, c)
}

func (s trainingStore) buildSnapshot(tx *sql.Tx, c *Corpus, op string, r *http.Request) (any, error) {
	rows, e := samples(tx, c.ID)
	if e != nil {
		return nil, e
	}
	issues := audit(rows)
	if op == "check" {
		return object{"issues": issues, "ready": len(issues) == 0, "train": c.Train, "holdout": c.Holdout, "exclude": c.Exclude}, nil
	}
	if len(issues) > 0 {
		return nil, errors.New(issues[0])
	}
	c.Manifest, e = freeze(r.Context(), s.forge, *c, rows)
	if e != nil {
		return nil, e
	}
	if _, e = tx.Exec("INSERT INTO training_snapshots(manifest,corpus,revision,digest) VALUES(?,?,?,?)", c.Manifest, c.ID, c.Revision, checksum(encode(rows))); e != nil {
		return nil, e
	}
	return c, saveCorpus(tx, c)
}

func samples(tx *sql.Tx, id string) ([]Sample, error) {
	return list[Sample](tx, "SELECT payload FROM training_samples WHERE corpus=? ORDER BY id", id)
}
func saveCorpus(tx *sql.Tx, c *Corpus) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || len(c.Name) > 512 || c.Art < 0 || c.Art > 5 {
		return errors.New("provide a name and a valid cover")
	}
	if e := tx.QueryRow(`SELECT count(*),count(*) FILTER (WHERE json_extract(payload,'$.use')='train'),count(*) FILTER (WHERE json_extract(payload,'$.use')='holdout') FROM training_samples WHERE corpus=? AND json_extract(payload,'$.archived')=0`, c.ID).Scan(&c.Total, &c.Train, &c.Holdout); e != nil {
		return e
	}
	c.Exclude = c.Total - c.Train - c.Holdout
	c.Revision++
	c.Updated = now()
	_, e := tx.Exec("INSERT INTO training_corpora VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,payload=excluded.payload", c.ID, c.Revision, encode(c))
	return e
}
func (a *Sample) revoke() { a.Use = "exclude"; a.Rights = "unknown"; a.Local = false; a.Evidence = "" }
func (a *Sample) validate() error {
	a.Text = strings.TrimSpace(strings.ReplaceAll(a.Text, "\r\n", "\n"))
	if a.Text == "" || strings.ContainsAny(a.Text, "\x00\ufffd") {
		return errors.New("provide nonempty UTF-8 text without binary data")
	}
	a.Hash = checksum(strings.Join(strings.Fields(a.Text), " "))
	if a.Source == "" {
		a.Source = "manual"
	}
	if a.SourceID == "" {
		a.SourceID = uuid.NewString()
	}
	if a.Use == "" {
		a.Use = "exclude"
	}
	if a.Rights == "" {
		a.Rights = "unknown"
	}
	return a.checkPermission()
}

func (a *Sample) checkPermission() error {
	switch a.Rights {
	case "own", "permission", "unknown", "mixed", "ai":
	default:
		return errors.New("unsupported rights declaration")
	}
	switch a.Use {
	case "exclude":
	case "train", "holdout":
		if a.Withdrawn || !a.Local || strings.TrimSpace(a.Author) == "" || strings.TrimSpace(a.Evidence) == "" || (a.Rights != "own" && a.Rights != "permission") {
			return errors.New("record author, declaration or permission evidence and local use before including this sample")
		}
	default:
		return errors.New("choose train, holdout or exclude")
	}
	return nil
}
func saveSample(tx *sql.Tx, id string, a Sample) error {
	if e := a.validate(); e != nil {
		return e
	}
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	a.Revision++
	a.Updated = now()
	raw := encode(a)
	if _, e := tx.Exec("INSERT INTO training_history VALUES(?,?,?,?,?)", id, a.ID, a.Revision, raw, a.Updated); e != nil {
		return e
	}
	_, e := tx.Exec("INSERT INTO training_samples VALUES(?,?,?,?,?) ON CONFLICT(corpus,id) DO UPDATE SET source=excluded.source,revision=excluded.revision,payload=excluded.payload", id, a.ID, encode([]string{a.Source, a.SourceID}), a.Revision, raw)
	return e
}

func catalogProjection(op string, q url.Values) string {
	projection := "payload"
	if op == "export" {
		projection = "json_remove(payload,'$.evidence')"
		if q.Get("text") != "true" {
			projection = "json_remove(payload,'$.evidence','$.text')"
		}
	}
	return projection
}
