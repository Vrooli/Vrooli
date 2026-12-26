package hygiene

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

type docManifest struct {
	Version         string
	Title           string
	SupportingFiles []string
	Sections        []struct{ Documents []struct{ Path string } }
	Documents       []struct{ Path string }
}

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
			entries = loadDeclaredDocEntries(root, dir)
			cache[dir] = entries
		}
		if entries[strings.Join(parts[i+1:], "/")] {
			return true
		}
	}
	return false
}

func loadDeclaredDocEntries(root, dir string) map[string]bool {
	entries := make(map[string]bool)
	data, err := os.ReadFile(filepath.Join(root, dir, "manifest.json"))
	if err != nil {
		return entries
	}
	var manifest docManifest
	if json.Unmarshal(data, &manifest) != nil || manifest.Version == "" || manifest.Title == "" {
		return entries
	}
	entries["manifest.json"] = true
	addDeclaredDocPaths(entries, manifest.SupportingFiles)
	addManifestDocumentPaths(entries, manifest.Documents)
	for _, section := range manifest.Sections {
		addManifestDocumentPaths(entries, section.Documents)
	}
	return entries
}

func addDeclaredDocPaths(entries map[string]bool, paths []string) {
	for _, path := range paths {
		entries[path] = true
	}
}

func addManifestDocumentPaths(entries map[string]bool, documents []struct{ Path string }) {
	for _, doc := range documents {
		entries[doc.Path] = true
	}
}
