package skills

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"prompt-manager/internal/skillfrontmatter"
)

// StripFrontmatter returns the instruction body represented by a skill file.
// Native runtimes consume the envelope themselves; CLI consumers retain the
// historical body-only response contract.
func StripFrontmatter(content string) string {
	if !strings.HasPrefix(strings.TrimSpace(content), "---") {
		return content
	}
	lines := strings.SplitAfter(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return content
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(strings.TrimSuffix(lines[i], "\n")) == "---" {
			return strings.Join(lines[i+1:], "")
		}
	}
	return content
}

// ValidateCorpus walks every scenario-owned and prompt-manager skill root.
// The discovered/processed comparison is intentionally set-based so adding a
// skill cannot silently bypass validation through a hard-coded count.
func ValidateCorpus(root string) error {
	// Discovery is by skill directory, not by SKILL.md. Counting the files that
	// exist can only ever prove that the files that exist are well formed; it
	// cannot notice a skill whose body was deleted or never written. A skill
	// directory is any directory holding a SKILL.md or a skill.json, so a
	// directory that has lost one of the pair is still discovered and still
	// has to answer for itself.
	discovered := make(map[string]struct{})
	if err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		switch info.Name() {
		case "SKILL.md", "skill.json":
			discovered[filepath.Dir(path)] = struct{}{}
		}
		return nil
	}); err != nil {
		return err
	}

	processed := make(map[string]struct{})
	var problems []string
	for dir := range discovered {
		skillPath := filepath.Join(dir, "SKILL.md")
		if _, err := os.Stat(skillPath); err != nil {
			problems = append(problems, fmt.Sprintf("%s: no SKILL.md beside its skill.json", dir))
			continue
		}
		if _, err := skillfrontmatter.ParseFile(skillPath); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", dir, err))
			continue
		}
		if err := validateGeneratedSidecar(skillPath); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", dir, err))
			continue
		}
		processed[dir] = struct{}{}
	}

	if len(problems) > 0 {
		sort.Strings(problems)
		return fmt.Errorf("frontmatter validation failed for %d of %d skill directories:\n  %s",
			len(problems), len(discovered), strings.Join(problems, "\n  "))
	}
	if len(discovered) != len(processed) {
		return fmt.Errorf("frontmatter validation incomplete: discovered=%d processed=%d", len(discovered), len(processed))
	}
	return nil
}

// GenerateSidecar regenerates the compatibility index fields that are owned by
// SKILL.md. The remaining sidecar fields are retained so older consumers keep
// their generated metadata until they are migrated to frontmatter directly.
func GenerateSidecar(skillPath string) error {
	fm, err := skillfrontmatter.ParseFile(skillPath)
	if err != nil {
		return err
	}
	sidecarPath := filepath.Join(filepath.Dir(skillPath), "skill.json")
	data, err := os.ReadFile(sidecarPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	fields := make(map[string]any, len(fm.Metadata)+6)
	for key, value := range fm.Metadata {
		fields[key] = value
	}
	if len(data) != 0 {
		var existing map[string]any
		if err := json.Unmarshal(data, &existing); err != nil {
			return fmt.Errorf("%s: invalid sidecar: %w", sidecarPath, err)
		}
		for key, value := range existing {
			if _, generated := fields[key]; !generated {
				fields[key] = value
			}
		}
	}
	fields["id"] = fm.Name
	fields["description"] = fm.Description
	if fm.License != "" {
		fields["license"] = fm.License
	}
	if fields["name"] == nil {
		fields["name"] = fm.Name
	}
	if fields["entry"] == nil {
		fields["entry"] = "SKILL.md"
	}
	if fields["kind"] == nil {
		fields["kind"] = "skill"
	}
	if fields["schemaVersion"] == nil {
		fields["schemaVersion"] = 1
	}
	out, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return fmt.Errorf("%s: encode generated sidecar: %w", sidecarPath, err)
	}
	out = append(out, '\n')
	if err := os.WriteFile(sidecarPath, out, 0o644); err != nil {
		return fmt.Errorf("%s: write generated sidecar: %w", sidecarPath, err)
	}
	return nil
}

// GenerateCorpus regenerates sidecars for every skill beneath root and uses
// the live walk as its coverage boundary.
func GenerateCorpus(root string) error {
	return filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() || info.Name() != "SKILL.md" {
			return nil
		}
		return GenerateSidecar(path)
	})
}

func validateGeneratedSidecar(skillPath string) error {
	sidecarPath := filepath.Join(filepath.Dir(skillPath), "skill.json")
	data, err := os.ReadFile(sidecarPath)
	if os.IsNotExist(err) {
		return nil
	} // scenario-owned roots need no sidecar
	if err != nil {
		return err
	}
	var sidecar struct {
		ID          string `json:"id"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(data, &sidecar); err != nil {
		return fmt.Errorf("%s: invalid generated sidecar: %w", sidecarPath, err)
	}
	fm, err := skillfrontmatter.ParseFile(skillPath)
	if err != nil {
		return err
	}
	if sidecar.ID != "" && sidecar.ID != fm.Name {
		return fmt.Errorf("%s: generated sidecar id %q does not match frontmatter %q", sidecarPath, sidecar.ID, fm.Name)
	}
	if sidecar.Description != "" && sidecar.Description != fm.Description {
		return fmt.Errorf("%s: generated sidecar description does not match frontmatter", sidecarPath)
	}
	return nil
}
