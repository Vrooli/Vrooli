package repocontract

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SourceRootPointerPath returns the operator runtime-home file that records
// the source checkout associated with an installed Vrooli control plane. The
// path is OS-native even though the runtime-home default is conventionally
// written as ~/.vrooli in documentation.
func SourceRootPointerPath(home string) string { return beforeContract(home, "source-root") }

// beforeContract is for the few things in the runtime home that lead to a Vrooli
// folder, and so have to be found before its contract can be read. It is empty
// without a home.
func beforeContract(home, name string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".vrooli", name)
}

// SourceCacheRoot returns the operator runtime-home directory that holds
// extracted release source trees keyed by content digest.
func SourceCacheRoot(home string) string { return beforeContract(home, "src") }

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

// ReleaseReceiptFile is what the release installer writes in the runtime home.
// The installer owns publication. ReadReleaseReceipt checks the versioned record.
const ReleaseReceiptFile = "release-receipt.json"

// ReleaseReceiptPath is where that file is.
func ReleaseReceiptPath(home string) string { return beforeContract(home, ReleaseReceiptFile) }

const releaseReceiptMaxBytes = 64 << 10

// InReleaseSource reports whether path is part of a Vrooli that was installed
// as a release. The next release is a new folder beside it, so nothing that has
// to stay may be written there. A checkout that somebody works in is not one.
func InReleaseSource(home, path string) bool {
	if strings.TrimSpace(home) == "" || strings.TrimSpace(path) == "" {
		return false
	}
	return isWithin(SourceCacheRoot(home), path) || isWithin(releaseSourceRoot(home), path)
}

// releaseSourceRoot is where the installed release was placed, also when the
// person chose the folder. Protect data in older unversioned installations
// too. This path hint alone does not establish release provenance.
func releaseSourceRoot(home string) string {
	file, err := os.Open(ReleaseReceiptPath(home))
	if err != nil {
		return ""
	}
	defer file.Close()
	var receipt struct {
		SourceRoot string `json:"source_root"`
		RunsFrom   string `json:"runs_from"`
	}
	if json.NewDecoder(io.LimitReader(file, releaseReceiptMaxBytes)).Decode(&receipt) != nil {
		return ""
	}
	if root := strings.TrimSpace(receipt.RunsFrom); root != "" {
		return root
	}
	return strings.TrimSpace(receipt.SourceRoot)
}

func isWithin(parent, path string) bool {
	if parent == "" {
		return false
	}
	relative, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(path))
	return err == nil && relative != "." && filepath.IsLocal(relative)
}
