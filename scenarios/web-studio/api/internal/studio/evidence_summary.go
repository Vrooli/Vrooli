package studio

import "sort"

// Each work gets one vote per dimension, however many revisions were rated.
// Repeated is a discovery filter. Users still inspect task fit and contrary
// observations before applying a method to a new brief.
type resourceSummary struct {
	Kind       string                 `json:"kind"`
	ResourceID string                 `json:"resourceId"`
	Revision   string                 `json:"revision"`
	Source     string                 `json:"source"`
	Works      int                    `json:"works"`
	Dimensions map[string]axisSupport `json:"dimensions"`
}
type axisSupport struct {
	Works    int  `json:"works"`
	Strong   int  `json:"strong"`
	Repeated bool `json:"repeated"`
}

func summarizeAssessments(entries []Assessment) []resourceSummary {
	type key struct{ kind, id, rev, source string }
	type observation struct {
		when  string
		score int
	}
	type votes map[string]map[string]observation
	groups := map[key]votes{}
	var keys []key
	for _, e := range entries {
		if e.Context != "work" || e.WorkID == "" {
			continue
		}
		k := key{e.Kind, e.ResourceID, e.Revision, e.Source}
		if groups[k] == nil {
			keys = append(keys, k)
			groups[k] = votes{}
		}
		for axis, value := range map[string]*int{"fidelity": e.Fidelity, "execution": e.Execution, "effectiveness": e.Effectiveness, "reliability": e.Reliability} {
			if value == nil {
				continue
			}
			if groups[k][axis] == nil {
				groups[k][axis] = map[string]observation{}
			}
			rows := groups[k][axis]
			old, ok := rows[e.WorkID]
			if !ok || e.UpdatedAt > old.when || (e.UpdatedAt == old.when && *value < old.score) {
				rows[e.WorkID] = observation{e.UpdatedAt, *value}
			}
		}
	}
	// Stable output makes the same observations reproducible in the CLI and UI.
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.kind != b.kind {
			return a.kind < b.kind
		}
		if a.id != b.id {
			return a.id < b.id
		}
		if a.rev != b.rev {
			return a.rev < b.rev
		}
		return a.source < b.source
	})
	out := []resourceSummary{}
	for _, k := range keys {
		item := resourceSummary{Kind: k.kind, ResourceID: k.id, Revision: k.rev, Source: k.source, Dimensions: map[string]axisSupport{}}
		distinct := map[string]bool{}
		for d, rows := range groups[k] {
			axis := axisSupport{Works: len(rows)}
			for id, v := range rows {
				distinct[id] = true
				if v.score >= 4 {
					axis.Strong++
				}
			}
			axis.Repeated = axis.Strong >= 2 && axis.Strong == axis.Works
			item.Dimensions[d] = axis
		}
		item.Works = len(distinct)
		out = append(out, item)
	}
	return out
}
