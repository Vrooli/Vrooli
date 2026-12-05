package skillfrontmatter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Frontmatter is the small, runtime-neutral contract shared by all Vrooli
// skills. The metadata block is intentionally opaque here: prompt-manager's
// generated skill.json remains the compatibility index while runtimes only
// need the specification fields at the top level.
type Frontmatter struct {
	Name        string
	Description string
	License     string
	Metadata    map[string]any
}

// ParseFile validates the Agent Skills frontmatter envelope and returns
// its required top-level fields. It deliberately rejects files that begin with
// prose, rather than treating legacy sidecars as an implicit format.
func ParseFile(path string) (Frontmatter, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return Frontmatter{}, fmt.Errorf("%s: read: %w", path, err)
	}
	return ParseContent(path, content)
}

// ParseContent is ParseFile over bytes already read; path
// names the file in errors and supplies the folder the name must match.
func ParseContent(path string, content []byte) (Frontmatter, error) {
	lines := strings.Split(string(content), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return Frontmatter{}, fmt.Errorf("%s: missing YAML frontmatter opener", path)
	}
	closeAt := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			closeAt = i
			break
		}
	}
	if closeAt < 0 {
		return Frontmatter{}, fmt.Errorf("%s: unterminated YAML frontmatter", path)
	}
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:closeAt], "\n")), &raw); err != nil {
		return Frontmatter{}, fmt.Errorf("%s: invalid YAML frontmatter: %w", path, err)
	}
	var fm Frontmatter
	fm.Name, _ = raw["name"].(string)
	fm.Description, _ = raw["description"].(string)
	fm.License, _ = raw["license"].(string)
	if metadata, ok := raw["metadata"].(map[string]any); ok {
		fm.Metadata = metadata
	} else if raw["metadata"] != nil {
		return Frontmatter{}, fmt.Errorf("%s: metadata must be a mapping", path)
	}
	if fm.Name == "" || fm.Description == "" {
		return Frontmatter{}, fmt.Errorf("%s: frontmatter requires non-empty name and description", path)
	}
	if filepath.Base(filepath.Dir(path)) != fm.Name {
		return Frontmatter{}, fmt.Errorf("%s: frontmatter name %q does not match folder %q", path, fm.Name, filepath.Base(filepath.Dir(path)))
	}
	return fm, nil
}
