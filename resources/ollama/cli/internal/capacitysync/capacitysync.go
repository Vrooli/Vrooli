// Package capacitysync is ollama's half of the capacity companion contract:
// observe how much VRAM the currently loaded models hold.
//
// Everything after the observation — claim, release, heartbeat, flags,
// signals and the exit contract — lives in packages/capacity/companion, shared
// with every other accelerated resource. This file holds only what is specific
// to ollama: the /api/ps footprint. The claim itself (tier, reservation ladder,
// idle-yield, idle grace and idle-unload TTL) is the resource.json
// acceleration.claim block, applied by the shared companion.
package capacitysync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	broker "github.com/vrooli/vrooli/internal/capacity"
	hostconfig "github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/operatorstate"
	resourceowner "github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/capacity/companion"
)

var (
	resourceName    = "ollama"
	defaultInterval = tuning.CompanionCapacitySyncInterval()
	// intervalEnv lets an operator slow the companion down without a rebuild.
	intervalEnv = "OLLAMA_CAPACITY_SYNC_INTERVAL"
)

// psClient is the slice of the Ollama client the observer needs: the
// loaded-model list from /api/ps. Tests inject a fake.
type psClient interface {
	ListRunning(ctx context.Context) ([]ensure.RunningModel, error)
}

// Handlers carries the injectable seams. Tests provide fakes; production takes
// the defaults.
type Handlers struct {
	Stdout    io.Writer
	Stderr    io.Writer
	GetEnv    func(string) string
	NewClient func() psClient
	// Exec runs the lifecycle status command that tells a stopped runtime
	// from an unreachable one.
	Exec    companion.Exec
	Refresh func(context.Context, string, bool) (resourceowner.CapacitySyncRefresh, error)
	// Ledger is the host capacity ledger the companion keeps the claim in. nil
	// is the host's.
	Ledger          companion.Ledger
	Claims          ClaimLedger
	Interval        time.Duration
	ReservationFile string
	Now             func() time.Time
	AdmitModel      func(context.Context, int64, int64, int64) (string, int64, bool, error)
	AdmitResource   func(context.Context, broker.AdmitOptions) (broker.AdmissionResult, error)
	// SizeModel sizes a model's reservation from the ledger's evidence. nil
	// reads the host ledger.
	SizeModel func(ctx context.Context, model string, estimate int64) (broker.SizedRung, string, error)
}

// Default returns Handlers wired to the real runtime and shell.
func Default() *Handlers {
	return &Handlers{
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		GetEnv:    os.Getenv,
		NewClient: func() psClient { return ensure.NewClient() },
		Exec:      companion.DefaultExec,
		Refresh:   resourceowner.RefreshOllamaCapacitySync,
		Ledger:    &companion.HostLedger{},
		Claims:    HostClaims{},
	}
}

// Command returns the `capacity-sync` command for registration.
func Command(h *Handlers) cliapp.Command {
	if h == nil {
		h = Default()
	}
	return cliapp.Command{
		Name:        "capacity-sync",
		Description: "Poll /api/ps for loaded model memory or refresh the managed reporter after a CLI update",
		Usage:       "resource-ollama capacity-sync --parent-pid PID [--interval 15s] [--once] | resource-ollama capacity-sync refresh [--check]",
		Run:         h.Run,
	}
}

