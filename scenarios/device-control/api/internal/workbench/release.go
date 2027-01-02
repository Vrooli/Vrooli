package workbench

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/workflows"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"google.golang.org/protobuf/encoding/protojson"
)

type revisionRef struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// Settings may be saved. A device selection, data supplied for a single
// execution, a session or permission to collect page images may not.
type releaseSettings struct {
	Validation  *checkPlan          `json:"validation,omitempty"`
	Environment *browserEnvironment `json:"environment,omitempty"`
}
type releaseCheck struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Version     int             `json:"version"`
	Browser     revisionRef     `json:"browser"`
	Device      revisionRef     `json:"device"`
	DeviceFirst bool            `json:"device_first"`
	Settings    releaseSettings `json:"settings"`
	UpdatedAt   int64           `json:"updated_at"`
}

const releaseColumns = `c.id,c.name,c.version,c.browser_id,c.browser_version,c.device_program_id,c.device_version,c.device_first,c.settings,c.updated_at`
const currentRelease = ` FROM workbench_release_checks c WHERE c.owner=? AND
 c.version=(SELECT MAX(version) FROM workbench_release_checks WHERE owner=c.owner AND id=c.id)`

func (c *releaseCheck) fields(config *string) []any {
	return []any{&c.ID, &c.Name, &c.Version, &c.Browser.ID, &c.Browser.Version, &c.Device.ID, &c.Device.Version, &c.DeviceFirst, config, &c.UpdatedAt}
}

func scanRelease(row rowScanner) (releaseCheck, error) {
	var c releaseCheck
	var config string
	if err := row.Scan(c.fields(&config)...); err != nil {
		return c, err
	}
	return c, decodeRaw([]byte(config), &c.Settings)
}

func (s *service) releaseChecks(ctx context.Context, owner string) ([]releaseCheck, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+releaseColumns+currentRelease+` ORDER BY c.updated_at DESC,c.id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []releaseCheck{}
	for rows.Next() {
		c, err := scanRelease(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

var releaseChanged = problem{409, "release_changed", "This check changed. Open the latest version and review both programs again."}

func (s *service) release(ctx context.Context, owner, id string, version int) (releaseCheck, error) {
	c, err := scanRelease(s.db.QueryRowContext(ctx, `SELECT `+releaseColumns+currentRelease+` AND c.id=?`, owner, id))
	if err == nil && version != c.Version {
		return c, releaseChanged
	}
	return c, err
}

func (s *service) saveRelease(r *http.Request, owner string) (any, error) {
	var c releaseCheck
	if err := decode(r.Body, &c); err != nil {
		return nil, err
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || len(c.Name) > 240 || strings.ContainsAny(c.Name, "\r\n\x00") || c.Version < 0 {
		return nil, invalid("Choose a short name for this release check.")
	}
	if c.ID == "" && c.Version == 0 {
		c.ID = uuid.NewString()
	} else if c.Version == 0 || uuid.Validate(c.ID) != nil {
		return nil, invalid("Open a saved release check or create a new one.")
	}
	ctx := r.Context()
	if c.Browser.Version < 1 || c.Device.Version < 1 || c.Browser.ID == c.Device.ID {
		return nil, invalid("Pin one saved revision for each surface.")
	}
	web, err := s.revision(ctx, owner, c.Browser.ID, c.Browser.Version)
	if err != nil {
		return nil, err
	}
	phone, err := s.revision(ctx, owner, c.Device.ID, c.Device.Version)
	if err != nil {
		return nil, err
	}
	var def browser.WorkflowDefinitionV2
	var flow execution.Flow
	if web.Kind != "browser" || phone.Kind != "device" || protojson.Unmarshal(web.Definition, &def) != nil ||
		decodeRaw(phone.Definition, &flow) != nil || workflows.CheckGraph(&def) != nil {
		return nil, invalid("Choose a browser program and an Android program with complete steps.")
	}
	if err := releaseBrowserSteps(&def); err != nil {
		return nil, err
	}
	if err := releaseDeviceSteps(&flow); err != nil {
		return nil, err
	}
	if plan := c.Settings.Validation; plan != nil && plan.Visual != nil {
		return nil, invalid("Choose image comparisons in a separate browser review.")
	}
	if err := c.Settings.Validation.validate(&def); err != nil {
		return nil, err
	}
	if _, err := c.Settings.Environment.apply(&def); err != nil {
		return nil, err
	}
	config, err := json.Marshal(c.Settings)
	if err != nil {
		return nil, err
	}
	c.UpdatedAt = s.now().UnixMilli()
	result, err := s.db.ExecContext(ctx, `INSERT INTO workbench_release_checks
 (owner,id,version,name,browser_id,browser_version,device_program_id,device_version,device_first,settings,updated_at)
 SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE COALESCE((SELECT MAX(version) FROM workbench_release_checks WHERE owner=? AND id=?),0)=?`,
		owner, c.ID, c.Version+1, c.Name, c.Browser.ID, c.Browser.Version, c.Device.ID, c.Device.Version, c.DeviceFirst, string(config), c.UpdatedAt, owner, c.ID, c.Version)
	if err != nil {
		return nil, err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return nil, releaseChanged
	}
	c.Version++
	return c, nil
}

// Removing a saved pair never erases its programs or underlying execution
// evidence. A stale editor cannot remove a newer revision or an active run.
func (s *service) removeRelease(r *http.Request, owner string) (any, error) {
	ctx := r.Context()
	id := mux.Vars(r)["id"]
	version, err := strconv.Atoi(r.URL.Query().Get("version"))
	if err != nil || version <= 0 {
		return nil, invalid("Confirm the current saved release revision.")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `DELETE FROM workbench_release_checks WHERE owner=? AND id=?
 AND (SELECT MAX(version) FROM workbench_release_checks WHERE owner=? AND id=?)=?
 AND NOT EXISTS (SELECT 1 FROM workbench_release_runs WHERE owner=? AND check_id=? AND finished_at IS NULL AND expires_at>?)`,
		owner, id, owner, id, version, owner, id, s.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	if n, e := result.RowsAffected(); e != nil || n == 0 {
		return nil, releaseInUse
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM workbench_bookmarks WHERE owner=? AND ref=?`, owner, "release:"+id); err != nil {
		return nil, err
	}
	return map[string]bool{"removed": true}, tx.Commit()
}

var releaseInUse = problem{409, "release_in_use", "Wait for the check to finish and reopen its current version."}
