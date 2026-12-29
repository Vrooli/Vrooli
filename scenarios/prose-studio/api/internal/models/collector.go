package models

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Each installation has a private store. Bind every page to a specific set
// revision. The offer and session never cross the SQL boundary.
type collectionScope struct {
	Mode        string    `json:"mode"`
	Source      string    `json:"sourceKind"`
	Author      string    `json:"authorId"`
	Publication string    `json:"publication"`
	Origin      string    `json:"origin"`
	From        string    `json:"from"`
	Through     string    `json:"through"`
	Deadline    time.Time `json:"deadline"`
	Limit       int       `json:"limit"`
	PageLimit   int       `json:"pageLimit"`
}
type tabOffer struct {
	URL string `json:"articleUrl"`
	Tab string `json:"sharedTab"`
}
type collection struct {
	collectionScope
	ID             string     `json:"id"`
	CorpusID       string     `json:"corpusId"`
	CorpusRevision int        `json:"corpusRevision"`
	Revision       int        `json:"revision"`
	Status         string     `json:"status"`
	Reason         string     `json:"reason"`
	Code           string     `json:"code"`
	LastSourceID   string     `json:"lastSourceId,omitempty"`
	Gaps           []string   `json:"gaps"`
	Pages          int        `json:"pages"`
	Accepted       int        `json:"accepted"`
	Excluded       int        `json:"excluded"`
	ImportID       string     `json:"importId,omitempty"`
	Committed      bool       `json:"committed"`
	Updated        time.Time  `json:"updatedAt"`
	RetryAfter     *time.Time `json:"retryAfter,omitempty"`
	offer          tabOffer
}

var errCollectionConflict = errors.New("the collection or writing set changed. Reload it before continuing")
var publicationName = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var articlePath = regexp.MustCompile(`^/p/[a-zA-Z0-9_-]{1,200}$`)
var authorHandle = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

func (s collectionScope) validate() error {
	if s.Mode != "sharedTab" || s.Source != "substack" {
		return errors.New("shared tabs support Substack articles only. Use an authored export for X")
	}
	if !publicationName.MatchString(s.Publication) || s.Origin != "https://"+s.Publication+".substack.com" || !authorHandle.MatchString(s.Author) {
		return errors.New("provide a lowercase author handle and the exact HTTPS Substack publication origin")
	}
	if !s.validDates() {
		return errors.New("provide an inclusive date range in YYYY-MM-DD format")
	}
	if !s.validLimits(50, 50) || !s.Deadline.After(time.Now()) {
		return errors.New("choose 1–50 articles, 1–50 pages and a deadline within 24 hours")
	}
	return nil
}
func (q *collection) save(tx *sql.Tx) error {
	q.Updated = time.Now().UTC()
	q.Revision++
	if q.Revision == 1 {
		_, err := tx.Exec("INSERT INTO training_collections VALUES(?,?,?)", q.ID, q.CorpusID, encode(q))
		return err
	}
	res, err := tx.Exec(`UPDATE training_collections SET payload=? WHERE id=? AND corpus=? AND payload->>'$.revision'=?`, encode(q), q.ID, q.CorpusID, q.Revision-1)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errCollectionConflict
	}
	return nil
}

// A restart loses only the transient offer. Never replay a share.
func (q *collection) snapshot() {
	if q.Status == "reading" && time.Since(q.Updated) > time.Minute {
		q.Status, q.Code, q.Reason = "paused", "interrupted", "The worker stopped before acknowledging this page. Share it again to resume."
	}
}
func (q *collection) start(tx *sql.Tx, offer tabOffer) error {
	if os.Getenv("PROSE_STUDIO_COLLECTION") == "off" {
		return errors.New("collection disabled by this installation. Import an export instead")
	}
	if err := q.validate(); err != nil {
		return err
	}
	if q.RetryAfter != nil && time.Now().Before(*q.RetryAfter) {
		return errors.New("wait until the recorded retry time before resuming")
	}
	if q.Pages >= q.PageLimit || q.Accepted >= q.Limit {
		return errors.New("the collection limit was reached")
	}
	if err := offer.validate(q.Origin); err != nil {
		return err
	}
	var seen int
	if err := tx.QueryRow("SELECT count(*) FROM training_collection_pages WHERE collection=? AND source=?", q.ID, offer.URL).Scan(&seen); err != nil {
		return err
	}
	if seen != 0 {
		return errors.New("this article was already acknowledged. Share the next article or finish")
	}
	q.Status, q.Reason, q.Code, q.offer, q.RetryAfter = "reading", "Checking the shared article and its author.", "", offer, nil
	return q.save(tx)
}

func startCollection(tx *sql.Tx, c *Corpus, b []byte) (collection, error) {
	var in struct {
		collectionScope
		tabOffer
	}
	if err := parse(b, &in); err != nil {
		return collection{}, err
	}
	q := collection{collectionScope: in.collectionScope, ID: uuid.NewString(), CorpusID: c.ID, CorpusRevision: c.Revision, Gaps: []string{}}
	err := q.start(tx, in.tabOffer)
	return q, err
}

