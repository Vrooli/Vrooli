// Package studio aggregates the transformation plane's durable state into one
// operator report.
//
// It is a read-only projection: it does not run a job, change a policy, or
// promote a variant. It exists so an operator can see jobs, experiments,
// variants, serving plans, and the repairs they imply without visiting five
// separate command groups.
package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/adaptercatalog"
	"github.com/vrooli/vrooli/packages/modelvariant/experiment"
	"github.com/vrooli/vrooli/packages/modelvariant/serving"
	"github.com/vrooli/vrooli/packages/modelvariant/variantcatalog"
	"github.com/vrooli/vrooli/packages/modelvariant/worker"
)

// Schema is the studio report schema.
const Schema = "model-variant-studio-report/v1"

// Report is the complete read-only view.
type Report struct {
	Schema        string              `json:"schema"`
	Root          string              `json:"root"`
	GeneratedAt   time.Time           `json:"generated_at"`
	Jobs          JobSection          `json:"jobs"`
	Experiments   ExperimentSection   `json:"experiments"`
	Variants      VariantSection      `json:"variants"`
	Adapters      AdapterSection      `json:"adapters"`
	ImageAdapters ImageAdapterSection `json:"image_adapters"`
	Serving       ServingSection      `json:"serving"`
	Workers       WorkerSection       `json:"workers"`
	Runtimes      RuntimeSection      `json:"runtimes"`
	Lineage       Lineage             `json:"lineage"`
	Attention     []string            `json:"attention"`
}

// JobSection summarizes the ledger.
type JobSection struct {
	Total       int              `json:"total"`
	Invalid     int              `json:"invalid"`
	InvalidJobs []InvalidJobItem `json:"invalid_jobs"`
	ByState     map[string]int   `json:"by_state"`
	Items       []JobItem        `json:"items"`
}

// InvalidJobItem identifies a ledger file whose contents did not pass strict
// job validation. Its filename is diagnostic only; no decoded fields are used.
type InvalidJobItem struct {
	File  string `json:"file"`
	Error string `json:"error"`
}

// JobItem is one job with its evaluation and promotion state.
type JobItem struct {
	JobID        string         `json:"job_id"`
	State        string         `json:"state"`
	Recipe       string         `json:"recipe"`
	Role         string         `json:"role"`
	ExperimentID string         `json:"experiment_id,omitempty"`
	ArmID        string         `json:"arm_id,omitempty"`
	UpdatedAt    time.Time      `json:"updated_at"`
	Gate         string         `json:"gate,omitempty"`
	Primary      *MetricSummary `json:"primary,omitempty"`
	Variant      string         `json:"variant,omitempty"`
	Measurement  *Measurement   `json:"measurement,omitempty"`
	Error        string         `json:"error,omitempty"`
}

// Measurement is the durable resource evidence a training or abliteration
// receipt actually recorded. It is not an estimate.
type Measurement struct {
	Kind                   string            `json:"kind"`
	Source                 string            `json:"source"`
	ElapsedSeconds         float64           `json:"elapsed_seconds"`
	PeakVRAMAllocatedBytes int64             `json:"peak_vram_allocated_bytes"`
	PeakVRAMReservedBytes  int64             `json:"peak_vram_reserved_bytes"`
	Device                 string            `json:"device,omitempty"`
	Rows                   int               `json:"rows,omitempty"`
	Tokens                 int               `json:"tokens,omitempty"`
	TokensPerSecond        float64           `json:"tokens_per_second,omitempty"`
	ParametersTotal        int64             `json:"parameters_total,omitempty"`
	ParametersTrainable    int64             `json:"parameters_trainable,omitempty"`
	Strength               float64           `json:"strength,omitempty"`
	ModifiedModules        int               `json:"modified_modules,omitempty"`
	Environment            map[string]string `json:"environment,omitempty"`
}

// MetricSummary is one primary metric comparison.
type MetricSummary struct {
	Name      string  `json:"name"`
	Base      float64 `json:"base"`
	Candidate float64 `json:"candidate"`
	Delta     float64 `json:"delta"`
}

// ExperimentSection summarizes experiment manifests.
type ExperimentSection struct {
	Items []ExperimentItem `json:"items"`
}

// ExperimentItem is one experiment and its last comparison.
type ExperimentItem struct {
	ID          string    `json:"id"`
	Description string    `json:"description,omitempty"`
	Arms        int       `json:"arms"`
	Role        string    `json:"role"`
	BaseDigest  string    `json:"base_digest"`
	Primary     string    `json:"primary"`
	Winner      string    `json:"winner,omitempty"`
	Ranking     []string  `json:"ranking,omitempty"`
	Digest      string    `json:"digest,omitempty"`
	CasesWon    int       `json:"cases_won"`
	CasesLost   int       `json:"cases_lost"`
	CasesTied   int       `json:"cases_tied"`
	DeltaCI95   []float64 `json:"delta_ci95"`
	UpdatedAt   time.Time `json:"updated_at"`
	Error       string    `json:"error,omitempty"`
}

// VariantSection summarizes the promotion catalog.
type VariantSection struct {
	Current  map[string]string `json:"current"`
	Variants []VariantItem     `json:"variants"`
}

// VariantItem is one promoted variant.
type VariantItem struct {
	ID         string    `json:"id"`
	Role       string    `json:"role"`
	JobID      string    `json:"job_id"`
	Recipe     string    `json:"recipe"`
	State      string    `json:"state"`
	PromotedAt time.Time `json:"promoted_at"`
}

// AdapterSection summarizes the promoted text-adapter catalog.
type AdapterSection struct {
	Items []AdapterItem `json:"items"`
}

// AdapterItem is one adapter and the targets that can consume it.
type AdapterItem struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Format      string    `json:"format"`
	BaseModelID string    `json:"base_model_id"`
	BaseDigest  string    `json:"base_digest"`
	Rank        int       `json:"rank"`
	Alpha       int       `json:"alpha"`
	Ready       bool      `json:"ready"`
	Pending     string    `json:"pending,omitempty"`
	Targets     []string  `json:"targets,omitempty"`
	JobID       string    `json:"job_id"`
	VariantID   string    `json:"variant_id"`
	CreatedAt   time.Time `json:"created_at"`
}

