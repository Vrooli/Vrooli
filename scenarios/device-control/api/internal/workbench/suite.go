package workbench

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/workflows"
)

// A private selection never changes the source or its execution restrictions.
type suite struct {
	ID        string   `json:"id"`
	Version   int      `json:"version"`
	Name      string   `json:"name"`
	Scenario  string   `json:"scenario"`
	Cases     []string `json:"case_ids"`
	UpdatedAt int64    `json:"updated_at"`
}

const suiteCols = "id,version,name,scenario,case_ids,updated_at"

func readSuite(row interface{ Scan(...any) error }) (suite, error) {
	var item suite
	var raw string
	if err := row.Scan(&item.ID, &item.Version, &item.Name, &item.Scenario, &raw, &item.UpdatedAt); err != nil {
		return suite{}, err
	}
	err := json.Unmarshal([]byte(raw), &item.Cases)
	return item, err
}

func (s *service) suites(ctx context.Context, owner string) ([]suite, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+suiteCols+" FROM workbench_suites WHERE owner=? ORDER BY updated_at DESC,id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []suite{}
	for rows.Next() {
		item, err := readSuite(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

var (
	scenarioArg = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)
	caseArg     = regexp.MustCompile(`^bas/cases/[A-Za-z0-9._/-]+\.json$`)
)

// The CLI accepts comma-separated paths. Reject ambiguous or shell-active
// characters even if the file is present in a local repository.
func (item suite) paths(snap *catalogSnapshot) ([]string, error) {
	if !scenarioArg.MatchString(item.Scenario) || len(item.Cases) == 0 || len(item.Cases) > 500 {
		return nil, invalid("Choose between one and 500 cases from a single scenario.")
	}
	distinct := make(map[string]bool, len(item.Cases))
	paths := make([]string, 0, len(item.Cases))
	for _, id := range item.Cases {
		a := snap.sources[id].item
		if a.Scenario != item.Scenario || a.Invalid || a.Kind != workflows.AssetTypeCase || a.StepCount < 1 || !caseArg.MatchString(a.Path) || path.Clean(a.Path) != a.Path || distinct[a.Path] {
			return nil, invalid("Refresh the index and choose distinct, valid test cases belonging to this scenario.")
		}
		distinct[a.Path] = true
		paths = append(paths, a.Path)
	}
	sort.Strings(paths)
	if len(strings.Join(paths, ",")) > 64<<10 {
		return nil, invalid("This selection is too long for a single command. Use smaller suites.")
	}
	return paths, nil
}

func (s *service) saveSuite(r *http.Request, owner string) (any, error) {
	var item suite
	if err := decode(r.Body, &item); err != nil {
		return nil, err
	}
	item.Name = strings.TrimSpace(item.Name)
	if item.ID == "" && item.Version == 0 {
		item.ID = uuid.NewString()
	}
	if id, err := uuid.Parse(item.ID); err != nil || id.String() != item.ID || item.Version < 0 || item.Name == "" || len(item.Name) > 240 {
		return nil, invalid("Provide a suite name up to 240 bytes and a valid revision.")
	}
	ctx := r.Context()
	snap, err := s.catalog.load(ctx, s.now(), false)
	if err != nil {
		return nil, err
	}
	if _, err = item.paths(snap); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(item.Cases)
	if err != nil {
		return nil, err
	}
	item.UpdatedAt = s.now().UnixMilli()
	var result sql.Result
	if item.Version == 0 {
		result, err = s.db.ExecContext(ctx, `INSERT INTO workbench_suites(owner,id,version,name,scenario,case_ids,updated_at) VALUES(?,?,1,?,?,?,?) ON CONFLICT(owner,id) DO NOTHING`, owner, item.ID, item.Name, item.Scenario, string(raw), item.UpdatedAt)
	} else {
		result, err = s.db.ExecContext(ctx, `UPDATE workbench_suites SET version=version+1,name=?,scenario=?,case_ids=?,updated_at=? WHERE owner=? AND id=? AND version=?`, item.Name, item.Scenario, string(raw), item.UpdatedAt, owner, item.ID, item.Version)
	}
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, conflict("This suite changed. Reopen it before saving.")
	}
	item.Version++
	return item, nil
}

func (s *service) handoff(r *http.Request, owner string) (any, error) {
	var review struct {
		Version int `json:"version"`
	}
	if err := decode(r.Body, &review); err != nil {
		return nil, err
	}
	ctx := r.Context()
	item, err := readSuite(s.db.QueryRowContext(ctx, "SELECT "+suiteCols+" FROM workbench_suites WHERE owner=? AND id=?", owner, mux.Vars(r)["id"]))
	if err != nil {
		return nil, err
	}
	if item.Version != review.Version {
		return nil, conflict("Reopen the latest suite before preparing the command.")
	}
	// Recheck this scenario now. The full workspace index can include hundreds
	// of unrelated workflows and must not be rescanned for a single handoff.
	if !scenarioArg.MatchString(item.Scenario) || s.catalog.root == "" {
		return nil, unavailable
	}
	sources, err := s.catalog.scanScenario(item.Scenario)
	if err != nil {
		return nil, unavailable
	}
	snap := &catalogSnapshot{sources: make(map[string]indexedSource, len(sources))}
	for _, source := range sources {
		snap.sources[source.item.ID] = source
	}
	paths, err := item.paths(snap)
	if err != nil {
		return nil, err
	}
	// Return text only, never credentials, mutation flags or an execution grant.
	return map[string]any{
		"command":    "workflow-health validate start-selected " + item.Scenario + " --case-paths " + strings.Join(paths, ",") + " --idempotency-key " + uuid.NewString(),
		"case_paths": paths,
	}, nil
}
