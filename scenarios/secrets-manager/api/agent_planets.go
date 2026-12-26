//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// An agent is a planet: a named worker that stays while its runs come and go.
// A run proves who is asking with a signed identity token; the planet is only
// how the owner recognises that worker. A planet is keyed by what the signed
// token says about the worker -- the tool and the project (the line of work its
// conversation belongs to) -- so later runs of the same tool on the same
// project join the planet it already has. Grants and asks point at the planet,
// so access outlives one run. This is the design's answer to "Echo is the same
// agent every day": the run is the proof, the planet is the recognition.

// planetPrincipalPrefix marks a principal that names a planet rather than a
// single run. It keeps a planet from colliding with a run ("agent-run:...") or
// a workspace member.
const planetPrincipalPrefix = "planet:"

var errPlanetNotFound = errors.New("no such agent")

// planetRecord is one agent. Tool and project are the signed facts a run
// presents; the owner chooses name once and it stays.
type planetRecord struct {
	InsideItemIDs []string  `json:"inside_item_ids,omitempty"`
	FinishedJobs  int       `json:"finished_jobs"`
	ID            string    `json:"id"`
	WorkspaceID   string    `json:"workspace_id"`
	Tool          string    `json:"tool"`
	Project       string    `json:"project,omitempty"`
	PrincipalID   string    `json:"principal_id"`
	Name          string    `json:"name"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	ConfirmedAt   time.Time `json:"confirmed_at,omitempty"`
	StoppedAt     time.Time `json:"stopped_at,omitempty"`
}

// newPlanetPrincipal derives a planet's principal from the signed facts a run
// presents. It is deterministic and pure, so the HTTP boundary can name a
// planet without a database round-trip and two runs of the same tool and
// project always meet on the same planet.
func newPlanetPrincipal(workspace, tool, project string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(workspace) + "\x00" + strings.TrimSpace(tool) + "\x00" + strings.TrimSpace(project)))
	return planetPrincipalPrefix + hex.EncodeToString(sum[:16])
}

// planetToolLabel turns a harness key ("claude-code") into a name a person
// reads ("Claude Code"). It is only the provisional name; the owner confirms
// the real one.
func planetToolLabel(tool string) string {
	tool = strings.TrimSpace(tool)
	if tool == "" {
		return "An agent"
	}
	parts := strings.FieldsFunc(tool, func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == ' ' })
	for i, part := range parts {
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}

// ensurePlanet records a planet the first time a run of its tool and project
// acts. The record is created at the safest status ("new", awaiting a name);
// repeating the call for the same (workspace, tool, project) is a no-op, which
// is how a later run joins the planet its predecessor made.
func (p *PasswordManager) ensurePlanet(ctx context.Context, workspace, principal, tool, project string) error {
	workspace = strings.TrimSpace(workspace)
	tool = strings.TrimSpace(tool)
	project = strings.TrimSpace(project)
	principal = strings.TrimSpace(principal)
	if workspace == "" || principal == "" {
		return nil
	}
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		if _, ok := p.planets[principal]; ok {
			return nil
		}
		p.planets[principal] = planetRecord{ID: principal, WorkspaceID: workspace, Tool: tool, Project: project, PrincipalID: principal, Name: planetToolLabel(tool), Status: "new", CreatedAt: time.Now().UTC()}
		return nil
	}
	_, err := p.db.ExecContext(ctx, `INSERT INTO pm_planets(id,workspace_id,tool,project,principal_id,name,status) VALUES($1,$2,$3,$4,$5,$6,'new') ON CONFLICT DO NOTHING`, principal, workspace, tool, project, principal, planetToolLabel(tool))
	return err
}

// listPlanets returns every agent the owner has met, newest first, so the
// Agents page can show who may open what.
func (p *PasswordManager) listPlanets(ctx context.Context, workspace string) ([]planetRecord, error) {
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		records := make([]planetRecord, 0, len(p.planets))
		for _, record := range p.planets {
			if record.WorkspaceID == workspace {
				records = append(records, record)
			}
		}
		sortPlanets(records)
		return records, nil
	}
	rows, err := p.db.QueryContext(ctx, `SELECT id,workspace_id,tool,COALESCE(project,''),principal_id,name,status,created_at,confirmed_at,stopped_at FROM pm_planets WHERE workspace_id=$1`, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := make([]planetRecord, 0)
	for rows.Next() {
		var record planetRecord
		var created string
		var confirmed, stopped sql.NullString
		if err := rows.Scan(&record.ID, &record.WorkspaceID, &record.Tool, &record.Project, &record.PrincipalID, &record.Name, &record.Status, &created, &confirmed, &stopped); err != nil {
			return nil, err
		}
		record.CreatedAt, record.ConfirmedAt, record.StoppedAt = parseTime(created), parseTime(confirmed.String), parseTime(stopped.String)
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortPlanets(records)
	return records, nil
}

// sortPlanets puts what needs the owner first (an unnamed planet), then by name.
func sortPlanets(records []planetRecord) {
	sort.SliceStable(records, func(i, j int) bool {
		leftNew, rightNew := records[i].Status == "new", records[j].Status == "new"
		if leftNew != rightNew {
			return leftNew
		}
		return records[i].Name < records[j].Name
	})
}

// getPlanet loads one planet by principal, or returns errPlanetNotFound.
func (p *PasswordManager) getPlanet(ctx context.Context, workspace, id string) (planetRecord, error) {
	if p.memory {
		p.mu.RLock()
		defer p.mu.RUnlock()
		record, ok := p.planets[strings.TrimSpace(id)]
		if !ok || record.WorkspaceID != workspace {
			return planetRecord{}, errPlanetNotFound
		}
		return record, nil
	}
	var record planetRecord
	var created string
	var confirmed, stopped sql.NullString
	err := p.db.QueryRowContext(ctx, `SELECT id,workspace_id,tool,COALESCE(project,''),principal_id,name,status,created_at,confirmed_at,stopped_at FROM pm_planets WHERE id=$1 AND workspace_id=$2`, strings.TrimSpace(id), workspace).Scan(&record.ID, &record.WorkspaceID, &record.Tool, &record.Project, &record.PrincipalID, &record.Name, &record.Status, &created, &confirmed, &stopped)
	if err != nil {
		return planetRecord{}, errPlanetNotFound
	}
	record.CreatedAt, record.ConfirmedAt, record.StoppedAt = parseTime(created), parseTime(confirmed.String), parseTime(stopped.String)
	return record, nil
}

// namePlanet confirms the one name an agent keeps. Naming a stopped planet
// leaves it stopped.
func (p *PasswordManager) namePlanet(ctx context.Context, workspace, id, name string) (planetRecord, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return planetRecord{}, errors.New("a name is required")
	}
	record, err := p.getPlanet(ctx, workspace, id)
	if err != nil {
		return planetRecord{}, err
	}
	record.Name, record.ConfirmedAt = name, time.Now().UTC()
	if record.Status != "stopped" {
		record.Status = "named"
	}
	if p.memory {
		p.mu.Lock()
		p.planets[record.ID] = record
		p.mu.Unlock()
		return record, nil
	}
	_, err = p.db.ExecContext(ctx, `UPDATE pm_planets SET name=$1,status=CASE WHEN status='stopped' THEN status ELSE $2 END,confirmed_at=CURRENT_TIMESTAMP WHERE id=$3 AND workspace_id=$4`, record.Name, record.Status, record.ID, workspace)
	return record, err
}

// stopPlanet ends an agent: it is marked stopped and every grant it holds is
// revoked, so a stopped agent can open nothing until the owner lets it back.
func (p *PasswordManager) stopPlanet(ctx context.Context, workspace, id string) (planetRecord, error) {
	records, err := p.stopCrew(ctx, workspace, []string{id})
	if err != nil {
		return planetRecord{}, err
	}
	return records[0], nil
}

// Crews are a view of the current list. Stop the exact members displayed at
// confirmation time, even if a new agent joins before this request arrives.
func (p *PasswordManager) stopCrew(ctx context.Context, ws string, ids []string) ([]planetRecord, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	if len(ids) == 0 {
		return nil, errAccessDenied
	}
	now := time.Now().UTC()
	records := make([]planetRecord, 0, len(ids))
	rules := make([]agentRule, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		a, err := p.getPlanet(ctx, ws, id)
		if err != nil || seen[a.ID] {
			return nil, errAccessDenied
		}
		seen[a.ID] = true
		a.Status = "stopped"
		a.StoppedAt = now
		if a.ConfirmedAt.IsZero() {
			a.ConfirmedAt = now
		}
		records = append(records, a)
		rules = append(rules, agentRule{Agent: a.PrincipalID})
	}
	err := p.changePolicy(ctx, ws, rules, func(tx *sql.Tx) error {
		return p.persistCrewStop(ctx, tx, ws, records)
	})
	return records, err
}

func (h *passwordManagerHandlers) stopCrewHandler(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityGrantManage); err != nil {
		writeVaultError(w, err)
		return
	}
	var body struct {
		IDs []string `json:"agent_ids"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeVaultError(w, err)
		return
	}
	ws, actor := requestIdentity(r)
	records, err := h.manager.stopCrew(r.Context(), ws, body.IDs)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	for _, a := range records {
		h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: ws, ActorID: actor, Action: "agent.planet.stop", Detail: a.ID, Outcome: "success"})
	}
	writeJSON(w, 200, map[string]int{"stopped": len(records)})
}

