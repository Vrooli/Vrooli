package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Descriptions are metadata only. Targeted ratings live in resource_evidence.
var skillDescriptions = map[string]string{
	"web-experience-design": "Page narrative, offer clarity and landing structure",
	"web-motion-design":     "Motion purpose, signature moment and reduced-motion branch",
	"polish":                "Responsive finish, hierarchy and interaction edge cases",
	"performance":           "Payload, Web Vitals and runtime performance budgets",
	"practical-seo":         "Metadata, crawlability and page structure",
	"typography":            "Type scale, pairing and reading rhythm",
	"pricing-comp-capture":  "Pricing evidence, plan framing and billing clarity",
	"ui-health":             "Accessibility, contrast and interface consistency",
	"design-floors":         "Design-system floors and anti-slop checks",
}

type findingRow struct {
	CarriedFrom string
	VersionID   string
	ID          string
	Severity    string
	Facet       string
	Skill       string
	State       string
	Title       string
	WorkID      string
	Label       string
	WorkTitle   string
}

type skillEvidence struct {
	Name     string
	Note     string
	Versions map[string]bool
	Facets   map[string]bool
	Open     int
	Resolved int
	Total    int
}

// Trace associations describe shared outcomes. Finding owners have separate counts.
func (s *Studio) qualityLedger(ctx context.Context) (QualityLedger, error) {
	versions, generators, err := s.qualityVersions(ctx)
	if err != nil {
		return QualityLedger{}, err
	}
	findings, err := s.qualityFindings(ctx)
	if err != nil {
		return QualityLedger{}, err
	}
	traceSkills, traceRoles, err := s.qualityTraceSkills(ctx)
	if err != nil {
		return QualityLedger{}, err
	}

	skills := map[string]*skillEvidence{}
	ensure := func(name string) *skillEvidence {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil
		}
		ev := skills[name]
		if ev == nil {
			ev = &skillEvidence{Name: name, Versions: map[string]bool{}, Facets: map[string]bool{}, Note: skillDescriptions[name]}
			skills[name] = ev
		}
		if ev.Note == "" {
			ev.Note = traceRoles[name]
		}
		return ev
	}

	facetTotals := map[string]int{}
	facetOpen := map[string]int{}
	fixQueue := []FixQueueItem{}
	for _, f := range currentFindings(findings) {
		open := f.State != "resolved" && f.State != "dismissed"
		facet := f.Facet
		if facet == "" {
			facet = "Craft"
		}
		facetTotals[facet]++
		if open {
			facetOpen[facet]++
		}
		if ev := ensure(f.Skill); ev != nil {
			ev.Facets[facet] = true
			ev.Total++
			if open {
				ev.Open++
			} else if f.State == "resolved" {
				ev.Resolved++
			}
		}
		skill := f.Skill
		if skill == "" {
			skill = "unassigned"
		}
		if open {
			fixQueue = append(fixQueue, FixQueueItem{
				WorkID: f.WorkID, VersionLabel: f.Label, FindingID: f.ID, Severity: f.Severity,
				State: f.State, Title: f.Title, Skill: skill, Where: strings.TrimSpace(f.WorkTitle + " " + f.Label),
			})
		}
	}
	for versionID, names := range traceSkills {
		if _, active := versions[versionID]; !active {
			continue
		}
		for _, name := range names {
			if ev := ensure(name); ev != nil {
				ev.Versions[versionID] = true
				if role := traceRoles[name]; role != "" {
					ev.Note = role
				}
			}
		}
	}

	ledgerSkills := make([]SkillTrust, 0, len(skills))
	for _, ev := range skills {
		reviews := 0
		for id := range ev.Versions {
			if versions[id] {
				reviews++
			}
		}
		facets := sortedKeys(ev.Facets)
		signal := skillSignal(ev, reviews, facets)
		ledgerSkills = append(ledgerSkills, SkillTrust{
			Name: ev.Name, Note: ev.Note, Reviews: reviews,
			FindingsOpen: ev.Open, FindingsResolved: ev.Resolved, Facets: facets, Signal: signal,
		})
	}
	sort.Slice(ledgerSkills, func(i, j int) bool {
		if ledgerSkills[i].Reviews != ledgerSkills[j].Reviews {
			return ledgerSkills[i].Reviews > ledgerSkills[j].Reviews
		}
		return ledgerSkills[i].Name < ledgerSkills[j].Name
	})

	facets := make([]FacetCount, 0, len(facetTotals))
	for label, count := range facetTotals {
		facets = append(facets, FacetCount{Label: label, Count: count, Open: facetOpen[label]})
	}
	sort.Slice(facets, func(i, j int) bool {
		if facets[i].Open != facets[j].Open {
			return facets[i].Open > facets[j].Open
		}
		if facets[i].Count != facets[j].Count {
			return facets[i].Count > facets[j].Count
		}
		return facets[i].Label < facets[j].Label
	})

	sort.SliceStable(fixQueue, func(i, j int) bool {
		return severityRank(fixQueue[i].Severity) < severityRank(fixQueue[j].Severity)
	})
	if len(fixQueue) > 12 {
		fixQueue = fixQueue[:12]
	}
	return QualityLedger{Generators: generators, Patterns: recurring(findings, ""), Skills: ledgerSkills, Facets: facets, FixQueue: fixQueue}, nil
}

