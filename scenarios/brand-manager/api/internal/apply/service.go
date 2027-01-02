package apply

import (
	"context"
	"log"
	"strings"
)

// Managed file locations within a scenario's source tree. Stable so a re-apply
// overwrites the same files (convergent, no accumulation).
const (
	brandCSSPath = "ui/src/styles/brand.css"
	manifestPath = "ui/public/manifest.json"
)

// Service is the application-layer surface the apply handlers depend on. It
// validates input, plans the per-element file writes, and — for Apply — performs
// them and records the assignment. The handler is intentionally thin around it:
// decode → call service → translate errors.
type Service interface {
	// Preview computes exactly what Apply would write WITHOUT touching the
	// filesystem or recording an assignment. The returned Result has DryRun=true.
	Preview(ctx context.Context, in Request) (Result, error)

	// Apply writes the requested brand elements into the scenario's source tree
	// and records the assignment when any elements have been applied. The
	// returned Result has DryRun=false.
	Apply(ctx context.Context, in Request) (Result, error)
}

type service struct {
	brands      BrandStore
	assets      AssetStore
	assignments AssignmentRecorder
	workspace   Workspace
	renderer    TargetRenderer
	styles      StyleStore
	logger      *log.Logger
}

// NewService constructs the production Service. renderer and styles may be nil
// (the profile-icon path then skips), which keeps the non-icon tests free of an
// image-tools dependency. A nil logger defaults to log.Default().
func NewService(brands BrandStore, assets AssetStore, assignments AssignmentRecorder, workspace Workspace, renderer TargetRenderer, styles StyleStore, logger *log.Logger) Service {
	if logger == nil {
		logger = log.Default()
	}
	return &service{brands: brands, assets: assets, assignments: assignments, workspace: workspace, renderer: renderer, styles: styles, logger: logger}
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) Preview(ctx context.Context, in Request) (Result, error) {
	return s.run(ctx, in, false)
}

func (s *service) Apply(ctx context.Context, in Request) (Result, error) {
	return s.run(ctx, in, true)
}

// run is the shared plan-and-maybe-write core. write=false is a pure preview
// (no filesystem mutation, no assignment); write=true performs the writes and
// records the assignment when at least one element was applied.
func (s *service) run(ctx context.Context, in Request, write bool) (Result, error) {
	brandID := strings.TrimSpace(in.BrandID)
	if brandID == "" {
		return Result{}, ErrInvalidApply{Field: "brand_id", Reason: "required"}
	}
	scenario := strings.TrimSpace(in.Scenario)
	if scenario == "" {
		return Result{}, ErrInvalidApply{Field: "scenario_name", Reason: "required"}
	}

	brand, err := s.brands.Get(ctx, brandID)
	if err != nil {
		return Result{}, err
	}

	exists, err := s.workspace.ScenarioExists(ctx, scenario)
	if err != nil {
		return Result{}, err
	}
	if !exists {
		return Result{}, ErrScenarioNotFound{Scenario: scenario}
	}

	p := &plan{service: s, scenario: scenario, inputs: map[string][]byte{}, files: map[string][]byte{}}
	pin, err := p.releasePin(ctx, brand)
	if err != nil {
		return Result{}, err
	}
	elements := normalizeElements(in.Elements)

	result := Result{
		Scenario:     scenario,
		BrandID:      brand.ID,
		BrandVersion: brand.Version,
		DryRun:       !write,
	}
	var appliedElements []string

	for _, elem := range elements {
		if pin == conflictingPin {
			result.Skipped = append(result.Skipped, Skip{Element: elem, Reason: "The release receipt does not match this brand and version. Check the delivery in Brand Manager."})
			continue
		}
		if pin == matchingPin && elem == ElementIcons {
			result.Skipped = append(result.Skipped, Skip{Element: elem, Reason: "This app has a versioned release. Use Brand Manager delivery to update its icons."})
			continue
		}
		actions, skip, err := p.applyElement(ctx, brand, elem)
		if err != nil {
			return Result{}, err
		}
		switch {
		case skip != nil:
			result.Skipped = append(result.Skipped, *skip)
		case len(actions) > 0:
			result.Applied = append(result.Applied, actions...)
			appliedElements = append(appliedElements, elem)
		}
	}

	if !write || len(appliedElements) == 0 {
		return result, nil
	}
	// The assignment index holds a single row per app. Keep the existing
	// delivered icons when adding CSS or identity from the same version.
	if pin == matchingPin {
		appliedElements = append(appliedElements, ElementIcons)
	}
	record := func() error { return s.assignments.Record(ctx, brand.ID, brand.Version, scenario, appliedElements) }
	if err := s.workspace.Publish(scenario, p.files, func() error { return p.validate(ctx) }, record); err != nil {
		return Result{}, err
	}
	return result, nil
}

