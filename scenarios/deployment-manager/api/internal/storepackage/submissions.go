package storepackage

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Submission is an operator's transcription of a dashboard, never a shop
// receipt. A dashboard can skip milestones, correct a status, or report on a
// previous build. Each entry is self-contained so none of those edits lends
// approval, progress or a store reference to a different file.
type Submission struct {
	Version   string `json:"version"`
	Digest    string `json:"digest"`
	Stage     string `json:"stage"`
	Reference string `json:"reference,omitempty"`
	Reason    string `json:"reason,omitempty"`
	FollowUp  string `json:"follow_up,omitempty"`
}

type Record struct {
	Submission
	Revision   int64     `json:"revision"`
	RecordedAt time.Time `json:"recorded_at"`
}

type Target struct {
	App     string `json:"app"`
	Profile string `json:"profile"`
	Shop    string `json:"shop"`
}

var (
	ErrTarget      = errors.New("Choose an app, its deployment profile and a supported store.")
	ErrSubmission  = errors.New("Check the build version, SHA-256 and store status.")
	ErrReference   = errors.New("Enter the store reference using letters, digits, dots, hyphens or underscores.")
	ErrReason      = errors.New("Choose a reason only when the store requests changes.")
	ErrFollowUp    = errors.New("Use a valid follow-up date in YYYY-MM-DD format.")
	ErrMSIX        = errors.New("Import the matching Windows package report first.")
	ErrRevision    = errors.New("A newer store update is available. Reload the history before saving.")
	versionLabel   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,63}$`)
	storeReference = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`)
)

type Dashboard struct {
	Name string `json:"dashboard"`
	URL  string `json:"url"`
}

// Dashboards covers stores where a person follows the submission in the
// provider's own console. Adapter-backed stores use the shop ledger instead.
func Dashboards() map[string]Dashboard {
	return map[string]Dashboard{
		"win":  {Name: "Partner Center", URL: "https://partner.microsoft.com/dashboard"},
		"mas":  {Name: "App Store Connect", URL: "https://appstoreconnect.apple.com/apps"},
		"ios":  {Name: "App Store Connect", URL: "https://appstoreconnect.apple.com/apps"},
		"play": {Name: "Play Console", URL: "https://play.google.com/console/"},
	}
}

func (t Target) valid() bool {
	_, supported := Dashboards()[t.Shop]
	return supported && t.validProfile()
}

func (t Target) validProfile() bool {
	return appPattern.MatchString(t.App) && t.Profile != "" && len(t.Profile) <= 160 && strings.TrimSpace(t.Profile) == t.Profile && strings.IndexFunc(t.Profile, unicode.IsControl) < 0
}

func (s Submission) validReason() bool {
	if s.Stage != "changes_requested" {
		return s.Reason == ""
	}
	return slices.Contains([]string{"access", "listing", "privacy", "billing", "build", "other"}, s.Reason)
}

func (s Submission) validate() error {
	if !versionLabel.MatchString(s.Version) || !digestPattern.MatchString(s.Digest) || !slices.Contains([]string{"preparing", "submitted", "in_review", "changes_requested", "approved", "release_requested", "released", "withdrawn"}, s.Stage) {
		return ErrSubmission
	}
	if (s.Reference != "" || s.Stage != "preparing") && !storeReference.MatchString(s.Reference) {
		return ErrReference
	}
	if !s.validReason() {
		return ErrReason
	}
	if s.FollowUp != "" {
		if _, err := time.Parse(time.DateOnly, s.FollowUp); err != nil {
			return ErrFollowUp
		}
	}
	return nil
}

func (s Store) verifyScope(ctx context.Context, t Target) error {
	if !t.valid() {
		return ErrTarget
	}
	return s.verifyProfile(ctx, t)
}

func (s Store) verifyProfile(ctx context.Context, t Target) error {
	var ok bool
	err := s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM profiles WHERE id=? AND scenario=?)", t.Profile, t.App).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrTarget
	}
	return nil
}

func (s Store) verifyPackage(ctx context.Context, t Target, update Submission) error {
	if t.Shop == "win" {
		var ok bool
		err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM shop_packages
  WHERE app=? AND shop='win' AND version=? AND sha256=? AND json_extract(receipt,'$.status')='local_only')`, t.App, update.Version, update.Digest).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return ErrMSIX
		}
	}

	return nil
}

// RecordSubmission uses a single guarded insert for concurrent edits. Windows
// receipts are immutable. Keep the originally submitted MSIX selectable even
// if a later package with the same version has since been imported.
func (s Store) RecordSubmission(ctx context.Context, t Target, actor string, expected int64, update Submission) (*Record, error) {
	if actor == "" || expected < 0 {
		return nil, ErrSubmission
	}
	if err := s.verifyScope(ctx, t); err != nil {
		return nil, err
	}
	if err := update.validate(); err != nil {
		return nil, err
	}
	if err := s.verifyPackage(ctx, t, update); err != nil {
		return nil, err
	}
	record := &Record{Submission: update, Revision: expected + 1, RecordedAt: time.Now().UTC()}
	data, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	result, err := s.DB.ExecContext(ctx, `INSERT INTO store_submissions(app,profile,shop,revision,actor,entry)
 SELECT scenario,id,?,?,?,? FROM profiles WHERE id=? AND scenario=?
 AND ?=(SELECT coalesce(max(revision),0) FROM store_submissions WHERE app=? AND profile=? AND shop=?)
 ON CONFLICT DO NOTHING`, t.Shop, record.Revision, actor, string(data), t.Profile, t.App, expected, t.App, t.Profile, t.Shop)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, ErrRevision
	}
	return record, nil
}

func (s Store) History(ctx context.Context, t Target) ([]Record, error) {
	if err := s.verifyScope(ctx, t); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT entry FROM store_submissions WHERE app=? AND profile=? AND shop=? ORDER BY revision DESC`, t.App, t.Profile, t.Shop)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []Record{}
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var rec Record
		if err := json.Unmarshal(data, &rec); err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	return records, rows.Err()
}

// CurrentSubmissions projects a portfolio without fetching any history or
// inferring a profile from another app or from an older transfer.
func (s Store) CurrentSubmissions(ctx context.Context, app, profile string) (map[string]*Record, error) {
	if app == "" || profile == "" {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT s.shop,s.entry FROM store_submissions s
 JOIN profiles p ON p.id=s.profile AND p.scenario=s.app
 WHERE s.app=? AND s.profile=? AND (s.shop,s.revision) IN
 (SELECT shop,max(revision) FROM store_submissions WHERE app=? AND profile=? GROUP BY shop)`, app, profile, app, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := map[string]*Record{}
	for rows.Next() {
		var shop string
		var data []byte
		if err := rows.Scan(&shop, &data); err != nil {
			return nil, err
		}
		var rec Record
		if err := json.Unmarshal(data, &rec); err != nil {
			return nil, err
		}
		records[shop] = &rec
	}
	return records, rows.Err()
}
