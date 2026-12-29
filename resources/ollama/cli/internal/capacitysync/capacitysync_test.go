package capacitysync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	resourceowner "github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
)

func TestRefreshDispatchUsesTheManagedHostOwner(t *testing.T) {
	t.Setenv("OLLAMA_BASE_URL", "http://localhost:11434/")
	var out bytes.Buffer
	h := Handlers{Stdout: &out}
	for _, tc := range []struct {
		args   []string
		check  bool
		action string
	}{
		{[]string{"refresh", "--check"}, true, "would_refresh"},
		{[]string{"refresh"}, false, "refreshed"},
	} {
		out.Reset()
		want := resourceowner.CapacitySyncRefresh{Resource: "ollama", Action: tc.action, ParentPID: 42, PreviousPID: 43, PID: 43}
		if !tc.check {
			want.PID = 44
		}
		h.Refresh = func(ctx context.Context, probe string, check bool) (resourceowner.CapacitySyncRefresh, error) {
			if _, ok := ctx.Deadline(); !ok || check != tc.check || probe != "http://127.0.0.1:11434/api/ps" {
				t.Fatalf("invalid refresh deadline=%t, check=%t, probe=%q", ok, check, probe)
			}
			return want, nil
		}
		if err := Command(&h).Run(tc.args); err != nil {
			t.Fatal(err)
		}
		var got resourceowner.CapacitySyncRefresh
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got != want {
			t.Fatalf("bad refresh receipt %q, %v", out.String(), err)
		}
	}
}

func TestRefreshRejectsUnsafeSwitchesAndOwnerFailure(t *testing.T) {
	t.Setenv("OLLAMA_BASE_URL", "http://127.0.0.1:11434/")
	var out bytes.Buffer
	calls := 0
	refused := errors.New("ambiguous ownership")
	h := Handlers{Stdout: &out, Refresh: func(context.Context, string, bool) (resourceowner.CapacitySyncRefresh, error) {
		calls++
		return resourceowner.CapacitySyncRefresh{}, refused
	}}
	for _, args := range [][]string{
		{"refresh", "--parent-pid", "42"}, {"refresh", "--once"}, {"refresh", "--check=false"},
		{"refresh", "--check", "--force"}, {"--parent-pid", "42", "refresh"},
	} {
		if err := h.Run(args); err == nil || calls != 0 {
			t.Fatalf("invoked refresh with %q", args)
		}
	}
	if err := h.Run([]string{"refresh"}); !errors.Is(err, refused) || calls != 1 || out.Len() != 0 {
		t.Fatalf("owner refusal: %v, calls=%d, output=%q", err, calls, out.String())
	}
	t.Setenv("OLLAMA_BASE_URL", "http://192.0.2.1:11434")
	if err := h.Run([]string{"refresh"}); err == nil || calls != 1 {
		t.Fatalf("accepted a remote probe: err=%v calls=%d", err, calls)
	}
}

// Feature: ollama reports its loaded footprint without guessing runtime overhead
//
//	As the ollama CLI
//	I want to account for the CUDA/runtime allocation omitted by /api/ps
//	So that the claim, resize, release and heartbeat logic is the same code
//	every other accelerated resource runs, fixed once rather than three times.

type fakePS struct {
	running []ensure.RunningModel
	err     error
}

func (f fakePS) ListRunning(context.Context) ([]ensure.RunningModel, error) {
	return f.running, f.err
}

func handlersFor(ps psClient) *Handlers {
	return &Handlers{
		GetEnv:    func(string) string { return "" },
		NewClient: func() psClient { return ps },
		Exec:      func(context.Context, string, ...string) ([]byte, error) { return []byte(`{}`), nil },
		Claims:    fixedClaims(),
	}
}

