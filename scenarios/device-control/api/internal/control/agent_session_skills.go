package control

import (
	"context"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/skills"
)

// AgentSessionSkillView is one declared skill projected against the session's
// selected device surface. Applicability is derived from the same executable
// steps and gap reasons the flow owner uses; it never guesses from a strategy
// name.
type AgentSessionSkillView struct {
	skills.Skill
	Applicable bool     `json:"applicable"`
	Gaps       []string `json:"gaps,omitempty"`
}

// AgentSessionSkills is the session-scoped skill catalog read.
type AgentSessionSkills struct {
	SessionID      string                  `json:"session_id"`
	Revision       int64                   `json:"revision"`
	DeviceID       string                  `json:"device_id"`
	Transport      string                  `json:"transport,omitempty"`
	CatalogVersion int                     `json:"catalog_version"`
	Skills         []AgentSessionSkillView `json:"skills"`
}

// AgentSessionSkillInput names one declared skill, its typed arguments and the
// session revision the caller planned against.
type AgentSessionSkillInput struct {
	Skill            string         `json:"skill"`
	Arguments        map[string]any `json:"arguments,omitempty"`
	ExpectedRevision int64          `json:"expected_revision"`
}

// SetSkillCatalog installs the loaded catalog (including any operator overlay).
func (s *Service) SetSkillCatalog(catalog skills.Catalog) {
	s.mu.Lock()
	s.skillCatalog = catalog.Clone()
	s.mu.Unlock()
}

// SkillCatalog returns the active declared catalog.
func (s *Service) SkillCatalog() skills.Catalog {
	s.mu.Lock()
	catalog := s.skillCatalog
	s.mu.Unlock()
	if strings.TrimSpace(catalog.Schema) == "" || len(catalog.Skills) == 0 {
		return skills.DefaultCatalog()
	}
	return catalog.Clone()
}

// Skill returns one declared skill by id.
func (s *Service) Skill(id string) (skills.Skill, bool) {
	return s.SkillCatalog().Find(id)
}

// AgentSessionSkills projects the declared skill catalog against one session's
// device surface so a caller learns which skills apply and why any do not.
func (s *Service) AgentSessionSkills(ctx context.Context, owner, id string) (AgentSessionSkills, error) {
	snapshot, allowed, transport, gaps, err := s.sessionSkillSurface(ctx, owner, id)
	if err != nil {
		return AgentSessionSkills{}, err
	}
	catalog := s.SkillCatalog()
	views := make([]AgentSessionSkillView, 0, len(catalog.Skills))
	for _, skill := range catalog.Skills {
		missing := unresolvedSkillGaps(skill, allowed, gaps)
		views = append(views, AgentSessionSkillView{
			Skill: skill, Applicable: len(missing) == 0, Gaps: missing,
		})
	}
	return AgentSessionSkills{
		SessionID: snapshot.ID, Revision: snapshot.Revision, DeviceID: snapshot.DeviceID,
		Transport: transport, CatalogVersion: catalog.Version, Skills: views,
	}, nil
}

// RunCatalogAgentSessionSkill resolves one declared skill with typed arguments,
// refuses it when the session's selected device cannot execute a step, and runs
// the resolved coordinate-free actions as one delegated skill turn. The flow
// owner still owns lease, readback, evidence, steering and pause boundaries.
func (s *Service) RunCatalogAgentSessionSkill(ctx context.Context, owner, id string, input AgentSessionSkillInput) (AgentSessionBatchResult, error) {
	if input.ExpectedRevision <= 0 {
		return AgentSessionBatchResult{}, fmt.Errorf("expected_revision is required; read the session and pass its current revision")
	}
	snapshot, allowed, _, gaps, err := s.sessionSkillSurface(ctx, owner, id)
	if err != nil {
		return AgentSessionBatchResult{}, err
	}
	catalog := s.SkillCatalog()
	resolved, rendered, err := catalog.Resolve(input.Skill, input.Arguments)
	if err != nil {
		return AgentSessionBatchResult{}, err
	}
	if missing := unresolvedSkillGaps(resolved, allowed, gaps); len(missing) > 0 {
		return AgentSessionBatchResult{}, fmt.Errorf("skill %q is not applicable to device %q: %s", resolved.ID, snapshot.DeviceID, strings.Join(missing, "; "))
	}
	actions := make([]AgentSessionAction, 0, len(rendered))
	for _, action := range rendered {
		actions = append(actions, AgentSessionAction{Kind: action.Kind, Target: action.Target, Arguments: action.Arguments})
	}
	arguments := make(map[string]any, len(input.Arguments))
	for key, value := range input.Arguments {
		arguments[key] = value
	}
	return s.runAgentSessionSkill(ctx, owner, id, resolved.ID, actions, input.ExpectedRevision, map[string]any{
		"source": "catalog", "catalog_version": catalog.Version, "arguments": arguments,
	})
}

func (s *Service) sessionSkillSurface(ctx context.Context, owner, id string) (AgentSession, map[string]bool, string, map[string]string, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSession{}, nil, "", nil, err
	}
	record.mu.Lock()
	snapshot := cloneAgentSession(record.session)
	record.mu.Unlock()
	if _, _, err := s.ensureAgentSessionDevice(ctx, owner, snapshot.DeviceID); err != nil {
		return AgentSession{}, nil, "", nil, err
	}
	device, err := s.DescribeDevice(ctx, snapshot.DeviceID)
	if err != nil {
		return AgentSession{}, nil, "", nil, err
	}
	steps, transport, _, _, gaps := s.resolveExecutableSurface(ctx, snapshot.DeviceID, device)
	allowed := make(map[string]bool, len(steps))
	for _, step := range steps {
		allowed[step] = true
	}
	return snapshot, allowed, transport, gaps, nil
}

func unresolvedSkillGaps(skill skills.Skill, allowed map[string]bool, gaps map[string]string) []string {
	var missing []string
	seen := make(map[string]bool, len(skill.Steps))
	for _, step := range skill.Steps {
		kind := strings.TrimSpace(step.Kind)
		if allowed[kind] || seen[kind] {
			continue
		}
		seen[kind] = true
		reason := strings.TrimSpace(gaps[kind])
		if reason == "" {
			reason = "step kind is not executable on the selected transport"
		}
		missing = append(missing, fmt.Sprintf("%s: %s", kind, reason))
	}
	return missing
}
