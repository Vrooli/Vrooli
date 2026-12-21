package quality

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"video-studio/internal/store"
)

type ShowcaseExample struct {
	VersionID string            `json:"version_id"`
	WorkID    string            `json:"work_id"`
	Title     string            `json:"title"`
	Style     string            `json:"style_key,omitempty"`
	Models    map[string]string `json:"models,omitempty"`
	Review    *store.Review     `json:"review,omitempty"`
}
type ShowcaseRoute struct {
	Description string            `json:"description,omitempty"`
	Format      string            `json:"format"`
	Name        string            `json:"name"`
	State       string            `json:"trust_state"`
	Rated       int               `json:"rated"`
	Approved    int               `json:"approved"`
	Blockers    int               `json:"open_blockers"`
	Examples    []ShowcaseExample `json:"examples"`
	Action      string            `json:"action"`
	Prompt      string            `json:"prompt"`
}

// ShowcasePlan keeps project exercises separate from concept and supporting evidence.
// Use live reviews even if a cached production snapshot predates a verdict.
func (s *Service) ShowcasePlan(ctx context.Context, format string) ([]*ShowcaseRoute, error) {
	formats, err := s.store.ListFormats(ctx)
	if err != nil {
		return nil, err
	}
	routes := map[string]*ShowcaseRoute{}
	out := []*ShowcaseRoute{}
	for _, f := range formats {
		if (format != "" && format != f.Key) || (format == "" && f.Status != "active") {
			continue
		}
		route := &ShowcaseRoute{Format: f.Key, Name: f.Name, Description: stringFrom(mapFrom(f.Record)["description"]), Examples: []ShowcaseExample{}}
		routes[f.Key] = route
		out = append(out, route)
	}
	if len(out) == 0 {
		return out, nil
	}
	snapshots, err := s.ListSnapshots(ctx, "project", false)
	if err != nil {
		return nil, err
	}
	styles := map[string]string{}
	for _, row := range snapshots {
		styles[stringFrom(row["version_id"])] = stringFrom(row["style_key"])
	}
	findings, err := s.ListFindings(ctx, "", "", "", "", "")
	if err != nil {
		return nil, err
	}
	blockers := map[string]int{}
	for _, finding := range findings {
		if containsValue([]string{"fixed", "verified", "accepted", "wontfix", "duplicate"}, stringFrom(finding["status"])) || !containsValue([]string{"high", "blocker"}, stringFrom(finding["severity"])) {
			continue
		}
		entity := stringFrom(mapFrom(finding["root_cause"])["shared_entity"])
		if strings.HasPrefix(entity, "format:") {
			blockers[entity]++
		} else {
			blockers[stringFrom(finding["version_id"])]++
		}
	}
	for offset := 0; ; offset += 500 {
		works, total, err := s.store.ListWorks(ctx, store.ListFilter{Purpose: "showcase", Scope: "project", FormatKey: format, Limit: 500, Offset: offset})
		if err != nil {
			return nil, err
		}
		for _, w := range works {
			route := routes[w.FormatKey]
			if route == nil {
				continue
			}
			for _, v := range w.Versions {
				ex := ShowcaseExample{WorkID: w.ID, Title: w.Title, VersionID: v.ID, Style: styles[v.ID], Models: v.Models}
				route.Blockers += blockers[v.ID]
				for _, r := range v.Reviews {
					if r.Rating == nil || (r.Reviewer != "operator" && r.Reviewer != "catalog-import") {
						continue
					}
					review := r
					ex.Review = &review
					route.Rated++
					scale := r.Scale
					if scale <= 0 {
						scale = 10
					}
					if *r.Rating/scale >= 0.95 && containsValue([]string{"publish_as_is", "publishable", "approve", "approved"}, r.Decision) {
						route.Approved++
					}
					break
				}
				route.Examples = append(route.Examples, ex)
			}
		}
		if offset+len(works) >= total {
			break
		}
	}
	for _, route := range out {
		route.Blockers += blockers["format:"+route.Format]
		route.finish()
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Rated != b.Rated {
			return a.Rated < b.Rated
		}
		if len(a.Examples) != len(b.Examples) {
			return len(a.Examples) < len(b.Examples)
		}
		return a.Format < b.Format
	})
	return out, nil
}

func (r *ShowcaseRoute) finish() {
	r.State = "experimental"
	switch {
	case r.Blockers > 0:
		r.Action = "resolve"
	case len(r.Examples) == 0:
		r.State = "unrecorded"
		r.Action = "create"
	case r.Rated == 0:
		r.State = "unrated"
		r.Action = "review"
	case r.Approved > 0:
		r.State = "verified"
		r.Action = "reference"
	default:
		r.Action = "revise"
	}
	lines := []string{fmt.Sprintf("Showcase evidence for %s (%s): %s. %d of %d cuts rated, %d approved, %d open high findings.", r.Name, r.Format, r.State, r.Rated, len(r.Examples), r.Approved, r.Blockers)}
	if r.Description != "" {
		lines = append(lines, r.Description)
	}
	switch r.Action {
	case "create":
		lines = append(lines, "For a showcase batch, make one original short exercise with a legible opening and payoff. Vary one craft choice and register it as a showcase.")
	case "review":
		lines = append(lines, "Request an operator review before repeating the exercise. Treat these cuts as unproven.")
	case "resolve":
		lines = append(lines, "Resolve open high findings before relying on this route.")
	case "revise":
		lines = append(lines, "Address the exact review evidence in a new cut. Compare the changed choice against the prior version.")
	case "reference":
		lines = append(lines, "Inspect approved cuts for transferable craft decisions. Approval applies only to the cited versions.")
	}
	sort.SliceStable(r.Examples, func(i, j int) bool {
		a, b := r.Examples[i].Review, r.Examples[j].Review
		return a != nil && (b == nil || a.ReviewedAt > b.ReviewedAt)
	})
	for i, x := range r.Examples {
		if i == 4 {
			break
		}
		verdict := "unrated"
		if v := x.Review; v != nil {
			verdict = fmt.Sprintf("%g/%g %s by %s. Feedback (quoted evidence): %.400q", *v.Rating, v.Scale, v.Decision, v.Reviewer, v.Feedback)
		}
		lines = append(lines, fmt.Sprintf("- %s (style %s, models %v): %s", x.VersionID, firstNonEmpty(x.Style, "unknown"), x.Models, verdict))
	}
	lines = append(lines, "For each new exercise, record the format, style choice, model IDs by task and exact cut. Review it separately from film concepts.")
	r.Prompt = strings.Join(lines, "\n")
}
