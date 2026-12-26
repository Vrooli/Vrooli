package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

type agentRule struct {
	Agent   string     `json:"agent_id"`
	Item    string     `json:"item_id"`
	Mode    string     `json:"mode"`
	Expires *time.Time `json:"expires_at,omitempty"`
}

func (r agentRule) current() agentRule {
	if r.Mode == "always" && (r.Expires == nil || !time.Now().Before(*r.Expires)) {
		r.Mode = "ask_first"
		r.Expires = nil
	}
	return r
}

func (p *PasswordManager) rulesFor(ctx context.Context, ws, agent, item string) ([]agentRule, error) {
	result := []agentRule{}
	if p.memory {
		return p.memoryRules(ws, agent, item), nil
	}
	rows, err := p.db.QueryContext(ctx, `SELECT agent_id,item_id,mode,expires_unix FROM pm_agent_rules WHERE workspace_id=$1 AND ($2='' OR agent_id=$2) AND ($3='' OR item_id=$3) ORDER BY agent_id,item_id`, ws, agent, item)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r agentRule
		var until int64
		if err := rows.Scan(&r.Agent, &r.Item, &r.Mode, &until); err != nil {
			return nil, err
		}
		if until > 0 {
			t := time.Unix(until, 0).UTC()
			r.Expires = &t
		}
		result = append(result, r.current())
	}
	return result, rows.Err()
}

func (p *PasswordManager) ruleMode(ctx context.Context, ws, actor, id string) (string, error) {
	if authorizationPolicy.Current().Open() || id == "" || !strings.HasPrefix(actor, planetPrincipalPrefix) {
		return "inherit", nil
	}
	rules, err := p.rulesFor(ctx, ws, actor, id)
	if err != nil || len(rules) == 0 {
		return "inherit", err
	}
	return rules[0].Mode, nil
}

func automaticItem(item VaultItem) bool {
	_, err := browserTargetOrigin(item.URI)
	return err == nil && !item.ActsForYou && (item.Type == "login" || item.Type == "api_credential") && (item.Who == itemWhoEveryAgent || item.Who == itemWhoSomeAgents)
}

func (p *PasswordManager) automaticPlace(ctx context.Context, ws, id, op, mode string) bool {
	item, err := p.jobItem(ctx, ws, id)
	return err == nil && permitsAutomatic(item, op, mode)
}

func permitsAutomatic(item VaultItem, op, mode string) bool {
	return automaticItem(item) && (mode == "always" || mode == "inherit" && item.Who == itemWhoEveryAgent) && (op == "use" || op == "inject" && item.Type == "login")
}

func (p *PasswordManager) brokerOnly(ctx context.Context, ws, id string) bool {
	if id == "" {
		return false
	}
	b, err := p.keyBudget(ctx, ws, id, nil, time.Now())
	return err != nil || b.Cost > 0
}

// Re-check policy at the point of use, including grants inherited via a group.
func (p *PasswordManager) allowsByRule(ctx context.Context, g grantRecord, actor, id, op string) bool {
	if op != "use" && p.brokerOnly(ctx, g.WorkspaceID, id) {
		return false
	}
	if p.checkJobAgent(ctx, g.WorkspaceID, actor) != nil {
		return false
	}
	mode, err := p.ruleMode(ctx, g.WorkspaceID, actor, id)
	if err != nil || mode == "never" {
		return false
	}
	return g.CreatedBy != "access-rule" || p.automaticPlace(ctx, g.WorkspaceID, id, op, mode)
}

func (p *PasswordManager) evaluateJob(ctx context.Context, r accessRequest) (accessRequest, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	automatic := r.AlwaysAllowed && r.Kind == "job" && !r.Rolling && (strings.HasPrefix(r.RequestedBy, planetPrincipalPrefix) || strings.HasPrefix(r.RequestedBy, "agent-run:"))
	for _, place := range r.Places {
		mode, err := p.ruleMode(ctx, r.WorkspaceID, r.RequestedBy, place.ItemID)
		if err != nil {
			return accessRequest{}, err
		}
		if mode == "never" {
			return p.answerUnderPolicy(ctx, r.WorkspaceID, "access-rule", r.ID, r.RequestDigest, "denied", "Agent rule", "job", jobLoginInput{})
		}
		automatic = automatic && p.automaticPlace(ctx, r.WorkspaceID, place.ItemID, place.Operation, mode)
	}
	if !automatic {
		return r, nil
	}
	return p.answerUnderPolicy(ctx, r.WorkspaceID, "access-rule", r.ID, r.RequestDigest, "approved", "Agent rule", "job", jobLoginInput{})
}

