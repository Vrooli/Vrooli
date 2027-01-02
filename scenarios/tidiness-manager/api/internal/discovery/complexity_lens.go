package discovery

// largeBranchingFunctions surfaces substantial Go functions with elevated
// cyclomatic complexity. It measures review surface, not removable code.
func largeBranchingFunctions(symbols []symbol) []Opportunity {
	var result []Opportunity
	for _, candidate := range symbols {
		if candidate.language != "go" || candidate.signature == "" || candidate.start <= 0 ||
			candidate.end < candidate.start || candidate.complexity < 15 || candidate.bodyLines < 40 {
			continue
		}
		result = append(result, Opportunity{
			Title:     "Review branching complexity: " + candidate.name,
			Locations: []Location{location(candidate)},
			Reason:    "This substantial Go function has cyclomatic complexity of at least 15. Complexity is a review signal, not proof that branches can be removed or safely extracted.",
			Action:    "Identify independent decisions and their obligations; simplify or extract only where behavior remains clear, then run focused branch and owner tests.",
		})
	}
	return result
}
