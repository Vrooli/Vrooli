package capacitysync

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	broker "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
)

type ollamaAttributor struct{}

func (ollamaAttributor) Attribute(context.Context, int) broker.Attribution {
	return broker.Attribution{OwnerID: "ollama"}
}

// Replay the same model handoff against a real isolated ledger. The API
// reports model bytes, while the independent process probe sees CUDA too.
func TestPollCorrectsResidentOnLoadAndIdleUnload(t *testing.T) {
	const embedding = 323150151
	host := companiontest.NewHost(t)
	root := t.TempDir()
	dir := filepath.Join(root, "resources", "ollama")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{"acceleration":{"claim":{"resource_kind":"vram","default_preferred_bytes":12884901888,"default_priority":"service","idle_grace_seconds":5,"profile":{"steps":[{"label":"chat","default_amount_bytes":12884901888},{"label":"cpu","default_amount_bytes":0}]}}}}`)
	if err := os.WriteFile(filepath.Join(dir, "resource.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	req := companiontest.VRAM("ollama", "resource", 0, embedding, embedding)
	req.PriorityTier, req.IdleGrace = "service", 5*time.Second
	id := host.Seed(req).ClaimID
	ps := &fakePS{running: []ensure.RunningModel{{Name: "nomic-embed-text:latest", SizeVRAM: embedding}}}
	h := handlersFor(ps)
	var log bytes.Buffer
	h.ReservationFile, h.Ledger, h.Stderr = filepath.Join(root, "reservation.json"), host.Ledger, &log
	var used uint64
	var startActivity bool
	h.AdmitResource = func(ctx context.Context, opts broker.AdmitOptions) (broker.AdmissionResult, error) {
		if !opts.NoReclaim || opts.AdmissionBytesOverride != 0 || opts.PreferredBytesOverride != opts.ObservedResidentBytes {
			t.Fatalf("poll attempted to authorize new work: %+v", opts)
		}
		opts.Root, opts.Clock, opts.EnforceEnv = root, host.Now, broker.EnforceAdvisory
		opts.OpenStore = func(ctx context.Context) (broker.AdmitStore, error) {
			return broker.NewSQLiteStore(ctx, broker.Config{DBPath: host.Ledger.DBPath, Clock: host})
		}
		opts.Attributor = ollamaAttributor{}
		opts.Source = broker.StaticSource{Inventory: hostinventory.Snapshot{
			GPUs:            []hostinventory.GPU{{Index: 0, Name: "Test", Source: "nvidia-smi", VRAMBytes: 16 << 30, VRAMTotalStatus: "measured", VRAMUsedStatus: "measured", VRAMUsedBytes: used}},
			GPUProcesses:    []hostinventory.GPUProcess{{PID: 4242, ProcessName: "llama-server", UsedBytes: used}},
			ProbeStatuses:   map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"},
			FieldProvenance: map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: host.Now(), Source: "nvidia-smi", Confidence: "high"}},
		}}
		if startActivity {
			startActivity = false
			if _, err := h.Ledger.Activity(ctx, id, 0, companion.ActivityActive); err != nil {
				t.Fatal(err)
			}
		}
		return broker.AdmitResource(ctx, opts)
	}
	runner, err := companion.New(h.config())
	if err != nil {
		t.Fatal(err)
	}
	poll := func(measured, want int64) {
		t.Helper()
		used = uint64(measured)
		runner.SyncOnce(context.Background())
		claim := host.Only("ollama")
		if claim.AmountBytes != want || claim.ClaimID != id {
			t.Fatalf("got %+v, want %s at %d bytes; %s", claim, id, want, log.String())
		}
	}
	poll(608<<20, 608<<20)
	ps.running = append(ps.running, ensure.RunningModel{Name: "chat", SizeVRAM: 3600 << 20})
	poll(4720<<20, 4720<<20)
	ps.running = ps.running[:1]
	host.Measure(id, 608<<20)
	if _, err := h.Ledger.Activity(context.Background(), id, 0, companion.ActivityIdle); err != nil {
		t.Fatal(err)
	}
	poll(608<<20, 4720<<20)
	host.Advance(6 * time.Second)
	// Work began after the poll decided to seek a shrink. Only the broker's
	// current activity check may authorize taking that capacity back.
	startActivity = true
	poll(608<<20, 4720<<20)
	if startActivity || host.Only("ollama").ActivityState != companion.ActivityActive {
		t.Fatal("concurrent activity did not reach the broker")
	}
	if _, err := h.Ledger.Activity(context.Background(), id, 0, companion.ActivityIdle); err != nil {
		t.Fatal(err)
	}
	host.Advance(6 * time.Second)
	poll(608<<20, 608<<20)
	ps.running = nil
	runner.SyncOnce(context.Background())
	if len(host.Live("ollama")) != 0 {
		t.Fatal("empty model list did not release the grant")
	}
	// A completed explicit handoff starts at amount == preferred. This is
	// still a dynamic claim for an owner with a named model ladder.
	req.PreferredBytes, req.FloorBytes = 4720<<20, 4720<<20
	id = host.Seed(req).ClaimID
	ps.running = []ensure.RunningModel{{Name: "nomic-embed-text:latest", SizeVRAM: embedding}}
	host.Measure(id, 608<<20)
	if _, err := h.Ledger.Activity(context.Background(), id, 0, companion.ActivityIdle); err != nil {
		t.Fatal(err)
	}
	host.Advance(6 * time.Second)
	poll(608<<20, 608<<20)
	// A lifecycle degrade named a model that has since left the device.
	// Keep its budget while that model is present, even below its ladder size.
	ps.running = nil
	runner.SyncOnce(context.Background())
	req.PreferredBytes, req.FloorBytes = 12<<30, 0
	req.ProfileJSON = `{"steps":[{"label":"large","amount_bytes":12884901888},{"label":"chat","amount_bytes":8589934592},{"label":"cpu","amount_bytes":0}]}`
	id = host.Seed(req).ClaimID
	if _, err := host.Writer().Degrade(context.Background(), capacityapp.Ref{ClaimID: id, ToStep: "chat"}); err != nil {
		t.Fatal(err)
	}
	host.Measure(id, 608<<20)
	if _, err := h.Ledger.Activity(context.Background(), id, 0, companion.ActivityIdle); err != nil {
		t.Fatal(err)
	}
	ps.running = []ensure.RunningModel{{Name: "other", SizeVRAM: embedding}}
	poll(608<<20, 8<<30)
	host.Advance(6 * time.Second)
	ps.running[0].Name = "chat:latest"
	poll(608<<20, 8<<30)
	ps.running[0].Name = ""
	poll(608<<20, 8<<30)
	ps.running[0].Name = "other"
	// The remaining worker is busy. No reduction until it drains, but that
	// work must not renew the other model's expired placement.
	if _, err := h.Ledger.Activity(context.Background(), id, 0, companion.ActivityActive); err != nil {
		t.Fatal(err)
	}
	poll(608<<20, 8<<30)
	if _, err := h.Ledger.Activity(context.Background(), id, 0, companion.ActivityIdle); err != nil {
		t.Fatal(err)
	}
	runner, err = companion.New(h.config())
	if err != nil {
		t.Fatal(err)
	}
	poll(608<<20, 608<<20)

}

func TestPendingReservationNeverAuthorizesFutureBytesOrDropsLease(t *testing.T) {
	host := companiontest.NewHost(t)
	id := host.Seed(companiontest.VRAM("ollama", "resource", 0, 1<<30, 1<<30)).ClaimID
	h := handlersFor(fakePS{running: []ensure.RunningModel{{Name: "other", SizeVRAM: 2 << 30}}})
	var log bytes.Buffer
	h.ReservationFile, h.Ledger, h.Stderr = filepath.Join(t.TempDir(), "reservation.json"), host.Ledger, &log
	if _, err := h.reservationStore().Create("chat", "target", 6<<30, time.Hour); err != nil {
		t.Fatal(err)
	}
	h.AdmitResource = func(_ context.Context, opts broker.AdmitOptions) (broker.AdmissionResult, error) {
		if opts.AllowIdleResidentShrink || opts.ObservedResidentBytes != 2<<30 || opts.PreferredBytesOverride != 2<<30 || opts.AdmissionBytesOverride != 0 {
			t.Fatalf("pending request leaked into correction: %+v", opts)
		}
		return broker.AdmissionResult{}, errors.New("stale sample")
	}
	runner, err := companion.New(h.config())
	if err != nil {
		t.Fatal(err)
	}
	before := host.Only("ollama")
	runner.SyncOnce(context.Background())
	after := host.Only("ollama")
	if after.ClaimID != id || after.Generation <= before.Generation || after.AmountBytes != before.AmountBytes || !strings.Contains(log.String(), "stale sample") {
		t.Fatalf("expected a renewal despite missing evidence: %+v %s", after, log.String())
	}
}

func TestPartlyLoadedTargetStillNeedsStrictAdmission(t *testing.T) {
	h := handlersFor(fakePS{running: []ensure.RunningModel{{Name: "chat", SizeVRAM: 2 << 30}}})
	h.ReservationFile = filepath.Join(t.TempDir(), "reservation.json")
	h.Stdout = &bytes.Buffer{}
	res, err := h.reservationStore().Create("chat", "chat:latest", 6<<30, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	h.Claims = fixedClaims(ollamaVRAM("covered", 8<<30))
	h.AdmitResource = func(_ context.Context, opts broker.AdmitOptions) (broker.AdmissionResult, error) {
		if !opts.NoReclaim || opts.AdmissionBytesOverride != 4<<30 || opts.PreferredBytesOverride != 6<<30 || opts.ObservedResidentBytes != 0 {
			t.Fatalf("incorrect strict increment: %+v", opts)
		}
		return broker.AdmissionResult{}, errors.New("insufficient headroom")
	}
	if err := h.ConfirmModelReservation([]string{"--id", res.ID, "--wait-seconds", "0"}); err == nil || !strings.Contains(err.Error(), "insufficient headroom") {
		t.Fatalf("partial model bypassed admission: %v", err)
	}
}

func TestOllamaOneShotReturnsFailedPass(t *testing.T) {
	host := companiontest.NewHost(t)
	ps := &fakePS{err: errors.New("runtime unavailable")}
	h := handlersFor(ps)
	h.ReservationFile = filepath.Join(t.TempDir(), "reservation.json")
	h.Ledger = host.Ledger
	h.AdmitResource = func(context.Context, broker.AdmitOptions) (broker.AdmissionResult, error) {
		return broker.AdmissionResult{}, errors.New("ambiguous attribution")
	}
	once := func(want string) {
		t.Helper()
		err := companion.Run(companion.CommandOptions{Config: h.config(), Stderr: &bytes.Buffer{}, Claim: func(string) (broker.ResourceClaimSpec, bool, error) {
			return broker.ResourceClaimSpec{ResourceKind: "vram", Priority: "service", PreferredBytes: 12 << 30}, true, nil
		}}, []string{"--once", "--parent-pid", "2"})
		if want == "" && err == nil {
			return
		}
		if err == nil || want == "" || !strings.Contains(err.Error(), want) {
			t.Fatalf("one-shot error = %v, wanted %q", err, want)
		}
	}
	once("runtime unavailable")
	ps.err = nil
	ps.running = []ensure.RunningModel{{Name: "chat", SizeVRAM: 8 << 30}}
	once("ambiguous attribution")
	h.Ledger = companiontest.UnreadableLedger(t)
	once("ledger unavailable")
	h.Ledger = host.Ledger
	ps.running = nil
	once("")
}
