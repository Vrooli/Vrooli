// Package executioninventory defines the Device Control files that may live under
// one canonical execution directory. It is shared by the writer and purge
// verifier so inventory refresh cannot bless unrelated neighboring files.
package executioninventory

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

var topLevelFiles = map[string]struct{}{
	"README.md":            {},
	"checkpoint.json":      {},
	"evidence.proto.json":  {},
	"execution.proto.json": {},
	"result.json":          {},
	"timeline.proto.json":  {},
}

var artifactRoots = map[string]struct{}{
	"accessibility": {},
	"console":       {},
	"dom":           {},
	"har":           {},
	"network":       {},
	"performance":   {},
	"screenshots":   {},
	"traces":        {},
	"videos":        {},
}

// IsOwnedPath accepts only known top-level files and known execution artifact
// subtrees. The inventory file is generated after this check and is excluded.
func IsOwnedPath(path string, executionIDs ...string) bool {
	if !isCanonicalRelativePath(path) {
		return false
	}
	if _, ok := topLevelFiles[path]; ok {
		return true
	}
	if !strings.HasPrefix(path, "artifacts/") {
		return false
	}
	parts := strings.Split(path, "/")
	if len(parts) < 3 {
		return false
	}
	if len(parts) == 3 && len(executionIDs) == 1 && executionIDs[0] != "" {
		if _, err := uuid.Parse(executionIDs[0]); err == nil && parts[1] == executionIDs[0] {
			return true
		}
	}
	_, ok := artifactRoots[parts[1]]
	return ok
}

// IsOwnedDirectory accepts only directories Device Control may create under an execution.
func IsOwnedDirectory(path string, executionIDs ...string) bool {
	if !isCanonicalRelativePath(path) {
		return false
	}
	if path == "artifacts" {
		return true
	}
	if !strings.HasPrefix(path, "artifacts/") {
		return false
	}
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return false
	}
	if len(parts) == 2 && len(executionIDs) == 1 && executionIDs[0] != "" {
		if _, err := uuid.Parse(executionIDs[0]); err == nil && parts[1] == executionIDs[0] {
			return true
		}
	}
	_, ok := artifactRoots[parts[1]]
	return ok
}

// RemotePrefix identifies the configured destination without credentials.
// Only new MinIO writes carry this namespace. Historical receipts retain
// their original keys for inventory review, never for provider selection.
func RemotePrefix(endpoint, bucket string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(strings.TrimSuffix(endpoint, "/")) + "/" + bucket))
	return "minio/" + hex.EncodeToString(digest[:]) + "/"
}

// IsExecutionObjectKey accepts only canonical object keys generated for one
// execution by the screenshot, telemetry or generic artifact storage paths.
// It is for private purge ownership receipts; public evidence manifests must
// continue to omit object keys entirely.
func IsExecutionObjectKey(key, executionID string) bool {
	if _, err := uuid.Parse(executionID); err != nil || executionID == "" || !isCanonicalRelativePath(key) {
		return false
	}
	if scoped, ok := strings.CutPrefix(key, "minio/"); ok {
		id, raw, ok := strings.Cut(scoped, "/")
		if !ok || len(id) != sha256.Size*2 || strings.ToLower(id) != id {
			return false
		}
		if _, err := hex.DecodeString(id); err != nil {
			return false
		}
		key = raw
	}
	parts := strings.Split(key, "/")
	if len(parts) == 3 && parts[0] == "artifacts" && parts[1] == executionID {
		return parts[2] != "" && parts[2] != "." && parts[2] != ".."
	}
	if len(parts) != 4 || parts[0] != executionID || parts[1] != "artifacts" || parts[3] == "" {
		return false
	}
	_, ok := artifactRoots[parts[2]]
	return ok
}

func isCanonicalRelativePath(path string) bool {
	if path == "" || filepath.IsAbs(path) || strings.Contains(path, "\\") {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	return clean == path && clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
}
