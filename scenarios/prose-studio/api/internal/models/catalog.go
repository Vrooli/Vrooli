package models

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// A Studio DB is scoped to one installation owner. No client-supplied tenant,
// actor, or permission flags are used to choose the storage boundary.
const Schema = ServingSchema + `
CREATE TABLE IF NOT EXISTS training_corpora(id TEXT PRIMARY KEY, revision INTEGER NOT NULL, payload TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS training_samples(corpus TEXT NOT NULL,id TEXT NOT NULL,source TEXT NOT NULL,revision INTEGER NOT NULL,payload TEXT NOT NULL, PRIMARY KEY(corpus,id), UNIQUE(corpus,source));
CREATE INDEX IF NOT EXISTS training_latest ON training_samples(corpus,json_extract(payload,'$.archived'),json_extract(payload,'$.updatedAt') DESC,id);
CREATE INDEX IF NOT EXISTS training_split ON training_samples(corpus,json_extract(payload,'$.archived'),json_extract(payload,'$.use'),json_extract(payload,'$.updatedAt') DESC,id);
CREATE TABLE IF NOT EXISTS training_history(corpus TEXT,id TEXT,revision INTEGER,payload TEXT, recorded TEXT,PRIMARY KEY(corpus,id,revision));
CREATE TABLE IF NOT EXISTS training_actions(key TEXT PRIMARY KEY, digest TEXT NOT NULL, response TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS training_imports(id TEXT PRIMARY KEY, corpus TEXT, revision INTEGER, digest TEXT, committed INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS training_chunks(batch TEXT, sequence INTEGER,payload TEXT,PRIMARY KEY(batch,sequence));
CREATE TABLE IF NOT EXISTS training_collections(id TEXT PRIMARY KEY,corpus TEXT,payload TEXT);
CREATE INDEX IF NOT EXISTS training_collection_set ON training_collections(corpus);
CREATE TABLE IF NOT EXISTS training_collection_pages(collection TEXT,source TEXT,sample TEXT,PRIMARY KEY(collection,source));
CREATE TABLE IF NOT EXISTS training_snapshots(manifest TEXT PRIMARY KEY,corpus TEXT,revision INTEGER,digest TEXT,revoked INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS training_readings(job TEXT, digest TEXT, case_id TEXT, swap INTEGER, vote TEXT, PRIMARY KEY(job,digest,case_id));
CREATE TABLE IF NOT EXISTS training_followups(job TEXT PRIMARY KEY,state TEXT,reason TEXT,observed TEXT,next_check INTEGER);
CREATE TABLE IF NOT EXISTS training_jobs(id TEXT PRIMARY KEY,manifest TEXT,plan TEXT,submitted TEXT,receipt TEXT);
`

