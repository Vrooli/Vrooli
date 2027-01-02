package components

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Which release does an `@vrooli/react-component-library/<Asset>/<major>`
// import mean? It depends on who imports it.
//
//   - A released version is frozen: it means the release recorded in that
//     version's dependencies.json (VersionLockDependency.Pin). Publishing a newer
//     child must never change an older parent.
//   - Anything else (a draft) means the newest active release on that major
//     right now (ActiveReleaseOnMajor). A draft's lock is derived from that same
//     rule, so reading it from the lock only adds a copy that goes stale the
//     moment a dependency publishes. Previews and the source revision therefore
//     apply the rule directly and never read a draft's lock.
//
// The lock generator (tooling/generate-locks.mjs) implements the same rule;
// library/dependency-resolution-cases.json pins the two together.

var releaseVersionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// IsReleasedVersion reports whether a version directory name is an exact
// x.y.z release, as opposed to a draft (any prerelease).
func IsReleasedVersion(version string) bool { return releaseVersionPattern.MatchString(version) }

// ActiveReleaseOnMajor picks, from an asset's version directory names, the
// newest exact release on major that is neither deprecated nor evicted. Drafts
// are never targets, and order is numeric.
func ActiveReleaseOnMajor(directories, deprecated, evicted []string, major int) (string, bool) {
	skip := map[string]bool{}
	for _, version := range deprecated {
		skip[version] = true
	}
	for _, version := range evicted {
		skip[version] = true
	}
	best, found := "", false
	for _, version := range directories {
		if !IsReleasedVersion(version) || skip[version] || !strings.HasPrefix(version, strconv.Itoa(major)+".") {
			continue
		}
		if !found || compareReleaseVersions(version, best) > 0 {
			best, found = version, true
		}
	}
	return best, found
}

func compareReleaseVersions(left, right string) int {
	l, r := strings.Split(left, "."), strings.Split(right, ".")
	for i := 0; i < 3; i++ {
		a, _ := strconv.Atoi(l[i])
		b, _ := strconv.Atoi(r[i])
		if a != b {
			if a > b {
				return 1
			}
			return -1
		}
	}
	return 0
}

// ActiveReleaseOnMajorAt applies ActiveReleaseOnMajor to an asset directory
// (library/<kind>/<asset>): its versions/ subdirectories and component.json.
func ActiveReleaseOnMajorAt(assetDir string, major int) (string, bool) {
	entries, err := os.ReadDir(filepath.Join(assetDir, "versions"))
	if err != nil {
		return "", false
	}
	directories := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			directories = append(directories, entry.Name())
		}
	}
	var manifest struct {
		Deprecated []string `json:"deprecatedVersions"`
		Evicted    []string `json:"evictedVersions"`
	}
	if raw, err := os.ReadFile(filepath.Join(assetDir, "component.json")); err == nil {
		_ = json.Unmarshal(raw, &manifest)
	}
	return ActiveReleaseOnMajor(directories, manifest.Deprecated, manifest.Evicted, major)
}

// ResolveImportedRelease is the one answer to "which release does this
// version's import of <asset> at <major> mean": the lock's pin when the
// importing version is a released one, the active release otherwise.
// assetDir is the imported asset's directory. pinned is that lock entry's pin,
// which a draft falls back to only when its major has no active release (the
// lock generator reports that case as an error at check time).
func ResolveImportedRelease(importerVersion, assetDir string, major int, pinned string) string {
	if IsReleasedVersion(importerVersion) {
		return pinned
	}
	if version, ok := ActiveReleaseOnMajorAt(assetDir, major); ok {
		return version
	}
	return pinned
}