func (s *plan) applyElement(ctx context.Context, brand BrandView, element string) ([]Action, *Skip, error) {
	switch element {
	case ElementColors:
		return one(s.applyColors(ctx, brand))
	case ElementTypography:
		return one(s.applyTypography(ctx, brand))
	case ElementIdentity:
		return one(s.applyIdentity(ctx, brand))
	case ElementIcons:
		return s.applyIcons(ctx, brand)
	default:
		return nil, &Skip{Element: element, Reason: "unknown element"}, nil
	}
}

// one adapts a single-action element helper to the []Action shape.
func one(action *Action, skip *Skip, err error) ([]Action, *Skip, error) {
	if err != nil || skip != nil || action == nil {
		return nil, skip, err
	}
	return []Action{*action}, nil, nil
}

func (s *plan) applyColors(ctx context.Context, brand BrandView) (*Action, *Skip, error) {
	if !brand.Colors.HasAny() {
		return nil, &Skip{Element: ElementColors, Reason: "no colors defined"}, nil
	}
	existing, err := s.read(ctx, brandCSSPath)
	if err != nil {
		return nil, nil, err
	}
	s.files[brandCSSPath] = updateCSS(existing, "colors", generateColorCSS(brand.Colors))
	return &Action{Type: ActionCSS, File: brandCSSPath, Element: ElementColors}, nil, nil
}

func (s *plan) applyTypography(ctx context.Context, brand BrandView) (*Action, *Skip, error) {
	if !brand.Typography.HasAny() {
		return nil, &Skip{Element: ElementTypography, Reason: "no typography defined"}, nil
	}
	existing, err := s.read(ctx, brandCSSPath)
	if err != nil {
		return nil, nil, err
	}
	s.files[brandCSSPath] = updateCSS(existing, "typography", generateTypographyCSS(brand.Typography))
	return &Action{Type: ActionCSS, File: brandCSSPath, Element: ElementTypography}, nil, nil
}

func (s *plan) applyIdentity(ctx context.Context, brand BrandView) (*Action, *Skip, error) {
	if brand.DisplayName == "" && brand.Tagline == "" {
		return nil, &Skip{Element: ElementIdentity, Reason: "no identity defined"}, nil
	}
	existing, err := s.read(ctx, manifestPath)
	if err != nil {
		return nil, nil, err
	}
	merged, err := mergeManifest(existing, brand)
	if err != nil {
		return nil, nil, err
	}
	s.files[manifestPath] = merged
	return &Action{Type: ActionJSON, File: manifestPath, Element: ElementIdentity}, nil, nil
}

// normalizeElements lower-cases and trims the requested elements, dropping
// empties. An empty request expands to AllElements (apply everything).
func normalizeElements(in []string) []string {
	if len(in) == 0 {
		return append([]string(nil), AllElements...)
	}
	out := make([]string, 0, len(in))
	for _, e := range in {
		if trimmed := strings.ToLower(strings.TrimSpace(e)); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), AllElements...)
	}
	return out
}
