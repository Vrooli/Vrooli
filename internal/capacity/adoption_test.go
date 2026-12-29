package capacity

import (
	"context"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestDocumentedSharedCapacityAdoptersExist(t *testing.T) {
	_, current, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(current), "..", ".."))
	// The four private workers need the admission gate as well as shared
	// reporting. Checking real imports distinguishes it from a comment or
	// an unrelated use of the passive companion.
	checkImport := func(path, pkg string) {
		t.Helper()
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, path), nil, parser.ImportsOnly)
		if err != nil {
			t.Error(err)
			return
		}
		for _, spec := range file.Imports {
			if imported, err := strconv.Unquote(spec.Path.Value); err == nil && imported == "github.com/vrooli/vrooli/packages/capacity/"+pkg {
				return
			}
		}
		t.Errorf("%s must import the shared %s package", path, pkg)
	}
	for _, name := range []string{"reranker", "whisper", "kokoro", "speaker-verification"} {
		checkImport(filepath.Join("resources", name, "cli", "main.go"), "residentcli")
	}
	for _, name := range []string{"ollama", "kyutai-stt"} {
		checkImport(filepath.Join("resources", name, "cli", "main.go"), "companion")
	}
	checkImport("packages/capacity/residentcli/resident.go", "companion")
	testGenieRoot := filepath.Join(root, "scenarios", "test-genie", "api")
	found := false
	_ = filepath.WalkDir(testGenieRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		found = found || strings.Contains(string(data), "packages/capacity")
		return nil
	})
	if !found {
		t.Error("documented adopter test-genie does not import packages/capacity")
	}
}

func kyutaiSpec() (ResourceClaimSpec, bool, error) {
	return ResourceClaimSpec{
		ResourceKind:   ResourceKindVRAM,
		PreferredBytes: 3 * gib, FloorBytes: 3 * gib, Priority: "service", Protected: true,
	}, true, nil
}

// declaredLoader serves a capacity block only for the named resources.
func declaredLoader(declared map[string]bool) SpecLoader {
	return func(name string) (ResourceClaimSpec, bool, error) {
		if declared[name] {
			return kyutaiSpec()
		}
		return ResourceClaimSpec{}, false, nil
	}
}

// An observed, declared, UNCLAIMED resident is adopted into the ledger.
func TestAdoptCreatesClaimForDeclaredUnclaimed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 23, 12, 0, 0, 0, time.UTC)
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: testenv.NewClock(now)})
	})

	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 2000, ProcessName: "python", UsedBytes: 3 * uint64(gib)})
	attr := fakeAttributor{2000: {ContainerName: "/vrooli-kyutai-stt-1", OwnerID: "kyutai-stt"}}

	created, err := AdoptObservedResidents(ctx, store, snap, attr, DefaultPolicy(), declaredLoader(map[string]bool{"kyutai-stt": true}), now)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if len(created) != 1 || created[0].OwnerID != "kyutai-stt" {
		t.Fatalf("expected one kyutai-stt claim, got %+v", created)
	}
	if created[0].Status != StatusGranted || created[0].AmountBytes != 3*gib || !created[0].Protected {
		t.Errorf("adopted claim wrong: %+v", created[0])
	}
}

// A second sweep is a no-op (idempotent) — the owner already has an active claim.
func TestAdoptIsIdempotent(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 23, 12, 0, 0, 0, time.UTC)
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: testenv.NewClock(now)})
	})
	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 2000, ProcessName: "python", UsedBytes: 3 * uint64(gib)})
	attr := fakeAttributor{2000: {ContainerName: "/vrooli-kyutai-stt-1", OwnerID: "kyutai-stt"}}
	loader := declaredLoader(map[string]bool{"kyutai-stt": true})

	if _, err := AdoptObservedResidents(ctx, store, snap, attr, DefaultPolicy(), loader, now); err != nil {
		t.Fatalf("first adopt: %v", err)
	}
	created, err := AdoptObservedResidents(ctx, store, snap, attr, DefaultPolicy(), loader, now)
	if err != nil {
		t.Fatalf("second adopt: %v", err)
	}
	if len(created) != 0 {
		t.Fatalf("second sweep must not duplicate, created %+v", created)
	}
	all, _ := store.ListClaims(ctx, ClaimFilter{OwnerID: "kyutai-stt"})
	if len(all) != 1 {
		t.Fatalf("ledger should hold exactly one kyutai-stt claim, has %d", len(all))
	}
}

// An UNDECLARED observed consumer is never adopted (reconcile still warns).
func TestAdoptSkipsUndeclared(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 23, 12, 0, 0, 0, time.UTC)
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: testenv.NewClock(now)})
	})
	snap := snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 3000, ProcessName: "python", UsedBytes: 5 * uint64(gib)})
	attr := fakeAttributor{3000: {ContainerName: "/some-random-job", OwnerID: "random-job"}}

	created, err := AdoptObservedResidents(ctx, store, snap, attr, DefaultPolicy(), declaredLoader(map[string]bool{"kyutai-stt": true}), now)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if len(created) != 0 {
		t.Fatalf("undeclared consumer must not be adopted, created %+v", created)
	}
}

func TestAdoptionPreservesDeclaredIdleGrace(t *testing.T) {
	ctx := context.Background()
	store := newResizeStore(t)
	spec := ResourceClaimSpec{ResourceKind: ResourceKindVRAM, PreferredBytes: 4 << 30, Priority: "batch", IdleGraceSeconds: 900}
	created, err := AdoptObservedResidents(ctx, store, snapshotWithProcs(hostinventory.GPUProcess{GPUIndex: 0, PID: 2000, UsedBytes: 3 << 30}), fakeAttributor{2000: Attribution{OwnerID: "model"}}, DefaultPolicy(), func(name string) (ResourceClaimSpec, bool, error) { return spec, name == "model", nil }, time.Now())
	if err != nil || len(created) != 1 {
		t.Fatalf("adopt=%v %v", created, err)
	}
	if created[0].IdleGrace != 900*time.Second {
		t.Fatalf("adopted idle grace=%v, want authored 15m", created[0].IdleGrace)
	}
}

func TestAdoptObservedResidentsRefusesConflictingIdentityBeforeSpecLookup(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(ctx, Config{DBPath: path, Clock: testenv.NewClock(now)})
	})
	lookups := 0
	snap := snapshotWithProcs(hostinventory.GPUProcess{PID: 1, GPUIndex: 0, ProcessName: "/tmp/artifacts/model-b/runtime/bin/python", UsedBytes: 3 << 30})
	created, err := AdoptObservedResidents(ctx, store, snap, fakeAttributor{1: {OwnerID: "model-a"}}, DefaultPolicy(), func(string) (ResourceClaimSpec, bool, error) { lookups++; return kyutaiSpec() }, now)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := store.ListClaims(ctx, ClaimFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if lookups != 0 || len(created) != 0 || len(rows) != 0 {
		t.Fatalf("conflict reached declaration/adoption: lookups=%d created=%+v rows=%+v", lookups, created, rows)
	}
}
