package discovery

import "strings"

const maxPreviewFieldWeight = 5.0

// previewScore measures where matching query terms occur. Trust is deliberately
// excluded: it remains an independent review signal rather than relevance.
func previewScore(e entry, keywords []string, toolsOnly bool) float64 {
	if len(keywords) == 0 {
		if toolsOnly {
			return 1
		}
		return 0
	}
	var total float64
	for _, term := range keywords {
		total += previewTermWeight(e, term)
	}
	score := total / (maxPreviewFieldWeight * float64(len(keywords)))
	phrase := strings.Join(keywords, " ")
	if phrase != "" && strings.Contains(strings.ToLower(e.Name), phrase) {
		score = 1
	}
	return score
}

func previewTermWeight(e entry, term string) float64 {
	weight := previewFieldWeight(e, term)
	for _, tool := range e.ToolMatches {
		if strings.Contains(strings.ToLower(tool.Name+" "+tool.Purpose), term) && weight < 1 {
			weight = 1
		}
	}
	return weight
}

func previewFieldWeight(e entry, term string) float64 {
	weight := 0.0
	for _, field := range []struct {
		value  string
		weight float64
	}{
		{e.Name, 5},
		{e.ID, 4},
		{e.Kind, 3},
		{e.Scope, 2},
		{e.Description, 1},
		{e.Offer, 1},
		{strings.Join(e.Warnings, " "), 1},
	} {
		if strings.Contains(strings.ToLower(field.value), term) && field.weight > weight {
			weight = field.weight
		}
	}
	return weight
}