// Run delegates refresh to the lifecycle owner. Only a polling invocation
// may reach the ledger. Reject misplaced refresh arguments because the
// shared flag parser stops at its first positional argument.
func (h *Handlers) Run(args []string) error {
	if slices.Contains(args, "refresh") {
		check := len(args) == 2 && args[1] == "--check"
		if args[0] != "refresh" || (!check && len(args) != 1) {
			return fmt.Errorf("usage: resource-ollama capacity-sync refresh [--check]")
		}
		if h.Refresh == nil || h.Stdout == nil {
			return fmt.Errorf("capacity-sync refresh requires the managed owner and output")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		// Use the local client's canonical loopback address. The shell may
		// spell it localhost while the owner declares a literal IP.
		client, err := ensure.NewLoopbackClient()
		if err != nil {
			return err
		}
		result, err := h.Refresh(ctx, client.BaseURL+"/api/ps", check)
		if err != nil {
			return err
		}
		return json.NewEncoder(h.Stdout).Encode(result)
	}
	return companion.Run(companion.CommandOptions{Config: h.config(), Stderr: h.Stderr}, args)
}

// LockSync serializes the shared companion's complete observe/reconcile pass
// with reservation confirmation and release.
func (h *Handlers) LockSync(ctx context.Context) (func(), error) {
	return h.reservationStore().LockSync(ctx)
}

func (h *Handlers) admitModelReservation(ctx context.Context, claimBytes, admissionBytes, observedResidentBytes int64) (string, int64, bool, error) {
	if h.AdmitModel != nil {
		return h.AdmitModel(ctx, claimBytes, admissionBytes, observedResidentBytes)
	}
	return h.admit(ctx, claimBytes, admissionBytes, observedResidentBytes, false, nil)
}

// ReconcileResident is called under LockSync. /api/ps omits CUDA runtime
// allocations. Ask the broker for the actual attributed total instead of
// guessing at the overhead, or treating future model bytes as resident.
func (h *Handlers) ReconcileResident(ctx context.Context, observed companion.Footprint) error {
	observedBytes := observed.ObservedBytes
	if observedBytes <= 0 {
		return fmt.Errorf("resident correction requires a positive Ollama footprint")
	}
	_, _, _, err := h.admit(ctx, observedBytes, 0, observedBytes, !observed.AdmissionRequired, observed.RungDeparted)
	return err
}

func (h *Handlers) admit(ctx context.Context, claimBytes, admissionBytes, observedResidentBytes int64, allowIdleShrink bool, departed func(string) bool) (string, int64, bool, error) {
	opts := broker.AdmitOptions{
		ResourceName: resourceName, NoReclaim: true,
		PreferredBytesOverride: claimBytes, AdmissionBytesOverride: admissionBytes,
		ObservedResidentBytes: observedResidentBytes, AllowIdleResidentShrink: allowIdleShrink, ResidentRungDeparted: departed, Log: h.Stderr,
	}
	admit := h.AdmitResource
	if admit == nil {
		root, err := buildinfo.ResolveSourceRoot()
		if err != nil {
			return "", 0, false, fmt.Errorf("resolve Ollama capacity manifest root: %w", err)
		}
		opts.Root = root
		admit = broker.AdmitResource
	}
	result, err := admit(ctx, opts)
	if err != nil {
		return "", 0, false, err
	}
	if result.Skipped || result.ClaimID == "" || !result.Verdict.Granted() || result.ClaimBytes < claimBytes {
		return "", 0, false, fmt.Errorf("Ollama model reservation admission did not establish %d bytes without reclaim", claimBytes)
	}
	return result.ClaimID, result.ClaimBytes, result.ClaimCreated, nil
}

// sizeModelReservation is the amount a model reservation holds: the ledger's
// sized amount for the model's rung. The model tag names the rung, as the
// footprint rows already do, and the declared figure is that rung's amount in
// resource.json, or the model policy's estimate for a model the ladder does not
// declare. A settled footprint sets it; with none, or when the ledger cannot
// be read, it is the declared figure.
func (h *Handlers) sizeModelReservation(ctx context.Context, model string, estimate int64) int64 {
	size := h.SizeModel
	if size == nil {
		size = func(ctx context.Context, model string, estimate int64) (broker.SizedRung, string, error) {
			root, err := buildinfo.ResolveSourceRoot()
			if err != nil {
				return broker.SizedRung{}, "", err
			}
			home, _ := hostconfig.HomeDir()
			return broker.SizeOwnerRung(ctx, broker.SizeOwnerRungOptions{
				Root: root, Resource: resourceName, Rung: model, Estimate: estimate,
				OperatorChoices: operatorstate.CapacityChoicesLoader(root, home),
			})
		}
	}
	rung, unresolved, err := size(ctx, model, estimate)
	if err != nil || rung.AmountBytes <= 0 {
		fmt.Fprintf(h.stderr(), "ollama capacity: reserving %s at its estimate of %d bytes; the ledger could not size it: %v\n", model, estimate, err)
		return estimate
	}
	note := ""
	if unresolved != "" {
		note = " (" + unresolved + ")"
	}
	fmt.Fprintf(h.stderr(), "ollama capacity: reserving %s at %d bytes, %s; declared %d%s\n", model, rung.AmountBytes, rung.Basis, rung.DeclaredBytes, note)
	return rung.AmountBytes
}

func (h *Handlers) stderr() io.Writer {
	if h.Stderr != nil {
		return h.Stderr
	}
	return io.Discard
}

// config declares ollama's companion.
func (h *Handlers) config() companion.Config {
	interval := h.Interval
	if interval <= 0 {
		interval = companion.PollInterval(h.GetEnv, intervalEnv, defaultInterval)
	}
	cfg := companion.Config{
		Resource: resourceName,
		Observer: h,
		Ledger:   h.Ledger,
		Interval: interval,
		Log:      h.Stderr,
	}
	return cfg
}

// Observe reports the VRAM the currently loaded models hold.
//
// A poll failure is an error rather than a zero footprint: ollama unloading
// every model and ollama being unreachable look identical from a zero, and only
// one of them should release the reservation.
func (h *Handlers) Observe(ctx context.Context) (companion.Footprint, error) {
	running, err := h.client().ListRunning(ctx)
	if err != nil {
		return companion.Footprint{}, err
	}
	observed, err := residentModelBytes(running)
	if err != nil {
		return companion.Footprint{}, err
	}
	reservation, err := h.reservationStore().Read()
	if err != nil {
		return companion.Footprint{}, err
	}
	if reservation == nil {
		return companion.Footprint{Bytes: observed, ObservedBytes: observed, RungDeparted: func(label string) bool {
			for _, model := range running {
				if strings.TrimSpace(model.Name) == "" || sameModel(model.Name, label) {
					return false
				}
			}
			return len(running) > 0
		}}, nil
	}
	need, err := reservationCapacityNeed(*reservation, running)
	if err != nil {
		return companion.Footprint{}, err
	}
	total := max(need, reservation.CapacityBytes)
	return companion.Footprint{
		Bytes: total, Activity: companion.ActivityActive, AdmissionRequired: true,
		ClaimPreferredBytes: total, ClaimFloorBytes: total, ObservedBytes: observed,
	}, nil
}

func sameModel(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a == b || a == b+":latest" || b == a+":latest"
}

func (h *Handlers) client() psClient {
	if h.NewClient != nil {
		return h.NewClient()
	}
	return ensure.NewClient()
}

func (h *Handlers) reservationStore() ReservationStore {
	path := strings.TrimSpace(h.ReservationFile)
	if path == "" {
		home, err := hostconfig.HomeDir()
		if err == nil {
			if dataRoot, pathErr := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyData); pathErr == nil {
				path = filepath.Join(dataRoot, "resources", resourceName, "model-capacity-reservation.json")
			}
		}
	}
	return ReservationStore{Path: path, Now: h.Now}
}
