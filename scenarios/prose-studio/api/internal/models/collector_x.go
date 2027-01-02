package models

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// X archives describe posts as JSON wrapped in a JavaScript assignment. Only
// the archive reader sees that wrapper. Studio receives one page of tweets,
// the numeric account ID and handle. No browser session or profile is needed.
type archivePage struct {
	Account string `json:"accountId"`
	Handle  string `json:"publication"`
	Rows    []struct {
		Tweet map[string]json.RawMessage `json:"tweet"`
	} `json:"rows"`
}

var xID = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
var xHandle = regexp.MustCompile(`^[a-z0-9_]{1,15}$`)
var replyPrefix = regexp.MustCompile(`^(?:@[a-zA-Z0-9_]{1,15}(?:\s+|$))+`)
var externalLink = regexp.MustCompile(`(?i)https?://\S+`)

func archiveCollection(tx *sql.Tx, c *Corpus, b []byte) (collection, error) {
	var in struct {
		archivePage
		Author              string `json:"authorId"`
		Source              string `json:"sourceKind"`
		Mode, From, Through string
		Deadline            time.Time
		Limit, PageLimit    int
	}
	if err := parse(b, &in); err != nil {
		return collection{}, err
	}
	scope := collectionScope{Mode: in.Mode, Source: in.Source, Author: in.Author, Publication: in.Handle, Origin: "https://x.com", From: in.From, Through: in.Through, Deadline: in.Deadline, Limit: in.Limit, PageLimit: in.PageLimit}
	q := collection{collectionScope: scope, ID: uuid.NewString(), CorpusID: c.ID, CorpusRevision: c.Revision, Gaps: []string{}}
	if !scope.validArchiveAccount() || !scope.validDates() || !scope.validLimits(10000, 256) {
		return collection{}, errors.New("choose X posts or replies, a numeric account ID, a handle, inclusive dates, up to 10,000 items and 256 pages within 24 hours")
	}
	err := q.archiveBatch(tx, in.archivePage)
	return q, err
}

type tweetFields map[string]json.RawMessage

func (f tweetFields) field(key string) string {
	raw := f[key]
	var s string
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '"' {
		_ = json.Unmarshal(raw, &s)
		return s
	}
	return string(raw)
}
func (f tweetFields) id(key string) string {
	if id := f.field(key + "_str"); id != "" {
		return id
	}
	return f.field(key)
}
func (f tweetFields) marked(keys ...string) bool {
	for _, k := range keys {
		switch f.field(k) {
		case "", "false", "0":
			continue
		}
		return true
	}
	return false
}
func (q collection) extractTweet(f tweetFields) (SampleFields, string) {
	skip := func(reason string) (SampleFields, string) { return SampleFields{}, reason }
	id := f.id("id")
	if !xID.MatchString(id) {
		return skip("missing post ID")
	}
	if reason := q.checkAttribution(f); reason != "" {
		return skip(reason)
	}
	thread, reason := q.threadFor(f, id)
	if reason != "" {
		return skip(reason)
	}
	stamp, ok := q.tweetDate(f)
	if !ok {
		return skip("outside selected dates or undated")
	}
	body, reason := f.visibleText()
	if reason != "" {
		return skip(reason)
	}
	body = strings.TrimSpace(html.UnescapeString(externalLink.ReplaceAllString(body, "")))
	if q.Source == "x_reply" {
		body = replyPrefix.ReplaceAllString(body, "")
	}
	a := Sample{SampleFields: SampleFields{Source: q.Source, SourceID: id, Author: q.Author, Thread: thread, Publication: q.Publication, Published: stamp.UTC().Format(time.RFC3339), Text: body}}
	a.revoke()
	if a.validate() != nil {
		return skip("no authored text")
	}
	return a.SampleFields, ""
}

