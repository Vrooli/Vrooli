package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The local worker only checks permission, attaches to an offered tab, reads
// a single scoped article and closes the lease. No page text becomes commands.
type collectionWorkers struct {
	db      *sql.DB
	browser commandRunner
	active  sync.Map
}

func browserID(value string) bool {
	if len(value) < 1 || len(value) > 128 || value[0] == '-' {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func browserArticleURL(value string) bool {
	if len(value) < 9 || len(value) > 2048 || !strings.HasPrefix(value, "https://") {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c <= 0x20 || c >= 0x7f || c == '?' || c == '#' {
			return false
		}
	}
	return true
}

// browserArgv builds a closed browser operation from fixed tokens and
// validated identifiers or HTTPS article URLs. No caller token is forwarded
// verbatim; the executable invokes the argument vector directly without a shell.
func browserArgv(args ...string) ([]string, error) {
	invalid := errors.New("invalid browser operation")
	argv := []string{"browser"}
	switch {
	case len(args) == 3 && args[0] == "capabilities" && args[1] == "--required" && args[2] == "observe,control":
		argv = append(argv, "capabilities", "--required", "observe,control")
	case len(args) == 5 && args[0] == "open" && args[1] == "--backend" && args[2] == "chrome" && args[3] == "--shared-tab" && browserID(args[4]):
		argv = append(argv, "open", "--backend", "chrome", "--shared-tab", args[4])
	case len(args) == 4 && args[0] == "observe" && args[2] == "--article-url" && browserID(args[1]) && browserArticleURL(args[3]):
		argv = append(argv, "observe", args[1], "--article-url", args[3])
	case len(args) == 2 && args[0] == "close" && browserID(args[1]):
		argv = append(argv, "close", args[1])
	default:
		return nil, invalid
	}
	return argv, nil
}

func browserCommand(ctx context.Context, args ...string) ([]byte, error) {
	argv, err := browserArgv(args...)
	if err != nil {
		return nil, err
	}
	// #nosec G702 -- fixed executable, no shell; browserArgv constructs the
	// argument vector from literals plus validated identifiers and HTTPS URLs.
	cmd := exec.CommandContext(ctx, "vrooli", argv...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill() })
	defer stop()
	b, readErr := io.ReadAll(io.LimitReader(out, maxBody+1))
	out.Close()
	if err = cmd.Wait(); err != nil {
		return nil, errors.New("browser owner declined operation")
	}
	if readErr != nil || len(b) > maxBody {
		return nil, errors.New("invalid observation")
	}
	return b, nil
}

type collectionCapability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
}

