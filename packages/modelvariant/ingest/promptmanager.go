package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// ingestPromptManager reads the operator's Prompt Manager skills through the
// supported CLI list command. Each skill becomes one text row; the skill file is
// read only from inside the declared source root, so a malicious or stale
// contentPath cannot turn ingestion into arbitrary file access.
func ingestPromptManager(ctx context.Context, source Source) ([]Row, int, []string, error) {
	root := source.Path
	info, err := os.Stat(root)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("inspect prompt-manager root: %w", err)
	}
	if info.Mode().IsRegular() {
		root = filepath.Dir(root)
	}
	timeout := source.TimeoutSeconds
	if timeout <= 0 {
		timeout = 120
	}
	command := append([]string(nil), source.Command...)
	if len(command) == 0 {
		command = []string{"prompt-manager", "skill", "list", "--json"}
	}
	body, stderr, err := runEventCommand(ctx, command, root, timeout)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("prompt-manager skill list: %w: %s", err, stderr)
	}
	skills, err := parsePromptManagerSkills(body)
	if err != nil {
		return nil, 0, nil, err
	}
	maxSkills := source.MaxSkills
	if maxSkills <= 0 {
		maxSkills = 500
	}
	folders := stringSet(source.Folders)
	tags := stringSet(source.Tags)
	rows := make([]Row, 0, len(skills))
	skipped := 0
	warnings := make([]string, 0)
	for _, skill := range skills {
		if len(rows) >= maxSkills {
			warnings = append(warnings, fmt.Sprintf("stopped after max_skills=%d", maxSkills))
			break
		}
		if strings.TrimSpace(skill.ID) == "" {
			skipped++
			continue
		}
		if skill.Draft && !source.IncludeDrafts {
			skipped++
			continue
		}
		if len(folders) > 0 && !folders[strings.ToLower(strings.TrimSpace(skill.Folder))] {
			skipped++
			continue
		}
		if len(tags) > 0 && !anyTag(skill.Tags, tags) {
			skipped++
			continue
		}
		content, path, err := promptManagerContent(root, skill)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", skill.ID, err))
			skipped++
			continue
		}
		if strings.TrimSpace(content) == "" || !utf8.ValidString(content) {
			skipped++
			continue
		}
		row := Row{
			"id":          "prompt-manager:" + skill.ID,
			"source":      "prompt-manager",
			"repo":        "prompt-manager",
			"task_family": "skill",
			"group":       "prompt-manager-skill:" + skill.ID,
			"text":        content,
			"metadata": map[string]any{
				"skill_id":     skill.ID,
				"name":         skill.Name,
				"description":  skill.Description,
				"folder":       skill.Folder,
				"tags":         skill.Tags,
				"usage_count":  skill.UsageCount,
				"content_path": relativePath(root, path),
			},
		}
		applyGroup(row, source)
		rows = append(rows, row)
	}
	return rows, skipped, warnings, nil
}

type promptManagerSkill struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Content     string   `json:"content"`
	Folder      string   `json:"folder"`
	Tags        []string `json:"tags"`
	Draft       bool     `json:"draft"`
	UsageCount  int      `json:"usageCount"`
	ContentPath string   `json:"contentPath"`
}

func parsePromptManagerSkills(body []byte) ([]promptManagerSkill, error) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return nil, fmt.Errorf("prompt-manager skill list returned empty output")
	}
	var skills []promptManagerSkill
	if err := json.Unmarshal(body, &skills); err == nil {
		return skills, nil
	}
	var wrapped struct {
		Skills []promptManagerSkill `json:"skills"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("decode prompt-manager skill list: %w", err)
	}
	return wrapped.Skills, nil
}

func promptManagerContent(root string, skill promptManagerSkill) (string, string, error) {
	if strings.TrimSpace(skill.Content) != "" {
		return skill.Content, "", nil
	}
	path := strings.TrimSpace(skill.ContentPath)
	if path == "" {
		return "", "", fmt.Errorf("skill has neither content nor content_path")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path = filepath.Clean(path)
	root = filepath.Clean(root)
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("content path is outside the declared prompt-manager root")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("content path is not a regular non-symlink file")
	}
	if info.Size() > 4<<20 {
		return "", "", fmt.Errorf("skill content exceeds 4 MiB")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	return string(body), path, nil
}

func stringSet(values []string) map[string]bool {
	out := map[string]bool{}
	for _, value := range values {
		if trimmed := strings.ToLower(strings.TrimSpace(value)); trimmed != "" {
			out[trimmed] = true
		}
	}
	return out
}

func anyTag(values []string, wanted map[string]bool) bool {
	for _, value := range values {
		if wanted[strings.ToLower(strings.TrimSpace(value))] {
			return true
		}
	}
	return false
}

func relativePath(root, path string) string {
	if path == "" {
		return ""
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.Base(path)
	}
	return filepath.ToSlash(relative)
}
