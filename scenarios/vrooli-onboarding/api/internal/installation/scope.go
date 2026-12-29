package installation

import (
	"strings"
)

// IsRepository reports whether the resolved roots describe a
// repository install rather than a desktop bundle.
//
// The distinction is deliberate and is not an accident of a missing file. A
// desktop bundle stages only scenario, resource, tool, and safeguard manifests;
// it must not inherit Vrooli's development-machine setup requirements, and
// internal/hostreq states the same intent through ResolveOptions.ExcludeRoot.
func IsRepository() bool {
	roots, err := ResolveRoots()
	return err == nil && strings.TrimSpace(roots.RepoRoot) != ""
}
