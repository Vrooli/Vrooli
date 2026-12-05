package contractscan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func stripLineComment(line, marker string) string {
	var quote rune
	escaped := false
	for i, r := range line {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && quote != 0 {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		if r == '\'' || r == '"' || r == '`' {
			quote = r
			continue
		}
		if strings.HasPrefix(line[i:], marker) {
			return line[:i]
		}
	}
	return line
}

func scenarioNames(root string) []string {
	entries, err := os.ReadDir(filepath.Join(root, "scenarios"))
	if err != nil {
		return nil
	}
	nameSet := map[string]struct{}{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		nameSet[entry.Name()] = struct{}{}
		data, readErr := os.ReadFile(filepath.Join(root, "scenarios", entry.Name(), ".vrooli", "service.json"))
		if readErr != nil {
			continue
		}
		var doc struct {
			Dependencies struct {
				Scenarios map[string]json.RawMessage `json:"scenarios"`
			} `json:"dependencies"`
		}
		if json.Unmarshal(data, &doc) == nil {
			for name := range doc.Dependencies.Scenarios {
				nameSet[name] = struct{}{}
			}
		}
	}
	names := make([]string, 0, len(nameSet))
	for name := range nameSet {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
