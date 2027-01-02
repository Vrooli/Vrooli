package goals

import (
	"os"
	"path/filepath"
	"testing"

	"personal-planner/internal/estimates"
	"personal-planner/internal/focus"
	"personal-planner/internal/workspace"
)

// plannerSchema returns Goals' schema with the real Focus, Workspace and Work tables
// it reads for hours progress and outlooks. Work's schema is read from its
// source file because Work imports Goals.
func plannerSchema(t *testing.T) string {
	t.Helper()
	workSQL, err := os.ReadFile(filepath.Join("..", "work", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	return focus.Schema() + "\n" + workspace.Schema() + "\n" + string(workSQL) + "\n" + estimates.Schema() + "\n" + schemaSQL
}