// noteAgentPlanet records the planet behind an agent request the first time it
// acts. It reads the signed tool and project the boundary placed in the request
// context, so a store failure is reported but never blocks the ask itself.
func (h *passwordManagerHandlers) noteAgentPlanet(r *http.Request, workspace, actor string) {
	auth, ok := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
	if !ok || auth.Role != "agent" || strings.TrimSpace(auth.PlanetTool) == "" || strings.TrimSpace(auth.PlanetProject) == "" {
		return
	}
	if _, err := h.manager.getPlanet(r.Context(), workspace, actor); err == nil {
		return
	}
	if err := h.manager.ensurePlanet(r.Context(), workspace, actor, auth.PlanetTool, auth.PlanetProject); err != nil {
		h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "agent.planet.register", Outcome: "failure", Detail: err.Error()})
	}
}

// listAgentsHandler returns every agent the owner has met.
func (h *passwordManagerHandlers) listAgentsHandler(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	agents, err := h.manager.listPlanets(r.Context(), workspace)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if err := h.manager.addPlanetActivity(r.Context(), workspace, agents); err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": agents})
}

// nameAgentHandler confirms the one name an agent keeps.
func (h *passwordManagerHandlers) nameAgentHandler(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityGrantManage); err != nil {
		writeVaultError(w, err)
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	record, err := h.manager.namePlanet(r.Context(), workspace, mux.Vars(r)["id"], input.Name)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "agent.planet.name", Outcome: "success", Detail: record.Name})
	writeJSON(w, http.StatusOK, record)
}

