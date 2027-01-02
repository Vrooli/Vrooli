// Package designfonts resolves stable font IDs to licensed local bytes.
package designfonts

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strings"
)

//go:embed fonts/manifest.json fonts/*.ttf fonts/*OFL.txt catalog/typography.json
var files embed.FS

type Source struct {
	URL      string `json:"url"`
	Revision string `json:"revision"`
	File     string `json:"file"`
}

type Font struct {
	ID          string   `json:"id"`
	Family      string   `json:"family"`
	Roles       []string `json:"roles"`
	License     string   `json:"license"`
	LicenseFile string   `json:"license_file"`
	File        string   `json:"file"`
	SHA256      string   `json:"sha256"`
	Source      Source   `json:"source"`
}

type Manifest struct {
	SchemaVersion int    `json:"schema_version"`
	Fonts         []Font `json:"fonts"`
}

type Resolved struct {
	Font
	Bytes []byte
}

type Registry struct {
	fonts map[string]Font
	files fs.FS
}

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	shaPattern      = regexp.MustCompile(`^[a-f0-9]{64}$`)
	revisionPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

// Default loads the repository-owned registry. It never reads from the network.
func Default() (*Registry, error) {
	return Load(files, "fonts/manifest.json")
}

// Load validates a manifest and builds a resolver over local filesystem bytes.
func Load(local fs.FS, manifestPath string) (*Registry, error) {
	data, err := fs.ReadFile(local, manifestPath)
	if err != nil {
		return nil, fmt.Errorf("design_fonts_manifest_read: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("design_fonts_manifest_invalid: %w", err)
	}
	if manifest.SchemaVersion != 1 {
		return nil, fmt.Errorf("design_fonts_schema_version_unsupported: %d", manifest.SchemaVersion)
	}
	registry := &Registry{fonts: make(map[string]Font, len(manifest.Fonts)), files: local}
	for _, font := range manifest.Fonts {
		if err := validate(font); err != nil {
			return nil, err
		}
		if _, exists := registry.fonts[font.ID]; exists {
			return nil, fmt.Errorf("design_fonts_duplicate_id: %s", font.ID)
		}
		registry.fonts[font.ID] = font
	}
	return registry, nil
}

// Resolve verifies the declared license and SHA-256 before returning local bytes.
func (r *Registry) Resolve(id string) (Resolved, error) {
	font, ok := r.fonts[id]
	if !ok {
		return Resolved{}, fmt.Errorf("design_fonts_unknown_id: %s", id)
	}
	license, err := fs.ReadFile(r.files, font.LicenseFile)
	if err != nil || len(strings.TrimSpace(string(license))) == 0 {
		return Resolved{}, fmt.Errorf("design_fonts_license_missing: %s", id)
	}
	data, err := fs.ReadFile(r.files, font.File)
	if err != nil {
		return Resolved{}, fmt.Errorf("design_fonts_file_missing: %s", id)
	}
	digest := sha256.Sum256(data)
	actual := hex.EncodeToString(digest[:])
	if actual != font.SHA256 {
		return Resolved{}, fmt.Errorf("design_fonts_sha256_mismatch: %s expected=%s actual=%s", id, font.SHA256, actual)
	}
	return Resolved{Font: font, Bytes: data}, nil
}

// VerifyEmbeddedFamily checks the renderer-reported family after embedding.
func (r *Registry) VerifyEmbeddedFamily(id, embeddedFamily string) error {
	font, ok := r.fonts[id]
	if !ok {
		return fmt.Errorf("design_fonts_unknown_id: %s", id)
	}
	if strings.TrimSpace(font.Family) != strings.TrimSpace(embeddedFamily) {
		return fmt.Errorf("design_fonts_family_mismatch: %s requested=%q embedded=%q", id, font.Family, embeddedFamily)
	}
	return nil
}

func validate(font Font) error {
	if !idPattern.MatchString(font.ID) {
		return fmt.Errorf("design_fonts_id_invalid: %q", font.ID)
	}
	if strings.TrimSpace(font.Family) == "" {
		return fmt.Errorf("design_fonts_family_missing: %s", font.ID)
	}
	if len(font.Roles) == 0 {
		return fmt.Errorf("design_fonts_roles_missing: %s", font.ID)
	}
	for _, role := range font.Roles {
		if strings.TrimSpace(role) == "" {
			return fmt.Errorf("design_fonts_role_invalid: %s", font.ID)
		}
	}
	if strings.TrimSpace(font.License) == "" || !safePath(font.LicenseFile) {
		return fmt.Errorf("design_fonts_license_missing: %s", font.ID)
	}
	if !safePath(font.File) {
		return fmt.Errorf("design_fonts_file_path_invalid: %s", font.ID)
	}
	if !shaPattern.MatchString(font.SHA256) {
		return fmt.Errorf("design_fonts_sha256_invalid: %s", font.ID)
	}
	parsed, err := url.Parse(font.Source.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || !revisionPattern.MatchString(font.Source.Revision) || strings.TrimSpace(font.Source.File) == "" {
		return fmt.Errorf("design_fonts_source_unpinned: %s", font.ID)
	}
	return nil
}

func safePath(value string) bool {
	return value != "" && !path.IsAbs(value) && path.Clean(value) == value && value != "." && !strings.HasPrefix(value, "../")
}
