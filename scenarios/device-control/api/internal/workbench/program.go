package workbench

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"google.golang.org/protobuf/encoding/protojson"
)

type program struct {
	ID          string          `json:"id"`
	Version     int             `json:"version"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	StepCount   int             `json:"step_count"`
	DeviceID    string          `json:"device_id"`
	RecordingID string          `json:"recording_id"`
	UpdatedAt   int64           `json:"updated_at"`
	Definition  json.RawMessage `json:"definition,omitempty"`
}
type bookmark struct {
	Ref     string `json:"ref"`
	Folder  string `json:"folder"`
	Starred bool   `json:"starred"`
}

func (s *service) programs(r *http.Request, owner string) (any, error) {
	items, err := s.revisions(r.Context(), owner, "")
	if err != nil {
		return nil, err
	}
	suites, err := s.suites(r.Context(), owner)
	if err != nil {
		return nil, err
	}
	releases, err := s.releaseChecks(r.Context(), owner)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT ref,folder,starred FROM workbench_bookmarks WHERE owner=?", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bookmarks := []bookmark{}
	for rows.Next() {
		var b bookmark
		if err := rows.Scan(&b.Ref, &b.Folder, &b.Starred); err != nil {
			return nil, err
		}
		bookmarks = append(bookmarks, b)
	}
	return map[string]any{"programs": items, "bookmarks": bookmarks, "suites": suites, "releases": releases}, rows.Err()
}

const summaryCols = "id,version,name,kind,step_count,device_id,recording_id,updated_at"

func (p *program) fields() []any {
	return []any{&p.ID, &p.Version, &p.Name, &p.Kind, &p.StepCount, &p.DeviceID, &p.RecordingID, &p.UpdatedAt}
}

func (s *service) revisions(ctx context.Context, owner, id string) ([]program, error) {
	const base = "SELECT " + summaryCols + " FROM workbench_revisions AS p WHERE owner=? AND "
	var rows *sql.Rows
	var err error
	if id == "" {
		rows, err = s.db.QueryContext(ctx, base+`version=(SELECT MAX(version) FROM workbench_revisions WHERE owner=p.owner AND id=p.id)
            ORDER BY updated_at DESC,id`, owner)
	} else {
		rows, err = s.db.QueryContext(ctx, base+"id=? ORDER BY version DESC", owner, id)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []program{}
	for rows.Next() {
		var p program
		if err := rows.Scan(p.fields()...); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *service) revision(ctx context.Context, owner, id string, version int) (program, error) {
	var p program
	var payload string
	err := s.db.QueryRowContext(ctx, "SELECT "+summaryCols+`,definition FROM workbench_revisions
        WHERE owner=? AND id=? AND (version=? OR ?=0) ORDER BY version DESC LIMIT 1`, owner, id, version, version).Scan(append(p.fields(), &payload)...)
	p.Definition = json.RawMessage(payload)
	return p, err
}

func (s *service) draft(r *http.Request, owner string) (any, error) {
	id := mux.Vars(r)["id"]
	var version int
	if raw := r.URL.Query().Get("version"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			return nil, invalid("Choose a saved version.")
		}
		version = value
	}
	p, err := s.revision(r.Context(), owner, id, version)
	if err != nil {
		return nil, err
	}
	history, err := s.revisions(r.Context(), owner, id)
	return map[string]any{"program": p, "history": history}, err
}

var inputRef = regexp.MustCompile(`^\{\{([a-zA-Z][a-zA-Z0-9_]{0,63})\}\}$`)

func checkDeviceStep(step execution.Step, retries int, draft bool) error {
	if step.Kind == "navigate" {
		if retries != 0 {
			return invalid("Simulator navigation cannot inherit flow retries.")
		}
		// Keep a missing address visible after redaction, never executable.
		if draft && step.Target == "" && step.RetryBudget == 0 && len(step.Arguments) == 0 {
			return nil
		}
		if err := control.ValidateNavigationStep(step); err != nil {
			return invalid(err.Error())
		}
		return nil
	}
	if step.Kind != "controller" {
		return nil
	}
	if retries != 0 {
		return invalid("Controller holds cannot inherit flow retries.")
	}
	if err := control.ValidateControllerStep(step); err != nil {
		return invalid(err.Error())
	}
	return nil
}

// Keep drafts in their owner's native format. Empty targets are allowed while
// editing. Only a reviewed revision can be tested.
func (p *program) check() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len(p.Name) > 240 || len(p.DeviceID) > 512 || len(p.RecordingID) > 256 || p.Version < 0 {
		return invalid("Use a name up to 240 bytes and a valid target and version.")
	}
	if p.ID == "" && p.Version == 0 {
		p.ID = uuid.NewString()
	}
	if _, err := uuid.Parse(p.ID); err != nil {
		return invalid("Invalid program ID.")
	}
	switch p.Kind {
	case "device":
		var flow execution.Flow
		if decodeRaw(p.Definition, &flow) != nil || flow.Steps == nil {
			return invalid("Use a device flow with a steps array.")
		}
		if flow.AllowUnredactedCapture {
			return invalid("Workbench programs require redacted capture.")
		}
		if err := control.ValidateWebViewSteps(flow); err != nil {
			return invalid(err.Error())
		}
		ids := map[string]bool{}
		for i, step := range flow.Steps {
			if step.Arguments == nil {
				flow.Steps[i].Arguments = map[string]any{}
			}
			if step.ID == "" || len(step.ID) > 128 || ids[step.ID] {
				return invalid("Each step needs a unique ID.")
			}
			ids[step.ID] = true
			if err := checkDeviceStep(step, flow.RetryBudget, true); err != nil {
				return err
			}
			if strings.HasPrefix(step.Kind, "clipboard-") {
				return invalid("Clipboard content cannot be retained in a draft.")
			}
			if step.Kind == "text" && step.Target != "" && !inputRef.MatchString(step.Target) {
				return invalid("Use an input reference like {{value}} for typed text.")
			}
		}
		flow.ID = p.ID
		flow.Name = p.Name
		flow.RedactSensitiveContent = true
		p.StepCount = len(flow.Steps)
		data, err := json.Marshal(flow)
		if err != nil {
			return err
		}
		p.Definition = data
	case "browser":
		var def browser.WorkflowDefinitionV2
		if err := protojson.Unmarshal(p.Definition, &def); err != nil {
			return invalid("The browser definition contains invalid workflow fields.")
		}
		if err := workflowservice.ValidateRunSimulation(&def, nil); err != nil {
			return invalid(err.Error())
		}
		ids := map[string]bool{}
		for _, node := range def.Nodes {
			if node.Id == "" || len(node.Id) > 128 || ids[node.Id] {
				return invalid("Each node needs a unique ID.")
			}
			ids[node.Id] = true
			input := node.GetAction().GetInput()
			if input.GetIsSensitive() && input.GetValue() != "" && !inputRef.MatchString(input.GetValue()) {
				return invalid("Replace sensitive text with an input reference before saving.")
			}
		}
		p.StepCount = len(def.Nodes)
	default:
		return invalid("Choose a browser or device program.")
	}
	return nil
}

func (s *service) save(r *http.Request, owner string) (any, error) {
	var p program
	if err := decode(r.Body, &p); err != nil {
		return nil, err
	}
	return s.saveProgram(r.Context(), owner, p)
}

func (s *service) saveProgram(ctx context.Context, owner string, p program) (program, error) {
	if err := p.check(); err != nil {
		return program{}, err
	}
	p.UpdatedAt = s.now().UnixMilli()
	// Compare and insert in the same SQLite statement, including the first
	// revision. Two editors can never replace one another's saved work.
	result, err := s.db.ExecContext(ctx, `INSERT INTO workbench_revisions
        (owner,id,version,name,kind,step_count,device_id,recording_id,definition,updated_at)
        SELECT ?,?,?,?,?,?,?,?,?,?
        WHERE COALESCE((SELECT MAX(version) FROM workbench_revisions WHERE owner=? AND id=?),0)=?
        AND NOT EXISTS(SELECT 1 FROM workbench_revisions WHERE owner=? AND id=? AND version=1 AND kind<>?)`,
		owner, p.ID, p.Version+1, p.Name, p.Kind, p.StepCount, p.DeviceID, p.RecordingID, string(p.Definition), p.UpdatedAt, owner, p.ID, p.Version, owner, p.ID, p.Kind)
	if err != nil {
		return program{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return program{}, err
	}
	if n != 1 {
		return program{}, conflict("This program changed while you were editing. Open the latest version or save your changes as a copy.")
	}
	p.Version++
	return p, nil
}

func (s *service) bookmark(r *http.Request, owner string) (any, error) {
	var b bookmark
	if err := decode(r.Body, &b); err != nil {
		return nil, err
	}
	b.Folder = strings.TrimSpace(b.Folder)
	if b.Ref == "" || len(b.Ref) > 512 || len(b.Folder) > 240 || strings.ContainsAny(b.Folder, "\r\n\x00") {
		return nil, invalid("Choose a shorter folder name.")
	}
	if b.Folder != "" {
		for _, part := range strings.Split(b.Folder, "/") {
			if strings.TrimSpace(part) == "" || part == "." || part == ".." || part != strings.TrimSpace(part) {
				return nil, invalid("Separate folder names with a single slash.")
			}
		}
	}
	var err error
	if !b.Starred && b.Folder == "" {
		_, err = s.db.ExecContext(r.Context(), `DELETE FROM workbench_bookmarks WHERE owner=? AND ref=?`, owner, b.Ref)
	} else {
		_, err = s.db.ExecContext(r.Context(), `INSERT INTO workbench_bookmarks(owner,ref,folder,starred) VALUES(?,?,?,?)
            ON CONFLICT(owner,ref) DO UPDATE SET folder=excluded.folder,starred=excluded.starred`, owner, b.Ref, b.Folder, b.Starred)
	}
	return b, err
}
