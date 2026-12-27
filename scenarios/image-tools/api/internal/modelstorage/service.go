package modelstorage

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/packages/scheduler"

	"image-tools/internal/diskpolicy"
	"image-tools/internal/fetch"
	"image-tools/internal/models"
)

// Errors callers map to actionable responses.
var (
	ErrModelKept = errors.New("unpin the model before removing it")

	// ErrAutoAcquireUnavailable: the model is not installed and cannot be
	// acquired automatically (switch off, caller opt-out, source not governed,
	// rights or enablement refusal). The wrapped message names the reason and
	// the explicit recovery command.
	ErrAutoAcquireUnavailable = errors.New("model weights cannot be acquired automatically")
	// The shared disk floor and installed weights survive a failed acquisition.
	ErrAcquireInsufficientDisk = errors.New("not enough disk headroom to acquire model weights")
	// ErrAcquireDiskBusy: free space covers the acquisition, but shared disk
	// admission refused it because other jobs hold active reservations. It
	// wraps jobs.ErrCapacityBusy, so the job requeues and waits.
	ErrAcquireDiskBusy = errors.New("shared disk is reserved by other jobs")
)

// Offload triggers recorded on receipts.
const (
	TriggerPeriodic   = "periodic"
	TriggerAcquire    = "pre_acquire"
	TriggerRequested  = "operator"
	TriggerBoot       = "boot"
	ownerJobKeyPrefix = "image-tools:auto-acquire"
)

// Installer is the subset of models.Installer this package drives. The
// Installer remains the only owner of downloads, verification and removal.
type Installer interface {
	Installed(ctx context.Context, id string) bool
	InstallForJob(ctx context.Context, id, jobID string, emit func(progress int, message string)) (models.InstallRecord, error)
	Remove(ctx context.Context, id string) error
}

// Deps wires the facts and effects the service needs.
type Deps struct {
	// Root is the models root; free space is observed on its filesystem.
	Root      string
	Installer Installer
	// Seed resolves the read-only seed catalog. Custom and imported entries
	// are not seed models and are never acquired or offloaded automatically.
	Seed func(id string) (models.Model, bool)
	// Custom lists operator-registered/imported entries (may be nil).
	Custom func(ctx context.Context) ([]models.Model, error)
	// InstallRecords lists durable install receipts.
	InstallRecords func(ctx context.Context) ([]models.InstallRecord, error)
	// LastSuccessfulUse returns the latest successful durable job per model.
	LastSuccessfulUse func(ctx context.Context) (map[string]time.Time, error)
	// ActiveModelIDs returns models referenced by queued/admitting/running jobs.
	ActiveModelIDs func(ctx context.Context) (map[string]bool, error)
	// InUse reports whether another reader or writer holds the model's shared
	// use lease right now (optional; removal re-checks under the exclusive lease).
	InUse func(id string) bool
	// Enabled reports the model's effective enabled state.
	Enabled func(ctx context.Context, m models.Model) (bool, error)
	// RuntimeReady reports the installed model's runtime lifecycle (ready and
	// reason). With it, EnsureInstalled revalidates installed-but-not-ready
	// models whose reason the Installer can resolve.
	RuntimeReady func(ctx context.Context, id string) (bool, string)
	// BackendReady is the installer's post-install backend check. A model
	// whose native backend cannot serve its operations would install as
	// needs_backend, so auto-acquisition refuses it before downloading.
	BackendReady func(ctx context.Context, m models.Model) error
	// Rights is the shared current-context rights owner.
	Rights    models.RightsEvaluator
	DiskAvail fetch.DiskSpaceFunc
	// Floors reads the host disk floor the shared ledger applies.
	Floors diskpolicy.FloorReader
	Store  *Store
	// Measure returns allocated bytes for a model path (MeasureAllocated).
	Measure func(path string) (int64, error)
	// AcquireNeedBytes is the full disk peak an acquisition reserves.
	AcquireNeedBytes func(ctx context.Context, m models.Model) (int64, error)
	Now              func() time.Time
	Logger           *log.Logger
	// StagingRoots overrides the directories scanned for acquisition staging
	// (default: Root/staging/{models,adapters}, plus Root/{models,adapters} for
	// leftovers of earlier releases).
	StagingRoots []string
}

// Config holds the service switches and the policy.
type Config struct {
	Policy Policy
	// AutoAcquire lets jobs acquire missing governed weights (default on).
	AutoAcquire bool
	// SweepAbandoned allows reclaiming abandoned acquisition scratch space.
	// The scheduler never removes an installed model.
	SweepAbandoned bool
	Interval       time.Duration
	// StagingGrace is how long an unowned staging directory must be silent
	// before it is abandoned (default DefaultStagingGrace).
	StagingGrace time.Duration
	// StagingBootDelay postpones the boot sweep so durable jobs requeued by the
	// restart can resume their partial staging first (default 2m).
	StagingBootDelay time.Duration
}

