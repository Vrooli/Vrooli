package channelmanager

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
)

// Separate from manual events. A comparison is one immutable observation,
// never another posting to the results ledger.
const comparisonSchema = `
CREATE TABLE IF NOT EXISTS channel_site_comparison (
 digest TEXT PRIMARY KEY,
 selection TEXT NOT NULL,
 observed_ns INTEGER NOT NULL,
 previous TEXT,
 snapshot TEXT NOT NULL CHECK(json_valid(snapshot)),
 UNIQUE(selection,observed_ns)
);
CREATE INDEX IF NOT EXISTS channel_site_observed ON channel_site_comparison(observed_ns);
`

type PlacementBinding struct {
	ReleaseID         string `json:"releaseId"`
	PostID            int64  `json:"postId,omitempty"`
	Title             string `json:"title"`
	DestinationDigest string `json:"destinationDigest"`
}

type SiteComparison struct {
	Query    placement.Query    `json:"query"`
	Bindings []PlacementBinding `json:"bindings"`
	Report   placement.Report   `json:"report"`
	Previous string             `json:"previous,omitempty"`
	Prior    *PriorBundle       `json:"prior,omitempty"`
}

// PriorBundle is an aggregate projection of the preceding validated receipt.
// It is rebuilt on read, never persisted as another financial observation.
type PriorBundle struct {
	Observed time.Time         `json:"observed"`
	Through  time.Time         `json:"through"`
	Bundle   []placement.Money `json:"bundle"`
}

// The publication receipt, never the current campaign name or a repurposed
// post, selects links. A manual assertion has its own evidence path.
func SelectPublished(placements []PublishedPlacement, now time.Time) (SiteComparison, error) {
	c := SiteComparison{Query: placement.Query{Version: placement.Version}}
	ordered := slices.Clone(placements)
	slices.SortFunc(ordered, func(a, b PublishedPlacement) int { return strings.Compare(a.ReleaseID, b.ReleaseID) })
	for _, p := range ordered {
		if p.Source != "verified_provider_receipt" {
			continue
		}
		u, err := url.Parse(p.DestinationURL)
		if err != nil {
			return SiteComparison{}, placement.ErrInvalid
		}
		if !strings.EqualFold(u.Hostname(), "vrooli.com") {
			continue
		}
		l, err := placement.FromURL(p.DestinationURL, p.PublishedAt)
		if err != nil || p.ReleaseID == "" || l.Source != p.PlatformID || len(c.Bindings) > 0 && c.Bindings[len(c.Bindings)-1].ReleaseID == p.ReleaseID {
			return SiteComparison{}, placement.ErrInvalid
		}
		c.Query.Links = append(c.Query.Links, l)
		c.Bindings = append(c.Bindings, PlacementBinding{
			ReleaseID: p.ReleaseID, PostID: p.WorkspacePostID, Title: p.Title,
			DestinationDigest: digest([]byte(p.DestinationURL)),
		})
	}
	if len(c.Query.Links) > 0 {
		if _, _, err := c.Query.Range(now); err != nil {
			return SiteComparison{}, err
		}
	}
	return c, nil
}

// The website knows only the query. Locally the same link can never be
// credited to a repurposed post by changing a title or a receipt on disk.
func (c SiteComparison) selection() string {
	if len(c.Bindings) != len(c.Query.Links) {
		return ""
	}
	for i, b := range c.Bindings {
		if b.ReleaseID == "" || !sha256Text.MatchString(b.DestinationDigest) || i > 0 && c.Bindings[i-1].ReleaseID >= b.ReleaseID {
			return ""
		}
	}
	b, err := json.Marshal(c.Bindings)
	if err != nil {
		return ""
	}
	return digest(append([]byte(c.Query.Digest()), b...))
}

func (s Store) SaveComparison(ctx context.Context, c SiteComparison, now time.Time) (SiteComparison, error) {
	selection := c.selection()
	if selection == "" || c.Report.Check(c.Query, now) != nil {
		return SiteComparison{}, placement.ErrInvalid
	}
	c.Previous, c.Prior = "", nil
	data, err := json.Marshal(c)
	if err != nil {
		return SiteComparison{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO channel_site_comparison(digest,selection,observed_ns,previous,snapshot)
      SELECT ?,?,?,(SELECT digest FROM channel_site_comparison WHERE selection=? AND observed_ns<? ORDER BY observed_ns DESC LIMIT 1),?
      ON CONFLICT DO NOTHING`,
		c.Report.Digest, selection, c.Report.Observed.UnixNano(), selection, c.Report.Observed.UnixNano(), string(data))
	if err != nil {
		return SiteComparison{}, err
	}
	var saved string
	err = s.db.QueryRowContext(ctx, `SELECT snapshot FROM channel_site_comparison WHERE digest=?`, c.Report.Digest).Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) || err == nil && saved != string(data) {
		return SiteComparison{}, ResultConflict
	}
	if err != nil {
		return SiteComparison{}, err
	}
	return s.Comparison(ctx, c.Report.Digest)
}

func (s Store) readComparison(ctx context.Context, id string) (SiteComparison, error) {
	var c SiteComparison
	var digest, selection, previous, raw string
	var observed int64
	if id != "latest" && !sha256Text.MatchString(id) {
		return c, placement.ErrInvalid
	}
	err := s.db.QueryRowContext(ctx, `SELECT digest,selection,observed_ns,coalesce(previous,''),snapshot FROM channel_site_comparison
        WHERE ?='latest' OR digest=? ORDER BY observed_ns DESC, digest LIMIT 1`, id, id).Scan(&digest, &selection, &observed, &previous, &raw)
	if err != nil {
		return c, err
	}
	if json.Unmarshal([]byte(raw), &c) != nil || digest != c.Report.Digest || selection == "" || selection != c.selection() ||
		c.Previous != "" || c.Prior != nil || observed != c.Report.Observed.UnixNano() ||
		c.Report.Check(c.Query, c.Report.Observed) != nil {
		return SiteComparison{}, errors.New("invalid saved comparison")
	}
	c.Previous = previous
	return c, nil
}

// Comparison replays a past decision even after the post is archived or the
// analytics reader goes offline. The timestamp here is historical by design.
func (s Store) Comparison(ctx context.Context, id string) (SiteComparison, error) {
	c, err := s.readComparison(ctx, id)
	if err != nil || c.Previous == "" {
		return c, err
	}
	previous, err := s.readComparison(ctx, c.Previous)
	if err != nil || previous.Report.Digest != c.Previous || !previous.Report.Observed.Before(c.Report.Observed) || previous.selection() != c.selection() {
		return SiteComparison{}, errors.New("invalid preceding comparison")
	}
	c.Prior = &PriorBundle{Observed: previous.Report.Observed, Through: previous.Report.Through, Bundle: previous.Report.Bundle}
	return c, nil
}