func collectionAction(tx *sql.Tx, c *Corpus, op string, r *http.Request, b []byte) (any, error) {
	if op == "collections" {
		rows, err := list[collection](tx, `SELECT payload FROM training_collections WHERE corpus=? AND payload->>'$.mode' IN ('sharedTab','xArchive') ORDER BY rowid DESC LIMIT 100`, c.ID)
		for i := range rows {
			rows[i].snapshot()
		}
		return object{"items": rows}, err
	}
	var data json.RawMessage
	if err := fetch(tx, "SELECT payload FROM training_collections WHERE id=?", &data, r.PathValue("cid")); err != nil {
		return nil, err
	}
	var q collection
	if err := json.Unmarshal(data, &q); err != nil {
		return nil, err
	}
	if q.Mode != "sharedTab" && q.Mode != "xArchive" {
		if op == "collection" {
			return data, nil
		}
		return nil, errors.New("an export has no live collection")
	}
	q.snapshot()
	if op == "collection" {
		return q, nil
	}
	return q.change(tx, c, op, r, b)
}

func (q collection) change(tx *sql.Tx, c *Corpus, op string, r *http.Request, b []byte) (any, error) {
	if strings.Trim(r.Header.Get("If-Match"), "\"") != strconv.Itoa(q.Revision) || q.Committed || q.Status == "cancelled" {
		return q, errCollectionConflict
	}
	if op != "collection_resume" && parse(b, &struct{}{}) != nil {
		return nil, errors.New("send an empty object")
	}
	if op == "collection_cancel" {
		return q.cancel(tx)
	}
	return q.advance(tx, c, op, b)
}

func (q collection) advance(tx *sql.Tx, c *Corpus, op string, b []byte) (any, error) {
	if q.Status != "partial" && q.Status != "paused" {
		return q, errCollectionConflict
	}
	if err := fetch(tx, "SELECT payload FROM training_corpora WHERE id=?", c, q.CorpusID); err != nil {
		return nil, err
	}
	if c.Archived || c.Revision != q.CorpusRevision {
		return q, errCollectionConflict
	}
	if op == "collection_finish" {
		if q.Accepted == 0 {
			return nil, errors.New("no article was accepted. Share an eligible article or cancel")
		}
		err := q.finish(tx)
		return q, err
	}
	return q.resume(tx, b)
}

func (q collection) resume(tx *sql.Tx, b []byte) (any, error) {
	if q.Mode == "xArchive" {
		var page archivePage
		if err := parse(b, &page); err != nil {
			return nil, err
		}
		err := q.archiveBatch(tx, page)
		return q, err
	}
	var offer tabOffer
	if err := parse(b, &offer); err != nil {
		return nil, err
	}
	err := q.start(tx, offer)
	return q, err
}

func (q *collection) finish(tx *sql.Tx) error {
	if q.Mode == "xArchive" && q.Source == "x_reply" {
		if err := q.groupReplies(tx); err != nil {
			return err
		}
	}
	q.ImportID = uuid.NewString()
	if _, err := tx.Exec("INSERT INTO training_imports(id,corpus,revision) VALUES(?,?,?)", q.ImportID, q.CorpusID, q.CorpusRevision); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO training_chunks(batch,sequence,payload)
 SELECT ?,row_number() OVER (ORDER BY rowid)-1,json_array(json(sample)) FROM training_collection_pages WHERE collection=? AND sample IS NOT NULL`, q.ImportID, q.ID); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE training_collection_pages SET sample=NULL WHERE collection=?", q.ID); err != nil {
		return err
	}
	q.Status, q.Code, q.Reason = "review", "", "Review the collected articles before importing. Each starts excluded."
	if q.Mode == "xArchive" {
		q.Reason = "Review the archived posts before importing. Each starts excluded."
	}
	return q.save(tx)
}

// Store a receipt reference, never a duplicate of private article text.
// A revoked preview can no longer be recovered with its replay key.
func previewRows(tx *sql.Tx, out object) error {
	if out["collectionId"] == nil {
		return nil
	}
	chunks, err := list[[]SampleFields](tx, "SELECT payload FROM training_chunks WHERE batch=? ORDER BY sequence", out["id"])
	if err != nil {
		return err
	}
	if len(chunks) == 0 {
		return sql.ErrNoRows
	}
	var rows []SampleFields
	for _, chunk := range chunks {
		rows = append(rows, chunk...)
	}
	out["rows"] = rows
	return nil
}

func (s collectionScope) validDates() bool {
	_, a := time.Parse(time.DateOnly, s.From)
	_, b := time.Parse(time.DateOnly, s.Through)
	return a == nil && b == nil && s.From <= s.Through
}

func (s collectionScope) validLimits(items, pages int) bool {
	return s.Limit >= 1 && s.Limit <= items && s.PageLimit >= 1 && s.PageLimit <= pages && !s.Deadline.After(time.Now().Add(24*time.Hour))
}

func (offer tabOffer) validate(origin string) error {
	if !strings.HasPrefix(offer.URL, origin) || !articlePath.MatchString(strings.TrimPrefix(offer.URL, origin)) {
		return errors.New("choose a canonical article URL in this publication without tracking parameters")
	}
	id, err := uuid.Parse(offer.Tab)
	if err != nil || id == uuid.Nil || id.String() != offer.Tab {
		return errors.New("use the UUID of a fresh Share this tab offer")
	}
	return nil
}

func (q collection) cancel(tx *sql.Tx) (any, error) {
	if q.ImportID != "" {
		if _, err := tx.Exec("DELETE FROM training_chunks WHERE batch=?", q.ImportID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec("DELETE FROM training_imports WHERE id=? AND corpus=? AND committed=0", q.ImportID, q.CorpusID); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec("DELETE FROM training_collection_pages WHERE collection=?", q.ID); err != nil {
		return nil, err
	}
	q.Status, q.Code, q.Reason, q.ImportID = "cancelled", "revoked", "Collection cancelled. Uncommitted material was discarded.", ""
	err := q.save(tx)
	return q, err
}