// Service is the model-storage lifecycle owner.
type Service struct {
	deps Deps
	cfg  Config

	passMu    sync.Mutex
	sweepMu   sync.Mutex
	acquireMu sync.Mutex
	acquiring map[string]chan struct{}
}

// New validates deps.
func New(deps Deps, cfg Config) (*Service, error) {
	if deps.Installer == nil || deps.Seed == nil || deps.InstallRecords == nil || deps.DiskAvail == nil || deps.Floors == nil || deps.Store == nil {
		return nil, errors.New("modelstorage: Installer, Seed, InstallRecords, DiskAvail, Floors and Store are required")
	}
	if strings.TrimSpace(deps.Root) == "" {
		return nil, errors.New("modelstorage: models root is required")
	}
	if deps.Measure == nil {
		deps.Measure = MeasureAllocated
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	if cfg.Policy == (Policy{}) {
		cfg.Policy = DefaultPolicy()
	}
	if cfg.Interval <= 0 {
		cfg.Interval = 30 * time.Minute
	}
	return &Service{deps: deps, cfg: cfg, acquiring: map[string]chan struct{}{}}, nil
}

// Config returns the effective configuration.
func (s *Service) Config() Config { return s.cfg }

// livePolicy is the configured policy with the host disk floor read now, so
// planning follows an operator change to the ledger's disk_floor lever.
func (s *Service) livePolicy(ctx context.Context) (Policy, error) {
	floor, err := diskpolicy.Floor(ctx, s.deps.Floors)
	if err != nil {
		return Policy{}, fmt.Errorf("modelstorage: %w", err)
	}
	policy := s.cfg.Policy
	policy.FloorBytes = floor
	return policy, nil
}

// Report is one evaluation of the policy against current facts.
type Report struct {
	ObservedAt  time.Time `json:"observed_at"`
	Trigger     string    `json:"trigger"`
	Policy      Policy    `json:"policy"`
	AutoAcquire bool      `json:"auto_acquire"`

	Selection
	InstalledBytes int64 `json:"installed_bytes"`
	// Staging totals acquisition staging directories, in progress or left behind.
	Staging StagingSummary `json:"staging"`
}

// Plan evaluates the policy without changing anything. needBytes is extra
// headroom a pending acquisition requires; requested restricts selection to
// named models (an operator's targeted offload).
func (s *Service) Plan(ctx context.Context, trigger string, needBytes int64, requested []string) (Report, error) {
	free, err := s.deps.DiskAvail(s.deps.Root)
	if err != nil {
		return Report{}, fmt.Errorf("modelstorage: observe free disk at %s: %w", s.deps.Root, err)
	}
	policy, err := s.livePolicy(ctx)
	if err != nil {
		return Report{}, err
	}
	candidates, err := s.candidates(ctx)
	if err != nil {
		return Report{}, err
	}
	// The threshold reflects the headroom left once a pending acquisition
	// lands; the reported headroom stays the observed value.
	pressure := policy.Evaluate(free - max(needBytes, 0))
	pressure.FreeBytes, pressure.HeadroomBytes = free, free-policy.FloorBytes
	selection := policy.Select(candidates, pressure, needBytes, requested)
	report := Report{ObservedAt: s.deps.Now().UTC(), Trigger: trigger, Policy: policy, AutoAcquire: s.cfg.AutoAcquire, Selection: selection}
	for _, c := range candidates {
		report.InstalledBytes += c.Bytes
	}
	staging, err := s.Staging(ctx)
	if err != nil {
		s.deps.Logger.Printf("modelstorage: staging scan: %v", err)
	}
	report.Staging = summarizeStaging(staging, s.stagingGrace())
	return report, nil
}

// candidates gathers every installed, weight-backed model with its evidence
// and protections.
func (s *Service) candidates(ctx context.Context) ([]Candidate, error) {
	records, err := s.deps.InstallRecords(ctx)
	if err != nil {
		return nil, fmt.Errorf("modelstorage: list install receipts: %w", err)
	}
	custom := map[string]models.Model{}
	if s.deps.Custom != nil {
		list, err := s.deps.Custom(ctx)
		if err != nil {
			return nil, fmt.Errorf("modelstorage: list custom models: %w", err)
		}
		for _, m := range list {
			custom[m.ID] = m
		}
	}
	lastUse := map[string]time.Time{}
	if s.deps.LastSuccessfulUse != nil {
		if lastUse, err = s.deps.LastSuccessfulUse(ctx); err != nil {
			return nil, fmt.Errorf("modelstorage: read successful model use: %w", err)
		}
	}
	active := map[string]bool{}
	if s.deps.ActiveModelIDs != nil {
		if active, err = s.deps.ActiveModelIDs(ctx); err != nil {
			return nil, fmt.Errorf("modelstorage: read active jobs: %w", err)
		}
	}
	kept, err := s.deps.Store.Kept(ctx)
	if err != nil {
		return nil, err
	}
	now := s.deps.Now()
	out := make([]Candidate, 0, len(records))
	for _, rec := range records {
		if !rec.Installed || strings.TrimSpace(rec.Path) == "" {
			continue
		}
		model, seed := s.deps.Seed(rec.ID)
		if !seed {
			if m, ok := custom[rec.ID]; ok {
				model = m
			} else {
				model = models.Model{ID: rec.ID, Backend: "unknown"}
			}
		}
		if !model.RequiresWeights() {
			continue
		}
		c := Candidate{ModelID: rec.ID, InstalledAt: rec.InstalledAt, Checksum: rec.Checksum, LastSuccessfulUse: lastUse[rec.ID]}
		if model.Source.LocalPath == "" {
			bytes, err := s.deps.Measure(rec.Path)
			if err == nil {
				c.Bytes, c.BytesBasis = bytes, "allocated"
			} else {
				c.Bytes, c.BytesBasis = rec.SizeBytes, "install_receipt"
			}
		} else {
			c.BytesBasis = "external_reference"
		}
		switch {
		case !c.LastSuccessfulUse.IsZero() && !c.LastSuccessfulUse.Before(c.InstalledAt):
			c.LastUse, c.LastUseBasis = c.LastSuccessfulUse, UseBasisSuccessfulJob
		case !c.InstalledAt.IsZero():
			c.LastUse, c.LastUseBasis = c.InstalledAt, UseBasisInstall
		default:
			c.LastUseBasis = UseBasisUnknown
		}
		if !c.LastUse.IsZero() && now.After(c.LastUse) {
			c.Idle = now.Sub(c.LastUse)
		}
		if reason := reacquireBlocker(model, seed); reason != "" {
			c.Protected = append(c.Protected, reason)
		}
		if _, ok := kept[rec.ID]; ok {
			c.Protected = append(c.Protected, ProtectKept)
		}
		if active[rec.ID] {
			c.Protected = append(c.Protected, ProtectActiveJob)
		}
		if s.deps.InUse != nil && s.deps.InUse(rec.ID) {
			c.Protected = append(c.Protected, ProtectInUse)
		}
		if !c.InstalledAt.IsZero() && now.Sub(c.InstalledAt) < s.cfg.Policy.RecentInstall {
			c.Protected = append(c.Protected, ProtectRecentlyInstalled)
		}
		if c.LastUseBasis == UseBasisUnknown {
			c.Protected = append(c.Protected, ProtectUseUnknown)
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModelID < out[j].ModelID })
	return out, nil
}

// reacquireBlocker names why weights could not come back automatically.
func reacquireBlocker(m models.Model, seed bool) string {
	if !seed || m.Source.Manual || strings.TrimSpace(m.Source.LocalPath) != "" || !m.HasFetchStrategy() {
		return ProtectNotReacquirable
	}
	if m.BuildProfile != nil {
		return ProtectLocallyBuilt
	}
	return ""
}

// Apply offloads the report's selected candidates and writes one durable
// receipt per attempt. Protections are re-read immediately before removal;
// the Installer's exclusive use lease is the final in-use guard.
func (s *Service) Apply(ctx context.Context, report Report) ([]Receipt, error) {
	s.passMu.Lock()
	defer s.passMu.Unlock()
	return s.applyLocked(ctx, report)
}

func (s *Service) applyLocked(ctx context.Context, report Report) ([]Receipt, error) {
	selected := make([]Candidate, 0)
	for _, c := range report.Candidates {
		if c.Selected {
			selected = append(selected, c)
		}
	}
	if len(selected) == 0 {
		return nil, nil
	}
	kept, err := s.deps.Store.Kept(ctx)
	if err != nil {
		return nil, err
	}
	active := map[string]bool{}
	if s.deps.ActiveModelIDs != nil {
		if active, err = s.deps.ActiveModelIDs(ctx); err != nil {
			return nil, fmt.Errorf("modelstorage: re-read active jobs before offload: %w", err)
		}
	}
	threshold := int64(-1)
	if !report.Pressure.Unlimited {
		threshold = int64(report.Pressure.IdleThreshold / time.Second)
	}
	var receipts []Receipt
	var errs []error
	for _, c := range selected {
		receipt := Receipt{
			ID: uuid.NewString(), ModelID: c.ModelID, Trigger: report.Trigger, Reason: c.SelectionReason,
			Bytes: c.Bytes, Checksum: c.Checksum, LastUseAt: c.LastUse, LastUseBasis: c.LastUseBasis,
			IdleSeconds: int64(c.Idle / time.Second), IdleThresholdSeconds: threshold, Mode: report.Pressure.Mode,
		}
		receipt.FreeBeforeBytes, _ = s.deps.DiskAvail(s.deps.Root)
		switch {
		case kept[c.ModelID].ModelID != "":
			receipt.Outcome, receipt.Error = OutcomeSkipped, ProtectKept
		case active[c.ModelID]:
			receipt.Outcome, receipt.Error = OutcomeSkipped, ProtectActiveJob
		default:
			if err := s.deps.Installer.Remove(ctx, c.ModelID); err != nil {
				receipt.Outcome, receipt.Error = OutcomeFailed, err.Error()
				if errors.Is(err, models.ErrModelInUse) {
					receipt.Outcome, receipt.Error = OutcomeSkipped, ProtectInUse
				}
			} else {
				receipt.Outcome = OutcomeRemoved
			}
		}
		receipt.FreeAfterBytes, _ = s.deps.DiskAvail(s.deps.Root)
		receipt.CreatedAt = s.deps.Now().UTC()
		if err := s.deps.Store.RecordReceipt(context.WithoutCancel(ctx), receipt); err != nil {
			errs = append(errs, err)
		}
		s.deps.Logger.Printf("modelstorage: offload %s outcome=%s reason=%s trigger=%s bytes=%d idle=%s mode=%s %s",
			c.ModelID, receipt.Outcome, receipt.Reason, receipt.Trigger, receipt.Bytes, c.Idle.Round(time.Minute), receipt.Mode, receipt.Error)
		receipts = append(receipts, receipt)
	}
	return receipts, errors.Join(errs...)
}

// Offload plans and, unless dryRun, applies one pass under the pass lock.
func (s *Service) Offload(ctx context.Context, trigger string, needBytes int64, requested []string, dryRun bool) (Report, []Receipt, error) {
	s.passMu.Lock()
	defer s.passMu.Unlock()
	report, err := s.Plan(ctx, trigger, needBytes, requested)
	if err != nil || dryRun {
		return report, nil, err
	}
	receipts, err := s.applyLocked(ctx, report)
	return report, receipts, err
}

// Receipts returns recent offload receipts.
func (s *Service) Receipts(ctx context.Context, limit int) ([]Receipt, error) {
	return s.deps.Store.Receipts(ctx, limit)
}

// Remove is explicit removal. Keep pins and active work still protect the
// files, even if the user opened the confirmation before either changed.
// Idle thresholds and automatic re-acquisition policy only apply to offload.
func (s *Service) Remove(ctx context.Context, id string) error {
	s.passMu.Lock()
	defer s.passMu.Unlock()
	kept, err := s.deps.Store.Kept(ctx)
	if err != nil {
		return err
	}
	if _, ok := kept[id]; ok {
		return ErrModelKept
	}
	if s.deps.ActiveModelIDs != nil {
		active, err := s.deps.ActiveModelIDs(ctx)
		if err != nil {
			return err
		}
		if active[id] {
			return models.ErrModelInUse
		}
	}
	return s.deps.Installer.Remove(ctx, id)
}

// SetKeep pins or unpins a model. Only installable catalog ids are accepted.
func (s *Service) SetKeep(ctx context.Context, id string, keep bool, reason string) error {
	id = strings.TrimSpace(id)
	if _, ok := s.deps.Seed(id); !ok {
		found := false
		if s.deps.Custom != nil {
			list, err := s.deps.Custom(ctx)
			if err != nil {
				return err
			}
			for _, m := range list {
				found = found || m.ID == id
			}
		}
		if !found {
			return fmt.Errorf("%w: %q", models.ErrModelNotFound, id)
		}
	}
	s.passMu.Lock()
	defer s.passMu.Unlock()
	return s.deps.Store.SetKeep(ctx, id, keep, reason, s.deps.Now())
}

// Start schedules only the cleanup of abandoned, unowned downloads.
func (s *Service) Start(ctx context.Context) {
	runner := scheduler.New(s.cfg.Interval, func(ctx context.Context) error {
		passCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		return s.sweepPass(passCtx, TriggerPeriodic)
	})
	runner.Start(ctx)
	go func() {
		delay := s.cfg.StagingBootDelay
		if delay <= 0 {
			delay = DefaultStagingBootDelay
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
			passCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			defer cancel()
			_ = s.sweepPass(passCtx, TriggerBoot)
		}
	}()
}

func (s *Service) sweepPass(ctx context.Context, trigger string) error {
	reclaimed, err := s.SweepStaging(ctx, trigger, !s.cfg.SweepAbandoned)
	if len(reclaimed) > 0 || err != nil {
		s.deps.Logger.Printf("modelstorage: staging sweep trigger=%s reclaim_abandoned=%t %s err=%v", trigger, s.cfg.SweepAbandoned, stagingText(reclaimed), err)
	}
	return err
}
