package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"os"
	"time"

	"image-tools/internal/catalogstate"
	"image-tools/internal/diskpolicy"
	"image-tools/internal/fetch"
	internaljobs "image-tools/internal/jobs"
	internalmeasures "image-tools/internal/measures"
	internalmodels "image-tools/internal/models"
	"image-tools/internal/modelstorage"
	"image-tools/internal/safety"

	"github.com/vrooli/api-core/database"

	modelsH "image-tools/handlers/models"
)

type modelStorageDeps struct {
	root      string
	installer *internalmodels.Installer
	registry  *internalmodels.Registry
	overlay   *internalmodels.Store
	usage     *internalmeasures.Recorder
	jobs      *internaljobs.Manager
	useGate   *internalmodels.ModelUseGate
	rights    internalmodels.RightsEvaluator
	db        *database.RoutedDB
	// installMBPerSecond is the operator's measured install throughput.
	installMBPerSecond int
	// floors reads the host disk floor from the shared ledger.
	floors diskpolicy.FloorReader
}

// newModelStorage wires the model-storage owner to the facts it reads: install
// receipts, durable successful use, active jobs, the shared use lease, the
// enabled overlay, rights and the install disk plan.
func newModelStorage(d modelStorageDeps) (*modelstorage.Service, error) {
	cfg, err := modelstorage.ConfigFromEnv(os.Getenv)
	if err != nil {
		return nil, err
	}
	if d.installMBPerSecond > 0 {
		cfg.Policy.ThroughputBytesPerSecond = int64(d.installMBPerSecond) << 20
	}
	return modelstorage.New(modelstorage.Deps{
		Root:      d.root,
		Floors:    d.floors,
		Installer: d.installer,
		Seed:      d.registry.ByID,
		Custom:    d.installer.Custom.List,
		RuntimeReady: func(ctx context.Context, id string) (bool, string) {
			return d.installer.RuntimeReadiness(ctx, id)
		},
		BackendReady: func(ctx context.Context, m internalmodels.Model) error {
			if d.installer.BackendReadiness == nil {
				return nil
			}
			return d.installer.BackendReadiness(ctx, m)
		},
		InstallRecords: d.installer.State.List,
		LastSuccessfulUse: func(ctx context.Context) (map[string]time.Time, error) {
			usage, err := d.usage.StorageUsage(ctx)
			if err != nil {
				return nil, err
			}
			out := make(map[string]time.Time, len(usage))
			for _, u := range usage {
				if at, err := time.Parse(time.RFC3339Nano, u.LastSuccessfulAt); err == nil {
					out[u.ModelID] = at
				}
			}
			return out, nil
		},
		ActiveModelIDs: func(ctx context.Context) (map[string]bool, error) {
			active, err := d.jobs.ListActive(ctx)
			if err != nil {
				return nil, err
			}
			out := map[string]bool{}
			for _, job := range active {
				var ref struct {
					ModelID  string   `json:"model_id"`
					ModelIDs []string `json:"model_ids"`
				}
				if json.Unmarshal(job.Payload, &ref) != nil {
					continue
				}
				if ref.ModelID != "" {
					out[ref.ModelID] = true
				}
				for _, id := range ref.ModelIDs {
					out[id] = true
				}
			}
			return out, nil
		},
		InUse: func(id string) bool {
			release, err := d.useGate.AcquireExclusive(id)
			if err != nil {
				return errors.Is(err, internalmodels.ErrModelInUse)
			}
			release()
			return false
		},
		Enabled: func(ctx context.Context, m internalmodels.Model) (bool, error) {
			overlay, err := d.overlay.LoadOverlay(ctx)
			if err != nil {
				return false, err
			}
			return internalmodels.EffectiveEnabled(m, overlay), nil
		},
		Rights:    d.rights,
		DiskAvail: fetch.DefaultDiskAvail,
		Store:     modelstorage.NewStore(d.db),
		AcquireNeedBytes: func(ctx context.Context, m internalmodels.Model) (int64, error) {
			expansion := m.BuildExpansion()
			request, err := fetch.PlanInstallDiskJob(ctx, "image-tools:model-install", "auto-acquire-plan-"+m.ID, d.root, m.SizeMBApprox, m.Source, expansion)
			if err != nil {
				return 0, err
			}
			total := int64(0)
			for _, path := range request.Paths {
				total += path.PeakBytes
			}
			return total, nil
		},
		Logger: log.Default(),
	}, cfg)
}

// hostModelRuntimeReadiness reads lifecycle evidence from the host catalog.
// The model weights, their smoke verdicts and runtime readiness are shared
// host artifacts; a routed test database must isolate user/job rows without
// making installed host models appear absent during a test-mode request.
func hostModelRuntimeReadiness(installer *internalmodels.Installer) func(context.Context, string) (bool, string) {
	return func(_ context.Context, id string) (bool, string) {
		return installer.RuntimeReadiness(context.Background(), id)
	}
}

// explainConsent hands the same rule to the explain surface, in the shape the
// models handler reports it.
func explainConsent(gate *safety.Gate) modelsH.ConsentRule {
	return func(op, weight, tier string) (bool, string, string) {
		need := gate.Policy().Requirement(safety.Weight(weight), op, tier)
		return need.Required, need.Basis, need.Reason
	}
}

// reconcileOverrides applies the override supersession rule at boot and logs
// every change it makes, so an override that stops applying is never silent.
func reconcileOverrides(ctx context.Context, kind string, store *catalogstate.Overlay, seed catalogstate.SeedState) {
	changes, err := store.Reconcile(ctx, seed, time.Now())
	if err != nil {
		log.Fatalf("%s override reconcile failed: %v", kind, err)
	}
	for _, c := range changes {
		slog.Info("catalog override reconciled", "kind", kind, "id", c.ID, "action", c.Action, "detail", c.Detail)
	}
}
