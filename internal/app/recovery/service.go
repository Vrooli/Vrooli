// Package recovery is the application service behind the `vrooli recovery`
// command group — the platform recovery floor's CLI surface for Baseline Modes.
//
// It is a thin orchestration over internal/baselinefloor: it resolves a
// scenario's working tree, stamps engagement timestamps, and composes the
// restore-point copy ladder with the floor-owned engagement manifest store. All
// the actual trusted-base primitives live in baselinefloor; this layer exists so
// the CLI handlers stay declarative and the orchestration is unit-testable
// without parsing argv.
//
// Like the floor it wraps, this package imports no scenario code and manages no
// running processes: the running-process truth lives in the scenarioruntime
// registry (P1), which the higher-level `git-control-tower baseline status` verb
// cross-references against the manifests this surface lists.
package recovery

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/baselinefloor"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	"github.com/vrooli/vrooli/internal/scenario"
)

const (
	recoveryVariantShadow = "shadow"
	recoveryVariantLive   = "live"
)

// Service composes the recovery-floor primitives for the CLI. Root is the
// repository root used to resolve a scenario's working tree when a caller does
// not pass an explicit source/destination; Store is the floor manifest store
// (production resolves it sudo-aware via baselinefloor.DefaultStore, tests inject
// a temp root). Clock is the time source for engagement timestamps — nil uses
// time.Now, tests pin it for deterministic golden output.
type Service struct {
	Root  string
	Store *baselinefloor.Store
	Clock func() time.Time
	// HomeDir resolves the operator home for the variant-aware data-dir query
	// (`recovery namespace`). Nil uses os.UserHomeDir; tests point it at a temp
	// tree. It is unused by the restore-point/manifest verbs.
	HomeDir func() (string, error)
	// SharedSourceRoots resolves the shared sources a capture freezes. Nil
	// uses lifecycle.SharedSourceRoots.
	SharedSourceRoots func(ctx context.Context, repoRoot string, item scenario.Scenario) ([]lifecycle.SharedSourceRoot, error)
	// Live reports which registered instances run from an engagement and
	// restarts or stops them, so `clean` never deletes a tree a live instance
	// runs from. Nil disables the guard (callers without a runtime).
	Live LiveControl
}

