package channelmanager

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
)

// Evidence is append-only. An opaque receipt identifies one fact across
// retries, including when two posts claim the same checkout confirmation.
const resultsSchema = `
CREATE TABLE IF NOT EXISTS channel_result (
 kind TEXT NOT NULL,
 ref TEXT NOT NULL,
 post_id INTEGER NOT NULL,
 happened INTEGER NOT NULL,
 quantity INTEGER NOT NULL,
 visit TEXT NOT NULL,
 PRIMARY KEY(kind,ref)
);
CREATE INDEX IF NOT EXISTS result_time ON channel_result(happened);
` + comparisonSchema

type ResultEvent struct {
	Kind      string    `json:"kind"`
	Ref       string    `json:"ref"`
	At        time.Time `json:"at"`
	PostID    int64     `json:"postId,omitempty"`
	TaggedURL string    `json:"taggedUrl,omitempty"`
	Visit     string    `json:"visit,omitempty"`
	Count     int64     `json:"count,omitempty"`
}

type ResultError string

func (e ResultError) Error() string { return string(e) }

const ResultConflict ResultError = "This receipt already identifies a different event."

var receiptID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

type resultsWorkspace struct {
	S struct {
		Name     string
		Accounts []struct{ P string }
		Posts    []resultPost
	}
}

type resultPost struct {
	ID                                            int64
	A                                             int
	St, Link, Campaign, D, ReleaseID, PublishedAt string
}

// RecordResult resolves attribution on the server. A conversion never takes
// a caller-supplied post ID. Visit URLs are inspected but never stored.
func (s Store) RecordResult(ctx context.Context, e ResultEvent, now time.Time) (bool, error) {
	if !receiptID.MatchString(e.Ref) {
		return false, ResultError("Use an opaque receipt ID of up to 128 letters, numbers, dots, colons, underscores or hyphens.")
	}
	if e.At.IsZero() || e.At.After(now) || e.At.Year() < 2000 {
		return false, ResultError("Enter the observed time in the past.")
	}
	if err := s.resolveAttribution(ctx, &e); err != nil {
		return false, err
	}
	return s.insertResult(ctx, e)
}

func (s Store) resolveAttribution(ctx context.Context, e *ResultEvent) error {
	switch e.Kind {
	case "views":
		if err := e.validateViews(); err != nil {
			return err
		}
		return s.validateResultSource(ctx, *e, nil)
	case "visit":
		u, err := e.visitDestination()
		if err != nil {
			return err
		}
		if placement.ValidKey(u.Query().Get("utm_content")) {
			places, readErr := s.PublishedPlacements(ctx)
			if readErr != nil {
				return readErr
			}
			for _, post := range places {
				if post.WorkspacePostID > 0 && post.DestinationURL == e.TaggedURL && !post.PublishedAt.After(e.At) {
					e.PostID = post.WorkspacePostID
					break
				}
			}
			if e.PostID == 0 {
				return ResultError("Include the exact link from the original published handoff.")
			}
		} else {
			e.PostID, err = taggedPostID(u)
		}
		if err != nil {
			return err
		}
		e.Count = 1
		return s.validateResultSource(ctx, *e, u)
	case "activation", "signup", "order":
		// A conversion inherits its post from a permanent, validated visit.
		return s.resolveConversion(ctx, e)
	default:
		return ResultError("Choose views, visit, activation, signup or order.")
	}
}

func (e ResultEvent) validateViews() error {
	if e.PostID <= 0 || e.Count < 1 || e.Count > 1e9 || e.TaggedURL != "" || e.Visit != "" {
		return ResultError("Supply a published post and its new views for this interval.")
	}
	return nil
}

