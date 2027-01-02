// Package settings owns workspace preferences and project-specific capability limits.
// A permitted capability still needs an explicit user operation and peer authorization.
package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"seo-optimizer-api/internal/workspace"
)

const (
	Browser     = "device-control"
	Investigate = "investigate"
	Draft       = "draft"
)

var ErrDenied = errors.New("access restricted for this project; review Settings → Agent permissions or Integrations")

type Account struct {
	Name      string `json:"name"`
	Zone      string `json:"zone"`
	Portrait  string `json:"portrait"`
	Preferred string `json:"preferred"`
	Cap       int    `json:"cap"`
	Warn      int    `json:"warn"`
}

type Policy struct {
	Grant      string            `json:"grant"`
	Disabled   []string          `json:"disabled"`
	Exposure   string            `json:"exposure"`
	Muted      bool              `json:"muted"`
	Alerts     map[string]string `json:"alerts"`
	QuietStart int               `json:"quietStart"`
	QuietEnd   int               `json:"quietEnd"`
	ReadAt     time.Time         `json:"readAt"`
}

func DefaultAccount() Account {
	return Account{Name: "Workspace owner", Zone: "UTC", Portrait: "ice", Warn: 80}
}

func DefaultPolicy() Policy {
	return Policy{Grant: Draft, Disabled: []string{}, Exposure: "public", Alerts: map[string]string{"checks": "now", "reviews": "now", "results": "digest", "runs": "now"}, QuietStart: 22, QuietEnd: 7}
}

func (a Account) Validate() error {
	if strings.TrimSpace(a.Name) == "" || utf8.RuneCountInString(a.Name) > 48 || strings.IndexFunc(a.Name, unicode.IsControl) >= 0 {
		return errors.New("use a display name of 1 to 48 characters")
	}
	if a.Zone == "" || a.Zone == "Local" || len(a.Zone) > 64 {
		return errors.New("choose a time zone")
	}
	if _, err := time.LoadLocation(a.Zone); err != nil {
		return errors.New("unknown time zone")
	}
	if !slices.Contains([]string{"ice", "ski", "snow", "gear"}, a.Portrait) {
		return errors.New("choose a portrait")
	}
	if len(a.Preferred) > 100 || a.Cap < 0 || a.Cap > 100000 || !slices.Contains([]int{50, 80, 90}, a.Warn) {
		return errors.New("check the preferred site, credit limit and warning threshold")
	}
	return nil
}

var integrations = []string{Browser, "search-console", "content-desk", "personal-planner", "channel-manager"}

func IsIntegration(key string) bool { return slices.Contains(integrations, key) }

func (p Policy) Validate() error {
	if !slices.Contains([]string{"off", Investigate, Draft}, p.Grant) || !slices.Contains([]string{"public", "private", "api", "unknown"}, p.Exposure) {
		return errors.New("choose an access level and route exposure")
	}
	if p.Disabled == nil {
		return errors.New("missing connection choices")
	}
	for i, key := range p.Disabled {
		if !IsIntegration(key) || slices.Contains(p.Disabled[:i], key) {
			return errors.New("invalid connection choice")
		}
	}
	if p.QuietStart < 0 || p.QuietStart > 23 || p.QuietEnd < 0 || p.QuietEnd > 23 {
		return errors.New("quiet hours must be between 0 and 23")
	}
	if len(p.Alerts) != len(DefaultPolicy().Alerts) {
		return errors.New("missing alert choice")
	}
	for key := range DefaultPolicy().Alerts {
		if !slices.Contains([]string{"off", "digest", "now"}, p.Alerts[key]) {
			return errors.New("invalid alert frequency")
		}
	}
	if p.ReadAt.After(time.Now().Add(time.Minute)) {
		return errors.New("cannot dismiss future alerts")
	}
	return nil
}

func (p Policy) Allows(key string) bool {
	switch key {
	case Draft:
		return p.Grant == Draft
	case Investigate:
		return p.Grant == Draft || p.Grant == Investigate
	case Browser:
		return p.Exposure == "public" && p.Allows(Investigate) && !slices.Contains(p.Disabled, key)
	default:
		return IsIntegration(key) && !slices.Contains(p.Disabled, key)
	}
}

// ReadPolicy requires the project lock held by workspace.Begin.
func ReadPolicy(ctx context.Context, tx *sql.Tx, project workspace.Project) (Policy, int64, error) {
	record, err := workspace.Get(ctx, tx, project, "settings", "policy")
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPolicy(), 0, nil
	}
	if err != nil {
		return Policy{}, 0, err
	}
	var p Policy
	if err = json.Unmarshal(record.Data, &p); err != nil {
		return Policy{}, 0, err
	}
	return p, record.Revision, p.Validate()
}

func Allows(ctx context.Context, tx *sql.Tx, project workspace.Project, key string) error {
	p, _, err := ReadPolicy(ctx, tx, project)
	if err != nil {
		return err
	}
	if !p.Allows(key) {
		return ErrDenied
	}
	return nil
}

// Revoke runs in the same transaction as a project deletion. Restoring saved
// evidence must never reactivate old permissions.
func Revoke(ctx context.Context, tx *sql.Tx, project workspace.Project) error {
	p, revision, err := ReadPolicy(ctx, tx, project)
	if err != nil {
		return err
	}
	p.Grant = "off"
	p.Muted = true
	p.Disabled = slices.Clone(integrations)
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = workspace.Put(ctx, tx, project, workspace.Record{Kind: "settings", Key: "policy", Revision: revision, Data: data})
	return err
}
