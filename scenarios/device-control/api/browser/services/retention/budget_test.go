package retention

import (
	"context"
	"errors"
	"github.com/google/uuid"
	coreRetention "github.com/vrooli/api-core/retention"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type evidenceRepository struct {
	database.Repository
	states  map[uuid.UUID]string
	deleted []uuid.UUID
	err     error
}

func (r *evidenceRepository) GetExecution(_ context.Context, id uuid.UUID) (*database.ExecutionIndex, error) {
	if r.err != nil {
		return nil, r.err
	}
	state, ok := r.states[id]
	if !ok {
		return nil, database.ErrNotFound
	}
	return &database.ExecutionIndex{ID: id, Status: state}, nil
}
func (r *evidenceRepository) DeleteExecution(_ context.Context, id uuid.UUID) error {
	r.deleted = append(r.deleted, id)
	delete(r.states, id)
	return nil
}

func (r *evidenceRepository) ListExecutions(_ context.Context, _ database.ExecutionQuery) ([]*database.ExecutionIndex, int, error) {
	items := make([]*database.ExecutionIndex, 0, len(r.states))
	for id, status := range r.states {
		items = append(items, &database.ExecutionIndex{ID: id, Status: status, StartedAt: time.Now().Add(-24 * time.Hour)})
	}
	return items, len(items), nil
}

// [REQ:BAS-P0-101]
func TestEvidenceRetentionBoundsYoungDataAndProtectsActive(t *testing.T) {
	for _, kind := range []string{"recordings", "captures"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			repo := &evidenceRepository{states: map[uuid.UUID]string{}}
			active, old, newest := uuid.New(), uuid.New(), uuid.New()
			for i, id := range []uuid.UUID{active, old, newest} {
				path := filepath.Join(root, id.String())
				if err := os.Mkdir(path, 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(path, "evidence"), make([]byte, 10), 0600); err != nil {
					t.Fatal(err)
				}
				at := time.Now().Add(time.Duration(i-10) * time.Minute)
				if err := os.Chtimes(path, at, at); err != nil {
					t.Fatal(err)
				}
				repo.states[id] = "completed"
			}
			repo.states[active] = "running"
			s := &Service{recordingsRoot: root, capturesRoot: root, store: repo}
			result, err := s.EnforceEvidenceBudget(context.Background(), kind, coreRetention.Budget{Name: kind, MaxAge: 7 * 24 * time.Hour, MaxBytes: 20}, 1)
			if err != nil || result.Deleted != 1 || result.After.Bytes != 20 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if _, err := os.Stat(filepath.Join(root, old.String())); !os.IsNotExist(err) {
				t.Fatalf("old data retained: %v", err)
			}
			for _, id := range []uuid.UUID{active, newest} {
				if _, err := os.Stat(filepath.Join(root, id.String())); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "recordings" && (len(repo.deleted) != 1 || repo.deleted[0] != old) {
				t.Fatalf("index cleanup=%v", repo.deleted)
			}
			repo.err = errors.New("repository unavailable")
			if _, err := s.EnforceEvidenceBudget(context.Background(), kind, coreRetention.Budget{Name: kind, MaxBytes: 1}, 0); err == nil {
				t.Fatal("repository failure must fail closed")
			}
		})
	}
}

func TestEvidenceBudgetsLoadManifestAndOverrideCapacity(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCENARIO_ROOT", root)
	policy := config.RetentionConfig{}
	budgets, err := configuredEvidenceBudgets(policy)
	if err != nil || budgets["recordings"].MaxBytes != 20<<30 || budgets["captures"].MaxBytes != 5<<30 {
		t.Fatalf("budgets=%+v err=%v", budgets, err)
	}
	policy.Captures.MaxBytes = 2 << 30
	policy.Recordings.MaxAge = 120 * time.Hour
	budgets, err = configuredEvidenceBudgets(policy)
	if err != nil || budgets["captures"].MaxBytes != 2<<30 || budgets["recordings"].MaxAge != 120*time.Hour || budgets["captures"].MaxAge != 168*time.Hour || budgets["recordings"].MaxBytes != 20<<30 {
		t.Fatalf("override=%+v err=%v", budgets, err)
	}
}

