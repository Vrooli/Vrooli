package catalogcoverage

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"

	"react-component-library/internal/gates"
)

// CountMatrixFailures evaluates the corpus matrix in-process. It is used by
// corpus reporting so measurement does not compile or launch a second copy of
// the gate executable.
func CountMatrixFailures(ctx context.Context, root string, database interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
},
) (int, error) {
	definitions, err := LoadGateDefinitions(filepath.Join(root, "scenarios", "react-component-library", "catalog", "config.json"))
	if err != nil {
		return 0, err
	}
	return countMatrixFailures(ctx, root, definitions, database)
}

func countMatrixFailures(ctx context.Context, root string, definitions []GateDefinition, database interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
},
) (int, error) {
	// Corpus reporting runs the same DB-backed gates as the production matrix.
	// The caller supplies the catalog database, so evidence-dependent gates are
	// not classified as zero-input failures merely because this probe is
	// in-process, and a test measures its own fixture.
	if database == nil {
		return 0, fmt.Errorf("matrix measurement needs a catalog database")
	}
	results := make([]gates.Result, len(definitions))
	measured := make([]bool, len(definitions))
	var firstErr error
	var mu sync.Mutex
	var wait sync.WaitGroup
	workers := make(chan struct{}, 8)
	for index, definition := range definitions {
		index, definition := index, definition
		wait.Add(1)
		go func() {
			defer wait.Done()
			select {
			case workers <- struct{}{}:
				defer func() { <-workers }()
			case <-ctx.Done():
				return
			}
			registered, ok := gates.Lookup(definition.ID)
			if !ok || registered.Run == nil {
				return
			}
			result, runErr := gates.RunDefinition(registered, gateScope(ctx, root, nil, database, GateEnvironment{}))
			if runErr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("run gate %s: %w", definition.ID, runErr)
				}
				mu.Unlock()
				return
			}
			mu.Lock()
			results[index] = gates.NormalizeResult(root, result)
			measured[index] = true
			mu.Unlock()
		}()
	}
	wait.Wait()
	if firstErr != nil {
		return 0, firstErr
	}
	failures := 0
	for index, definition := range definitions {
		if definition.Attribution == "corpus" {
			continue
		}
		if !measured[index] {
			continue
		}
		// RunDefinition normalizes findings with no resolvable asset identity
		// into RunnerError. Those are the only matrix failures that lack an
		// attributable finding; a clean result must not be counted once per
		// inspected asset.
		failures += len(results[index].RunnerError)
	}
	return failures, nil
}

// GateEnvironment is what the caller of an in-process gate run supplies that
// this package cannot reach itself: what the current component-test report
// measured of a version's stories. The HTTP handler owns the test service that
// judges a report current, so it passes the reader in; a run without one (the
// corpus diagnostics) has no measurement, and a claim that needs one reads as
// unverified. Every evidence path takes the same environment so the same gate
// does not give a different verdict per entry point.
type GateEnvironment struct {
	StoryMeasurements func(libraryID, version string) (map[string]gates.StoryMeasurement, error)
}

// gateScope is the scope every in-process gate run in this package is given, so
// matrix measurement and recomputed evidence judge with the same inputs as the
// request path: the DB for report-backed gates, the source revision of a version
// and the environment's story measurements.
func gateScope(ctx context.Context, root string, assets []string, database interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, env GateEnvironment) gates.Scope {
	return gates.Scope{Context: ctx, Root: root, Assets: assets, DB: database, StoryMeasurements: env.StoryMeasurements, Revision: func(libraryID, version string) (string, error) {
		return CurrentRevisionForVersion(root, libraryID, version)
	}}
}
