package workbench

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
)

var checkNode = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)

// Profiles hold decisions and budgets only. A run signs the exact resolved
// policy and its own page checkpoints, independent of future profile edits.
type checkPolicy struct {
	Accessibility string  `json:"accessibility"`
	Console       string  `json:"console"`
	Network       string  `json:"network"`
	Effort        string  `json:"effort"`
	Prediction    string  `json:"prediction"`
	Lighthouse    string  `json:"lighthouse"`
	MaxClicks     int     `json:"max_clicks"`
	MaxDistance   int     `json:"max_distance"`
	MaxDifficulty float64 `json:"max_difficulty"`
}

type checkPlan struct {
	checkPolicy
	Checkpoints []string     `json:"checkpoints,omitempty"`
	Visual      *visualCheck `json:"visual,omitempty"`
}

type checkProfile struct {
	ID      string      `json:"id"`
	Version int         `json:"version"`
	Name    string      `json:"name"`
	Policy  checkPolicy `json:"policy"`
}

func (p checkPolicy) validate(visual bool) error {
	active := visual
	for _, mode := range []string{p.Accessibility, p.Console, p.Network, p.Effort, p.Prediction, p.Lighthouse} {
		switch mode {
		case "off":
		case "report", "block":
			active = true
		default:
			return invalid("Choose Block, Report or Off for every check.")
		}
	}
	if p.Prediction == "block" {
		return invalid("Pointing difficulty is an estimate. Choose Report or Off.")
	}
	if !active {
		return invalid("Choose at least one check or use the steps-only option.")
	}
	if p.MaxClicks < 1 || p.MaxClicks > 256 || p.MaxDistance < 1 || p.MaxDistance > 100000 || p.MaxDifficulty < 0.1 || p.MaxDifficulty > 20 {
		return invalid("Choose 1–256 clicks, 1–100,000 CSS pixels and 0.1–20 bits of pointing difficulty.")
	}
	return nil
}

// A portable policy never retains a frame authorization, even while a
// comparison is pending. Re-running always needs a fresh selection.
func (p checkPlan) retained() checkPlan {
	p.Visual = nil
	return p
}

func (p checkPlan) capture() contracts.JourneyCapture {
	return contracts.JourneyCapture{Console: p.Console != "off", Network: p.Network != "off", Interactions: p.Effort != "off" || p.Prediction != "off", Checkpoints: p.Checkpoints}
}

func (p *checkPlan) validate(def *browser.WorkflowDefinitionV2) error {
	if p == nil {
		return nil
	}
	if err := p.checkPolicy.validate(p.Visual != nil); err != nil {
		return err
	}
	// The per-page probes share the simulation owner's single-context limits.
	if err := workflowservice.ValidateRunSimulation(def, &base.BrowserSimulation{Network: base.BrowserNetworkMode_BROWSER_NETWORK_MODE_ONLINE}); err != nil {
		return invalid("Use an anonymous browser and one tab without subflows, media, proxies, custom headers or network mocks for these checks.")
	}
	if p.Lighthouse != "off" {
		if _, ok := reviewedRoute(def); !ok {
			return invalid("For Lighthouse, start with a named local scenario and one configured route without a query or fragment.")
		}
	}
	if p.Accessibility == "off" && len(p.Checkpoints) == 0 {
		p.Checkpoints = nil
		return nil
	}
	if p.Accessibility == "off" || len(p.Checkpoints) < 1 || len(p.Checkpoints) > 3 {
		return invalid("Select one to three accessibility checkpoints when this check is on.")
	}
	nodes := map[string]bool{}
	for _, n := range def.GetNodes() {
		nodes[n.Id] = true
	}
	for _, id := range p.Checkpoints {
		if !nodes[id] || !checkNode.MatchString(id) {
			return invalid("Choose distinct page checkpoints from this revision.")
		}
		delete(nodes, id)
	}
	return nil
}

func (s *service) checkProfiles(r *http.Request, owner string) (any, error) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id,version,name,policy FROM workbench_check_profiles WHERE owner=? ORDER BY name COLLATE NOCASE,id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []checkProfile{}
	for rows.Next() {
		var item checkProfile
		var policy []byte
		if err := rows.Scan(&item.ID, &item.Version, &item.Name, &policy); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(policy, &item.Policy); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return map[string]any{"profiles": items}, rows.Err()
}

func (s *service) saveChecks(r *http.Request, owner string) (any, error) {
	var item checkProfile
	if err := decode(r.Body, &item); err != nil {
		return nil, err
	}
	item.Name = strings.TrimSpace(item.Name)
	if item.Name == "" || len(item.Name) > 240 || strings.ContainsAny(item.Name, "\r\n\x00") {
		return nil, invalid("Use a short profile name.")
	}
	if err := item.Policy.validate(false); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(item.Policy)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	var n int64
	if item.ID == "" && item.Version == 0 {
		item.ID = uuid.NewString()
		changed, err := s.db.ExecContext(ctx, `INSERT INTO workbench_check_profiles(owner,id,version,name,policy)
     SELECT ?,?,1,?,? WHERE (SELECT count(*) FROM workbench_check_profiles WHERE owner=?)<50 ON CONFLICT DO NOTHING`, owner, item.ID, item.Name, string(raw), owner)
		if err != nil {
			return nil, err
		}
		n, err = changed.RowsAffected()
		if err != nil {
			return nil, err
		}
	} else {
		if uuid.Validate(item.ID) != nil || item.Version < 1 {
			return nil, invalid("Choose a saved check profile.")
		}
		changed, err := s.db.ExecContext(ctx, `UPDATE OR IGNORE workbench_check_profiles SET version=version+1,name=?,policy=? WHERE owner=? AND id=? AND version=?`, item.Name, string(raw), owner, item.ID, item.Version)
		if err != nil {
			return nil, err
		}
		n, err = changed.RowsAffected()
		if err != nil {
			return nil, err
		}
	}
	if n != 1 {
		return nil, conflict("Refresh your profiles and choose an unused name or update an existing profile. You can keep up to 50 profiles.")
	}
	item.Version++
	return item, nil
}

// Deleting a profile removes only a reusable input. Existing signed reviews
// and reports already contain the policy they approved.
func (s *service) deleteChecks(r *http.Request, owner string) (any, error) {
	id := mux.Vars(r)["id"]
	var input struct {
		Version int `json:"version"`
	}
	if err := decode(r.Body, &input); err != nil {
		return nil, err
	}
	if uuid.Validate(id) != nil || input.Version < 1 {
		return nil, invalid("Choose a saved check profile.")
	}
	result, err := s.db.ExecContext(r.Context(), "DELETE FROM workbench_check_profiles WHERE owner=? AND id=? AND version=?", owner, id, input.Version)
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return nil, conflict("This check profile changed. Refresh before removing it.")
	}
	return map[string]string{"id": id}, nil
}
