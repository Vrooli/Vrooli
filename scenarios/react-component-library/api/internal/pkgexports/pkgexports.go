// Package pkgexports resolves an import of an npm-style package to the file its
// package.json `exports` map names. The preview serves installed packages
// through their entry module and bundles repository packages from source; both
// need the same answer for `pkg` and `pkg/subpath`, so there is one reader.
package pkgexports

import (
	"encoding/json"
	"strings"
)

// conditions are the export conditions a browser ES-module consumer takes, in
// order of preference.
var conditions = []string{"browser", "import", "module", "default"}

// Resolve returns the path (as written in the map, for example
// "./dist/client/notifications.js") that `exports` names for subpath, where
// subpath is "." for the package root or "./notifications" and so on. It
// understands exact keys, a single `*` pattern, conditional objects and the
// shorthand where `exports` is itself a string or a conditional object for ".".
func Resolve(exports json.RawMessage, subpath string) (string, bool) {
	if len(exports) == 0 || string(exports) == "null" {
		return "", false
	}
	var value any
	if err := json.Unmarshal(exports, &value); err != nil {
		return "", false
	}
	table, isTable := value.(map[string]any)
	if !isTable || !hasSubpathKeys(table) {
		// `exports` is a string or a conditional object: it describes the root.
		if subpath != "." {
			return "", false
		}
		return target(value, "")
	}
	if entry, ok := table[subpath]; ok {
		return target(entry, "")
	}
	for key, entry := range table {
		prefix, suffix, found := strings.Cut(key, "*")
		if !found || !strings.HasPrefix(subpath, prefix) || !strings.HasSuffix(subpath, suffix) || len(subpath) < len(prefix)+len(suffix) {
			continue
		}
		return target(entry, subpath[len(prefix):len(subpath)-len(suffix)])
	}
	return "", false
}

func hasSubpathKeys(table map[string]any) bool {
	for key := range table {
		if strings.HasPrefix(key, ".") {
			return true
		}
	}
	return false
}

// target picks the file out of a string or conditional value and substitutes
// the matched `*`.
func target(value any, wildcard string) (string, bool) {
	switch typed := value.(type) {
	case string:
		typed = strings.TrimSpace(typed)
		if typed == "" {
			return "", false
		}
		return strings.ReplaceAll(typed, "*", wildcard), true
	case map[string]any:
		for _, condition := range conditions {
			if candidate, ok := typed[condition]; ok {
				if entry, found := target(candidate, wildcard); found {
					return entry, true
				}
			}
		}
	}
	return "", false
}

// Clean makes a map target safe to join under a package root: relative, inside
// the package, with the leading "./" removed.
func Clean(entry string) (string, bool) {
	entry = strings.TrimPrefix(strings.TrimSpace(entry), "./")
	if entry == "" || strings.Contains(entry, "..") || strings.HasPrefix(entry, "/") {
		return "", false
	}
	return entry, true
}
