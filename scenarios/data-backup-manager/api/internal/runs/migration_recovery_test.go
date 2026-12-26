package runs_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/runs"
	"data-backup-manager/internal/sources"
)

func TestMigrationCaptureRequiresExactRecoverableScope(t *testing.T) {
	exact := []string{"dbm.migration_key:stable", "dbm:true", "dbm.target_id:t1", "dbm.destination_id:dst-1", "dbm.kind:filesystem"}
	tagChange := func(i int, value string) engine.Snapshot {
		tags := append([]string(nil), exact...)
		tags[i] = value
		return engine.Snapshot{ID: "foreign", Tags: tags}
	}
	prior := engine.Snapshot{ID: "prior", Tags: exact, SizeBytes: 17}
	conflicting := prior
	conflicting.Tags = append(slices.Clone(exact), "dbm.kind:workspace-checkpoint")
	withUnrelated := prior
	withUnrelated.Tags = append(slices.Clone(exact), "dbm.plan_id:scratch", "dbm.retention:keep")
	for _, tc := range []struct {
		name          string
		rows          []engine.Snapshot
		listErr       error
		missingTarget bool
		wantError     string
	}{
		{name: "exact historical tags", rows: []engine.Snapshot{prior}},
		{name: "exact scope and unrelated metadata", rows: []engine.Snapshot{withUnrelated}},
		{name: "wrong target", rows: []engine.Snapshot{tagChange(2, "dbm.target_id:elsewhere")}, wantError: "conflicting snapshot scope"},
		{name: "wrong destination", rows: []engine.Snapshot{tagChange(3, "dbm.destination_id:elsewhere")}, wantError: "conflicting snapshot scope"},
		{name: "wrong profile", rows: []engine.Snapshot{tagChange(4, "dbm.kind:workspace-checkpoint")}, wantError: "conflicting snapshot scope"},
		{name: "missing scope", rows: []engine.Snapshot{{ID: "legacy", Tags: exact[:2]}}, wantError: "conflicting snapshot scope"},
		{name: "malformed matching row", rows: []engine.Snapshot{{ID: " ", Tags: exact}}, wantError: "conflicting snapshot scope"},
		{name: "exact and conflicting row", rows: []engine.Snapshot{prior, tagChange(2, "dbm.target_id:elsewhere")}, wantError: "conflicting snapshot scope"},
		{name: "one row with contradictory scope tags", rows: []engine.Snapshot{conflicting}, wantError: "conflicting snapshot scope"},
		{name: "ambiguity", rows: []engine.Snapshot{prior, {ID: "second", Tags: exact}}, wantError: "multiple committed snapshots"},
		{name: "inventory unavailable", listErr: errors.New("unavailable"), wantError: "reconcile migration snapshots"},
		{name: "target owner unavailable", rows: []engine.Snapshot{prior}, missingTarget: true, wantError: "resolve migration target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := runs.PlanForRun{ID: "scratch", TargetIDs: []string{"t1"}}
			targets := map[string]runs.TargetForRun{}
			if !tc.missingTarget {
				targets["t1"] = runs.TargetForRun{ID: "t1", Kind: sources.KindFilesystem, Locator: "/fixture"}
			}
			service, eng, _, _ := buildService(t, plan, targets, nil)
			eng.SnapshotListFn = func(context.Context, string, string) ([]engine.Snapshot, error) {
				return tc.rows, tc.listErr
			}
			eng.SnapshotListByTagsFn = func(_ context.Context, repo string, tags []string) ([]engine.Snapshot, error) {
				if repo != "nightly" || !reflect.DeepEqual(tags, []string{exact[0]}) {
					t.Fatalf("unexpected query: %q %v", repo, tags)
				}
				return tc.rows, tc.listErr
			}
			out, err := service.CaptureMigrationTarget(context.Background(), "scratch", "t1", "dst-1", "stable")
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || out.SnapshotID != "" {
					t.Fatalf("want %q and no snapshot: %+v %v", tc.wantError, out, err)
				}
			} else if err != nil || out.SnapshotID != "prior" || out.Bytes != 17 || out.Status != runs.OutcomeSucceeded {
				t.Fatalf("exact historical tags failed: %+v %v", out, err)
			}
			if len(eng.SnapshotMetas) != 0 {
				t.Fatal("lookup recovery issued a new write")
			}
		})
	}
}
