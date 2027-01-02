// Package workspace owns private project state. Authorize by subject first,
// then lock a project and bind transaction-local row policies before any read
// or write of its children. Never hold this transaction during network calls.
package workspace

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrConflict  = errors.New("This has changed. Reload before saving again.")
	ErrInvalid   = errors.New("Check the name, goal and website address. Use a public HTTP or HTTPS URL without credentials.")
	ErrActive    = errors.New("Stop the agent and wait for outstanding work to finish first.")
	ErrExpired   = errors.New("The seven-day recovery window has closed.")
	projectID    = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	scenarioName = regexp.MustCompile(`^[a-zA-Z0-9_-]{0,128}$`)
)

type Project struct {
	ID             string     `json:"id"`
	WorkspaceID    string     `json:"workspaceId"`
	Name           string     `json:"name"`
	URL            string     `json:"url"`
	Scenario       string     `json:"scenario"`
	Goal           string     `json:"goal"`
	Revision       int64      `json:"revision"`
	ScopeChangedAt time.Time  `json:"scopeChangedAt"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	DeletedAt      *time.Time `json:"deletedAt,omitempty"`
	Properties     []Property `json:"properties"`
}
type Property struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}
type Changes struct {
	Revision int64   `json:"revision"`
	Name     *string `json:"name"`
	URL      *string `json:"url"`
	Goal     *string `json:"goal"`
}

func (p *Project) validate() error {
	p.Name = strings.TrimSpace(p.Name)
	p.Goal = strings.TrimSpace(p.Goal)
	p.URL = strings.TrimSpace(p.URL)
	u, err := url.Parse(p.URL)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 200 || len(p.Goal) > 4096 || len(p.URL) > 4096 || !scenarioName.MatchString(p.Scenario) || strings.ContainsRune(p.Name+p.Goal+p.URL, 0) || p.URL != "" && (err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https")) {
		return ErrInvalid
	}
	return nil
}

func owner(ctx context.Context, db *sql.DB, actor string, create bool) (*sql.Tx, string, error) {
	if strings.TrimSpace(actor) == "" {
		return nil, "", sql.ErrNoRows
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", err
	}
	var id string
	if _, err = tx.ExecContext(ctx, "SELECT set_config('opt.actor',$1,true)", actor); err == nil && create {
		_, err = tx.ExecContext(ctx, `INSERT INTO seo_workspaces(owner_subject) VALUES($1) ON CONFLICT(owner_subject) DO NOTHING`, actor)
	}
	if err == nil {
		err = tx.QueryRowContext(ctx, "SELECT id FROM seo_workspaces WHERE owner_subject=$1", actor).Scan(&id)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "SELECT set_config('opt.tenant',$1,true)", id)
	}
	if err != nil {
		tx.Rollback()
		return nil, "", err
	}
	return tx, id, nil
}

const columns = "workspace_id,id,name,goal,scenario,revision,created_at,updated_at,deleted_at,scope_changed_at"

func (p *Project) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&p.WorkspaceID, &p.ID, &p.Name, &p.Goal, &p.Scenario, &p.Revision, &p.CreatedAt, &p.UpdatedAt, &p.DeletedAt, &p.ScopeChangedAt)
}

func bind(ctx context.Context, tx *sql.Tx, p Project) error {
	_, err := tx.ExecContext(ctx, `SELECT set_config('opt.project',$1,true)`, p.ID)
	return err
}
func (p *Project) properties(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,url FROM seo_properties WHERE workspace_id=$1 AND project_id=$2 ORDER BY is_primary DESC,created_at,id`, p.WorkspaceID, p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	p.Properties = []Property{}
	for rows.Next() {
		var v Property
		if err = rows.Scan(&v.ID, &v.URL); err != nil {
			return err
		}
		p.Properties = append(p.Properties, v)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(p.Properties) == 0 {
		p.URL = ""
		return nil
	}
	p.URL = p.Properties[0].URL
	return nil
}

func Begin(ctx context.Context, db *sql.DB, actor, id string) (*sql.Tx, Project, error) {
	return begin(ctx, db, actor, id, false)
}
func begin(ctx context.Context, db *sql.DB, actor, id string, deleted bool) (*sql.Tx, Project, error) {
	var p Project
	if !projectID.MatchString(id) {
		return nil, p, sql.ErrNoRows
	}
	tx, wid, err := owner(ctx, db, actor, false)
	if err != nil {
		return nil, p, err
	}
	err = p.scan(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM seo_projects WHERE workspace_id=$1 AND id=$2 AND (deleted_at IS NOT NULL)=$3 FOR UPDATE", wid, id, deleted))
	if err == nil {
		err = bind(ctx, tx, p)
	}
	if err == nil {
		err = p.properties(ctx, tx)
	}
	if err != nil {
		tx.Rollback()
		return nil, Project{}, err
	}
	return tx, p, nil
}
func List(ctx context.Context, db *sql.DB, actor string) ([]Project, error) {
	ps := []Project{}
	tx, wid, err := owner(ctx, db, actor, false)
	if errors.Is(err, sql.ErrNoRows) {
		return ps, nil
	}
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT "+columns+" FROM seo_projects WHERE workspace_id=$1 AND (deleted_at IS NULL OR deleted_at + interval '168 hours' > statement_timestamp()) ORDER BY created_at DESC,id", wid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Project
		if err = p.scan(rows); err != nil {
			return nil, err
		}
		ps = append(ps, p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i, p := range ps {
		if err = bind(ctx, tx, p); err != nil {
			return nil, err
		}
		if err = ps[i].properties(ctx, tx); err != nil {
			return nil, err
		}
	}
	return ps, tx.Commit()
}

func (p *Project) setPrimary(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE seo_properties SET is_primary=false WHERE workspace_id=$1 AND project_id=$2 AND is_primary`, p.WorkspaceID, p.ID)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO seo_properties(workspace_id,project_id,url,is_primary) VALUES($1,$2,$3,true) ON CONFLICT(workspace_id,project_id,url) DO UPDATE SET is_primary=true`, p.WorkspaceID, p.ID, p.URL)
	if err != nil {
		return err
	}
	return p.properties(ctx, tx)
}

func Create(ctx context.Context, db *sql.DB, actor string, p Project) (Project, error) {
	if err := p.validate(); err != nil {
		return Project{}, err
	}
	tx, wid, err := owner(ctx, db, actor, true)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	err = p.scan(tx.QueryRowContext(ctx, `INSERT INTO seo_projects(workspace_id,name,goal,scenario) VALUES($1,$2,$3,$4) RETURNING `+columns, wid, p.Name, p.Goal, p.Scenario))
	if err == nil {
		err = bind(ctx, tx, p)
	}
	if err == nil {
		if p.URL != "" {
			err = p.setPrimary(ctx, tx)
		} else {
			p.Properties = []Property{}
		}
	}
	if err == nil {
		err = activity(ctx, tx, p, "create", "project", p.ID, p.Revision)
	}
	if err != nil {
		return Project{}, err
	}
	return p, tx.Commit()
}

func Change(ctx context.Context, db *sql.DB, actor, id, action string, c Changes, revoke func(context.Context, *sql.Tx, Project) error) (Project, error) {
	tx, p, err := begin(ctx, db, actor, id, action == "restore")
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	if c.Revision != p.Revision {
		return Project{}, ErrConflict
	}
	scopeChanged := action == "restore"
	switch action {
	case "update":
		oldURL, oldGoal := p.URL, p.Goal
		if c.Name != nil {
			p.Name = *c.Name
		}
		if c.Goal != nil {
			p.Goal = *c.Goal
		}
		if c.URL != nil {
			p.URL = *c.URL
		}
		if err = p.validate(); err != nil {
			return Project{}, err
		}
		scopeChanged = oldURL != p.URL || oldGoal != p.Goal
		if p.URL != oldURL {
			if p.URL == "" {
				return Project{}, ErrInvalid
			}
			if err = p.setPrimary(ctx, tx); err != nil {
				return Project{}, err
			}
		}
	case "delete":
		var active bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM seo_batches WHERE workspace_id=$1 AND project_id=$2 AND state IN ('queued','running','stopping','reconciling'))`, p.WorkspaceID, id).Scan(&active)
		if err != nil {
			return Project{}, err
		}
		if active {
			return Project{}, ErrActive
		}
		if revoke == nil {
			return Project{}, ErrInvalid
		}
		if err = revoke(ctx, tx, p); err != nil {
			return Project{}, err
		}
		var now time.Time
		if err = tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
			return Project{}, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE seo_workspaces SET settings=settings-'preferred',settings_revision=settings_revision+1,settings_at=clock_timestamp()
           WHERE id=$1 AND settings->>'preferred'=$2`, p.WorkspaceID, p.ID); err != nil {
			return Project{}, err
		}
		p.DeletedAt = &now
	case "restore":
		var eligible bool
		if err = tx.QueryRowContext(ctx, `SELECT clock_timestamp() < $1::timestamptz + interval '168 hours'`, p.DeletedAt).Scan(&eligible); err != nil {
			return Project{}, err
		}
		if !eligible {
			return Project{}, ErrExpired
		}
		p.DeletedAt = nil
	default:
		return Project{}, ErrInvalid
	}
	err = p.scan(tx.QueryRowContext(ctx, `UPDATE seo_projects SET name=$3,goal=$4,deleted_at=$5,scope_changed_at=CASE WHEN $6 THEN clock_timestamp() ELSE scope_changed_at END,revision=revision+1,updated_at=clock_timestamp() WHERE workspace_id=$1 AND id=$2 RETURNING `+columns, p.WorkspaceID, id, p.Name, p.Goal, p.DeletedAt, scopeChanged))
	if err == nil {
		err = activity(ctx, tx, p, action, "project", p.ID, p.Revision)
	}
	if err != nil {
		return Project{}, err
	}
	return p, tx.Commit()
}
