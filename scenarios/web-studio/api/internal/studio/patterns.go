package studio

import (
	"sort"
	"strings"
)

// Count independent reports across works. Renewed captures, inherited findings
// and sibling alternatives in the same proposal cannot inflate recurrence.
type Pattern struct {
	Title    string    `json:"title"`
	Skill    string    `json:"skill,omitempty"`
	Facet    string    `json:"facet"`
	Examples []Example `json:"examples"`
}
type Example struct {
	WorkID    string `json:"workId"`
	Label     string `json:"label"`
	FindingID string `json:"findingId"`
}

// Follow individual findings, since a review can arrive after a fork.
// Preserve query order and every independent branch, including closed tips.
func currentFindings(rows []findingRow) []findingRow {
	superseded := make(map[Example]bool)
	for _, r := range rows {
		if r.CarriedFrom != "" {
			superseded[Example{r.WorkID, r.CarriedFrom, r.ID}] = true
		}
	}
	current := make([]findingRow, 0, len(rows))
	for _, r := range rows {
		if !superseded[Example{r.WorkID, r.Label, r.ID}] {
			current = append(current, r)
		}
	}
	return current
}

func recurring(rows []findingRow, relevantTo string) []Pattern {
	type key struct{ title, skill, facet string }
	groups := map[key]map[string]Example{}
	sources := map[Example]bool{}
	for _, r := range rows {
		sources[Example{r.WorkID, r.Label, r.ID}] = true
	}
	for _, r := range currentFindings(rows) {
		if r.CarriedFrom != "" && !sources[Example{r.WorkID, r.CarriedFrom, r.ID}] {
			continue
		}
		if r.State != "open" || strings.TrimSpace(r.Title) == "" {
			continue
		}
		k := key{strings.Join(strings.Fields(strings.ToLower(r.Title)), " "), r.Skill, r.Facet}
		if groups[k] == nil {
			groups[k] = map[string]Example{}
		}
		if _, seen := groups[k][r.WorkID]; !seen {
			groups[k][r.WorkID] = Example{r.WorkID, r.Label, r.ID}
		}
	}
	out := []Pattern{}
	for k, group := range groups {
		if len(group) < 2 {
			continue
		}
		if _, ok := group[relevantTo]; relevantTo != "" && !ok {
			continue
		}
		p := Pattern{Title: k.title, Skill: k.skill, Facet: k.facet}
		for _, ex := range group {
			p.Examples = append(p.Examples, ex)
		}
		sort.Slice(p.Examples, func(i, j int) bool { return p.Examples[i].WorkID < p.Examples[j].WorkID })
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if len(a.Examples) != len(b.Examples) {
			return len(a.Examples) > len(b.Examples)
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		if a.Skill != b.Skill {
			return a.Skill < b.Skill
		}
		return a.Facet < b.Facet
	})
	return out
}
