package store

import (
	"context"
	"fmt"
	"path/filepath"
)

// SkillUsageIdentity describes what the canonical skill store can currently
// prove about an ID found in historical usage telemetry.
type SkillUsageIdentity struct {
	Status          string `json:"status"`
	Pack            string `json:"pack,omitempty"`
	LifecycleAction string `json:"lifecycleAction,omitempty"`
	RetiredAt       string `json:"retiredAt,omitempty"`
}

// UsageIdentityIndex joins telemetry IDs to the current active catalog and
// lineage-preserving retirement store. It does not infer retirement from
// missing active content or usage counts.
func (s *FileSkillStore) UsageIdentityIndex(ctx context.Context) (map[string]SkillUsageIdentity, error) {
	resolved, err := s.forContext(ctx)
	if err != nil {
		return nil, err
	}
	activePacks, err := resolved.getActivePacks()
	if err != nil {
		return nil, fmt.Errorf("list active skill packs: %w", err)
	}
	activeCandidates := map[string]string{}
	for _, pack := range activePacks {
		ids, err := ListDirectories(filepath.Join(resolved.packsDir(), pack))
		if err != nil {
			return nil, fmt.Errorf("list active %s skills: %w", pack, err)
		}
		for _, id := range ids {
			if _, exists := activeCandidates[id]; !exists {
				activeCandidates[id] = pack
			}
		}
	}
	for _, root := range resolved.scenarioRoots {
		scenarioSkills, err := resolved.listScenarioRoot(root)
		if err != nil {
			return nil, fmt.Errorf("list scenario skills under %s: %w", root, err)
		}
		for _, skill := range scenarioSkills {
			activeCandidates[skill.ID] = skill.Pack
		}
	}
	active, err := resolved.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("load active skills: %w", err)
	}
	identities := make(map[string]SkillUsageIdentity, len(active)+len(activeCandidates))
	for id, pack := range activeCandidates {
		identities[id] = SkillUsageIdentity{Status: "unresolved", Pack: pack}
	}
	for _, skill := range active {
		identities[skill.ID] = resolvedActiveSkillUsageIdentity(resolved, skill)
	}

	for _, pack := range []string{"core", "local"} {
		root := filepath.Join(resolved.skillsDir(), "retired", pack)
		ids, err := ListDirectories(root)
		if err != nil {
			return nil, fmt.Errorf("list retired %s skills: %w", pack, err)
		}
		for _, id := range ids {
			if prior, exists := identities[id]; exists {
				identities[id] = SkillUsageIdentity{Status: "unresolved", Pack: prior.Pack}
				continue
			}
			record, found, err := readLastSkillRetirement(filepath.Join(root, id, "lifecycle.jsonl"))
			if err != nil {
				identities[id] = SkillUsageIdentity{Status: "unresolved", Pack: pack}
				continue
			}
			if !found || record.SkillID != id || record.Pack != pack || record.Action != "retired" {
				identities[id] = SkillUsageIdentity{Status: "unresolved", Pack: pack, LifecycleAction: record.Action}
				continue
			}
			identities[id] = SkillUsageIdentity{Status: "retired", Pack: pack, LifecycleAction: record.Action, RetiredAt: record.RetiredAt}
		}
	}
	return identities, nil
}

func resolvedActiveSkillUsageIdentity(s *FileSkillStore, skill Skill) SkillUsageIdentity {
	identity := SkillUsageIdentity{Status: "active", Pack: skill.Pack}
	if skill.SourceDir != "" {
		return identity
	}
	if skill.Pack == "" {
		identity.Status = "unresolved"
		return identity
	}
	record, found, err := readLastSkillRetirement(filepath.Join(s.packsDir(), skill.Pack, skill.ID, "lifecycle.jsonl"))
	if err != nil {
		identity.Status = "unresolved"
		return identity
	}
	if !found {
		return identity
	}
	if record.SkillID != skill.ID || record.Pack != skill.Pack || record.Action != "restored" {
		identity.Status = "unresolved"
		identity.LifecycleAction = record.Action
		return identity
	}
	identity.LifecycleAction = record.Action
	return identity
}
