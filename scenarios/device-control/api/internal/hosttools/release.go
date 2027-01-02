package hosttools

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// StagedManifestSchema is the release manifest the desktop host-tools stager
// writes beside a bundled tool tree (bundle/stage-host-tools.mjs). Reading it
// makes "what did we actually ship?" answerable from the API, not just the
// build log.
const StagedManifestSchema = "device-control.host-tools.release/v2"

// StagedFile is one staged binary with its recorded integrity and size.
type StagedFile struct {
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// StagedTool is the provenance one bundled tool carries: where it came from,
// its license, and the digests of the files staged for it.
type StagedTool struct {
	Files         []StagedFile `json:"files"`
	Executable    string       `json:"executable,omitempty"`
	Source        string       `json:"source,omitempty"`
	Archive       string       `json:"archive,omitempty"`
	URL           string       `json:"url,omitempty"`
	ArchiveSHA256 string       `json:"archive_sha256,omitempty"`
	License       string       `json:"license,omitempty"`
	Notice        string       `json:"notice,omitempty"`
}

// StagedBundle is the release manifest for one staged platform. Release is true
// only when the tree was built against the reviewed pin; a development staging
// records false.
type StagedBundle struct {
	Schema   string                `json:"schema"`
	Release  bool                  `json:"release"`
	Platform StagedPlatform        `json:"platform"`
	Tools    map[string]StagedTool `json:"tools"`
}

type StagedPlatform struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

// ReadStaged reads the release manifest a bundled tool tree carries. It returns
// false when the directory holds no manifest (a PATH tool, or a bundle older
// than the manifest) rather than inventing provenance.
func ReadStaged(dir string) (StagedBundle, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "release.json"))
	if err != nil {
		return StagedBundle{}, false
	}
	var bundle StagedBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		return StagedBundle{}, false
	}
	if bundle.Schema != StagedManifestSchema || len(bundle.Tools) == 0 {
		return StagedBundle{}, false
	}
	return bundle, true
}

// Digest returns the recorded digest of the tool's executable file, or the
// first file's digest when no executable name is recorded.
func (t StagedTool) Digest() string {
	for _, file := range t.Files {
		if file.Name == t.Executable {
			return file.SHA256
		}
	}
	if len(t.Files) == 1 {
		return t.Files[0].SHA256
	}
	return ""
}