// Scenario: the observer supplies the sum of all models as a lower bound.
func TestObserveSumsLoadedModelFootprints(t *testing.T) {
	// Given two models resident on the device
	h := handlersFor(fakePS{running: []ensure.RunningModel{
		{Name: "qwen3.5:9b", SizeVRAM: 8 << 30},
		{Name: "nomic-embed-text", SizeVRAM: 1 << 30},
	}})

	// When the observer looks
	footprint, err := h.Observe(context.Background())
	// The broker verifies the API lower bound with its own process probe.
	if err != nil {
		t.Fatalf("Observe() = %v, want nil", err)
	}
	if want := int64(9) << 30; footprint.Bytes != want {
		t.Fatalf("Bytes = %d, want %d", footprint.Bytes, want)
	}
	if want := int64(9) << 30; footprint.ObservedBytes != want {
		t.Fatalf("ObservedBytes = %d, want exact /api/ps sum %d", footprint.ObservedBytes, want)
	}
}

// Scenario: the live Ollama over-claim reproduction is covered at the owner.
func TestLM16ExactModelBytesForBrokerVerification(t *testing.T) {
	modelBytes := int64(3_505_599_282) // captured live /api/ps sum on 2026-12-22
	h := handlersFor(fakePS{running: []ensure.RunningModel{
		{Name: "nomic-embed-text:latest", SizeVRAM: 323_150_151},
		{Name: "qwen3.5:4b", SizeVRAM: 3_182_449_131},
	}})
	footprint, err := h.Observe(context.Background())
	if err != nil {
		t.Fatalf("Observe() = %v, want nil", err)
	}
	if footprint.ObservedBytes != modelBytes {
		t.Fatalf("ObservedBytes = %d, want retained live /api/ps total %d", footprint.ObservedBytes, modelBytes)
	}
	if want := modelBytes; footprint.Bytes != want {
		t.Fatalf("Bytes = %d, want exact model total %d", footprint.Bytes, want)
	}
}

// Scenario: nothing loaded is an honest zero.
func TestObserveReportsZeroWhenNothingIsLoaded(t *testing.T) {
	// Given no resident models
	h := handlersFor(fakePS{})

	// When the observer looks
	footprint, err := h.Observe(context.Background())

	// Then zero is reported, which the shared loop turns into a release
	if err != nil || footprint.Bytes != 0 {
		t.Fatalf("Observe() = %+v, %v; want an empty footprint and no error", footprint, err)
	}
}

// Scenario: an unreachable ollama is an error, never a zero.
//
// "Everything unloaded" and "cannot reach ollama" look identical from a zero,
// and only one of them should release a live reservation.
func TestObserveSurfacesAPollFailureRatherThanReportingZero(t *testing.T) {
	// Given ollama's API unavailable
	h := handlersFor(fakePS{err: context.DeadlineExceeded})

	// When the observer looks
	_, err := h.Observe(context.Background())

	// Then the failure surfaces
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Observe() = %v, want the poll failure", err)
	}
}

// Scenario: ollama declares only its observation. The claim's tier, ladder and
// idle policy come from resource.json through the shared companion, so there is
// no per-resource copy to fall out of step with the manifest.
func TestConfigDeclaresOnlyTheObservation(t *testing.T) {
	// Given the default handlers
	h := handlersFor(fakePS{})

	// When the companion declaration is built
	cfg := h.config()

	// Then it names ollama and carries no claim policy of its own
	if cfg.Resource != resourceName {
		t.Fatalf("resource = %q, want %q", cfg.Resource, resourceName)
	}
	if cfg.Priority != "" || cfg.YieldWhenIdle || cfg.IdleGrace != 0 || cfg.IdleUnloadTTL != 0 || cfg.PreferredBytes != 0 || cfg.FloorBytes != 0 || cfg.Profile != "" {
		t.Fatalf("config = %+v, want the claim policy left to resource.json", cfg)
	}
	// And ollama satisfies the shared observer contract
	var _ companion.Observer = h
}

func TestMissingModelMeasurementDoesNotSignalUnload(t *testing.T) {
	h := handlersFor(fakePS{running: []ensure.RunningModel{{Name: "unknown"}}})
	if _, err := h.Observe(context.Background()); err == nil {
		t.Fatal("missing size_vram signaled an unload")
	}
	h = handlersFor(fakePS{running: []ensure.RunningModel{{Name: "cpu", SizeVRAMKnown: true}}})
	if f, err := h.Observe(context.Background()); err != nil || f.Bytes != 0 {
		t.Fatalf("known CPU placement should release VRAM: %+v, %v", f, err)
	}
}
