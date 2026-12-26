// Package gatedecl owns the declarations of the catalog's quality gates: each
// gate's tier, rung, applicability, blocking flag, description and per-target
// runner. They are compiled into the binary that registers the gate runners
// (see internal/gates), so a declaration and its runner can never be in
// different binaries: adding a gate is one change that needs no config edit
// before or after a restart. The registry test requires the two sets to match
// exactly, and `catalog validate` checks the file against the
// GateDeclarations schema in .vrooli/schemas/catalog-asset.schema.json.
package gatedecl

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

// RelativePath is the authored file, relative to the repository root, for
// findings and docs that point a reader at where a gate is declared.
const RelativePath = "scenarios/react-component-library/api/internal/gatedecl/declarations.json"

//go:embed declarations.json
var declarations []byte

// Raw returns the declarations document: a JSON array of gate objects in the
// GateDeclaration schema. Callers that need every field decode it into their
// own type; the schema is the shared contract.
func Raw() []byte {
	mu.Lock()
	defer mu.Unlock()
	return declarations
}

// Declaration is the part of a gate's declaration every consumer reads.
type Declaration struct {
	ID        string   `json:"id"`
	Tier      string   `json:"tier"`
	Rung      string   `json:"rung"`
	Blocking  bool     `json:"blocking"`
	AppliesTo []string `json:"appliesTo"`
}

var (
	mu       sync.Mutex
	parsed   []Declaration
	parseErr error
	isParsed bool
)

// Replace installs another declarations document and returns the function that
// restores the compiled-in one. It exists so a test can run the catalog against
// a small, known gate set; production code never calls it.
func Replace(raw []byte) (restore func()) {
	mu.Lock()
	defer mu.Unlock()
	previous := declarations
	declarations, isParsed = raw, false
	return func() {
		mu.Lock()
		defer mu.Unlock()
		declarations, isParsed = previous, false
	}
}

// All returns the declarations in authored order. A malformed file or a
// duplicate id is an error, never a shorter list.
func All() ([]Declaration, error) {
	mu.Lock()
	defer mu.Unlock()
	if !isParsed {
		parsed, parseErr = parse(declarations)
		isParsed = true
	}
	return append([]Declaration(nil), parsed...), parseErr
}

func parse(raw []byte) ([]Declaration, error) {
	var all []Declaration
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("parse gate declarations: %w", err)
	}
	seen := make(map[string]bool, len(all))
	for _, declaration := range all {
		if declaration.ID == "" || seen[declaration.ID] {
			return nil, fmt.Errorf("gate declaration id %q is empty or declared twice", declaration.ID)
		}
		seen[declaration.ID] = true
	}
	return all, nil
}
