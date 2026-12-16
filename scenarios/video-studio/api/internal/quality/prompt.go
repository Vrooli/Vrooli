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
func (s *Service) ResolvePrompt(ctx context.Context, posture, formatKey, productionID string, skills, deviations []string, ambition string) (map[string]any, error) {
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
		if strings.TrimSpace(formatKey) == "" {
			formatKey = found.FormatKey
		}
		if strings.TrimSpace(posture) == "" {
			posture = found.Posture
		}
		if strings.TrimSpace(ambition) == "" {
			ambition = stringFrom(found.Guidance["ambition"])
		}
		for _, raw := range listFrom(found.Guidance["skills"]) {
			if item := stringFrom(raw); item != "" {
				skills = append(skills, item)
			}
		}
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

	lines := []string{definition.PromptTemplate}
	if lines[0] == "" {
		lines[0] = definition.Directive
	}
	lines = append(lines, "")
	lines = append(lines, "Guidance posture: "+posture+" ("+definition.Label+").")
	if strings.TrimSpace(ambition) != "" {
		lines = append(lines, "Ambition: "+strings.TrimSpace(ambition))
	}
	contextParts := []string{}
	if production != nil {
		contextParts = append(contextParts, "production="+production.ID)
		if production.Title != "" {
			contextParts = append(contextParts, "title="+production.Title)
		}
		if production.Stage != "" {
			contextParts = append(contextParts, "stage="+production.Stage)
		}
		if production.Campaign != "" {
			contextParts = append(contextParts, "campaign="+production.Campaign)
		}
	}
	if strings.TrimSpace(formatKey) != "" {
		contextParts = append(contextParts, "format="+strings.TrimSpace(formatKey))
	}
	if len(contextParts) > 0 {
		lines = append(lines, "Video context: "+strings.Join(contextParts, ", ")+".")
	}
	if len(selected) > 0 {
		lines = append(lines, "Selected skills (launchpads and strong starting guidance, not ceilings):")
		for _, skill := range selected {
			lines = append(lines, "- "+skill)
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

	return map[string]any{
		"schema_version":  1,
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
