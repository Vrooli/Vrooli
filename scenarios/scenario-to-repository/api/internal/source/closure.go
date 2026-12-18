package source

import (
	"context"
	"errors"
	"fmt"
	"strings"

	closure "github.com/vrooli/vrooli/scenarios/scenario-dependency-analyzer/api/closure"
	"path/filepath"
)

var ErrSourceChanged = errors.New("source changed after closure review")

// AnalyzeClosure delegates to Scenario Dependency Analyzer, the authoritative
// owner of source dependency closure and local-module obligations.
func AnalyzeClosure(root, scenario, sourceDigest string) (Closure, error) {
	return closure.NewResolver().Resolve(root, scenario, sourceDigest)
}

// AnalyzeSourceTarget resolves the typed source target through the canonical
// dependency analyzer. A legacy scenario argument is normalized by callers.
func AnalyzeSourceTarget(root, kind, id, sourceDigest string) (Closure, error) {
	return AnalyzeSourceTargetContext(context.Background(), root, kind, id, sourceDigest)
}

func AnalyzeSourceTargetContext(ctx context.Context, root, kind, id, sourceDigest string) (Closure, error) {
	result, err := closure.NewResolver().ResolveTargetsContext(ctx, root, []closure.SourceTarget{{Kind: kind, ID: id}})
	if err != nil {
		return Closure{}, err
	}
	currentDigest := digestFiles(result.Files)
	if expected := strings.TrimSpace(sourceDigest); expected != "" && expected != currentDigest {
		return Closure{}, fmt.Errorf("%w: expected %s, current %s", ErrSourceChanged, expected, currentDigest)
	}
	result.SourceDigest = currentDigest
	return result, nil
}

func privatePath(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return strings.HasPrefix(base, ".env") || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".p12") || strings.Contains(filepath.ToSlash(path), ".vrooli/plan-artifacts/")
}
