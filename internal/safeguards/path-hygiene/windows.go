package pathhygiene

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// windowsHomeEnvRef matches Windows environment references that denote the
// invoking user's profile in persisted PATH entries.
var windowsHomeEnvRef = regexp.MustCompile(`(?i)%(USERPROFILE|HOME)%`)

// WindowsFindings describes how one managed Windows user PATH rewrite changes
// the persisted HKCU\Environment\Path value.
type WindowsFindings struct {
	CanonicalCount int
	CanonicalFirst bool
	Changed        bool
}

// windowsCanonicalBin returns the canonical Vrooli CLI directory for home in
// Windows path syntax without depending on the build host's separator rules.
func windowsCanonicalBin(home string) string {
	home = strings.TrimSpace(home)
	home = strings.TrimRight(strings.ReplaceAll(home, "/", `\`), `\`)
	if home == "" {
		return `\.vrooli\bin`
	}
	return home + `\.vrooli\bin`
}

func windowsExpandHome(value, home string) string {
	return windowsHomeEnvRef.ReplaceAllStringFunc(value, func(string) string { return home })
}

// windowsPathKey normalizes one PATH entry for case-insensitive Windows
// comparison: environment references are expanded to the invoking home,
// separators are unified, quotes and trailing separators are removed, and the
// result is lower-cased. The returned key is not a filesystem path to use;
// callers preserve the original entry text when writing it back.
func windowsPathKey(entry, home string) string {
	entry = strings.TrimSpace(entry)
	entry = strings.Trim(entry, `"`)
	if entry == "" {
		return ""
	}
	entry = windowsExpandHome(entry, home)
	entry = strings.ReplaceAll(entry, `\`, "/")
	cleaned := path.Clean(entry)
	if cleaned == "." {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(cleaned, "/"))
}

// RewriteWindowsPath keeps the canonical Vrooli bin directory first and exactly
// once in the persisted Windows user PATH, preserving every unrelated entry in
// order. Duplicate canonical entries, directory forms that resolve to the same
// profile path, and quoted/forward-slash variants are all collapsed into one
// canonical absolute entry at the front.
func RewriteWindowsPath(userPath, home string) (string, WindowsFindings) {
	canonical := windowsCanonicalBin(home)
	canonicalKey := windowsPathKey(canonical, home)
	var findings WindowsFindings

	entries := []string{}
	if userPath != "" {
		entries = strings.Split(userPath, ";")
	}
	others := make([]string, 0, len(entries))
	for index, entry := range entries {
		if windowsPathKey(entry, home) == canonicalKey && canonicalKey != "" {
			findings.CanonicalCount++
			if index == 0 {
				findings.CanonicalFirst = true
			}
			continue
		}
		others = append(others, entry)
	}
	if findings.CanonicalCount != 1 {
		findings.CanonicalFirst = false
	}
	rewrittenEntries := append([]string{canonical}, others...)
	rewritten := strings.Join(rewrittenEntries, ";")
	findings.Changed = rewritten != userPath
	return rewritten, findings
}

// windowsPathEntries returns the raw entries of a Windows PATH string without
// applying host-OS filepath separator rules (so Linux-hosted tests can verify
// Windows semantics).
func windowsPathEntries(pathEnv string) []string {
	if pathEnv == "" {
		return nil
	}
	return strings.Split(pathEnv, ";")
}

// windowsPathCounts returns total non-empty entries and unique normalized
// directories for reporting only. It never rewrites unrelated duplicates.
func windowsPathCounts(pathEnv, home string) (int, int) {
	total := 0
	unique := map[string]struct{}{}
	for _, entry := range windowsPathEntries(pathEnv) {
		key := windowsPathKey(entry, home)
		if key == "" {
			continue
		}
		total++
		unique[key] = struct{}{}
	}
	return total, len(unique)
}

func windowsDuplicateEntries(pathEnv, home string) []DuplicateEntry {
	counts := map[string]int{}
	display := map[string]string{}
	for _, entry := range windowsPathEntries(pathEnv) {
		key := windowsPathKey(entry, home)
		if key == "" {
			continue
		}
		counts[key]++
		if _, exists := display[key]; !exists {
			display[key] = strings.TrimSpace(strings.Trim(entry, `"`))
		}
	}
	dups := make([]DuplicateEntry, 0)
	for key, count := range counts {
		if count > 1 {
			dups = append(dups, DuplicateEntry{Dir: display[key], Count: count})
		}
	}
	sort.Slice(dups, func(i, j int) bool {
		if dups[i].Count != dups[j].Count {
			return dups[i].Count > dups[j].Count
		}
		return dups[i].Dir < dups[j].Dir
	})
	return dups
}

// windowsShadowingBinaries reports directories ahead of the canonical Vrooli
// bin on the persisted Windows user PATH that contain a vrooli.exe copy.
func windowsShadowingBinaries(pathEnv, canonicalDir, name, home string) []string {
	canonicalKey := windowsPathKey(canonicalDir, home)
	shadows := make([]string, 0)
	for _, entry := range windowsPathEntries(pathEnv) {
		key := windowsPathKey(entry, home)
		if key == "" {
			continue
		}
		if key == canonicalKey {
			return shadows
		}
		expanded := windowsExpandHome(entry, home)
		dir := strings.TrimRight(strings.ReplaceAll(expanded, "/", `\`), `\`)
		candidate := dir + `\` + name + `.exe`
		if isExecutableFileFn(candidate) {
			shadows = append(shadows, candidate)
		}
	}
	return shadows
}

func describeWindowsPending(canonical string, findings WindowsFindings) string {
	switch {
	case findings.CanonicalCount == 0:
		return "user PATH is missing " + canonical + "; setup will prepend it"
	case findings.CanonicalCount > 1:
		return fmt.Sprintf("user PATH contains %s %d times; setup will keep exactly one entry first", canonical, findings.CanonicalCount)
	case !findings.CanonicalFirst:
		return "user PATH has " + canonical + " behind other entries; setup will move it first"
	default:
		return "user PATH entry for " + canonical + " will be normalized"
	}
}