// stopAgentHandler ends an agent and every grant it holds.
func (h *passwordManagerHandlers) stopAgentHandler(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityGrantManage); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	record, err := h.manager.stopPlanet(r.Context(), workspace, mux.Vars(r)["id"])
	if err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: workspace, ActorID: actor, Action: "agent.planet.stop", Outcome: "success", Detail: record.Name})
	writeJSON(w, http.StatusOK, record)
}

// registerAgentRoutes mounts the Agents surface: the list of agents the owner
// has met, the one name an agent keeps, and the switch that stops it.
func (h *passwordManagerHandlers) registerAgentRoutes(r *mux.Router) {
	r.HandleFunc("/agents/stop-crew", h.stopCrewHandler).Methods(http.MethodPost)
	r.HandleFunc("/agent-rules", h.agentRuleHandler).Methods(http.MethodGet)
	r.HandleFunc("/agents/{id}/rules/{item}", h.agentRuleHandler).Methods(http.MethodPut)
	r.HandleFunc("/agents/{id}/resume", h.agentRuleHandler).Methods(http.MethodPost)
	r.HandleFunc("/access-requests/{id}/narrow", h.narrowJobHandler).Methods(http.MethodPost)
	r.HandleFunc("/agents", h.listAgentsHandler).Methods(http.MethodGet)
	r.HandleFunc("/agents/{id}/name", h.nameAgentHandler).Methods(http.MethodPut)
	r.HandleFunc("/agents/{id}/stop", h.stopAgentHandler).Methods(http.MethodPost)
}

func (p *PasswordManager) persistCrewStop(ctx context.Context, tx *sql.Tx, ws string, records []planetRecord) error {
	for _, a := range records {
		if err := p.revokeSteps(ctx, tx, ws, a.PrincipalID); err != nil {
			return err
		}
		if p.memory {
			p.planets[a.ID] = a
			continue
		}
		res, err := tx.ExecContext(ctx, `UPDATE pm_planets SET status='stopped',stopped_at=CURRENT_TIMESTAMP,confirmed_at=COALESCE(confirmed_at,CURRENT_TIMESTAMP) WHERE id=$1 AND workspace_id=$2`, a.ID, ws)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errDecisionConflict
		}
	}
	return nil
}
