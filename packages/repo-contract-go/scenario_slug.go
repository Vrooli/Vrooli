package repocontract

// IsScenarioSlug reports whether value uses the bounded scenario identifier
// syntax accepted by source-analysis APIs: 1-64 ASCII bytes, starting with a
// lowercase letter or digit and containing only lowercase letters, digits,
// and hyphens. It intentionally does not check whether the scenario exists.
func IsScenarioSlug(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	first := value[0]
	if (first < 'a' || first > 'z') && (first < '0' || first > '9') {
		return false
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
			return false
		}
	}
	return true
}
