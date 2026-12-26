package evidence

import (
	_ "embed"
	"strings"
)

//go:embed schema.sql
var schemaSQL string

// Schema declares the evidence store's tables. It is registered in the
// product schema inventory so the scenario database always owns the store.
func Schema() string { return schemaSQL }

func schemaStatements() []string {
	parts := strings.Split(schemaSQL, ";")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if stmt := strings.TrimSpace(part); stmt != "" {
			out = append(out, stmt)
		}
	}
	return out
}
