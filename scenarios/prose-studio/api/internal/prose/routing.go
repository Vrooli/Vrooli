package prose

import (
	"regexp"
	"sort"
	"strings"
)

var routeToken = regexp.MustCompile(`[\pL\pN]+`)

func termsForRoute(s string) map[string]bool {
	result := map[string]bool{}
	for _, term := range routeToken.FindAllString(strings.ToLower(s), -1) {
		switch term {
		case "ugc", "x":
			result[term] = true
		case "this", "that", "with", "from", "into", "your", "about", "write", "these", "those", "their", "some", "only", "when", "have", "make", "what", "will", "using", "want", "need", "please":
			continue
		}
		if len(term) >= 4 {
			result[term] = true
		}
	}
	return result
}

// Constrained local models sometimes return the first enum member. Put the
// strongest catalog matches first without removing any valid model choices.
// Title and slug give direct format clues. Discount common description words.
func rankSituations(list []Situation, message string) {
	query := termsForRoute(message)
	frequency := map[string]int{}
	descriptions := map[string]map[string]bool{}
	for _, v := range list {
		desc := termsForRoute(v.Description)
		descriptions[v.ID] = desc
		for term := range desc {
			frequency[term]++
		}
	}
	scores := map[string]int{}
	for _, v := range list {
		score := 0
		if v.ID == "general" {
			score = 1
		}
		for term := range termsForRoute(v.Title + " " + v.ID) {
			if query[term] {
				score += 4 * len(list)
			}
		}
		for term := range descriptions[v.ID] {
			if query[term] {
				score += len(list) / frequency[term]
			}
		}
		scores[v.ID] = score
	}
	sort.SliceStable(list, func(i, j int) bool { return scores[list[i].ID] > scores[list[j].ID] })
}

// Only use literal catalog names when classification is unavailable. A brief
// mentioning multiple formats needs a model decision or an explicit choice.
func namedSituation(list []Situation, message string) *Situation {
	normalize := func(value string) string {
		return " " + strings.Join(routeToken.FindAllString(strings.ToLower(value), -1), " ") + " "
	}
	text := normalize(message)
	var match *Situation
	for i, item := range list {
		if !strings.Contains(text, normalize(item.Title)) && !strings.Contains(text, normalize(item.ID)) {
			continue
		}
		if match != nil {
			return nil
		}
		match = &list[i]
	}
	return match
}