func (w *collectionWorkers) capability(ctx context.Context) collectionCapability {
	if os.Getenv("PROSE_STUDIO_COLLECTION") == "off" {
		return collectionCapability{false, "Collection is disabled by this installation. Use a private export."}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, err := w.browser(ctx, "capabilities", "--required", "observe,control")
	var profile struct {
		Modes []struct {
			Backend string
			Allowed bool `json:"open_request_allowed"`
		}
	}
	if err == nil && json.Unmarshal(b, &profile) == nil {
		for _, m := range profile.Modes {
			if m.Backend == "user_attached" && m.Allowed {
				return collectionCapability{true, "Only the article in the offered tab will be read."}
			}
		}
	}
	return collectionCapability{false, "Device Control requires a signed Agent Manager run with shared Chrome access. Use an export or restore that permission."}
}

var browserSession = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type collectionPage struct {
	sample    *SampleFields
	code      string
	reason    string
	omissions int
}

func blockedPage(code, reason string) collectionPage {
	return collectionPage{code: code, reason: reason}
}

func (w *collectionWorkers) current(ctx context.Context, q collection) bool {
	var found bool
	err := w.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM training_collections a JOIN training_corpora c ON c.id=a.corpus
 WHERE a.id=? AND a.corpus=? AND a.payload->>'$.revision'=? AND a.payload->>'$.status'='reading'
 AND c.revision=? AND c.payload->>'$.archived'=0)`, q.ID, q.CorpusID, q.Revision, q.CorpusRevision).Scan(&found)
	return err == nil && found && time.Now().Before(q.Deadline) && os.Getenv("PROSE_STUDIO_COLLECTION") != "off"
}
func (w *collectionWorkers) read(ctx context.Context, q collection) (page collectionPage) {
	if cap := w.capability(ctx); !cap.Available {
		return blockedPage("permission", cap.Reason)
	}
	if !w.current(ctx, q) {
		return blockedPage("revoked", "The collection scope is no longer active. Check your writing set.")
	}
	b, err := w.browser(ctx, "open", "--backend", "chrome", "--shared-tab", q.offer.Tab)
	var session struct {
		ID   string `json:"session_id"`
		Mode string
		Tab  string `json:"shared_tab"`
	}
	if err != nil || json.Unmarshal(b, &session) != nil || !browserSession.MatchString(session.ID) {
		return blockedPage("share", "The share expired or was denied. Offer the intended article again.")
	}
	defer w.release(session.ID, &page)
	if session.Mode != "user_attached" || session.Tab != q.offer.Tab {
		return blockedPage("tab", "The offered tab did not match. Share only the intended article.")
	}
	if !w.current(ctx, q) {
		return blockedPage("revoked", "Collection permission expired or was revoked.")
	}
	b, err = w.browser(ctx, "observe", session.ID, "--article-url", q.offer.URL)
	if err != nil {
		return blockedPage("observation", "Check the exact URL, active share and article support in the Device Control extension.")
	}
	return checkArticle(q, session.ID, b)
}

func checkArticle(q collection, session string, b []byte) collectionPage {
	var observation articleObservation
	if json.Unmarshal(b, &observation) != nil || observation.Session != session || observation.URL != q.offer.URL || observation.Warning != "" || observation.At.Before(q.Updated.Add(-time.Second)) || observation.At.After(time.Now().Add(time.Second)) {
		return blockedPage("scope", "The browser could not verify this page and time. Renew the share.")
	}
	return observation.inspect(q)
}

func (observation articleObservation) inspect(q collection) collectionPage {
	a := observation.Article
	switch a.Issue {
	case "login":
		return blockedPage("login", "Sign in yourself, then share the article again.")
	case "rate":
		return blockedPage("rate", "The publication asked to slow down. Wait before sharing again.")
	case "truncated":
		return blockedPage("truncated", "The article was incomplete. Use a complete publication export.")
	case "author":
		return blockedPage("author", "The byline was missing or multiple authors were present.")
	case "":
	default:
		return blockedPage("structure", "No complete article was identified. Use a publication export.")
	}
	if a.Author != q.Author {
		return blockedPage("author", "The byline does not match the approved author.")
	}
	if !q.articleInRange(a.Published) {
		return blockedPage("date", "Publication date is missing or outside the approved dates.")
	}
	return observation.stageArticle(q)
}

func (q collection) articleInRange(published string) bool {
	date, err := time.Parse(time.RFC3339, published)
	if err != nil {
		date, err = time.Parse(time.DateOnly, published)
	}
	return err == nil && date.Format(time.DateOnly) >= q.From && date.Format(time.DateOnly) <= q.Through
}

func (observation articleObservation) stageArticle(q collection) collectionPage {
	a := observation.Article
	sample := Sample{SampleFields: SampleFields{Source: q.Source, SourceID: q.offer.URL, Title: observation.Title, Author: q.Author, Publication: q.Publication, Published: a.Published, Text: a.Body}}
	sample.revoke()
	if len(sample.Text) > 128000 || strings.TrimSpace(sample.Title) == "" || len(sample.Title) > 1200 || a.Omitted < 0 || sample.validate() != nil {
		return blockedPage("structure", "The article was empty or incomplete. Use a publication export.")
	}
	return collectionPage{sample: &sample.SampleFields, omissions: a.Omitted}
}

// Start only after the action receipt commits. On restart an interrupted
// read needs another explicit offer; acknowledged pages never need a replay.
func (w *collectionWorkers) dispatch(q collection) {
	if q.Status == "cancelled" {
		if stop, ok := w.active.Load(q.ID); ok {
			(*stop.(*context.CancelFunc))()
		}
		return
	}
	if q.Status != "reading" || q.offer.Tab == "" {
		return
	}
	until := time.Now().Add(40 * time.Second)
	if q.Deadline.Before(until) {
		until = q.Deadline
	}
	ctx, stop := context.WithDeadline(context.Background(), until)
	w.active.Store(q.ID, &stop)
	go func() {
		defer stop()
		defer w.active.CompareAndDelete(q.ID, &stop)
		page := w.read(ctx, q)
		if ctx.Err() != nil {
			page = blockedPage("deadline", "The browser deadline passed. Check the share before retrying.")
		}
		_ = w.checkpoint(q, page)
	}()
}
func (w *collectionWorkers) checkpoint(q collection, page collectionPage) error {
	tx, err := w.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var c Corpus
	if err = fetch(tx, "SELECT payload FROM training_corpora WHERE id=?", &c, q.CorpusID); err != nil {
		return err
	}
	if c.Archived || c.Revision != q.CorpusRevision || os.Getenv("PROSE_STUDIO_COLLECTION") == "off" {
		page = blockedPage("revoked", "The writing set changed. Cancel and start a new collection.")
	}
	if !time.Now().Before(q.Deadline) {
		page = blockedPage("deadline", "The collection deadline passed. Finish or cancel.")
	}
	if err = q.recordPage(tx, page); err != nil {
		return err
	}
	if err = q.saveCheckpoint(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (q *collection) recordPage(tx *sql.Tx, page collectionPage) error {
	if page.sample == nil {
		return q.pausePage(tx, page)
	}
	if _, err := tx.Exec("INSERT INTO training_collection_pages(collection,source,sample) VALUES(?,?,?)", q.ID, q.offer.URL, encode(page.sample)); err != nil {
		return err
	}
	q.Pages++
	q.Accepted++
	q.LastSourceID = q.offer.URL
	q.Status, q.Code, q.Reason = "partial", "", "Share another article in this publication or finish and review."
	if page.omissions > 0 {
		q.Gaps = append(q.Gaps, "Quoted or embedded material was omitted. Check the preview.")
	}
	return nil
}

func (q *collection) pausePage(tx *sql.Tx, page collectionPage) error {
	q.Status, q.Code, q.Reason = "paused", page.code, page.reason
	if page.code == "rate" {
		retry := time.Now().UTC().Add(15 * time.Minute)
		q.RetryAfter = &retry
	}
	if page.code == "author" || page.code == "date" || page.code == "structure" || page.code == "truncated" {
		q.Excluded++
		q.Pages++
		q.LastSourceID = q.offer.URL
		q.Gaps = append(q.Gaps, page.reason)
		if _, err := tx.Exec("INSERT INTO training_collection_pages(collection,source) VALUES(?,?)", q.ID, q.offer.URL); err != nil {
			return err
		}
	}

	return nil
}

func (q *collection) saveCheckpoint(tx *sql.Tx) error {
	if q.Pages < q.PageLimit && q.Accepted < q.Limit {
		return q.save(tx)
	}
	if q.Accepted > 0 {
		return q.finish(tx)
	}
	q.Status = "partial"
	q.Reason = "Page limit reached without eligible articles. Cancel and review the source."
	return q.save(tx)
}
func (w *collectionWorkers) release(id string, page *collectionPage) {
	closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := w.browser(closeCtx, "close", id); err != nil {
		*page = blockedPage("release", "Chrome release could not be confirmed. Stop sharing in Device Control before retrying.")
	}
}

type articleObservation struct {
	Session    string `json:"session_id"`
	URL, Title string
	At         time.Time `json:"observed_at"`
	Warning    string    `json:"evidence_warning"`
	Article    struct {
		Author, Body, Issue string
		Published           string `json:"published_at"`
		Omitted             int
	}
}