// WorkerSection summarizes registered hosts and job assignments.
type WorkerSection struct {
	Items       []WorkerItem     `json:"items"`
	Assignments []AssignmentItem `json:"assignments"`
}

// WorkerItem is one registered execution host.
type WorkerItem struct {
	ID         string    `json:"id"`
	State      string    `json:"state"`
	Hostname   string    `json:"hostname,omitempty"`
	Platform   string    `json:"platform"`
	Labels     []string  `json:"labels,omitempty"`
	GPUCount   int       `json:"gpu_count,omitempty"`
	Slots      int       `json:"slots"`
	Runtime    string    `json:"runtime,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	LastSeenAt time.Time `json:"last_heartbeat"`
}

// AssignmentItem is one job placement.
type AssignmentItem struct {
	JobID      string     `json:"job_id"`
	WorkerID   string     `json:"worker_id"`
	State      string     `json:"state"`
	Role       string     `json:"role"`
	PlanSHA256 string     `json:"plan_sha256"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	ClaimedAt  *time.Time `json:"claimed_at,omitempty"`
}

// RuntimeSection summarizes the managed worker-runtime catalog.
type RuntimeSection struct {
	Items []RuntimeItem `json:"items"`
}

// RuntimeItem is one digest-pinned Python/engine environment.
type RuntimeItem struct {
	SHA256       string    `json:"sha256"`
	Python       string    `json:"python"`
	Platform     string    `json:"platform"`
	Packages     []string  `json:"packages,omitempty"`
	Engines      []string  `json:"engines,omitempty"`
	ArchiveBytes int64     `json:"archive_bytes,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	Path         string    `json:"path"`
}

// ImageAdapterSection summarizes Model Forge image-adapter handoffs waiting for
// the image-tools owner to import and prove them.
type ImageAdapterSection struct {
	Items []ImageAdapterItem `json:"items"`
}

// ImageAdapterItem is one image-tools handoff and its owner import state.
type ImageAdapterItem struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Architecture  string   `json:"architecture"`
	VariantID     string   `json:"variant_id"`
	JobID         string   `json:"job_id"`
	Ready         bool     `json:"ready"`
	Enabled       bool     `json:"enabled"`
	Pending       string   `json:"pending,omitempty"`
	HandoffPath   string   `json:"handoff_path"`
	ImportCommand []string `json:"import_command,omitempty"`
	Imported      bool     `json:"imported"`
	ReceiptPath   string   `json:"receipt_path,omitempty"`
	// ProofPresent records a machine execution proof next to the handoff. It
	// is not readiness: the operator still attests and flips the seed.
	ProofPresent     bool      `json:"proof_present"`
	ProofPath        string    `json:"proof_path,omitempty"`
	ProofOperator    string    `json:"proof_operator,omitempty"`
	ProofGeneratedAt string    `json:"proof_generated_at,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// ServingSection summarizes serving plans on disk.
type ServingSection struct {
	Items []ServingItem `json:"items"`
}

// ServingItem is one owner-specific serving plan and its receipts.
type ServingItem struct {
	Path         string    `json:"path"`
	Target       string    `json:"target"`
	Role         string    `json:"role"`
	Model        string    `json:"model,omitempty"`
	Provider     string    `json:"provider,omitempty"`
	ResourceRole string    `json:"resource_role,omitempty"`
	VariantID    string    `json:"variant_id"`
	CreatedAt    time.Time `json:"created_at"`
	Applied      bool      `json:"applied"`
	RolledBack   bool      `json:"rolled_back"`
}

// Build reads the data root and returns the report. A missing ledger, catalog,
// or serving directory is an empty section, not an error.
func Build(ctx context.Context, root string, now time.Time) (Report, error) {
	root = filepath.Clean(strings.TrimSpace(root))
	if !filepath.IsAbs(root) {
		return Report{}, fmt.Errorf("studio root must be absolute")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	report := Report{
		Schema: Schema, Root: root, GeneratedAt: now.UTC(),
		Jobs:          JobSection{ByState: map[string]int{}, InvalidJobs: []InvalidJobItem{}},
		Experiments:   ExperimentSection{Items: []ExperimentItem{}},
		Variants:      VariantSection{Current: map[string]string{}, Variants: []VariantItem{}},
		Adapters:      AdapterSection{Items: []AdapterItem{}},
		ImageAdapters: ImageAdapterSection{Items: []ImageAdapterItem{}},
		Serving:       ServingSection{Items: []ServingItem{}},
		Workers:       WorkerSection{Items: []WorkerItem{}, Assignments: []AssignmentItem{}},
		Runtimes:      RuntimeSection{Items: []RuntimeItem{}},
		Lineage:       Lineage{Nodes: []LineageNode{}, Edges: []LineageEdge{}},
		Attention:     []string{},
	}
	journal, err := modelvariant.NewFileStore(filepath.Join(root, "ledger"))
	if err != nil {
		return Report{}, err
	}
	journal.Now = func() time.Time { return now.UTC() }
	jobs, jobIssues, err := journal.ListForInspection(ctx)
	if err != nil {
		return Report{}, err
	}
	report.Jobs.Invalid = len(jobIssues)
	for _, issue := range jobIssues {
		report.Jobs.InvalidJobs = append(report.Jobs.InvalidJobs, InvalidJobItem{File: issue.File, Error: issue.Error})
		report.Attention = append(report.Attention, fmt.Sprintf("ledger job %s is invalid and excluded from report state: %s", issue.File, issue.Error))
	}
	catalog, err := variantcatalog.NewStore(filepath.Join(root, "catalog", "variants.json"))
	if err != nil {
		return Report{}, err
	}
	catalog.Now = func() time.Time { return now.UTC() }
	index, err := catalog.Load()
	if err != nil {
		return Report{}, err
	}
	variantByJob := map[string]string{}
	for id, variant := range index.Variants {
		variantByJob[variant.JobID] = id
	}
	jobByID := map[string]modelvariant.JobRecord{}
	for _, record := range jobs {
		jobByID[record.JobID] = record
		report.Jobs.Total++
		report.Jobs.ByState[string(record.State)]++
		item := JobItem{
			JobID: record.JobID, State: string(record.State), Recipe: record.Plan.Recipe.ID,
			Role: record.Plan.Role, ExperimentID: record.Plan.ExperimentID, ArmID: record.Plan.ArmID,
			UpdatedAt: record.UpdatedAt, Variant: variantByJob[record.JobID],
		}
		if record.Result != nil && record.Result.Evaluation != nil {
			evaluation := *record.Result.Evaluation
			decision, gateErr := modelvariant.Gate(evaluation, record.Plan, modelvariant.GatePolicyFor(record.Plan))
			if gateErr != nil {
				item.Gate = "error"
				item.Error = gateErr.Error()
			} else if decision.Pass {
				item.Gate = "pass"
			} else {
				item.Gate = "fail"
			}
			metric := record.Plan.Evaluation.PrimaryMetric
			baseValue, baseOK := evaluation.BaseMetrics[metric]
			candidateValue, candidateOK := evaluation.CandidateMetrics[metric]
			if baseOK && candidateOK {
				item.Primary = &MetricSummary{Name: metric, Base: baseValue, Candidate: candidateValue, Delta: candidateValue - baseValue}
			}
		}
		measurement, measurementErr := readMeasurement(root, record.JobID)
		if measurementErr != nil {
			report.Attention = append(report.Attention, fmt.Sprintf("job %s measurement receipt is unreadable: %v", record.JobID, measurementErr))
		} else if measurement != nil {
			item.Measurement = measurement
		}
		report.Jobs.Items = append(report.Jobs.Items, item)
		switch record.State {
		case modelvariant.StatePlanned, modelvariant.StateAdmitted, modelvariant.StateRunning,
			modelvariant.StateInterrupted, modelvariant.StateFailed:
			report.Attention = append(report.Attention, fmt.Sprintf("job %s is %s", record.JobID, record.State))
		case modelvariant.StateEvaluated:
			if item.Gate == "pass" {
				report.Attention = append(report.Attention, fmt.Sprintf("job %s passed its gate but is not qualified", record.JobID))
			}
		case modelvariant.StateQualified:
			if item.Variant == "" {
				report.Attention = append(report.Attention, fmt.Sprintf("job %s is qualified but not promoted", record.JobID))
			}
		}
	}
	sort.Slice(report.Jobs.Items, func(i, j int) bool { return report.Jobs.Items[i].UpdatedAt.After(report.Jobs.Items[j].UpdatedAt) })

	for _, variant := range index.Variants {
		report.Variants.Variants = append(report.Variants.Variants, VariantItem{
			ID: variant.ID, Role: variant.Role, JobID: variant.JobID, Recipe: variant.Recipe,
			State: variant.State, PromotedAt: variant.PromotedAt,
		})
	}
	sort.Slice(report.Variants.Variants, func(i, j int) bool {
		return report.Variants.Variants[i].PromotedAt.After(report.Variants.Variants[j].PromotedAt)
	})
	for role, id := range index.Roles {
		report.Variants.Current[role] = id
	}

	expStore, err := experiment.NewStore(root)
	if err != nil {
		return Report{}, err
	}
	expStore.Now = func() time.Time { return now.UTC() }
	manifests, err := expStore.List(ctx)
	if err != nil {
		return Report{}, err
	}
	for _, manifest := range manifests {
		item := ExperimentItem{
			ID: manifest.ID, Description: manifest.Description, Arms: len(manifest.Arms),
			Role: manifest.Role, BaseDigest: manifest.BaseDigest, Primary: manifest.Evaluation.PrimaryMetric, UpdatedAt: manifest.UpdatedAt,
		}
		comparison, compareErr := expStore.Compare(ctx, manifest.ID, journal, now)
		if compareErr != nil {
			item.Error = compareErr.Error()
			report.Attention = append(report.Attention, fmt.Sprintf("experiment %s: %v", manifest.ID, compareErr))
		} else {
			item.Winner = comparison.Winner
			item.Ranking = comparison.Ranking
			item.Digest = comparison.Digest
			for _, arm := range comparison.Arms {
				if arm.JobID != comparison.Winner || arm.Statistics == nil {
					continue
				}
				item.CasesWon = arm.Statistics.Wins
				item.CasesLost = arm.Statistics.Losses
				item.CasesTied = arm.Statistics.Ties
				item.DeltaCI95 = append([]float64(nil), arm.Statistics.DeltaCI95...)
				if len(item.DeltaCI95) == 2 && item.DeltaCI95[0] <= 0 && item.DeltaCI95[1] >= 0 {
					report.Attention = append(report.Attention, fmt.Sprintf("experiment %s winner per-case evidence includes zero; the aggregate may be too small to separate", manifest.ID))
				}
			}
			if comparison.Winner == "" {
				report.Attention = append(report.Attention, fmt.Sprintf("experiment %s has no eligible winner", manifest.ID))
			}
		}
		report.Experiments.Items = append(report.Experiments.Items, item)
	}
	sort.Slice(report.Experiments.Items, func(i, j int) bool {
		return report.Experiments.Items[i].UpdatedAt.After(report.Experiments.Items[j].UpdatedAt)
	})

	adapterStore, err := adaptercatalog.NewStore(root)
	if err != nil {
		return Report{}, err
	}
	adapterStore.Now = func() time.Time { return now.UTC() }
	adapters, err := adapterStore.List(ctx)
	if err != nil {
		return Report{}, err
	}
	for _, adapter := range adapters {
		targets := make([]string, 0, len(adapter.Serving))
		for _, support := range adapter.Serving {
			if support.Mode == adaptercatalog.ModeHotLoad || support.Mode == adaptercatalog.ModeDerivedModel {
				targets = append(targets, string(support.Target)+":"+string(support.Mode))
			}
		}
		report.Adapters.Items = append(report.Adapters.Items, AdapterItem{
			ID: adapter.ID, Kind: string(adapter.Kind), Format: adapter.Format,
			BaseModelID: adapter.BaseModelID, BaseDigest: adapter.BaseDigest,
			Rank: adapter.Rank, Alpha: adapter.Alpha, Ready: adapter.Ready, Pending: adapter.Pending,
			Targets: targets, JobID: adapter.JobID, VariantID: adapter.VariantID, CreatedAt: adapter.CreatedAt,
		})
		if !adapter.Ready {
			report.Attention = append(report.Attention, fmt.Sprintf("adapter %s is not ready: %s", adapter.ID, adapter.Pending))
		}
		if len(targets) == 0 {
			report.Attention = append(report.Attention, fmt.Sprintf("adapter %s has no hot-load or derived-model serving target", adapter.ID))
		}
	}
	sort.Slice(report.Adapters.Items, func(i, j int) bool {
		return report.Adapters.Items[i].CreatedAt.After(report.Adapters.Items[j].CreatedAt)
	})

	imageAdapterDir := filepath.Join(root, "catalog", "serving")
	// #nosec G122 -- walk root is the operator-owned data root; entries are filtered by exact filename.
	if err := filepath.WalkDir(imageAdapterDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() || entry.Name() != "image-adapter-handoff.json" {
			return nil
		}
		// #nosec G304 -- path comes from a walk rooted at the operator-owned data root.
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var handoff serving.ImageAdapterHandoff
		if err := json.Unmarshal(body, &handoff); err != nil {
			report.Attention = append(report.Attention, fmt.Sprintf("image adapter handoff %s is unreadable: %v", path, err))
			return nil
		}
		receiptPath := path + ".import-receipt.json"
		if !exists(receiptPath) {
			candidate := filepath.Join(filepath.Dir(path), "import-receipt.json")
			if exists(candidate) {
				receiptPath = candidate
			}
		}
		imported := exists(receiptPath)
		if !imported {
			receiptPath = ""
		}
		item := ImageAdapterItem{
			ID: handoff.Adapter.ID, Name: handoff.Adapter.Name, Architecture: handoff.Adapter.Architecture,
			VariantID: handoff.VariantID, JobID: handoff.JobID, Ready: handoff.Adapter.Ready,
			Enabled: handoff.Adapter.Enabled, Pending: handoff.Adapter.Pending,
			HandoffPath: path, ImportCommand: append([]string(nil), handoff.Import.Command...),
			Imported: imported, ReceiptPath: receiptPath, CreatedAt: handoff.CreatedAt,
		}
		proofPath := filepath.Join(filepath.Dir(path), "adapter-execution-proof.json")
		if exists(proofPath) {
			// #nosec G304 -- path is inside the operator-owned handoff directory.
			if body, err := os.ReadFile(proofPath); err == nil {
				var proof struct {
					Schema      string    `json:"schema"`
					Operator    string    `json:"operator"`
					GeneratedAt time.Time `json:"generated_at"`
				}
				if json.Unmarshal(body, &proof) == nil && proof.Schema == "image-tools.adapter-execution-proof/v1" {
					item.ProofPresent = true
					item.ProofPath = proofPath
					item.ProofOperator = proof.Operator
					if !proof.GeneratedAt.IsZero() {
						item.ProofGeneratedAt = proof.GeneratedAt.UTC().Format(time.RFC3339)
					}
				}
			}
		}
		report.ImageAdapters.Items = append(report.ImageAdapters.Items, item)
		if !imported {
			report.Attention = append(report.Attention, fmt.Sprintf("image adapter %s has not been imported by image-tools", handoff.Adapter.ID))
		}
		return nil
	}); err != nil && !os.IsNotExist(err) {
		return Report{}, err
	}
	sort.Slice(report.ImageAdapters.Items, func(i, j int) bool {
		return report.ImageAdapters.Items[i].CreatedAt.After(report.ImageAdapters.Items[j].CreatedAt)
	})

	servingDir := filepath.Join(root, "catalog", "serving")
	// #nosec G122 -- walk root is the operator-owned data root; entries are filtered by exact filename.
	if err := filepath.WalkDir(servingDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() || entry.Name() != "serving-plan.json" {
			return nil
		}
		// #nosec G304 -- path comes from a walk rooted at the operator-owned data root.
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var plan serving.Plan
		if err := json.Unmarshal(body, &plan); err != nil {
			report.Attention = append(report.Attention, fmt.Sprintf("serving plan %s is unreadable: %v", path, err))
			return nil
		}
		dir := filepath.Dir(path)
		item := ServingItem{
			Path: path, Target: plan.Target, Role: plan.Role, Model: plan.ModelID,
			Provider: plan.Provider, ResourceRole: plan.ResourceRole, VariantID: plan.VariantID,
			CreatedAt:  plan.CreatedAt,
			Applied:    exists(filepath.Join(dir, "apply-receipt.json")),
			RolledBack: exists(filepath.Join(dir, "rollback-receipt.json")),
		}
		if !item.Applied && !item.RolledBack {
			report.Attention = append(report.Attention, fmt.Sprintf("serving plan for role %s has not been applied", plan.Role))
		}
		report.Serving.Items = append(report.Serving.Items, item)
		return nil
	}); err != nil && !os.IsNotExist(err) {
		return Report{}, err
	}
	sort.Slice(report.Serving.Items, func(i, j int) bool { return report.Serving.Items[i].CreatedAt.After(report.Serving.Items[j].CreatedAt) })
	workers, workerErr := worker.List(root, now, false)
	if workerErr != nil {
		report.Attention = append(report.Attention, fmt.Sprintf("workers: %v", workerErr))
	}
	for _, item := range workers {
		report.Workers.Items = append(report.Workers.Items, WorkerItem{
			ID: item.ID, State: item.State, Hostname: item.Hostname, Platform: item.Platform,
			Labels: item.Labels, GPUCount: item.GPUCount, Slots: item.SlotsOrDefault(), Runtime: item.Runtime, ExpiresAt: item.ExpiresAt, LastSeenAt: item.LastHeartbeat,
		})
		if item.State == "expired" {
			report.Attention = append(report.Attention, fmt.Sprintf("worker %s lease expired", item.ID))
		}
		if item.State == "draining" {
			report.Attention = append(report.Attention, fmt.Sprintf("worker %s is draining", item.ID))
		}
	}
	assignments, assignmentErr := worker.ListAssignments(root, now)
	if assignmentErr != nil {
		report.Attention = append(report.Attention, fmt.Sprintf("assignments: %v", assignmentErr))
	}
	for _, item := range assignments {
		report.Workers.Assignments = append(report.Workers.Assignments, AssignmentItem{
			JobID: item.JobID, WorkerID: item.WorkerID, State: item.State, Role: item.Role,
			PlanSHA256: item.PlanSHA256, CreatedAt: item.CreatedAt, ExpiresAt: item.ExpiresAt, ClaimedAt: item.ClaimedAt,
		})
		if item.State == "expired" {
			report.Attention = append(report.Attention, fmt.Sprintf("job %s assignment to worker %s expired", item.JobID, item.WorkerID))
		}
	}
	runtimes, runtimeErr := worker.ListRuntimeBundles(root)
	if runtimeErr != nil {
		report.Attention = append(report.Attention, fmt.Sprintf("runtimes: %v", runtimeErr))
	}
	for _, bundle := range runtimes {
		item := RuntimeItem{
			SHA256: bundle.SHA256, Python: bundle.Python.Version, Platform: bundle.Platform,
			CreatedAt: bundle.CreatedAt, Path: filepath.Join(worker.RuntimeCatalogDir(root), bundle.SHA256+".json"),
		}
		if bundle.Archive != nil {
			item.ArchiveBytes = bundle.Archive.Bytes
		}
		for _, pkg := range bundle.Packages {
			item.Packages = append(item.Packages, pkg.Name+"="+pkg.Version)
		}
		for _, engine := range bundle.Engines {
			item.Engines = append(item.Engines, engine.Name+"="+engine.Version)
		}
		report.Runtimes.Items = append(report.Runtimes.Items, item)
	}
	report.Lineage = BuildLineage(jobs, index, adapters, report.Serving.Items)
	sort.Strings(report.Attention)
	return report, nil
}

