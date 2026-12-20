package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

// skillDescriptions is descriptive metadata only. Trust and evidence always come
// from exact-version findings, recorded verdicts and recorded input traces.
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

var severityPenalty = map[string]float64{
	"blocker": 2.5,
	"high":    1.5,
	"medium":  0.75,
	"low":     0.25,
}

var verdictPoints = map[string]float64{
	"Approve":    10,
	"Promising":  6,
	"Needs work": 2,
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

type qualityVersion struct {
	ID        string
	WorkID    string
	Label     string
	WorkTitle string
	Verdict   string
	Recorded  bool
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

// qualityLedger derives skill trust, facet counts and the fix queue from
// exact-version records. There is no hardcoded skill list and no synthetic
// score: a skill appears only when a finding or recorded input trace attributes
// work to it, and it is trusted only after an operator verdict is recorded on an
// attributed version.
func (s *Studio) qualityLedger(ctx context.Context) (QualityLedger, error) {
	versions, err := s.qualityVersions(ctx)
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
	// Keep historical skill attribution for recorded reviews.
	for _, f := range findings {
		if ev := ensure(f.Skill); ev != nil {
			ev.Versions[f.VersionID] = true
		}
	}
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

	// Recorded verdicts that can support trust are only those on versions
	// attributed to the skill. A finding or trace with no recorded verdict
	// still appears in the ledger, but stays untrusted with score 0.
	ledgerSkills := make([]SkillTrust, 0, len(skills))
	for _, ev := range skills {
		var reviews int
		verdictSum := 0.0
		verdicts := map[string]int{}
		for versionID := range ev.Versions {
			v, ok := versions[versionID]
			if !ok || !v.Recorded {
				continue
			}
			reviews++
			verdicts[v.Verdict]++
			pts, ok := verdictPoints[v.Verdict]
			if !ok {
				pts = 4
			}
			verdictSum += pts
		}
		score := 0.0
		trusted := reviews > 0
		if trusted {
			mean := verdictSum / float64(reviews)
			penalty := 0.0
			// Keep historical skill attribution for recorded reviews.
			for _, f := range findings {
				if ev := ensure(f.Skill); ev != nil {
					ev.Versions[f.VersionID] = true
				}
			}
			for _, f := range currentFindings(findings) {
				if f.Skill != ev.Name || f.State == "resolved" || f.State == "dismissed" {
					continue
				}
				penalty += severityPenalty[f.Severity]
			}
			score = clampScore(mean - penalty)
		}
		facets := sortedKeys(ev.Facets)
		signal := skillSignal(ev, reviews, facets)
		ledgerSkills = append(ledgerSkills, SkillTrust{
			Name: ev.Name, Note: ev.Note, Score: round1(score), Trusted: trusted, Reviews: reviews,
			FindingsOpen: ev.Open, FindingsResolved: ev.Resolved, Facets: facets, Signal: signal,
		})
	}
	sort.Slice(ledgerSkills, func(i, j int) bool {
		if ledgerSkills[i].Trusted != ledgerSkills[j].Trusted {
			return ledgerSkills[i].Trusted
		}
		if ledgerSkills[i].Score != ledgerSkills[j].Score {
			return ledgerSkills[i].Score > ledgerSkills[j].Score
		}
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
	return QualityLedger{Patterns: recurring(findings, ""), Skills: ledgerSkills, Facets: facets, FixQueue: fixQueue}, nil
}

func (s *Studio) qualityVersions(ctx context.Context) (map[string]qualityVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT v.id, v.work_id, v.label, w.title, COALESCE(f.verdict,'Needs work'), COALESCE(f.recorded,0) FROM versions v JOIN works w ON w.id=v.work_id LEFT JOIN feedback f ON f.version_id=v.id WHERE COALESCE(w.archived,0)=0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]qualityVersion{}
	for rows.Next() {
		var v qualityVersion
		var recorded int
		if err := rows.Scan(&v.ID, &v.WorkID, &v.Label, &v.WorkTitle, &v.Verdict, &recorded); err != nil {
			return nil, err
		}
		v.Recorded = recorded != 0
		out[v.ID] = v
	}
	return out, rows.Err()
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
	if reviews == 0 {
		if ev.Total > 0 {
			return fmt.Sprintf("%d finding(s) attributed; no recorded operator verdict yet.", ev.Total)
		}
		return "Attributed by the recorded input trace; no operator verdict yet."
	}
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
	return "Operator verdict recorded; no findings attributed."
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

func clampScore(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 10 {
		return 10
	}
	return v
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
