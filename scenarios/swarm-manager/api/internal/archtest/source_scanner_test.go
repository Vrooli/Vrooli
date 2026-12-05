package archtest

import (
	"os"
	"path/filepath"
	"strings"
)

// walkProductionGoFiles gives architecture rules the same deterministic source
// boundary while leaving their exclusions and expectations with each caller.
func walkProductionGoFiles(root string, visit func(path, relative string, source []byte) error) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return visit(path, filepath.ToSlash(relative), source)
	})
}

func workflowTransportReferences(apiRoot string) ([]string, error) {
	var violations []string
	err := walkProductionGoFiles(apiRoot, func(path, relative string, source []byte) error {
		if strings.HasPrefix(relative, "internal/transitionrunner/") || strings.HasPrefix(relative, "internal/agentmanager/") {
			return nil
		}
		references, err := goSourceReferences(source, "StartWorkflow", "CollectWorkflow")
		if err != nil {
			return err
		}
		for _, reference := range references {
			violations = append(violations, path+": "+reference)
		}
		return nil
	})
	return violations, err
}
