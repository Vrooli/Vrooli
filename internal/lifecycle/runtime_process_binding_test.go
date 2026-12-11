package lifecycle

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestRecordRuntimeProcessRefRequiresCurrentRuntimeGeneration(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	instance, err := store.CreateLease(ctx, scenarioruntime.Instance{
		Scenario: "alpha", Variant: "live", Status: scenarioruntime.StatusStarting, HostBootID: "boot",
	}, scenarioruntime.DefaultHeartbeatTTL)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	deps := lifecycleDeps{
		runtimeRegistry: func(ctx context.Context, home string) (scenarioRuntimeStore, error) {
			return scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
		},
		hostSession: func(context.Context, string) (hostsession.Snapshot, error) {
			return hostsession.Snapshot{BootID: "boot"}, nil
		},
	}
	env := map[string]string{
		runtimeRegistryInstanceEnv:   instance.InstanceID,
		runtimeRegistryGenerationEnv: strconv.FormatInt(instance.Generation, 10),
	}
	record := process.Record{
		Generation:        "11223344556677889900aabbccddeeff",
		RuntimeInstanceID: instance.InstanceID,
		RuntimeGeneration: instance.Generation,
		PID:               4242,
		PGID:              4242,
		Step:              "start-api",
		Status:            process.RecordStatusRunning,
		StartedAt:         time.Now().UTC(),
	}

	staleEnv := map[string]string{
		runtimeRegistryInstanceEnv:   instance.InstanceID,
		runtimeRegistryGenerationEnv: strconv.FormatInt(instance.Generation+1, 10),
	}
	if err := recordRuntimeProcessRef(ctx, deps, home, staleEnv, record); err == nil {
		t.Fatal("stale runtime generation was accepted")
	}
	staleRecord := record
	staleRecord.RuntimeGeneration++
	if err := recordRuntimeProcessRef(ctx, deps, home, env, staleRecord); err == nil {
		t.Fatal("launch record with mismatched runtime generation was accepted")
	}
	if err := recordRuntimeProcessRef(ctx, deps, home, env, record); err != nil {
		t.Fatalf("record current runtime generation: %v", err)
	}
	stopped, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stopped.StopLease(ctx, instance.InstanceID, instance.Generation, "test stop"); err != nil {
		t.Fatal(err)
	}
	if err := stopped.Close(); err != nil {
		t.Fatal(err)
	}
	if err := recordRuntimeProcessRef(ctx, deps, home, env, record); err == nil {
		t.Fatal("inactive runtime instance accepted a new process ref")
	}
	read, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	refs, err := read.ListProcessRefs(ctx, instance.InstanceID)
	if err != nil || len(refs) != 1 || refs[0].RefID != process.LaunchRefID(record.Generation) {
		t.Fatalf("runtime refs = %+v, err=%v; want exactly the admitted launch", refs, err)
	}
}