func (s *Studio) qualityVersions(ctx context.Context) (map[string]bool, []GeneratorHistory, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT v.id,v.work_id,v.label,COALESCE(f.recorded,0),COALESCE(f.verdict,''),
 COALESCE(i.payload_json->>'$.kind',''), COALESCE(i.payload_json->>'$.agent',''),
 COALESCE(i.payload_json->>'$.model',''), COALESCE(i.payload_json->>'$.executionId','')
 FROM versions v JOIN works w ON w.id=v.work_id LEFT JOIN feedback f ON f.version_id=v.id
 LEFT JOIN inputs i ON i.version_id=v.id AND i.payload_json->>'$.sourceHash'=v.source_hash
 WHERE COALESCE(w.archived,0)=0 ORDER BY v.work_id,v.label`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	groups := map[[2]string]int{}
	histories := []GeneratorHistory{}
	for rows.Next() {
		var id, kind, agent, model string
		var recorded int
		var o GenerationOutcome
		if err := rows.Scan(&id, &o.WorkID, &o.Label, &recorded, &o.Verdict, &kind, &agent, &model, &o.ExecutionID); err != nil {
			return nil, nil, err
		}
		out[id] = recorded != 0
		if kind != "generation" {
			continue
		}
		if recorded == 0 {
			o.Verdict = ""
		}
		key := [2]string{strings.TrimSpace(agent), strings.TrimSpace(model)}
		i, ok := groups[key]
		if !ok {
			i = len(histories)
			groups[key] = i
			histories = append(histories, GeneratorHistory{Agent: key[0], Model: key[1]})
		}
		histories[i].Outcomes = append(histories[i].Outcomes, o)
	}
	return out, histories, rows.Err()
}

func (s *Studio) qualityFindings(ctx context.Context) ([]findingRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT f.version_id, f.id, COALESCE(f.severity,'medium'), COALESCE(f.facet,'Craft'), COALESCE(f.skill,''), COALESCE(f.state,'open'), COALESCE(f.title,''), v.work_id, v.label, w.title, COALESCE(f.carried_from,'') FROM findings f JOIN versions v ON v.id=f.version_id JOIN works w ON w.id=v.work_id WHERE COALESCE(w.archived,0)=0 ORDER BY CASE f.severity WHEN 'blocker' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 ELSE 3 END, f.seq, f.id, v.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []findingRow
	for rows.Next() {
		var f findingRow
		if err := rows.Scan(&f.VersionID, &f.ID, &f.Severity, &f.Facet, &f.Skill, &f.State, &f.Title, &f.WorkID, &f.Label, &f.WorkTitle, &f.CarriedFrom); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Studio) qualityTraceSkills(ctx context.Context) (map[string][]string, map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version_id, payload_json FROM inputs`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	roles := map[string]string{}
	for rows.Next() {
		var versionID, raw string
		if err := rows.Scan(&versionID, &raw); err != nil {
			return nil, nil, err
		}
		var trace map[string]any
		if json.Unmarshal([]byte(raw), &trace) != nil {
			continue
		}
		seen := map[string]bool{}
		add := func(name, role string) {
			name = strings.TrimSpace(name)
			if name == "" || seen[name] {
				return
			}
			seen[name] = true
			out[versionID] = append(out[versionID], name)
			if role != "" && roles[name] == "" {
				roles[name] = role
			}
		}
		collect := func(list any) {
			items, ok := list.([]any)
			if !ok {
				return
			}
			for _, item := range items {
				switch v := item.(type) {
				case string:
					add(v, "")
				case map[string]any:
					name := firstString(v, "name", "skill", "id")
					add(name, firstString(v, "role", "note", "contribution"))
				}
			}
		}
		uses, _ := trace["resourceUses"].([]any)
		for _, raw := range uses {
			ref, _ := raw.(map[string]any)
			kind := strings.ToLower(firstString(ref, "kind"))
			if ref["confirmed"] == true && (kind == "skill" || kind == "skills") {
				add(firstString(ref, "resourceId"), firstString(ref, "reason"))
			}
		}
		collect(trace["skills"])
		if blocks, ok := trace["blocks"].([]any); ok {
			for _, item := range blocks {
				b, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if firstString(b, "kind") == "skills" || firstString(b, "id") == "skills" {
					collect(b["skills"])
				}
			}
		}
	}
	return out, roles, rows.Err()
}

func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func skillSignal(ev *skillEvidence, reviews int, facets []string) string {
	if ev.Open > 0 {
		label := "findings"
		if ev.Open == 1 {
			label = "finding"
		}
		if len(facets) > 0 {
			limit := len(facets)
			if limit > 2 {
				limit = 2
			}
			return fmt.Sprintf("%d open %s · %s", ev.Open, label, strings.Join(facets[:limit], ", "))
		}
		return fmt.Sprintf("%d open %s", ev.Open, label)
	}
	if ev.Total > 0 {
		return "All attributed findings are resolved."
	}
	if reviews > 0 {
		return fmt.Sprintf("%d reviewed version(s) mention this skill. Outcomes apply to the whole version.", reviews)
	}
	return "Input trace only. No reviewed versions."
}

func severityRank(sev string) int {
	switch sev {
	case "blocker":
		return 0
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	default:
		return 4
	}
}
