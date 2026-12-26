package templateengine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	templatecontracts "github.com/vrooli/vrooli/scenarios/template-manager/api/internal/templatecontracts"
)

type designAestheticTable struct {
	Records []designAestheticRecord `json:"records"`
}

type designAestheticRecord struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	DistinctFrom []string `json:"distinctFrom"`
	FailureModes []string `json:"failureModes"`
}

type designAestheticRelation struct {
	ID           string
	Kind         string
	Path         string
	DistinctFrom []string
}

func loadDesignAesthetics(root string) (map[string]struct{}, []templatecontracts.DesignValidationIssue) {
	pattern := filepath.Join(root, "templates", "design", "aesthetics", "*.json")
	paths, err := filepath.Glob(pattern)
	if err != nil || len(paths) == 0 {
		return nil, []templatecontracts.DesignValidationIssue{{Path: "templates/design/aesthetics", Message: "aesthetic catalogue is missing"}}
	}
	sort.Strings(paths)
	known := make(map[string]struct{})
	seen := make(map[string]struct{})
	recordCount := 0
	relations := []designAestheticRelation{}
	var issues []templatecontracts.DesignValidationIssue
	for _, fullPath := range paths {
		relative, err := filepath.Rel(root, fullPath)
		if err != nil {
			relative = fullPath
		}
		path := filepath.ToSlash(relative)
		data, err := os.ReadFile(fullPath)
		if err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("cannot read aesthetic table: %v", err)})
			continue
		}
		var document any
		if err := json.Unmarshal(data, &document); err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("invalid JSON: %v", err)})
			continue
		}
		if err := validateJSONSchema(root, "design-aesthetics.schema.json", document); err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("schema validation failed: %v", err)})
			continue
		}
		var table designAestheticTable
		if err := json.Unmarshal(data, &table); err != nil {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("invalid aesthetic table: %v", err)})
			continue
		}
		for index, record := range table.Records {
			recordCount++
			relations = append(relations, designAestheticRelation{ID: record.ID, Kind: record.Kind, Path: fmt.Sprintf("%s:records[%d].distinctFrom", path, index), DistinctFrom: record.DistinctFrom})
			if _, exists := seen[record.ID]; exists {
				issues = append(issues, templatecontracts.DesignValidationIssue{Path: path, Message: fmt.Sprintf("records[%d] duplicates aesthetic id %q", index, record.ID)})
				continue
			}
			seen[record.ID] = struct{}{}
			if record.Kind == "aesthetic" {
				known[record.ID] = struct{}{}
			}
		}
	}
	if recordCount < 60 {
		issues = append(issues, templatecontracts.DesignValidationIssue{Path: "templates/design/aesthetics", Message: fmt.Sprintf("catalogue has %d records; at least 60 are required", recordCount)})
	}
	for _, relation := range relations {
		if relation.Kind == "comparison" && len(relation.DistinctFrom) < 2 {
			issues = append(issues, templatecontracts.DesignValidationIssue{Path: relation.Path, Message: "comparison must identify at least two aesthetic ids"})
		}
		for _, id := range relation.DistinctFrom {
			if id == relation.ID {
				issues = append(issues, templatecontracts.DesignValidationIssue{Path: relation.Path, Message: fmt.Sprintf("aesthetic %q cannot be distinct from itself", id)})
			} else if _, exists := known[id]; !exists {
				issues = append(issues, templatecontracts.DesignValidationIssue{Path: relation.Path, Message: fmt.Sprintf("unknown aesthetic id %q", id)})
			}
		}
	}
	return known, issues
}