func (q *collection) archiveBatch(tx *sql.Tx, page archivePage) error {
	if err := q.authorizeArchive(page); err != nil {
		return err
	}
	if err := q.claimArchivePage(tx, page); err != nil {
		return err
	}
	if err := q.stageArchiveRows(tx, page); err != nil {
		return err
	}
	q.Status, q.Reason = "partial", "Continue with the next archive page or finish to review."
	if q.Pages == q.PageLimit || q.Accepted == q.Limit {
		if q.Accepted > 0 {
			return q.finish(tx)
		}
		q.Reason = "No eligible posts. Check your account, dates and post type before restarting."
	}
	return q.save(tx)
}

// Older exports identify a reply's parent but omit conversation_id. Follow
// known parents across page boundaries before train and holdout can diverge.
func (q collection) groupReplies(tx *sql.Tx) error {
	replies, err := list[SampleFields](tx, "SELECT sample FROM training_collection_pages WHERE collection=? AND sample IS NOT NULL", q.ID)
	if err != nil {
		return err
	}
	parent := make(map[string]string, len(replies))
	for _, r := range replies {
		parent[r.SourceID] = r.Thread
	}
	for _, r := range replies {
		root, err := replyRoot(parent, r)
		if err != nil {
			return err
		}
		if root != r.Thread {
			if _, err = tx.Exec("UPDATE training_collection_pages SET sample=json_set(sample,'$.threadId',?) WHERE collection=? AND source=?", root, q.ID, r.SourceID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s collectionScope) validArchiveAccount() bool {
	return s.Mode == "xArchive" && (s.Source == "x_post" || s.Source == "x_reply") && xID.MatchString(s.Author) && xHandle.MatchString(s.Publication)
}

func (q collection) checkAttribution(f tweetFields) string {
	var user tweetFields
	if raw := f["user"]; raw != nil && json.Unmarshal(raw, &user) != nil {
		return "unverified author"
	}
	for _, owner := range []string{f.id("user_id"), f.id("author_id"), user.id("id")} {
		if owner != "" && owner != q.Author {
			return "different author"
		}
	}
	if name := user.field("screen_name"); name != "" && !strings.EqualFold(name, q.Publication) {
		return "different author"
	}
	if user.marked("protected") || f.marked("private", "protected", "possibly_sensitive", "coauthor", "coauthors", "direct_message", "messageCreate", "recipient_id", "truncated", "note_tweet", "retweeted_status", "retweeted_status_id", "retweeted_status_id_str", "quoted_status", "quoted_status_id_str", "quoted_status_id", "is_quote_status") {
		return "private, shared, quoted, reposted or incomplete"
	}
	return ""
}

func (q collection) threadFor(f tweetFields, id string) (string, string) {
	parent := f.id("in_reply_to_status_id")
	if (parent != "") != (q.Source == "x_reply") || parent != "" && !xID.MatchString(parent) || parent == "" && f.marked("in_reply_to_user_id_str", "in_reply_to_screen_name") {
		return "", "outside selected post type"
	}
	thread := f.id("conversation_id")
	if thread == "" {
		thread = parent
	}
	if thread == "" {
		thread = id
	}
	if !xID.MatchString(thread) {
		return "", "unclear thread"
	}
	return thread, ""
}

func (q collection) tweetDate(f tweetFields) (time.Time, bool) {
	stamp, err := time.Parse(time.RubyDate, f.field("created_at"))
	if err != nil {
		stamp, err = time.Parse(time.RFC3339, f.field("created_at"))
	}
	day := stamp.UTC().Format(time.DateOnly)
	return stamp, err == nil && day >= q.From && day <= q.Through
}

func (f tweetFields) visibleText() (string, string) {
	var body string
	if json.Unmarshal(f["full_text"], &body) != nil || strings.TrimSpace(body) == "" {
		return "", "incomplete post"
	}
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(body)), "RT @") {
		return "", "repost"
	}
	if reason := f.checkLinks(); reason != "" {
		return "", reason
	}
	return f.displayRange(body)
}

func (f tweetFields) checkLinks() string {
	var entities struct {
		URLs []struct {
			Expanded string `json:"expanded_url"`
		}
	}
	if raw := f["entities"]; raw != nil {
		if json.Unmarshal(raw, &entities) != nil {
			return "unclear link"
		}
		for _, u := range entities.URLs {
			if strings.Contains(strings.ToLower(u.Expanded), "/status/") {
				return "linked post"
			}
		}
	}
	return ""
}

func (f tweetFields) displayRange(body string) (string, string) {
	if raw := f["display_text_range"]; raw != nil {
		var offsets []json.Number
		chars := []rune(body)
		if json.Unmarshal(raw, &offsets) != nil || len(offsets) != 2 {
			return "", "invalid display range"
		}
		start, e1 := offsets[0].Int64()
		end, e2 := offsets[1].Int64()
		if e1 != nil || e2 != nil || start < 0 || end <= start || end > int64(len(chars)) {
			return "", "invalid display range"
		}
		body = string(chars[start:end])
	}
	return body, ""
}

func (q collection) authorizeArchive(page archivePage) error {
	if os.Getenv("PROSE_STUDIO_COLLECTION") == "off" || !time.Now().Before(q.Deadline) || q.Pages >= q.PageLimit || q.Accepted >= q.Limit {
		return errors.New("this archive collection has expired, is disabled or reached its limit")
	}
	if page.Account != q.Author || page.Handle != q.Publication || len(page.Rows) < 1 || len(page.Rows) > 500 {
		return errors.New("check the account ID, handle and page size of 1–500 posts")
	}
	return nil
}

func (q collection) claimArchivePage(tx *sql.Tx, page archivePage) error {
	keys := make([]string, len(page.Rows))
	for i, row := range page.Rows {
		keys[i] = tweetFields(row.Tweet).id("id")
	}
	cursor := "archive:" + checksum(encode(keys))
	result, err := tx.Exec("INSERT OR IGNORE INTO training_collection_pages(collection,source) VALUES(?,?)", q.ID, cursor)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.New("archive page already acknowledged. Continue with the next page")
	}
	return nil
}