// readMeasurement reads the trainer or abliteration receipt referenced by a
// job's run receipt. A missing receipt is not an error: older jobs predate the
// measured fields. A present but unreadable receipt is surfaced as attention.
func readMeasurement(root, jobID string) (*Measurement, error) {
	runPath := filepath.Join(root, "artifacts", jobID, "run-receipt.json")
	if !exists(runPath) {
		return nil, nil
	}
	// #nosec G304 -- runPath is derived from the operator-owned data root and a validated job id.
	raw, err := os.ReadFile(runPath)
	if err != nil {
		return nil, err
	}
	var run struct {
		Output *modelvariant.ArtifactPin `json:"output"`
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		return nil, err
	}
	if run.Output == nil {
		return nil, nil
	}
	receiptPath := ""
	for _, file := range run.Output.Files {
		base := filepath.Base(file.Path)
		if base == "training_receipt.json" || base == "abliteration_receipt.json" {
			receiptPath = file.Path
			break
		}
	}
	if receiptPath == "" {
		return nil, nil
	}
	raw, err = os.ReadFile(receiptPath)
	if err != nil {
		return nil, err
	}
	var receipt struct {
		ElapsedSeconds float64 `json:"elapsed_seconds"`
		Resources      struct {
			Device                 string `json:"device"`
			PeakVRAMAllocatedBytes int64  `json:"peak_vram_allocated_bytes"`
			PeakVRAMReservedBytes  int64  `json:"peak_vram_reserved_bytes"`
		} `json:"resources"`
		Throughput struct {
			TokensPerSecond float64 `json:"tokens_per_second"`
		} `json:"throughput"`
		Data struct {
			Rows   int `json:"rows"`
			Tokens int `json:"tokens"`
		} `json:"data"`
		ParametersTotal     int64             `json:"parameters_total"`
		ParametersTrainable int64             `json:"parameters_trainable"`
		Strength            float64           `json:"strength"`
		ModifiedModules     int               `json:"modified_modules"`
		Environment         map[string]string `json:"environment"`
	}
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return nil, err
	}
	kind := "peft-training"
	if strings.Contains(filepath.Base(receiptPath), "abliteration") {
		kind = "abliteration"
	}
	return &Measurement{
		Kind: kind, Source: receiptPath, ElapsedSeconds: receipt.ElapsedSeconds,
		PeakVRAMAllocatedBytes: receipt.Resources.PeakVRAMAllocatedBytes,
		PeakVRAMReservedBytes:  receipt.Resources.PeakVRAMReservedBytes,
		Device:                 receipt.Resources.Device,
		Rows:                   receipt.Data.Rows, Tokens: receipt.Data.Tokens,
		TokensPerSecond: receipt.Throughput.TokensPerSecond,
		ParametersTotal: receipt.ParametersTotal, ParametersTrainable: receipt.ParametersTrainable,
		Strength: receipt.Strength, ModifiedModules: receipt.ModifiedModules,
		Environment: receipt.Environment,
	}, nil
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// RenderText writes the human report.
func RenderText(w io.Writer, report Report) error {
	if _, err := fmt.Fprintf(w, "Model transformation studio\nroot: %s\ngenerated: %s\n\n", report.Root, report.GeneratedAt.Format(time.RFC3339)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "JOBS: %d\n", report.Jobs.Total); err != nil {
		return err
	}
	for _, state := range modelvariant.SortedStates() {
		if count := report.Jobs.ByState[string(state)]; count > 0 {
			if _, err := fmt.Fprintf(w, "  %-12s %d\n", state, count); err != nil {
				return err
			}
		}
	}
	if len(report.Jobs.Items) > 0 {
		if _, err := fmt.Fprintf(w, "\n%-28s %-12s %-16s %-8s %-8s %-20s %s\n", "JOB", "STATE", "RECIPE", "GATE", "VARIANT", "EXPERIMENT", "PRIMARY"); err != nil {
			return err
		}
		for _, item := range report.Jobs.Items {
			primary := ""
			if item.Primary != nil {
				primary = fmt.Sprintf("%s %.4g->%.4g", item.Primary.Name, item.Primary.Base, item.Primary.Candidate)
			}
			if _, err := fmt.Fprintf(w, "%-28s %-12s %-16s %-8s %-8s %-20s %s\n", item.JobID, item.State, item.Recipe, empty(item.Gate), empty(item.Variant), item.ExperimentID+"/"+item.ArmID, primary); err != nil {
				return err
			}
		}
	}
	if len(report.Jobs.Items) > 0 {
		measured := make([]JobItem, 0, len(report.Jobs.Items))
		for _, item := range report.Jobs.Items {
			if item.Measurement != nil {
				measured = append(measured, item)
			}
		}
		if len(measured) > 0 {
			if _, err := fmt.Fprintf(w, "\nMEASURED RESOURCES\n%-28s %-14s %-10s %-12s %-10s %s\n", "JOB", "KIND", "ELAPSED", "PEAK VRAM", "TOK/S", "DETAIL"); err != nil {
				return err
			}
			for _, item := range measured {
				measurement := item.Measurement
				detail := ""
				if measurement.Rows > 0 {
					detail = fmt.Sprintf("%d rows, %d tokens", measurement.Rows, measurement.Tokens)
				}
				if measurement.Strength > 0 {
					detail = fmt.Sprintf("strength %.2f, %d modules", measurement.Strength, measurement.ModifiedModules)
				}
				elapsed := fmt.Sprintf("%.1fs", measurement.ElapsedSeconds)
				throughput := "-"
				if measurement.TokensPerSecond > 0 {
					throughput = fmt.Sprintf("%.1f", measurement.TokensPerSecond)
				}
				if _, err := fmt.Fprintf(w, "%-28s %-14s %-10s %-12s %-10s %s\n", item.JobID, measurement.Kind, elapsed, formatGiB(measurement.PeakVRAMReservedBytes), throughput, detail); err != nil {
					return err
				}
			}
		}
	}
	if len(report.Experiments.Items) > 0 {
		if _, err := fmt.Fprintf(w, "\nEXPERIMENTS\n%-28s %-6s %-18s %-24s %-12s %-10s %-20s %s\n", "ID", "ARMS", "ROLE", "WINNER", "PRIMARY", "CASES W/L/T", "DELTA CI95", "DIGEST"); err != nil {
			return err
		}
		for _, item := range report.Experiments.Items {
			cases := fmt.Sprintf("%d/%d/%d", item.CasesWon, item.CasesLost, item.CasesTied)
			ci := ""
			if len(item.DeltaCI95) == 2 {
				ci = fmt.Sprintf("[%.4g, %.4g]", item.DeltaCI95[0], item.DeltaCI95[1])
			}
			if _, err := fmt.Fprintf(w, "%-28s %-6d %-18s %-24s %-12s %-10s %-20s %s\n", item.ID, item.Arms, item.Role, empty(item.Winner), item.Primary, cases, empty(ci), short(item.Digest)); err != nil {
				return err
			}
			if item.Error != "" {
				if _, err := fmt.Fprintf(w, "  error: %s\n", item.Error); err != nil {
					return err
				}
			}
		}
	}
	if len(report.Variants.Current) > 0 {
		if _, err := fmt.Fprintln(w, "\nCURRENT ROLES"); err != nil {
			return err
		}
		roles := make([]string, 0, len(report.Variants.Current))
		for role := range report.Variants.Current {
			roles = append(roles, role)
		}
		sort.Strings(roles)
		for _, role := range roles {
			if _, err := fmt.Fprintf(w, "  %-28s %s\n", role, report.Variants.Current[role]); err != nil {
				return err
			}
		}
	}
	if len(report.Adapters.Items) > 0 {
		if _, err := fmt.Fprintf(w, "\nADAPTERS\n%-28s %-7s %-10s %-6s %-22s %s\n", "ADAPTER", "KIND", "FORMAT", "READY", "BASE", "TARGETS"); err != nil {
			return err
		}
		for _, item := range report.Adapters.Items {
			if _, err := fmt.Fprintf(w, "%-28s %-7s %-10s %-6t %-22s %s\n", item.ID, item.Kind, item.Format, item.Ready, item.BaseModelID+"@"+short(item.BaseDigest), strings.Join(item.Targets, ", ")); err != nil {
				return err
			}
			if item.Pending != "" {
				if _, err := fmt.Fprintf(w, "  pending: %s\n", item.Pending); err != nil {
					return err
				}
			}
		}
	}
	if len(report.ImageAdapters.Items) > 0 {
		if _, err := fmt.Fprintf(w, "\nIMAGE ADAPTERS\n%-28s %-10s %-10s %-10s %-10s %s\n", "ADAPTER", "ARCH", "READY", "IMPORTED", "VARIANT", "HANDOFF"); err != nil {
			return err
		}
		for _, item := range report.ImageAdapters.Items {
			if _, err := fmt.Fprintf(w, "%-28s %-10s %-10t %-10t %-10s %s\n", item.ID, item.Architecture, item.Ready, item.Imported, item.VariantID, item.HandoffPath); err != nil {
				return err
			}
		}
	}
	if len(report.Serving.Items) > 0 {
		if _, err := fmt.Fprintf(w, "\nSERVING PLANS\n%-16s %-24s %-24s %-8s %s\n", "TARGET", "ROLE", "MODEL", "APPLIED", "PATH"); err != nil {
			return err
		}
		for _, item := range report.Serving.Items {
			model := item.Model
			if model == "" {
				model = item.Provider + "/" + item.ResourceRole
			}
			if _, err := fmt.Fprintf(w, "%-16s %-24s %-24s %-8t %s\n", item.Target, item.Role, model, item.Applied, item.Path); err != nil {
				return err
			}
		}
	}
	if len(report.Workers.Items) > 0 {
		if _, err := fmt.Fprintf(w, "\nWORKERS\n%-18s %-12s %-18s %-6s %-6s %-14s %s\n", "WORKER", "STATE", "PLATFORM", "GPUS", "SLOTS", "RUNTIME", "EXPIRES"); err != nil {
			return err
		}
		for _, item := range report.Workers.Items {
			runtimeDigest := short(item.Runtime)
			if runtimeDigest == "" {
				runtimeDigest = "—"
			}
			if _, err := fmt.Fprintf(w, "%-18s %-12s %-18s %-6d %-6d %-14s %s\n", item.ID, item.State, item.Platform, item.GPUCount, item.Slots, runtimeDigest, item.ExpiresAt.Format(time.RFC3339)); err != nil {
				return err
			}
		}
	}
	if len(report.Runtimes.Items) > 0 {
		if _, err := fmt.Fprintf(w, "\nRUNTIMES\n%-14s %-10s %-16s %-28s %s\n", "DIGEST", "PYTHON", "PLATFORM", "ENGINES", "CREATED"); err != nil {
			return err
		}
		for _, item := range report.Runtimes.Items {
			if _, err := fmt.Fprintf(w, "%-14s %-10s %-16s %-28s %s\n", short(item.SHA256), item.Python, item.Platform, strings.Join(item.Engines, ","), item.CreatedAt.Format(time.RFC3339)); err != nil {
				return err
			}
		}
	}
	if len(report.Workers.Assignments) > 0 {
		if _, err := fmt.Fprintf(w, "\nASSIGNMENTS\n%-28s %-18s %-10s %s\n", "JOB", "WORKER", "STATE", "EXPIRES"); err != nil {
			return err
		}
		for _, item := range report.Workers.Assignments {
			if _, err := fmt.Fprintf(w, "%-28s %-18s %-10s %s\n", item.JobID, item.WorkerID, item.State, item.ExpiresAt.Format(time.RFC3339)); err != nil {
				return err
			}
		}
	}
	if err := renderLineage(w, report.Lineage); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "\nATTENTION"); err != nil {
		return err
	}
	if len(report.Attention) == 0 {
		_, err := fmt.Fprintln(w, "  none")
		return err
	}
	for _, note := range report.Attention {
		if _, err := fmt.Fprintf(w, "  - %s\n", note); err != nil {
			return err
		}
	}
	return nil
}

