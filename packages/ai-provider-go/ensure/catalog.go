package ensure

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ObserveCatalog records only evidence supported by complete source responses.
// A positive ID remains useful even when another source fails; absence is
// returned only after every source produced a complete, valid list.
func ObserveCatalog(ctx context.Context, sources, models []string, fetch func(context.Context, string) ([]string, error)) (map[string]bool, error) {
	if fetch == nil {
		return nil, errors.New("catalog fetcher is required")
	}

	complete := len(sources) > 0
	seen := make(map[string]bool)
	var failures []error
	for _, source := range sources {
		ids, err := fetch(ctx, source)
		if err != nil {
			complete = false
			failures = append(failures, fmt.Errorf("catalog source %q: %w", source, err))
		}
		if ids == nil && err == nil {
			complete = false
			failures = append(failures, fmt.Errorf("catalog source %q returned no complete ID list", source))
		}
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" {
				complete = false
				failures = append(failures, fmt.Errorf("catalog source %q returned a blank model ID", source))
				continue
			}
			seen[id] = true
		}
	}
	observed := make(map[string]bool, len(models))
	for _, model := range models {
		if seen[model] {
			observed[model] = true
		} else if complete {
			observed[model] = false
		}
	}
	if len(observed) == 0 {
		observed = nil
	}
	return observed, errors.Join(failures...)
}
