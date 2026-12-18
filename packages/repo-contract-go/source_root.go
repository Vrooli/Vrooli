package repocontract

import (
	"path/filepath"
	"strings"
)

// SourceRootPointerPath returns the operator runtime-home file that records
// the source checkout associated with an installed Vrooli control plane. The
// path is OS-native even though the runtime-home default is conventionally
// written as ~/.vrooli in documentation.
func SourceRootPointerPath(home string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".vrooli", "source-root")
}

// SourceCacheRoot returns the operator runtime-home directory that holds
// extracted release source trees keyed by content digest.
func SourceCacheRoot(home string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".vrooli", "src")
}

// SourceCacheDir returns the content-digest directory for one extracted release
// source archive.
func SourceCacheDir(home, digest string) string {
	root := SourceCacheRoot(home)
	if root == "" {
		return ""
	}
	return filepath.Join(root, strings.TrimSpace(digest))
}

// SourceRootInCache returns the canonical extracted Vrooli checkout path for
// one release source digest.
func SourceRootInCache(home, digest string) string {
	dir := SourceCacheDir(home, digest)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "Vrooli")
}

// SourceDigestFromRoot returns the release source digest when sourceRoot is
// the canonical extracted checkout for that digest inside the runtime-home
// source cache. Any other path returns an empty string.
func SourceDigestFromRoot(home, sourceRoot string) string {
	home = strings.TrimSpace(home)
	sourceRoot = strings.TrimSpace(sourceRoot)
	if home == "" || sourceRoot == "" {
		return ""
	}
	cacheRoot := SourceCacheRoot(home)
	rel, err := filepath.Rel(cacheRoot, filepath.Clean(sourceRoot))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 2 && parts[1] == "Vrooli" && strings.TrimSpace(parts[0]) != "" {
		return parts[0]
	}
	return ""
}
