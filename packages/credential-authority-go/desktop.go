package credentialauthority

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
)

// DesktopIdentity separates credentials for one installation from global
// credentials and other installations using the same OS account. The digest
// avoids embedding local paths in public credential references. It identifies
// storage scope, never authorizes a caller.
func DesktopIdentity(logicalID, appDataDir string) (Identity, error) {
	id, err := ParseIdentity(logicalID)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(appDataDir) || filepath.Dir(filepath.Clean(appDataDir)) == filepath.Clean(appDataDir) {
		return "", fmt.Errorf("desktop credential scope requires an absolute app data directory")
	}
	return ParseIdentity(fmt.Sprintf("%s/desktop/%x", id, sha256.Sum256([]byte(filepath.Clean(appDataDir)))))
}
