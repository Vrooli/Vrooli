package census

import (
	"path/filepath"
	"strings"
)

// rootIndex bounds per-file classification by path depth, independent of
// portfolio size. The walk starts at an absolute path. Preserve filepath.Rel
// semantics for relative probes and Windows volume and case handling.
type rootIndex struct {
	roots     []string
	positions map[string]int
}

func indexRoots(roots []string) rootIndex {
	idx := rootIndex{roots: roots, positions: make(map[string]int, len(roots))}
	for i := len(roots) - 1; i >= 0; i-- {
		idx.positions[filepath.Clean(roots[i])] = i
	}
	return idx
}

// first returns the earliest matching input even for nested roots. Orphan
// accounting uses input order, unlike the most-specific declaration rule.
func (idx rootIndex) first(path string) (string, bool) {
	if len(idx.roots) == 0 {
		return "", false
	}
	if filepath.Separator != '/' || !filepath.IsAbs(path) {
		for _, r := range idx.roots {
			if isWithinOrEqual(path, r) {
				return r, true
			}
		}
		return "", false
	}
	best := len(idx.roots)
	for p := filepath.Clean(path); ; {
		if i, ok := idx.positions[p]; ok && i < best {
			best = i
		}
		if p == "/" {
			break
		}
		p = cleanParent(p)
	}
	if best < len(idx.roots) {
		return idx.roots[best], true
	}
	return "", false
}

// cleanParent avoids cleaning each prefix again in deep package trees.
func cleanParent(p string) string {
	if filepath.Separator == '/' && filepath.IsAbs(p) {
		return p[:max(1, strings.LastIndexByte(p, '/'))]
	}
	return filepath.Dir(p)
}
