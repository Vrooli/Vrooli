package ensure

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"
)

// The fixture table declares source facts independently of the fetch results.
// A missing result key represents unknown, while false represents absence.
func TestCatalogObservationModel(t *testing.T) {
	type source struct {
		name     string
		ids      []string
		err      error
		complete bool
		seen     []string
	}
	alphabet := []source{
		{name: "empty", ids: []string{}, complete: true},
		{name: "unrelated", ids: []string{"other"}, complete: true},
		{name: "first", ids: []string{" first ", "first"}, complete: true, seen: []string{"first"}},
		{name: "second", ids: []string{"second"}, complete: true, seen: []string{"second"}},
		{name: "both", ids: []string{"first", "second"}, complete: true, seen: []string{"first", "second"}},
		{name: "missing"},
		{name: "invalid", ids: []string{" "}},
		{name: "mixed rows", ids: []string{"", "first"}, seen: []string{"first"}},
		{name: "timeout", err: context.DeadlineExceeded},
		{name: "decoded partial", ids: []string{"second"}, err: context.Canceled, seen: []string{"second"}},
	}
	models := []string{"first", "second", "unseen", "first"}
	var check func([]source)
	check = func(trace []source) {
		names := make([]string, len(trace))
		sources := make([]string, len(trace))
		incomplete := false
		for i, response := range trace {
			names[i] = response.name
			sources[i] = fmt.Sprintf("source-%d", i)
			incomplete = incomplete || !response.complete
		}

		want := make(map[string]bool)
		for _, model := range models {
			if slices.ContainsFunc(trace, func(response source) bool {
				return slices.Contains(response.seen, model)
			}) {
				want[model] = true
			} else if len(trace) > 0 && !incomplete {
				want[model] = false
			}
		}

		next := 0
		got, err := ObserveCatalog(t.Context(), sources, models, func(_ context.Context, name string) ([]string, error) {
			if next >= len(trace) || name != sources[next] {
				t.Fatalf("%v: unexpected fetch %q at index %d", names, name, next)
			}
			response := trace[next]
			next++
			return response.ids, response.err
		})
		if next != len(trace) || !maps.Equal(got, want) || (err != nil) != incomplete {
			t.Errorf("%v: observation %v, error %v, fetched %d; want %v, error=%t, fetched %d",
				names, got, err, next, want, incomplete, len(trace))
		}

		if len(trace) < 3 {
			for _, response := range alphabet {
				check(append(trace, response))
			}
		}
	}
	check(nil)
}