type CorpusFields struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Author      string `json:"authorId"`
	Source      string `json:"sourceKind"`
	Art         int    `json:"art"`
	Kind        string `json:"kind"`
}
type Corpus struct {
	CorpusFields
	ID       string   `json:"id"`
	Revision int      `json:"revision"`
	Updated  string   `json:"updatedAt"`
	Archived bool     `json:"archived"`
	Train    int      `json:"train"`
	Holdout  int      `json:"holdout"`
	Exclude  int      `json:"exclude"`
	Total    int      `json:"total"`
	Manifest string   `json:"manifest,omitempty"`
	Jobs     []string `json:"jobs"`
}
type SampleFields struct {
	Source      string   `json:"sourceKind"`
	Author      string   `json:"authorId"`
	SourceID    string   `json:"sourceId"`
	Thread      string   `json:"threadId,omitempty"`
	Title       string   `json:"title"`
	Text        string   `json:"text"`
	Use         string   `json:"use"`
	Rights      string   `json:"rights"`
	Evidence    string   `json:"evidence"`
	Local       bool     `json:"localInference"`
	Publication string   `json:"publication,omitempty"`
	Published   string   `json:"publishedAt,omitempty"`
	Language    string   `json:"language,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}
type Sample struct {
	SampleFields
	ID        string `json:"id"`
	Revision  int    `json:"revision"`
	Withdrawn bool   `json:"withdrawn"`
	Archived  bool   `json:"archived"`
	Hash      string `json:"hash"`
	Updated   string `json:"updatedAt"`
}
type object = map[string]any

func encode(v any) string      { b, _ := json.Marshal(v); return string(b) }
func checksum(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func now() string              { return time.Now().UTC().Format(time.RFC3339Nano) }
func parse(b []byte, v any) error {
	if len(b) == 0 {
		b = []byte("{}")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if !utf8.Valid(b) || !strings.HasPrefix(strings.TrimSpace(string(b)), "{") || d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("check request fields and supply one UTF-8 JSON object")
	}
	return nil
}

type trainingStore struct {
	db    *sql.DB
	forge commandRunner
}
type route struct{ ID, Method, Path, Summary string }

var Routes = []route{
	{"status", "GET", "jobs/{job}", "Read progress and queue state"},
	{"resume_status", "GET", "jobs/{job}/resume", "Inspect interrupted job recovery checks and remedy"},
	{"resume", "POST", "jobs/{job}/resume", "Queue one reviewed resume from a verified checkpoint"},
	{"cancel", "POST", "jobs/{job}/cancel", "Request cancellation and verify process exit"},
	{"receipt", "GET", "jobs/{job}/receipt", "Download a redacted job receipt"},
	{"comparison", "GET", "jobs/{job}/comparison", "Read blind held-out comparisons"},
	{"votes", "POST", "jobs/{job}/votes", "Lock a reading decision"},
	{"promote", "POST", "jobs/{job}/promote", "Check qualification for private serving"},
	{"recipes", "GET", "recipes", "Read compatible Forge training recipes"},
	{"readiness", "GET", "readiness", "Check installed bases, hardware and training prerequisites"},
	{"corpora", "GET", "corpora", "Find writing sets"},
	{"create", "POST", "corpora", "Create a writing set"},
	{"show", "GET", "corpora/{id}", "Inspect a writing set"},
	{"update", "PATCH", "corpora/{id}", "Update set details"},
	{"archive", "DELETE", "corpora/{id}", "Archive a set"},
	{"restore", "POST", "corpora/{id}/restore", "Restore a set"},
	{"samples", "GET", "corpora/{id}/samples", "Read a page of private samples"},
	{"add", "POST", "corpora/{id}/samples", "Add a writing sample"},
	{"sample", "GET", "corpora/{id}/samples/{sid}", "Inspect one sample"},
	{"edit", "PATCH", "corpora/{id}/samples/{sid}", "Revise a writing sample"},
	{"remove", "DELETE", "corpora/{id}/samples/{sid}", "Archive a writing sample"},
	{"recover", "POST", "corpora/{id}/samples/{sid}/restore", "Restore a writing sample"},
	{"withdraw", "POST", "corpora/{id}/samples/{sid}/withdraw", "Revoke permission across affected snapshots"},
	{"bulk", "POST", "corpora/{id}/bulk", "Assign selected samples to a split"},
	{"export", "GET", "corpora/{id}/export", "Export metadata or explicitly include private text"},
	{"check", "POST", "corpora/{id}/check", "Check permissions and split isolation"},
	{"build", "POST", "corpora/{id}/build", "Freeze verified training and held-out partitions"},
	{"imports", "POST", "corpora/{id}/imports", "Start a resumable import"},
	{"chunk", "PUT", "corpora/{id}/imports/{iid}/chunks/{n}", "Acknowledge a numbered import chunk"},
	{"preview", "POST", "corpora/{id}/imports/{iid}/preview", "Preview an exact import"},
	{"commit", "POST", "corpora/{id}/imports/{iid}/commit", "Commit a reviewed import"},
	{"collect", "POST", "corpora/{id}/collections", "Collect authored material from an export or one shared article"},
	{"collection_capabilities", "GET", "collections/capabilities", "Check shared Chrome authority without opening any tab"},
	{"collections", "GET", "corpora/{id}/collections", "List private collection checkpoints"},
	{"collection", "GET", "collections/{cid}", "Inspect collection counts and gaps"},
	{"collection_resume", "POST", "collections/{cid}/resume", "Read one more explicitly offered article"},
	{"collection_finish", "POST", "collections/{cid}/finish", "Freeze collected articles for private review"},
	{"collection_cancel", "POST", "collections/{cid}/cancel", "Stop reading and discard uncommitted material"},
}

func (s trainingStore) serve(op string, w http.ResponseWriter, r *http.Request, workers *collectionWorkers) {
	if op == "collection_capabilities" {
		writeJSON(w, 200, workers.capability(r.Context()))
		return
	}
	if r.PathValue("job") != "" {
		s.job(op, w, r)
		return
	}
	if op == "recipes" || op == "readiness" {
		planning(op, s.forge, w, r)
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if e != nil {
		writeError(w, 413, "send chunks smaller than 1 MiB")
		return
	}
	tx, e := s.db.BeginTx(r.Context(), nil)
	if e != nil {
		writeError(w, 503, "writing storage unavailable")
		return
	}
	defer tx.Rollback()
	s.catalogRequest(tx, w, r, op, b, workers)
}

func (s trainingStore) catalogRequest(tx *sql.Tx, w http.ResponseWriter, r *http.Request, op string, b []byte, workers *collectionWorkers) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	match := strings.Trim(r.Header.Get("If-Match"), "\"")
	hash := checksum(r.Method + " " + r.URL.RequestURI() + "\n" + match + "\n" + string(b))
	write := r.Method != "GET" && op != "check"
	if write && replayCatalogAction(tx, w, key, hash, op) {
		return
	}
	var c Corpus
	if !loadCorpusForAction(tx, w, r, op, write, match, &c) {
		return
	}
	result, err := s.apply(tx, &c, op, r, b)
	if err != nil {
		catalogError(w, result, err)
		return
	}
	if write {
		if !commitCatalogAction(tx, w, key, hash, op, result) {
			return
		}
		s.afterCatalogWrite(r, op, &c, result, workers)
	}
	writeJSON(w, 200, result)
}

// Rehydrate private previews only while their frozen rows still exist.
func replayCatalogAction(tx *sql.Tx, w http.ResponseWriter, key, hash, op string) bool {
	if key == "" || len(key) > 160 {
		writeError(w, 400, "send an Idempotency-Key")
		return true
	}
	var previous, response string
	err := tx.QueryRow("SELECT digest,response FROM training_actions WHERE key=?", key).Scan(&previous, &response)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false
	case err != nil:
		writeError(w, 503, "cannot read action receipt")
	case hash != previous:
		writeError(w, 409, "key already used with different input")
	case op == "preview":
		var preview object
		if json.Unmarshal([]byte(response), &preview) != nil || previewRows(tx, preview) != nil {
			writeError(w, 409, "preview unavailable or revoked")
			return true
		}
		writeJSON(w, 200, preview)
	default:
		writeJSON(w, 200, json.RawMessage(response))
	}
	return true
}

func loadCorpusForAction(tx *sql.Tx, w http.ResponseWriter, r *http.Request, op string, write bool, match string, c *Corpus) bool {

	if id := r.PathValue("id"); id != "" {
		if e := fetch(tx, "SELECT payload FROM training_corpora WHERE id=?", c, id); e != nil {
			writeError(w, 404, "writing set unavailable")
			return false
		}
		if write && match != strconv.Itoa(c.Revision) {
			writeJSON(w, 409, object{"error": "This set changed. Reload before editing.", "current": c, "revision": c.Revision})
			return false
		}
		if write && c.Archived && op != "restore" && op != "withdraw" {
			writeError(w, 409, "restore this set first")
			return false
		}
	}
	return true
}

func catalogError(w http.ResponseWriter, result any, err error) {
	if errors.Is(err, errCollectionConflict) {
		writeJSON(w, 409, object{"error": err.Error(), "current": result})
		return
	}

	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "record unavailable")
		return
	}
	if strings.Contains(err.Error(), "SQL") || strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "constraint") {
		writeError(w, 409, "conflicting write or duplicate source. Refresh and retry.")
		return
	}
	writeError(w, 422, err.Error())
	return
}

func commitCatalogAction(tx *sql.Tx, w http.ResponseWriter, key, hash, op string, result any) bool {
	receipt := encode(result)
	if op == "preview" {
		if err := previewRows(tx, result.(object)); err != nil {
			writeError(w, 409, "preview unavailable")
			return false
		}
	}
	if _, err := tx.Exec("INSERT INTO training_actions VALUES(?,?,?)", key, hash, receipt); err != nil || tx.Commit() != nil {
		writeError(w, 409, "refresh and retry with the same key")
		return false
	}
	return true
}

func (s trainingStore) afterCatalogWrite(r *http.Request, op string, c *Corpus, result any, workers *collectionWorkers) {
	if run, ok := result.(collection); ok {
		workers.dispatch(run)
	}
	if op == "withdraw" {
		for _, id := range c.Jobs {
			var submitted int
			if s.db.QueryRow("SELECT count(*) FROM training_jobs WHERE id=? AND submitted IS NOT NULL", id).Scan(&submitted) == nil && submitted > 0 {
				cancelQueue(r.Context(), id)
			}
		}
	}
}
func fetch(tx *sql.Tx, q string, dst any, args ...any) error {
	var raw string
	if e := tx.QueryRow(q, args...).Scan(&raw); e != nil {
		return e
	}
	return json.Unmarshal([]byte(raw), dst)
}
func list[T any](tx *sql.Tx, q string, args ...any) ([]T, error) {
	rows, e := tx.Query(q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var raw string
		var v T
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