func (p *PasswordManager) changeRule(ctx context.Context, ws string, r agentRule) (agentRule, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	a, err := p.getPlanet(ctx, ws, r.Agent)
	if err != nil || r.Item == "" {
		return agentRule{}, errAccessDenied
	}
	r.Expires = nil
	switch r.Mode {
	case "always":
		item, err := p.jobItem(ctx, ws, r.Item)
		if err != nil || a.Status == "stopped" || !automaticItem(item) {
			return agentRule{}, errAccessDenied
		}
		expiry := time.Now().UTC().Add(rollingGrantQuietWindow).Truncate(time.Second)
		r.Expires = &expiry
	case "never", "ask_first", "inherit":
	default:
		return agentRule{}, errors.New("invalid agent rule")
	}
	return r, p.changePolicy(ctx, ws, []agentRule{r}, nil)
}

// The upsert takes a PostgreSQL row lock or the SQLite write lock. Every
// writer uses the same order, before inspecting an agent, grant or item.
func lockAgentPolicy(ctx context.Context, tx *sql.Tx, ws string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO pm_agent_policy(workspace_id,generation) VALUES($1,1) ON CONFLICT(workspace_id) DO UPDATE SET generation=pm_agent_policy.generation+1`, ws)
	return err
}

// changePolicy commits a policy change and retires affected grants together.
// An empty rule mode demotes automatic access within the supplied scope.
// update runs under the memory lock or with the locked transaction.
func (p *PasswordManager) changePolicy(ctx context.Context, ws string, rules []agentRule, update func(*sql.Tx) error) error {
	var ids []string
	var err error
	if p.memory {
		ids, err = p.changeMemoryPolicy(ws, rules, update)
	} else {
		ids, err = p.changeStoredPolicy(ctx, ws, rules, update)
	}
	if err != nil {
		return err
	}
	for _, id := range ids {
		p.terminateCredentialUse(ctx, ws, id, "", "policy_changed")
	}
	return nil
}

func activePlanet(ctx context.Context, tx *sql.Tx, ws, agent string) bool {
	var status string
	return tx.QueryRowContext(ctx, `SELECT status FROM pm_planets WHERE workspace_id=$1 AND id=$2`, ws, agent).Scan(&status) == nil && status != "stopped"
}

func (p *PasswordManager) resumePlanet(ctx context.Context, ws, id string) (planetRecord, error) {
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	a, err := p.getPlanet(ctx, ws, id)
	if err != nil || a.Status != "stopped" {
		return planetRecord{}, errAccessDenied
	}
	a.StoppedAt = time.Time{}
	a.Status = "named"
	err = p.changePolicy(ctx, ws, []agentRule{{Agent: id}}, func(tx *sql.Tx) error {
		if p.memory {
			p.planets[id] = a
			return nil
		}
		res, err := tx.ExecContext(ctx, `UPDATE pm_planets SET status='named',stopped_at=NULL WHERE workspace_id=$1 AND id=$2 AND status='stopped'`, ws, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errDecisionConflict
		}
		return nil
	})
	return a, err
}

func (h *passwordManagerHandlers) agentRuleHandler(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityGrantManage); err != nil {
		writeVaultError(w, err)
		return
	}
	ws, actor := requestIdentity(r)
	ctx := r.Context()
	if r.Method == "GET" {
		rules, err := h.manager.rulesFor(ctx, ws, "", "")
		if err != nil {
			writeVaultError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"rules": rules})
		return
	}
	h.updateAgentRule(w, r, ws, actor)
}

// Decisions may be prepared by one process while another stops an agent.
// Re-read authority under the workspace lock held through grant publication.
func (p *PasswordManager) checkDecisionPolicy(ctx context.Context, tx *sql.Tx, r *accessRequest) error {
	ws, agent := r.WorkspaceID, r.RequestedBy
	if err := lockAgentPolicy(ctx, tx, ws); err != nil {
		return err
	}
	if r.Status == "denied" {
		return nil
	}
	if strings.HasPrefix(agent, planetPrincipalPrefix) && !authorizationPolicy.Current().Open() && !activePlanet(ctx, tx, ws, agent) {
		return errAccessDenied
	}
	if err := checkCurrentGrant(ctx, tx, r); err != nil {
		return err
	}
	for _, place := range r.Places {
		if err := p.checkPlacePolicy(ctx, tx, r, place); err != nil {
			return err
		}
	}
	return nil
}

func retireGrantIDs(ctx context.Context, tx *sql.Tx, ws string, r agentRule) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `UPDATE pm_grants SET status='revoked' WHERE workspace_id=$1 AND principal_type='agent' AND status='active' AND ($2='' OR principal_id=$2) AND ($3='' OR item_id=$3) RETURNING id`, ws, r.Agent, r.Item)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (p *PasswordManager) memoryRules(ws, agent, item string) []agentRule {
	result := []agentRule{}
	p.mu.RLock()
	defer p.mu.RUnlock()
	for key, r := range p.agentRules {
		if key[0] == ws && r.matches(agent, item) {
			result = append(result, r.current())
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		return a.Agent < b.Agent || a.Agent == b.Agent && a.Item < b.Item
	})
	return result
}

func (r agentRule) matches(agent, item string) bool {
	return (agent == "" || agent == r.Agent) && (item == "" || item == r.Item)
}

func (p *PasswordManager) applyMemoryRule(ws string, r agentRule) {
	if p.agentRules == nil {
		p.agentRules = make(map[[3]string]agentRule)
	}
	key := [3]string{ws, r.Agent, r.Item}
	switch r.Mode {
	case "":
		for k, v := range p.agentRules {
			if k[0] == ws && v.matches(r.Agent, r.Item) && v.Mode == "always" {
				v.Mode = "ask_first"
				v.Expires = nil
				p.agentRules[k] = v
			}
		}
	case "inherit":
		delete(p.agentRules, key)
	default:
		p.agentRules[key] = r
	}
}

func (p *PasswordManager) retireMemoryGrants(ws string, r agentRule) []string {
	var ids []string
	for id, g := range p.grants {
		if g.WorkspaceID == ws && g.Status == "active" && g.PrincipalType == "agent" && (r.Agent == "" || g.PrincipalID == r.Agent) && (r.Item == "" || g.ItemID == r.Item) {
			g.Status = "revoked"
			p.grants[id] = g
			ids = append(ids, id)
		}
	}
	return ids
}

func (p *PasswordManager) changeMemoryPolicy(ws string, rules []agentRule, update func(*sql.Tx) error) ([]string, error) {
	var ids []string
	p.mu.Lock()
	defer p.mu.Unlock()
	if update != nil {
		if err := update(nil); err != nil {
			return nil, err
		}
	}
	for _, r := range rules {
		p.applyMemoryRule(ws, r)
		ids = append(ids, p.retireMemoryGrants(ws, r)...)
	}
	for id, s := range p.brokers {
		if s.Workspace == ws && contains(ids, s.GrantID) {
			s.Status = "revoked"
			p.brokers[id] = s
		}
	}

	return ids, nil
}

func (p *PasswordManager) persistRule(ctx context.Context, tx *sql.Tx, ws string, r agentRule) error {
	if r.Mode == "always" {
		item, err := p.readJobItem(ctx, tx, ws, r.Item)
		if err != nil || !automaticItem(item) || !activePlanet(ctx, tx, ws, r.Agent) {
			return errAccessDenied
		}
	}
	var err error
	switch r.Mode {
	case "":
		_, err = tx.ExecContext(ctx, `UPDATE pm_agent_rules SET mode='ask_first',expires_unix=0 WHERE workspace_id=$1 AND ($2='' OR agent_id=$2) AND ($3='' OR item_id=$3) AND mode='always'`, ws, r.Agent, r.Item)
	case "inherit":
		_, err = tx.ExecContext(ctx, `DELETE FROM pm_agent_rules WHERE workspace_id=$1 AND agent_id=$2 AND item_id=$3`, ws, r.Agent, r.Item)
	default:
		var until int64
		if r.Expires != nil {
			until = r.Expires.Unix()
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO pm_agent_rules(workspace_id,agent_id,item_id,mode,expires_unix) VALUES($1,$2,$3,$4,$5) ON CONFLICT(workspace_id,agent_id,item_id) DO UPDATE SET mode=excluded.mode,expires_unix=excluded.expires_unix`, ws, r.Agent, r.Item, r.Mode, until)
	}
	return err
}

