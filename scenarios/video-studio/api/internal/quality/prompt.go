package quality

import (
	"context"
	"sort"
	"strings"

	"video-studio/internal/store"
)

// ResolvePrompt builds an agent-ready prompt for a guidance posture and video
// production context. Postures, skills and invariants come from quality config
// so the same directive text drives skills, CLI/API callers and snapshots.
func (s *Service) ResolvePrompt(ctx context.Context, posture, formatKey, productionID string, skills, deviations []string, ambition, research string) (map[string]any, error) {
	var production *store.Production
	if strings.TrimSpace(productionID) != "" {
		found, err := s.store.GetProduction(ctx, productionID)
		if err != nil {
			if err == store.ErrNotFound {
				return nil, notFound("production not found")
			}
			return nil, err
		}
		production = &found
		if research == "" {
			research = stringFrom(found.Guidance["research"])
		}
		if strings.TrimSpace(formatKey) == "" {
			formatKey = found.FormatKey
		}
		if strings.TrimSpace(posture) == "" {
			posture = found.Posture
		}
		if strings.TrimSpace(ambition) == "" {
			ambition = stringFrom(found.Guidance["ambition"])
		}
		skills = append(skills, stringsFromAny(found.Guidance["skills"])...)
		for _, raw := range listFrom(found.Guidance["deviations"]) {
			switch value := raw.(type) {
			case string:
				if strings.TrimSpace(value) != "" {
					deviations = append(deviations, strings.TrimSpace(value))
				}
			case map[string]any:
				note := strings.TrimSpace(stringFrom(value["note"]))
				if note != "" {
					if why := strings.TrimSpace(stringFrom(value["why"])); why != "" {
						deviations = append(deviations, note+" — "+why)
					} else {
						deviations = append(deviations, note)
					}
				}
			}
		}
	}
	if strings.TrimSpace(posture) == "" {
		posture = s.cfg.DefaultPosture
	}
	if posture == "unrecorded" {
		return nil, badRequest("unrecorded is reserved for historical productions; choose strict, adaptive or open")
	}
	definition, ok := s.cfg.Postures[posture]
	if !ok {
		names := make([]string, 0, len(s.cfg.Postures))
		for name := range s.cfg.Postures {
			if name != "unrecorded" {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		return nil, badRequest("posture must be one of: %s", strings.Join(names, ", "))
	}

	selected := []string{}
	addSkill := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		for _, existing := range selected {
			if existing == value {
				return
			}
		}
		selected = append(selected, value)
	}
	for _, skill := range s.DefaultSkills(ctx, formatKey) {
		addSkill(skill)
	}
	for _, skill := range skills {
		addSkill(skill)
	}

	if research == "" {
		research = s.cfg.DefaultResearch
	}
	mode, ok := s.cfg.ResearchModes[research]
	if !ok {
		return nil, badRequest("unknown research mode, see quality config")
	}
	lines := []string{definition.PromptTemplate}
	if lines[0] == "" {
		lines[0] = definition.Directive
	}
	lines = append(lines, "", mode.Label+": "+mode.Directive, "")
	lines = append(lines, "Guidance posture: "+posture+" ("+definition.Label+").")
	if strings.TrimSpace(ambition) != "" {
		lines = append(lines, "Ambition: "+strings.TrimSpace(ambition))
	}
	lines = append(assignment(production, formatKey), lines...)
	if len(selected) > 0 {
		lines = append(lines, "Selected skills (read with prompt-manager skill read NAME and apply the chosen posture):")
		for _, skill := range selected {
			lines = append(lines, "- "+skill)
			if skill == "video-studio-minecraft" || skill == "video-studio-roblox" {
				lines = append(lines, "Read scenarios/video-studio/skills/"+skill+"/SKILL.md")
				if _, body, ok := strings.Cut(skillSource(skill), "\n---\n"); ok {
					lines = append(lines, strings.TrimSpace(body))
				}
			}
		}
	}
	if len(s.cfg.Invariants) > 0 {
		lines = append(lines, "Hard invariants that apply in every posture:")
		for _, invariant := range s.cfg.Invariants {
			lines = append(lines, "- "+invariant)
		}
	}
	if clean := uniqueStrings(deviations); len(clean) > 0 {
		lines = append(lines, "Recorded departures and stronger alternatives:")
		for _, item := range clean {
			lines = append(lines, "- "+item)
		}
	}

	if formatKey != "" {
		routes, err := s.ShowcasePlan(ctx, formatKey)
		if err != nil {
			return nil, err
		}
		if len(routes) > 0 {
			lines = append(lines, formatEvidence(routes[0])...)
		}
	}
	flags := []map[string]any{}
	if production != nil {
		found, err := s.UnresolvedFlags(ctx, "production", production.ID)
		if err != nil {
			return nil, err
		}
		flags = found
		if len(flags) > 0 {
			lines = append(lines, "")
			lines = append(lines, "Current review evidence to resolve (do not ignore or duplicate):")
			for _, flag := range flags {
				lines = append(lines, "- [flag/"+stringFrom(flag["status"])+"] "+stringFrom(flag["finding_title"])+" — "+stringFrom(flag["why"]))
			}
		}
	}
	lines = append(lines, "")
	lines = append(lines, "Record every departure from selected guidance, the stronger alternative you chose, and your craft decisions in the production snapshot so the exact version stays honest and reviewable.")

	lines = append(lines, delivery)
	return map[string]any{
		"schema_version":  1,
		"research":        research,
		"posture":         posture,
		"label":           definition.Label,
		"summary":         definition.Summary,
		"directive":       definition.Directive,
		"prompt_template": definition.PromptTemplate,
		"prompt":          strings.Join(lines, "\n") + "\n",
		"skills":          selected,
		"invariants":      s.cfg.Invariants,
		"deviations":      uniqueStrings(deviations),
		"format_key":      strings.TrimSpace(formatKey),
		"production_id":   productionID,
		"flags":           flags,
	}, nil
}
