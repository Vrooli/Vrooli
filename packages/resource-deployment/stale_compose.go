package resourcedeployment

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// StaleComposeKey recognizes only disposable cache entries, never installed
// artifacts. The caller holds the resource owner lock through removal.
func StaleComposeKey(path string, active []ArtifactCacheKey, before time.Time) (ArtifactCacheKey, bool) {
	var zero ArtifactCacheKey
	if len(active) == 0 {
		return zero, false
	}
	root, err := os.Lstat(path)
	if err != nil || !root.IsDir() || !root.ModTime().Before(before) {
		return zero, false
	}
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) != 2 || entries[0].Name() != artifactCacheManifestName || !entries[0].Type().IsRegular() || entries[1].Name() != "payload" || !entries[1].IsDir() {
		return zero, false
	}
	meta, err := entries[0].Info()
	if err != nil || meta.Size() > 65536 || !meta.ModTime().Before(before) {
		return zero, false
	}
	data, err := os.ReadFile(filepath.Join(path, artifactCacheManifestName))
	var m artifactCacheManifest
	if err != nil || json.Unmarshal(data, &m) != nil || m.SchemaVersion != artifactCacheSchemaVersion || len(m.Artifacts) != 1 || m.Artifacts[0].Name != "payload" {
		return zero, false
	}
	key := m.Key
	if key.Resource != active[0].Resource || key.Platform != active[0].Platform || key.Version != "compose-part" || active[0].Version != key.Version {
		return zero, false
	}
	for _, s := range []string{key.SourceIdentity, m.Artifacts[0].SHA256} {
		if d, err := hex.DecodeString(s); err != nil || len(d) != sha256.Size {
			return zero, false
		}
	}
	for _, keep := range active {
		if keep == key {
			return zero, false
		}
	}
	expected, err := artifactCacheDirectory(filepath.Dir(path), key)
	return key, err == nil && expected == path
}
