package discovery

// unreferencedPrivateTopLevelFunctions proposes source-review candidates for
// private package functions that have no production references beyond their
// declarations. Code Facts does not resolve string-based registries, reflection,
// platform-specific build-tag relationships, or test references, so this lens
// never treats a hit as proof that deletion is safe.
func unreferencedPrivateTopLevelFunctions(symbols []symbol) []Opportunity {
	var result []Opportunity
	for _, candidate := range symbols {
		if candidate.language != "go" || candidate.signature == "" || candidate.receiver != "" ||
			candidate.exported || candidate.nameOccurrences != 1 || candidate.name == "init" || candidate.name == "main" ||
			candidate.start <= 0 || candidate.end < candidate.start || candidate.bodyLines < 3 {
			continue
		}
		result = append(result, Opportunity{
			Title:          "Review private function without a production caller: " + candidate.name,
			Locations:      []Location{location(candidate)},
			RemovableLines: candidate.end - candidate.start + 1,
			Reason:         "The Go symbol graph found only the private function declaration in production. Test-only callers can move with the helper; string registries, reflection, build tags and other dynamic references still require source review.",
			Action:         "Search the owning module, tests, generated registries, build-tagged files and string/reflection dispatch. If the function is test-only, move it to a _test.go file; if no behavior path uses it, delete it and its obsolete tests, then run the owner suite.",
		})
	}
	return result
}
