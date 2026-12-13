package hygiene

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// declaredDoc recognizes exact manifest entries, including supporting data
// that should be versioned without appearing in the documentation sidebar.
// Missing or malformed manifests grant no exemptions.
func declaredDoc(root, rel string, cache map[string]map[string]bool) bool {
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if part != "docs" || i == len(parts)-1 {
			continue
		}
		dir := strings.Join(parts[:i+1], "/")
		entries, ok := cache[dir]
		if !ok {
			entries = make(map[string]bool)
			cache[dir] = entries
			var manifest struct {
				Version         string
				Title           string
				SupportingFiles []string
				Sections        []struct{ Documents []struct{ Path string } }
				Documents       []struct{ Path string }
			}
			data, err := os.ReadFile(filepath.Join(root, dir, "manifest.json"))
			if err != nil || json.Unmarshal(data, &manifest) != nil || manifest.Version == "" || manifest.Title == "" {
				continue
			}
			entries["manifest.json"] = true
			for _, path := range manifest.SupportingFiles {
				entries[path] = true
			}
			for _, section := range manifest.Sections {
				manifest.Documents = append(manifest.Documents, section.Documents...)
			}
			for _, doc := range manifest.Documents {
				entries[doc.Path] = true
			}
		}
		if entries[strings.Join(parts[i+1:], "/")] {
			return true
		}
	}
	return false
}