// RenderHTML writes a self-contained operator dashboard.
func RenderHTML(w io.Writer, report Report) error {
	return htmlTemplate.Execute(w, report)
}

var htmlTemplate = template.Must(template.New("studio").Funcs(template.FuncMap{
	"empty": empty,
	"short": short,
	"gib":   formatGiB,
	"join":  strings.Join,
}).Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Model transformation studio</title>
<style>
:root { color-scheme: light dark; }
body { font: 15px/1.45 system-ui, -apple-system, Segoe UI, sans-serif; margin: 2rem auto; max-width: 72rem; padding: 0 1rem; background: Canvas; color: CanvasText; }
h1 { margin-bottom: .2rem; }
.meta { opacity: .7; margin-bottom: 1.5rem; }
h2 { margin-top: 2rem; border-bottom: 1px solid color-mix(in srgb, CanvasText 20%, transparent); padding-bottom: .3rem; }
table { border-collapse: collapse; width: 100%; margin: .5rem 0 1rem; }
th, td { text-align: left; padding: .35rem .5rem; border-bottom: 1px solid color-mix(in srgb, CanvasText 12%, transparent); vertical-align: top; }
th { font-size: .8rem; text-transform: uppercase; letter-spacing: .04em; opacity: .75; }
code { font-size: .85em; }
.state { font-weight: 600; }
.attention { padding-left: 1.2rem; }
.ok { color: #2e7d32; }
.warn { color: #a15c00; }
.badge { display: inline-block; border: 1px solid currentColor; border-radius: .4rem; padding: 0 .35rem; font-size: .75rem; opacity: .85; }
</style>
</head>
<body>
<h1>Model transformation studio</h1>
<div class="meta">root <code>{{.Root}}</code> · generated {{.GeneratedAt.Format "2006-01-02 15:04:05Z"}}</div>

<h2>Jobs <span class="badge">{{.Jobs.Total}}</span></h2>
<table>
<thead><tr><th>Job</th><th>State</th><th>Recipe</th><th>Gate</th><th>Variant</th><th>Experiment / arm</th><th>Primary</th></tr></thead>
<tbody>
{{range .Jobs.Items}}<tr>
<td><code>{{.JobID}}</code></td><td class="state">{{.State}}</td><td>{{.Recipe}}</td><td>{{empty .Gate}}</td><td>{{empty .Variant}}</td><td>{{empty .ExperimentID}} / {{empty .ArmID}}</td>
<td>{{if .Primary}}<code>{{.Primary.Name}}</code> {{printf "%.4g" .Primary.Base}} → {{printf "%.4g" .Primary.Candidate}}{{end}}</td>
</tr>{{else}}<tr><td colspan="7">No jobs.</td></tr>{{end}}
</tbody>
</table>

<h2>Measured resources</h2>
<table>
<thead><tr><th>Job</th><th>Kind</th><th>Elapsed</th><th>Peak VRAM</th><th>Tokens/s</th><th>Detail</th></tr></thead>
<tbody>
{{range .Jobs.Items}}{{if .Measurement}}<tr>
<td><code>{{.JobID}}</code></td><td>{{.Measurement.Kind}}</td><td>{{printf "%.1fs" .Measurement.ElapsedSeconds}}</td><td>{{gib .Measurement.PeakVRAMReservedBytes}}</td><td>{{if .Measurement.TokensPerSecond}}{{printf "%.1f" .Measurement.TokensPerSecond}}{{end}}</td>
<td>{{if .Measurement.Rows}}{{.Measurement.Rows}} rows, {{.Measurement.Tokens}} tokens{{else if .Measurement.Strength}}strength {{printf "%.2f" .Measurement.Strength}}, {{.Measurement.ModifiedModules}} modules{{end}}</td>
</tr>{{end}}{{end}}
</tbody>
</table>

<h2>Experiments <span class="badge">{{len .Experiments.Items}}</span></h2>
<table>
<thead><tr><th>Experiment</th><th>Arms</th><th>Role</th><th>Winner</th><th>Primary</th><th>Cases W/L/T</th><th>Delta CI95</th><th>Digest</th></tr></thead>
<tbody>
{{range .Experiments.Items}}<tr>
<td><code>{{.ID}}</code></td><td>{{.Arms}}</td><td><code>{{.Role}}</code></td><td>{{empty .Winner}}</td><td>{{.Primary}}</td><td>{{.CasesWon}}/{{.CasesLost}}/{{.CasesTied}}</td><td>{{if .DeltaCI95}}{{index .DeltaCI95 0}} – {{index .DeltaCI95 1}}{{end}}</td><td><code>{{short .Digest}}</code></td>
</tr>{{if .Error}}<tr><td colspan="8" class="warn">{{.Error}}</td></tr>{{end}}{{else}}<tr><td colspan="8">No experiments.</td></tr>{{end}}
</tbody>
</table>

<h2>Current roles <span class="badge">{{len .Variants.Current}}</span></h2>
<table>
<thead><tr><th>Role</th><th>Variant</th></tr></thead>
<tbody>
{{range $role, $id := .Variants.Current}}<tr><td><code>{{$role}}</code></td><td><code>{{$id}}</code></td></tr>{{else}}<tr><td colspan="2">No promoted roles.</td></tr>{{end}}
</tbody>
</table>

<h2>Adapters <span class="badge">{{len .Adapters.Items}}</span></h2>
<table>
<thead><tr><th>Adapter</th><th>Kind</th><th>Format</th><th>Base</th><th>Ready</th><th>Targets</th></tr></thead>
<tbody>
{{range .Adapters.Items}}<tr>
<td><code>{{.ID}}</code></td><td>{{.Kind}}</td><td>{{.Format}}</td><td>{{.BaseModelID}}@{{short .BaseDigest}}</td><td>{{.Ready}}</td><td>{{range .Targets}}<code>{{.}}</code> {{end}}</td>
</tr>{{if .Pending}}<tr><td colspan="6" class="warn">{{.Pending}}</td></tr>{{end}}{{else}}<tr><td colspan="6">No promoted adapters.</td></tr>{{end}}
</tbody>
</table>

<h2>Image adapters <span class="badge">{{len .ImageAdapters.Items}}</span></h2>
<table>
<thead><tr><th>Adapter</th><th>Architecture</th><th>Ready</th><th>Imported</th><th>Variant</th><th>Handoff</th></tr></thead>
<tbody>
{{range .ImageAdapters.Items}}<tr><td><code>{{.ID}}</code></td><td>{{.Architecture}}</td><td>{{.Ready}}</td><td>{{.Imported}}</td><td><code>{{.VariantID}}</code></td><td><code>{{.HandoffPath}}</code></td></tr>{{if .Pending}}<tr><td colspan="6" class="warn">{{.Pending}}</td></tr>{{end}}{{else}}<tr><td colspan="6">No image adapter handoffs.</td></tr>{{end}}
</tbody>
</table>

<h2>Serving plans <span class="badge">{{len .Serving.Items}}</span></h2>
<table>
<thead><tr><th>Target</th><th>Role</th><th>Model</th><th>Applied</th><th>Rolled back</th><th>Plan</th></tr></thead>
<tbody>
{{range .Serving.Items}}<tr>
<td>{{.Target}}</td><td><code>{{.Role}}</code></td><td>{{if .Model}}{{.Model}}{{else}}{{.Provider}}/{{.ResourceRole}}{{end}}</td>
<td>{{.Applied}}</td><td>{{.RolledBack}}</td><td><code>{{.Path}}</code></td>
</tr>{{else}}<tr><td colspan="6">No serving plans.</td></tr>{{end}}
</tbody>
</table>

<h2>Workers <span class="badge">{{len .Workers.Items}}</span></h2>
<table>
<thead><tr><th>Worker</th><th>State</th><th>Hostname</th><th>Platform</th><th>GPUs</th><th>Slots</th><th>Runtime</th><th>Expires</th></tr></thead>
<tbody>
{{range .Workers.Items}}<tr><td><code>{{.ID}}</code></td><td>{{.State}}</td><td>{{empty .Hostname}}</td><td>{{.Platform}}</td><td>{{.GPUCount}}</td><td>{{.Slots}}</td><td><code>{{short .Runtime}}</code></td><td>{{.ExpiresAt.Format "2006-01-02 15:04:05Z"}}</td></tr>{{else}}<tr><td colspan="8">No workers.</td></tr>{{end}}
</tbody>
</table>
<table>
<thead><tr><th>Job</th><th>Worker</th><th>State</th><th>Role</th><th>Expires</th></tr></thead>
<tbody>
{{range .Workers.Assignments}}<tr><td><code>{{.JobID}}</code></td><td><code>{{.WorkerID}}</code></td><td>{{.State}}</td><td><code>{{.Role}}</code></td><td>{{.ExpiresAt.Format "2006-01-02 15:04:05Z"}}</td></tr>{{else}}<tr><td colspan="5">No assignments.</td></tr>{{end}}
</tbody>
</table>

<h2>Runtimes <span class="badge">{{len .Runtimes.Items}}</span></h2>
<table>
<thead><tr><th>Digest</th><th>Python</th><th>Platform</th><th>Packages</th><th>Engines</th><th>Created</th></tr></thead>
<tbody>
{{range .Runtimes.Items}}<tr><td><code>{{short .SHA256}}</code></td><td>{{.Python}}</td><td>{{.Platform}}</td><td>{{join .Packages ", "}}</td><td>{{join .Engines ", "}}</td><td>{{.CreatedAt.Format "2006-01-02 15:04:05Z"}}</td></tr>{{else}}<tr><td colspan="6">No runtime bundles.</td></tr>{{end}}
</tbody>
</table>

<h2>Lineage <span class="badge">{{len .Lineage.Nodes}}</span></h2>
<table>
<thead><tr><th>Node</th><th>Kind</th><th>Label</th><th>State</th><th>Detail</th></tr></thead>
<tbody>
{{range .Lineage.Nodes}}<tr><td><code>{{.ID}}</code></td><td>{{.Kind}}</td><td>{{.Label}}</td><td>{{empty .State}}</td><td>{{empty .Detail}}</td></tr>{{else}}<tr><td colspan="5">No lineage yet.</td></tr>{{end}}
</tbody>
</table>
<table>
<thead><tr><th>From</th><th>Relationship</th><th>To</th></tr></thead>
<tbody>
{{range .Lineage.Edges}}<tr><td><code>{{.From}}</code></td><td>{{.Label}}</td><td><code>{{.To}}</code></td></tr>{{else}}<tr><td colspan="3">No edges.</td></tr>{{end}}
</tbody>
</table>

<h2>Attention</h2>
{{if .Attention}}<ul class="attention">{{range .Attention}}<li class="warn">{{.}}</li>{{end}}</ul>{{else}}<p class="ok">No pending repairs.</p>{{end}}
</body>
</html>
`))

func formatGiB(bytes int64) string {
	if bytes <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.2f GiB", float64(bytes)/(1<<30))
}

func empty(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
}

func short(value string) string {
	if len(value) <= 12 {
		return value
	}
	return value[:12]
}