func TestEvidenceBudgetsFromLifecycleRepoWorkingDirectory(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCENARIO_ROOT", "")
	t.Setenv("VROOLI_ROOT", repoRoot)
	t.Chdir(repoRoot)
	budgets, err := configuredEvidenceBudgets(config.RetentionConfig{})
	if err != nil || len(budgets) != 2 {
		t.Fatalf("lifecycle budgets=%+v err=%v", budgets, err)
	}
}

// [REQ:BAS-P0-101]
func TestEvidenceRetentionIncludesNestedArtifactBundles(t *testing.T) {
	root := t.TempDir()
	old, active, newest := uuid.New(), uuid.New(), uuid.New()
	repo := &evidenceRepository{states: map[uuid.UUID]string{old: "completed", active: "running", newest: "completed"}}
	entries := []struct {
		path  string
		bytes int
		age   time.Duration
	}{
		{old.String(), 10, 3 * time.Hour},
		{filepath.Join("artifacts", old.String()), 60, 2 * time.Hour},
		{filepath.Join("artifacts", active.String()), 20, 4 * time.Hour},
		{filepath.Join("artifacts", newest.String()), 10, time.Hour},
	}
	for _, entry := range entries {
		path := filepath.Join(root, entry.path)
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "artifact"), make([]byte, entry.bytes), 0600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-entry.age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	service := &Service{recordingsRoot: root, store: repo}
	result, err := service.EnforceEvidenceBudget(context.Background(), "recordings", coreRetention.Budget{Name: "recordings", MaxBytes: 30, MaxAge: 7 * 24 * time.Hour}, 0)
	if err != nil || result.After.Bytes != 30 || result.FreedBytes != 70 || result.Incomplete {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	for _, id := range []uuid.UUID{active, newest} {
		if _, err := os.Stat(filepath.Join(root, "artifacts", id.String(), "artifact")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "artifacts", old.String())); !os.IsNotExist(err) {
		t.Fatalf("expired bundle survived: %v", err)
	}
}

func TestBudgetPreservesExecutionWhenFileRemovalFails(t *testing.T) {
	root := t.TempDir()
	id := uuid.New()
	dir := filepath.Join(root, id.String())
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	repo := &evidenceRepository{states: map[uuid.UUID]string{id: "completed"}}
	service := NewService(repo, OSFileSystem{}, root, nil)
	failure := errors.New("filesystem refused removal")
	err := service.removeBudgetEntry(t.Context(), dir, func() error {
		if len(repo.deleted) != 0 {
			t.Fatal("index disappeared before file removal")
		}
		return failure
	})
	if !errors.Is(err, failure) || len(repo.deleted) != 0 || repo.states[id] != "completed" {
		t.Fatalf("lost run on refusal: %v %+v", err, repo.deleted)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}

func TestBudgetRetainsRunWhenOnlyDetachedBundleIsSelected(t *testing.T) {
	root := t.TempDir()
	id := uuid.New()
	dir := filepath.Join(root, id.String())
	bundle := filepath.Join(root, "artifacts", id.String())
	for _, path := range []string{dir, bundle} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	repo := &evidenceRepository{states: map[uuid.UUID]string{id: "completed"}}
	service := NewService(repo, OSFileSystem{}, root, nil)
	err := service.removeBudgetEntry(t.Context(), bundle, func() error { return os.Remove(bundle) })
	if err != nil || len(repo.deleted) != 0 || repo.states[id] != "completed" {
		t.Fatalf("deleted main run along with detached bundle: %v %+v", err, repo.deleted)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bundle); !os.IsNotExist(err) {
		t.Fatalf("bundle still present: %v", err)
	}
}