func (s Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

// scenarioDir resolves a scenario's working tree under the repository root —
// <root>/scenarios/<scenario>. This is the default capture source and restore
// destination; callers pass an explicit path to override it.
func (s Service) scenarioDir(scenario string) string {
	return filepath.Join(s.Root, repocontractmeta.ScenarioDir, scenario)
}

// view wraps a manifest with the derived expiry fields the renderers and JSON
// consumers want, computed against now (pure — no registry lookup).
func (s Service) view(m baselinefloor.Manifest) EngagementView {
	now := s.now()
	out := EngagementView{Manifest: m, Expired: m.Expired(now)}
	if expiry, ok := m.ExpiresAt(); ok {
		out.ExpiresAt = &expiry
	}
	if record, ok, err := s.Store.ReadCaptureRecord(m.Scenario, m.Slug); err == nil && ok {
		out.Capture = &record
	}
	return out
}

// EngagementView is a manifest plus its derived idle-expiry, the shape every
// engagement-returning verb emits. The embedded Manifest flattens into the JSON
// object so the manifest fields sit alongside expiresAt/expired.
type EngagementView struct {
	baselinefloor.Manifest
	// ExpiresAt is the absolute idle-expiry (lastTouchedAt + ttl), omitted when
	// the engagement has no TTL (orchestrator-heartbeat mode).
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Expired reports whether the idle TTL has elapsed as of the service clock.
	Expired bool `json:"expired"`
	// Capture is the latest capture record (capture ID and shared-source
	// freeze state); nil for an engagement captured before capture records.
	Capture *baselinefloor.CaptureRecord `json:"capture,omitempty"`
}

// CaptureRequest takes a restore point of a scenario's working tree.
type CaptureRequest struct {
	Scenario string
	Slug     string
	// Source overrides the working-tree path; empty uses <root>/scenarios/<scenario>.
	Source string
	// NoReflink forces the portable deep-copy floor even where CoW is available
	// (deterministic copy stats; mainly for tests).
	NoReflink bool
	// AllowUnfrozen records an unfrozen capture when the shared sources cannot
	// be resolved or copied, instead of failing the capture. The serving tree
	// then links the repository's current shared sources.
	AllowUnfrozen bool
	// Replace takes over an open engagement for the same scenario and slug:
	// its restore point is recaptured from the working tree. Without it a
	// capture into an open engagement is refused, because that restore point
	// is what the engaged live instance serves and what abandon restores.
	Replace bool
	// SharedSourcesOnly refreshes dependencies for an existing shadow while
	// preserving its scenario restore point.
	SharedSourcesOnly bool
}

// RefreshSharedSourcesRequest updates only the frozen build dependencies of an
// open shadow engagement. The scenario restore point and its rollback source
// remain untouched.
type RefreshSharedSourcesRequest struct {
	Scenario  string
	Slug      string
	NoReflink bool
}

// CaptureOutput reports a completed capture.
type CaptureOutput struct {
	Scenario         string                  `json:"scenario"`
	Slug             string                  `json:"slug"`
	Source           string                  `json:"source"`
	RestorePointPath string                  `json:"restorePointPath"`
	Stats            baselinefloor.CopyStats `json:"stats"`
	// CaptureID identifies this capture; it is the serving-tree generation.
	CaptureID string `json:"captureId"`
	// SharedSources reports the shared-source freeze.
	SharedSources baselinefloor.SharedSources `json:"sharedSources"`
}

// Capture takes the engagement's restore point and freezes the shared
// sources the scenario build reaches outside its directory.
//
// The restore point holds source and configuration only: the repository's
// .gitignore rules, the scenario's declared build outputs and data
// directories, and the floor patterns exclude runtime data and build
// outputs, while the scenario's .vrooli configuration is kept. The shared
// sources are resolved and copied first: when they cannot be frozen the
// capture fails before the restore point changes, unless AllowUnfrozen.
// Every capture gets a new capture ID, so the next serving start
// materializes a tree from this capture. The restore point itself is an
// overlay (a re-capture refreshes it).
func (s Service) Capture(req CaptureRequest) (CaptureOutput, error) {
	if req.SharedSourcesOnly {
		if !req.Replace {
			return CaptureOutput{}, fmt.Errorf("recovery: --shared-sources-only requires --replace")
		}
		return s.RefreshSharedSources(RefreshSharedSourcesRequest{
			Scenario: req.Scenario, Slug: req.Slug, NoReflink: req.NoReflink,
		})
	}
	if err := requireRef(req.Scenario, req.Slug); err != nil {
		return CaptureOutput{}, err
	}
	if existing, err := s.Store.ReadManifest(req.Scenario, req.Slug); err == nil && !req.Replace && !existing.Expired(s.now()) {
		return CaptureOutput{}, fmt.Errorf("%w: %s/%s in %s mode since %s; capturing would overwrite its restore point (pass --replace to recapture it)", ErrEngagementLive,
			existing.Scenario, existing.Slug, existing.Mode, existing.CreatedAt.UTC().Format(time.RFC3339))
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = s.scenarioDir(req.Scenario)
	}
	if abs, err := filepath.Abs(source); err == nil {
		source = abs
	}
	item, declared, err := captureScenario(req.Scenario, source)
	if err != nil {
		return CaptureOutput{}, err
	}
	captureID := baselinefloor.NewCaptureID(s.now())
	shared := baselinefloor.SharedSources{Status: baselinefloor.SharedSourcesFrozen}
	if declared {
		if shared, err = s.freezeSharedSources(req, item, s.Store.SharedSourcesPath(req.Scenario, req.Slug)); err != nil {
			return CaptureOutput{}, err
		}
	}
	dest := s.Store.RestorePointPath(req.Scenario, req.Slug)
	stats, err := baselinefloor.Capture(source, dest, &baselinefloor.CopyOptions{
		Exclude: baselinefloor.DefaultExcludes(),
		Ignore:  s.treeIgnorer(item, declared, source),
		Reflink: !req.NoReflink,
	})
	if err != nil {
		return CaptureOutput{}, err
	}
	now := s.now()
	record := baselinefloor.CaptureRecord{
		CaptureID:     captureID,
		CapturedAt:    now,
		Source:        source,
		SharedSources: shared,
	}
	if err := s.Store.WriteCaptureRecord(req.Scenario, req.Slug, record); err != nil {
		return CaptureOutput{}, err
	}
	return CaptureOutput{
		Scenario:         req.Scenario,
		Slug:             req.Slug,
		Source:           source,
		RestorePointPath: dest,
		Stats:            stats,
		CaptureID:        record.CaptureID,
		SharedSources:    shared,
	}, nil
}

// RefreshSharedSources captures a new immutable dependency generation for an
// open shadow engagement while retaining the original scenario restore point.
// The lifecycle restart can then materialize the exact source generation
// without replacing the recovery baseline that `abandon` restores.
func (s Service) RefreshSharedSources(req RefreshSharedSourcesRequest) (CaptureOutput, error) {
	if err := requireRef(req.Scenario, req.Slug); err != nil {
		return CaptureOutput{}, err
	}
	manifest, err := s.Store.ReadManifest(req.Scenario, req.Slug)
	if err != nil {
		return CaptureOutput{}, fmt.Errorf("recovery: read open engagement: %w", err)
	}
	if manifest.Expired(s.now()) {
		return CaptureOutput{}, fmt.Errorf("recovery: cannot refresh shared sources for expired engagement %s/%s", req.Scenario, req.Slug)
	}
	if manifest.Mode != baselinefloor.ModeShadow {
		return CaptureOutput{}, fmt.Errorf("recovery: shared-source refresh requires a shadow engagement, got %q", manifest.Mode)
	}
	prior, ok, err := s.Store.ReadCaptureRecord(req.Scenario, req.Slug)
	if err != nil {
		return CaptureOutput{}, err
	}
	if !ok || strings.TrimSpace(prior.CaptureID) == "" {
		return CaptureOutput{}, fmt.Errorf("recovery: engagement %s/%s has no capture record to refresh", req.Scenario, req.Slug)
	}
	if !prior.SharedSources.Frozen() {
		return CaptureOutput{}, fmt.Errorf("recovery: engagement %s/%s has no frozen shared sources to refresh", req.Scenario, req.Slug)
	}
	restorePoint := s.Store.RestorePointPath(req.Scenario, req.Slug)
	var frozen []string
	for _, root := range prior.SharedSources.Roots {
		frozen = append(frozen, root.Path)
	}
	workingScenario := s.scenarioDir(req.Scenario)
	servingScenario, err := baselinefloor.MaterializeServing(s.Store.ServingBasePath(req.Scenario, req.Slug), baselinefloor.ServingSpec{
		Scenario:       req.Scenario,
		RepoRoot:       s.Root,
		RestorePoint:   restorePoint,
		Generation:     prior.CaptureID,
		SharedSources:  s.Store.SharedSourcesPathForRecord(req.Scenario, req.Slug, prior.SharedSources),
		Frozen:         frozen,
		ConfigFallback: workingScenario,
		Ignore:         ScenarioCopyIgnorer(s.Root, req.Scenario, restorePoint, workingScenario),
	})
	if err != nil {
		return CaptureOutput{}, fmt.Errorf("recovery: materialize current frozen generation before refreshing dependencies: %w", err)
	}
	servingRoot := filepath.Dir(filepath.Dir(servingScenario))
	source := servingScenario
	item, declared, err := captureScenario(req.Scenario, source)
	if err != nil {
		return CaptureOutput{}, err
	}
	if !declared {
		return CaptureOutput{}, fmt.Errorf("recovery: engagement %s/%s has no declared build source", req.Scenario, req.Slug)
	}
	id := baselinefloor.NewCaptureID(s.now())
	reqCapture := CaptureRequest{Scenario: req.Scenario, Slug: req.Slug, NoReflink: req.NoReflink}
	dest := s.Store.SharedSourcesSnapshotPath(req.Scenario, req.Slug, id)
	shared, err := s.freezeSharedSourcesFrom(reqCapture, item, dest, servingRoot)
	if err != nil {
		return CaptureOutput{}, err
	}
	shared.SnapshotID = id
	updated := baselinefloor.CaptureRecord{
		CaptureID:     id,
		CapturedAt:    s.now(),
		Source:        prior.Source,
		SharedSources: shared,
	}
	if err := s.Store.WriteCaptureRecord(req.Scenario, req.Slug, updated); err != nil {
		return CaptureOutput{}, fmt.Errorf("recovery: publish refreshed shared-source generation: %w", err)
	}
	return CaptureOutput{
		Scenario: req.Scenario, Slug: req.Slug, Source: source,
		RestorePointPath: source, CaptureID: id, SharedSources: shared,
	}, nil
}

// RestoreRequest overlays a captured restore point back onto a scenario.
type RestoreRequest struct {
	Scenario string
	Slug     string
	// Dest overrides where the restore point is overlaid; empty uses the working tree.
	Dest      string
	NoReflink bool
}

// RestoreOutput reports a completed restore.
type RestoreOutput struct {
	Scenario         string                  `json:"scenario"`
	Slug             string                  `json:"slug"`
	RestorePointPath string                  `json:"restorePointPath"`
	Dest             string                  `json:"dest"`
	Stats            baselinefloor.CopyStats `json:"stats"`
}

// Restore overlays the engagement's restore point onto the destination — the
// sanctioned, git-free code-level undo. The destination's ignore rules apply
// to the overlay, so a restore point captured before runtime data was
// excluded never overlays a stale database, log or binary onto the working
// tree.
func (s Service) Restore(req RestoreRequest) (RestoreOutput, error) {
	if err := requireRef(req.Scenario, req.Slug); err != nil {
		return RestoreOutput{}, err
	}
	dest := strings.TrimSpace(req.Dest)
	if dest == "" {
		dest = s.scenarioDir(req.Scenario)
	}
	if abs, err := filepath.Abs(dest); err == nil {
		dest = abs
	}
	item, declared, err := captureScenario(req.Scenario, dest)
	if err != nil {
		return RestoreOutput{}, err
	}
	src := s.Store.RestorePointPath(req.Scenario, req.Slug)
	stats, err := baselinefloor.Restore(src, dest, &baselinefloor.CopyOptions{
		Exclude: baselinefloor.DefaultExcludes(),
		Ignore:  s.treeIgnorer(item, declared, dest),
		Reflink: !req.NoReflink,
	})
	if err != nil {
		return RestoreOutput{}, err
	}
	return RestoreOutput{
		Scenario:         req.Scenario,
		Slug:             req.Slug,
		RestorePointPath: src,
		Dest:             dest,
		Stats:            stats,
	}, nil
}

// WriteRequest records (or refreshes) an engagement manifest. The restore-point
// path is derived from (scenario, slug) so it can never drift from where capture
// writes; timestamps are stamped by the service clock.
type WriteRequest struct {
	Scenario          string
	Slug              string
	Mode              string
	Variant           string
	TTL               time.Duration
	AmbientVar        string
	ShadowInstanceKey string
	Anchor            string
	// Replace is the explicit override for writing over a live engagement.
	// Without it a second start for the same scenario and slug is refused,
	// naming the holder, so two sessions cannot silently share one
	// restore point.
	Replace bool
}

// ErrEngagementLive is returned when a live engagement already exists for the
// scenario and slug and the request did not ask to replace it.
var ErrEngagementLive = errors.New("recovery: engagement is live")

// WriteEngagement validates and persists the engagement manifest. A re-write
// of a live engagement is refused unless req.Replace is set; with it, the
// original CreatedAt is preserved (so the engagement age is stable) and
// LastTouchedAt is renewed to now.
func (s Service) WriteEngagement(req WriteRequest) (EngagementView, error) {
	if err := requireRef(req.Scenario, req.Slug); err != nil {
		return EngagementView{}, err
	}
	mode := baselinefloor.Mode(strings.ToLower(strings.TrimSpace(req.Mode)))
	if !mode.Valid() {
		return EngagementView{}, fmt.Errorf("recovery: invalid mode %q (want shadow|live)", req.Mode)
	}
	variant := strings.TrimSpace(req.Variant)
	if variant == "" {
		if mode == baselinefloor.ModeShadow {
			variant = recoveryVariantShadow
		} else {
			variant = recoveryVariantLive
		}
	}
	now := s.now()
	created := now
	if existing, err := s.Store.ReadManifest(req.Scenario, req.Slug); err == nil {
		if !req.Replace && !existing.Expired(now) {
			return EngagementView{}, fmt.Errorf("%w: %s/%s in %s mode since %s (touched %s); pass --replace to take it over", ErrEngagementLive,
				existing.Scenario, existing.Slug, existing.Mode, existing.CreatedAt.UTC().Format(time.RFC3339), existing.LastTouchedAt.UTC().Format(time.RFC3339))
		}
		created = existing.CreatedAt
	}
	shadowKey := strings.TrimSpace(req.ShadowInstanceKey)
	if shadowKey == "" && mode == baselinefloor.ModeShadow {
		shadowKey = req.Scenario + "@" + variant
	}
	m := baselinefloor.Manifest{
		Scenario:           req.Scenario,
		Slug:               req.Slug,
		Variant:            variant,
		Mode:               mode,
		RestorePointPath:   s.Store.RestorePointPath(req.Scenario, req.Slug),
		AnchorBaselineName: strings.TrimSpace(req.Anchor),
		AmbientVar:         strings.TrimSpace(req.AmbientVar),
		ShadowInstanceKey:  shadowKey,
		CreatedAt:          created,
		LastTouchedAt:      now,
		TTL:                baselinefloor.Duration(req.TTL),
	}
	if err := s.Store.WriteManifest(m); err != nil {
		return EngagementView{}, err
	}
	return s.view(m), nil
}

// SetModeRequest flips an existing engagement's recorded mode in place.
type SetModeRequest struct {
	Scenario string
	Slug     string
	Mode     string
}

// SetMode changes ONLY the recorded mode of an existing engagement, preserving
// every other field (variant, anchor, ambient var, shadow key, timestamps, TTL)
// and the restore-point copy on disk. It is the non-lossy lever Baseline Modes
// promote uses to re-point a serving instance without tearing the engagement
// down: flipping a shadow engagement to live makes the lifecycle's
// EngagementResolver stop routing live to the frozen copy (a live-mode
// engagement creates no source-dir split — live runs the working tree directly,
// protected only by the still-present restore point, which is exactly
// ModeLive's definition), so a subsequent live restart picks up the blessed
// working tree. Flipping back to shadow reverses it for an auto-rollback. Unlike
// WriteEngagement it never rebuilds the manifest from request fields, so it
// cannot silently drop engagement metadata during the transient promote window.
func (s Service) SetMode(req SetModeRequest) (EngagementView, error) {
	if err := requireRef(req.Scenario, req.Slug); err != nil {
		return EngagementView{}, err
	}
	mode := baselinefloor.Mode(strings.ToLower(strings.TrimSpace(req.Mode)))
	if !mode.Valid() {
		return EngagementView{}, fmt.Errorf("recovery: invalid mode %q (want shadow|live)", req.Mode)
	}
	m, err := s.Store.ReadManifest(req.Scenario, req.Slug)
	if err != nil {
		return EngagementView{}, err
	}
	m.Mode = mode
	m.LastTouchedAt = s.now()
	if err := s.Store.WriteManifest(m); err != nil {
		return EngagementView{}, err
	}
	return s.view(m), nil
}

// Ref names a single engagement by (scenario, slug).
type Ref struct {
	Scenario string
	Slug     string
}

// ShowEngagement reads one engagement manifest.
func (s Service) ShowEngagement(ref Ref) (EngagementView, error) {
	if err := requireRef(ref.Scenario, ref.Slug); err != nil {
		return EngagementView{}, err
	}
	m, err := s.Store.ReadManifest(ref.Scenario, ref.Slug)
	if err != nil {
		return EngagementView{}, err
	}
	return s.view(m), nil
}

// ListOutput is the result of globbing every engagement manifest — the source
// for `git-control-tower baseline status`.
type ListOutput struct {
	Engagements []EngagementView `json:"engagements"`
}

// ListEngagements globs every engagement manifest under the cache root, sorted
// oldest-first, skipping any corrupt sibling.
func (s Service) ListEngagements() (ListOutput, error) {
	manifests, err := s.Store.ListManifests()
	if err != nil {
		return ListOutput{}, err
	}
	views := make([]EngagementView, 0, len(manifests))
	for _, m := range manifests {
		views = append(views, s.view(m))
	}
	return ListOutput{Engagements: views}, nil
}

// Touch renews an engagement lease (the touch-on-access path keeping a
// human-owned shadow alive between checks).
func (s Service) Touch(ref Ref) (EngagementView, error) {
	if err := requireRef(ref.Scenario, ref.Slug); err != nil {
		return EngagementView{}, err
	}
	m, err := s.Store.Touch(ref.Scenario, ref.Slug, s.now())
	if err != nil {
		return EngagementView{}, err
	}
	return s.view(m), nil
}

// SetTTLRequest adjusts an engagement's idle TTL.
type SetTTLRequest struct {
	Scenario string
	Slug     string
	TTL      time.Duration
}

// SetTTL adjusts an engagement's idle TTL (a non-positive value clears it,
// switching to orchestrator-heartbeat mode).
func (s Service) SetTTL(req SetTTLRequest) (EngagementView, error) {
	if err := requireRef(req.Scenario, req.Slug); err != nil {
		return EngagementView{}, err
	}
	m, err := s.Store.SetTTL(req.Scenario, req.Slug, req.TTL)
	if err != nil {
		return EngagementView{}, err
	}
	return s.view(m), nil
}

func requireRef(scenario, slug string) error {
	if strings.TrimSpace(scenario) == "" {
		return fmt.Errorf("recovery: scenario is required")
	}
	if strings.TrimSpace(slug) == "" {
		return fmt.Errorf("recovery: slug is required")
	}
	return nil
}