func (e ResultEvent) visitDestination() (*url.URL, error) {
	u, err := url.Parse(e.TaggedURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || e.PostID != 0 || e.Visit != "" || e.Count != 0 {
		return nil, ResultError("Supply a tagged destination for the visit.")
	}
	return u, nil
}

func taggedPostID(u *url.URL) (int64, error) {
	tags, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(tags["utm_content"]) != 1 || len(tags["utm_source"]) != 1 || len(tags["utm_campaign"]) != 1 {
		return 0, ResultError("Include one each of utm_source, utm_content and utm_campaign.")
	}
	postID, err := strconv.ParseInt(tags.Get("utm_content"), 10, 64)
	if err != nil || postID <= 0 || strconv.FormatInt(postID, 10) != tags.Get("utm_content") {
		return 0, ResultError("The post tag is invalid.")
	}
	return postID, nil
}

func (s Store) resolveConversion(ctx context.Context, e *ResultEvent) error {
	if !receiptID.MatchString(e.Visit) || e.PostID != 0 || e.Count != 0 || e.TaggedURL != "" {
		return ResultError("Conversions require the original tagged visit ID.")
	}
	err := s.db.QueryRowContext(ctx, "SELECT post_id FROM channel_result WHERE kind='visit' AND ref=? AND happened<=?", e.Visit, e.At.UnixMilli()).Scan(&e.PostID)
	if errors.Is(err, sql.ErrNoRows) {
		return ResultError("No matching tagged visit at or before this conversion.")
	}
	if err != nil {
		return err
	}
	e.Count = 1
	return nil
}

func (s Store) insertResult(ctx context.Context, e ResultEvent) (bool, error) {
	result, err := s.db.ExecContext(ctx, `INSERT INTO channel_result(kind,ref,post_id,happened,quantity,visit)
 VALUES(?,?,?,?,?,?) ON CONFLICT(kind,ref) DO NOTHING`, e.Kind, e.Ref, e.PostID, e.At.UnixMilli(), e.Count, e.Visit)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 1 {
		return n == 1, err
	}
	var same bool
	err = s.db.QueryRowContext(ctx, `SELECT post_id=? AND happened=? AND quantity=? AND visit=? FROM channel_result WHERE kind=? AND ref=?`, e.PostID, e.At.UnixMilli(), e.Count, e.Visit, e.Kind, e.Ref).Scan(&same)
	if err != nil {
		return false, err
	}
	if !same {
		return false, ResultConflict
	}
	return false, nil
}

// ResultDays bounds the response by post, day and event type. Only the
// latest evidence per bucket leaves the database, alongside its total.
func (s Store) ResultDays(ctx context.Context, now time.Time) (json.RawMessage, error) {
	since := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -6)
	var data string
	err := s.db.QueryRowContext(ctx, `
 WITH events AS (
 SELECT *,date(happened/1000,'unixepoch') AS day
 FROM channel_result WHERE happened BETWEEN ? AND ?
 ), totals AS (
 SELECT *,sum(quantity) OVER bucket AS total,
 row_number() OVER (bucket ORDER BY happened DESC, ref DESC) AS rank
 FROM events WINDOW bucket AS (PARTITION BY day, post_id, kind)
 )
 SELECT json_group_array(json_object('postId',post_id,'day',day,'kind',kind,'count',total,'latestRef',ref,'visit',visit,'at',happened))
 FROM totals WHERE rank=1 `, since.UnixMilli(), now.UnixMilli()).Scan(&data)
	return json.RawMessage(data), err
}

func destinationPath(u *url.URL) string {
	if u.EscapedPath() == "" {
		return "/"
	}
	return u.EscapedPath()
}

func (s Store) validateResultSource(ctx context.Context, e ResultEvent, attribution *url.URL) error {
	ws, err := s.LoadWorkspace(ctx)
	if err != nil {
		return err
	}
	var w resultsWorkspace
	if len(ws.State) > 0 {
		if err = json.Unmarshal(ws.State, &w); err != nil {
			return err
		}
	}
	for _, p := range w.S.Posts {
		if p.ID != e.PostID || p.St != "Published" || p.A < 0 || p.A >= len(w.S.Accounts) {
			continue
		}
		return p.validateVisit(e.At, attribution, w.S.Name, w.S.Accounts[p.A].P)
	}
	return ResultError("The post must be published in the current workspace.")
}

func (p resultPost) validateVisit(at time.Time, attribution *url.URL, campaign, platform string) error {
	// The publication day is local to the workspace. Exclude activity
	// before the earliest possible UTC instant for that calendar day.
	if published, err := time.Parse(time.DateOnly, p.D); err == nil && at.Before(published.Add(-14*time.Hour)) {
		return ResultError("The event predates this publication.")
	}
	if p.ReleaseID != "" {
		published, err := time.Parse(time.RFC3339Nano, p.PublishedAt)
		if err != nil || at.Before(published) {
			return ResultError("The event predates this publication.")
		}
		if attribution != nil && (attribution.String() != p.Link || !placement.ValidKey(attribution.Query().Get("utm_content"))) {
			return ResultError("Use the exact reviewed placement.")
		}
		return nil
	}
	if attribution == nil {
		return nil
	}
	if p.Campaign != "" {
		campaign = p.Campaign
	}
	return validateDestination(p.Link, attribution, campaign, platform)
}

func validateDestination(link string, attribution *url.URL, campaign, platform string) error {
	u, err := url.Parse(link)
	tags := attribution.Query()
	if err != nil || !strings.EqualFold(u.Host, attribution.Host) ||
		u.Scheme != attribution.Scheme || destinationPath(u) != destinationPath(attribution) ||
		tags.Get("utm_source") != strings.ToLower(platform) ||
		tags.Get("utm_campaign") != strings.ReplaceAll(strings.ToLower(campaign), " ", "-") {
		return ResultError("The destination, channel or campaign does not match the published post.")
	}
	return nil
}