func (q *collection) stageArchiveRows(tx *sql.Tx, page archivePage) error {
	omitted := map[string]int{}
	for _, row := range page.Rows {
		sample, reason := q.extractTweet(row.Tweet)
		if q.Accepted >= q.Limit {
			reason = "item limit"
		}
		if reason == "" {
			result, err := tx.Exec("INSERT OR IGNORE INTO training_collection_pages(collection,source,sample) VALUES(?,?,?)", q.ID, sample.SourceID, encode(sample))
			if err != nil {
				return err
			}
			if n, _ := result.RowsAffected(); n == 1 {
				q.LastSourceID = sample.SourceID
				q.Accepted++
				continue
			}
			reason = "duplicate post"
		}
		q.Excluded++
		omitted[reason]++
	}
	q.Pages++
	var gaps []string
	for reason, count := range omitted {
		gaps = append(gaps, fmt.Sprintf("%d %s", count, reason))
	}
	sort.Strings(gaps)
	if len(gaps) > 0 {
		q.Gaps = append(q.Gaps, fmt.Sprintf("Page %d omitted %s.", q.Pages, strings.Join(gaps, ", ")))
	}
	return nil
}

func replyRoot(parent map[string]string, r SampleFields) (string, error) {
	root := r.Thread
	for n := 0; parent[root] != "" && parent[root] != root; n++ {
		if n >= len(parent) {
			return "", errors.New("the export contains a circular reply chain")
		}
		root = parent[root]
	}
	// Compress each visited path so a long conversation is linear overall.
	for key := r.SourceID; key != root && parent[key] != ""; {
		next := parent[key]
		parent[key] = root
		key = next
	}
	return root, nil
}