func (p *PasswordManager) changeStoredPolicy(ctx context.Context, ws string, rules []agentRule, update func(*sql.Tx) error) ([]string, error) {
	var ids []string
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockAgentPolicy(ctx, tx, ws); err != nil {
		return nil, err
	}
	if update != nil {
		if err := update(tx); err != nil {
			return nil, err
		}
	}
	for _, r := range rules {
		if err := p.persistRule(ctx, tx, ws, r); err != nil {
			return nil, err
		}
		revoked, err := retireGrantIDs(ctx, tx, ws, r)
		if err != nil {
			return nil, err
		}
		ids = append(ids, revoked...)
		for _, id := range revoked {
			if _, err := tx.ExecContext(ctx, `UPDATE pm_broker_sessions SET status='revoked' WHERE workspace_id=$1 AND grant_id=$2`, ws, id); err != nil {
				return nil, err
			}
		}
	}
	return ids, tx.Commit()
}

func (p *PasswordManager) checkPlacePolicy(ctx context.Context, tx *sql.Tx, r *accessRequest, place accessRequestPlace) error {
	ws, agent := r.WorkspaceID, r.RequestedBy
	var mode string
	var cost int64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT CASE WHEN mode='always' AND expires_unix<=$4 THEN 'ask_first' ELSE mode END FROM pm_agent_rules WHERE workspace_id=$1 AND agent_id=$2 AND item_id=$3),'inherit'),COALESCE((SELECT max_cost FROM pm_key_limits WHERE workspace_id=$1 AND item_id=$3),0)`, ws, agent, place.ItemID, time.Now().Unix()).Scan(&mode, &cost)
	if err != nil {
		return err
	}
	if !allowsOperation(mode, cost, place.Operation) {
		return errAccessDenied
	}
	if r.DecidedBy == "access-rule" {
		item, err := p.readJobItem(ctx, tx, ws, place.ItemID)
		if err != nil || !permitsAutomatic(item, place.Operation, mode) {
			return errAccessDenied
		}
	}
	return nil
}

func allowsOperation(mode string, cost int64, operation string) bool {
	return (mode != "never" || authorizationPolicy.Current().Open()) && (cost <= 0 || operation == "use")
}

func (h *passwordManagerHandlers) updateAgentRule(w http.ResponseWriter, r *http.Request, ws, actor string) {
	ctx := r.Context()
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var body struct {
		Mode       string `json:"mode"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeVaultError(w, err)
		return
	}
	agent, item := mux.Vars(r)["id"], mux.Vars(r)["item"]
	if item == "" || body.Mode == "always" || body.Mode == "inherit" {
		if err := h.manager.checkProof(r, "agent.rule", body.Passphrase); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	var result any
	var err error
	action := "agent.resume"
	if item == "" {
		result, err = h.manager.resumePlanet(ctx, ws, agent)
	} else {
		action = "agent.rule." + body.Mode
		result, err = h.manager.changeRule(ctx, ws, agentRule{Agent: agent, Item: item, Mode: body.Mode})
	}
	if err != nil {
		writeVaultError(w, err)
		return
	}
	h.manager.recordAudit(ctx, auditEvent{WorkspaceID: ws, ActorID: actor, ItemID: item, Action: action, Outcome: "success", Detail: agent})
	writeJSON(w, 200, result)
}

func checkCurrentGrant(ctx context.Context, tx *sql.Tx, r *accessRequest) error {
	if r.GrantID != "" {
		var available bool
		if err := tx.QueryRowContext(ctx, `SELECT status='active' AND expires_at>CURRENT_TIMESTAMP AND (NOT one_use OR use_count=0) FROM pm_grants WHERE workspace_id=$1 AND id=$2`, r.WorkspaceID, r.GrantID).Scan(&available); err != nil || !available {
			return errAccessDenied
		}
	}
	return nil
}
