package activity

import (
	"context"
	"slices"

	"compute-manager/internal/plain"
)

// Problem is a source that could not be read, so something may be missing.
type Problem struct{ Source, Reason string }

// Source computes the open facts one domain knows, from its state now. A fact
// leaves the list by no longer being true.
type Source struct {
	// Name is what a person is told could not be read.
	Name string
	Open func(ctx context.Context) ([]Entry, []Problem, error)
}

// NeedsYou gathers every open fact, the newest first.
func NeedsYou(ctx context.Context, sources []Source) ([]Entry, []Problem) {
	var out []Entry
	var problems []Problem
	for _, source := range sources {
		entries, partial, err := source.Open(ctx)
		if err != nil {
			problems = append(problems, Problem{Source: source.Name, Reason: plain.Of(err, "could not be read just now")})
			continue
		}
		out = append(out, entries...)
		for _, p := range partial {
			if !slices.Contains(problems, p) {
				problems = append(problems, p)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return b.At.Compare(a.At) })
	return out, problems
}
