package scenarioruntime

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/testenv"
)

func TestRuntimeReleaseReferences(t *testing.T) {
	ctx := context.Background()
	store := testenv.NewSQLiteStore(t, "runtime.db", func(path string) (*SQLiteStore, error) { return NewSQLiteStore(ctx, Config{DBPath: path}) })
	a, b, c, d, e := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 64)
	in, err := store.CreateInstance(ctx, Instance{Scenario: "sample", RuntimeReleaseID: a, WorkingDir: "/releases/" + b + "/runtime"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertHealthSnapshot(ctx, HealthSnapshot{InstanceID: in.InstanceID, Scenario: in.Scenario, RuntimeReleaseID: c, Status: "healthy"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddProcessRef(ctx, ProcessRef{InstanceID: in.InstanceID, Command: "/releases/" + d + "/runtime/api"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginStartOperation(ctx, StartOperation{Scenario: in.Scenario, Operation: "restart", StepsJSON: `[{"evidence":{"previous_release_id":"` + e + `"}}]`}); err != nil {
		t.Fatal(err)
	}
	refs, err := store.RuntimeReleaseReferences(ctx, in.Scenario, in.Variant)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a, b, c, d, e} {
		if !slices.Contains(refs, id) {
			t.Fatalf("missing %s in %v", id, refs)
		}
	}
}
