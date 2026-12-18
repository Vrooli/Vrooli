package hostreqkit

import (
	"os"
	"path"
	"regexp"
	"strings"
)

// RefreshProcessPathFn refreshes the current process PATH from persisted host
// environment state. It is a variable so package-install tests can assert the
// refresh happened without touching a real registry.
var RefreshProcessPathFn = func() string { return refreshProcessPath() }

func getProcessPath() string { return os.Getenv("PATH") }

// RefreshProcessPath makes newly installed host tools visible to this process.
// It returns the resulting PATH value.
func RefreshProcessPath() string { return RefreshProcessPathFn() }

// windowsPathEnvRef matches the %NAME% environment references Windows
// persists in registry PATH values.
var windowsPathEnvRef = regexp.MustCompile(`%([^%]+)%`)

// ExpandWindowsPathReferences expands %NAME% references using lookup without
// depending on the build host's environment semantics. Unknown references are
// left intact so a malformed value is visible rather than silently dropped.
func ExpandWindowsPathReferences(value string, lookup func(string) (string, bool)) string {
	if lookup == nil || !strings.Contains(value, "%") {
		return value
	}
	return windowsPathEnvRef.ReplaceAllStringFunc(value, func(reference string) string {
		name := strings.Trim(reference, "%")
		if resolved, ok := lookup(name); ok {
			return resolved
		}
		return reference
	})
}

// windowsPathEntryKey normalizes one PATH entry for case-insensitive Windows
// comparison. The original entry text is preserved when it is kept.
func windowsPathEntryKey(entry string, lookup func(string) (string, bool)) string {
	entry = strings.TrimSpace(entry)
	entry = strings.Trim(entry, `"`)
	if entry == "" {
		return ""
	}
	entry = ExpandWindowsPathReferences(entry, lookup)
	entry = strings.ReplaceAll(entry, `\`, "/")
	cleaned := path.Clean(entry)
	if cleaned == "." {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(cleaned, "/"))
}

// MergeWindowsPath returns currentPath followed by any persisted entries that
// are not already present. Existing process entries keep their order and
// meaning; newly discovered entries are appended so an installer's registry
// PATH update becomes visible to the current process without demoting paths
// setup intentionally placed first (such as the Vrooli bin directory).
func MergeWindowsPath(currentPath, persistedPath string, lookup func(string) (string, bool)) string {
	if strings.TrimSpace(persistedPath) == "" {
		return currentPath
	}
	seen := map[string]struct{}{}
	merged := make([]string, 0)
	appendEntry := func(entry string, expand bool) {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			return
		}
		key := windowsPathEntryKey(trimmed, lookup)
		if key == "" {
			return
		}
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		if expand {
			trimmed = strings.Trim(ExpandWindowsPathReferences(trimmed, lookup), `"`)
			if len(trimmed) > 3 {
				trimmed = strings.TrimRight(trimmed, `\/`)
			}
		}
		merged = append(merged, trimmed)
	}
	if strings.TrimSpace(currentPath) != "" {
		for _, entry := range strings.Split(currentPath, ";") {
			appendEntry(entry, false)
		}
	}
	for _, entry := range strings.Split(persistedPath, ";") {
		appendEntry(entry, true)
	}
	return strings.Join(merged, ";")
}
