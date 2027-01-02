package candidates

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"brand-manager/internal/generation"

	"github.com/google/uuid"
)

const (
	maxConcepts   = 8
	maxVariations = 4
	// exploreConcurrency bounds parallel generations in one explore round. Cloud
	// jobs run on image-tools' network lane, so a round costs about one job's
	// latency instead of the sum of every job.
	exploreConcurrency = 4
	// exploreBudget bounds one explore round once it is detached from the
	// caller's request.
	exploreBudget = 2 * time.Hour
	// conceptEdge is the square size concepts are rendered at.
	conceptEdge = 1024
	// referenceEdge is the square size a vector style reference is rendered at.
	referenceEdge = 1024
)

// OpenRouter roles for explore and refine. Concepts are rendered by an
// illustration model and traced to a vector at pick. The vector role draws flat
// geometric marks that look unfinished next to a rendered concept, so it is used
// only when a caller asks for a deliberately flat direction (PreferVector).
const (
	roleConcept   = "image.generate.default"
	roleReference = "image.edit.default"
	roleVector    = "image.vector.default"
)

// Explore renders every concept × variation as a proposed candidate. Concepts
// render in parallel on a context detached from the caller, and each candidate is
// stored the moment its image lands, so a dropped client connection loses no
// generation already paid for. A style reference (another brand's approved mark,
// or an asset) makes every concept match that reference's rendering.
func (s *Service) Explore(ctx context.Context, in ExploreInput) ([]Candidate, []string, error) {
	if strings.TrimSpace(in.BrandID) == "" {
		return nil, nil, InvalidRequest("candidates: brand_id is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	info := BrandInfo{ID: strings.TrimSpace(in.BrandID)}
	if s.brands != nil {
		resolved, err := s.brands.Resolve(ctx, info.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("candidates: resolve target: %w", err)
		}
		info = resolved
	}
	in.BrandID = info.ID
	reference, referenceNote, err := s.styleReference(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	role := exploreRole(in, reference != nil)
	if !generation.BrandImageAllowBYOK(in.AllowBYOK, in.FallbackPolicy) && strings.TrimSpace(in.QualityPolicy) == "" {
		// Balanced lets Image Tools prioritize installed models and local results.
		// Explicit quality requests can still acquire a higher-ranked model.
		in.QualityPolicy = "balanced"
	}

	// Detach only accepted rounds. A cancelled preflight must never start a job.
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), exploreBudget)
	defer cancel()

	slots := explorationSlots(in)
	sem := make(chan struct{}, exploreConcurrency)
	var wg sync.WaitGroup
	for _, sl := range slots {
		wg.Add(1)
		go func(sl *exploreSlot) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			sl.result = s.exploreOne(work, in, info, reference, referenceNote, role, sl.concept, sl.variation)
		}(sl)
	}
	wg.Wait()

	return collectExploration(slots)
}

type exploreSlot struct {
	concept   string
	variation int
	result    exploreResult
}

func explorationSlots(in ExploreInput) []*exploreSlot {
	concepts := in.Concepts
	if len(concepts) == 0 {
		concepts = []string{""}
	}
	if len(concepts) > maxConcepts {
		concepts = concepts[:maxConcepts]
	}
	variations := in.Variations
	if variations <= 0 {
		variations = 1
	}
	if variations > maxVariations {
		variations = maxVariations
	}

	var slots []*exploreSlot
	for _, concept := range concepts {
		for v := 1; v <= variations; v++ {
			slots = append(slots, &exploreSlot{concept: concept, variation: v})
		}
	}
	return slots
}

func collectExploration(slots []*exploreSlot) ([]Candidate, []string, error) {
	var out []Candidate
	var warnings []string
	var storeErr error
	for _, sl := range slots {
		warnings = append(warnings, sl.result.warnings...)
		switch {
		case sl.result.storeErr != nil:
			if storeErr == nil {
				storeErr = sl.result.storeErr
			}
		case sl.result.genErr != nil:
			warnings = append(warnings, fmt.Sprintf("concept %q variation %d: %v", sl.concept, sl.variation, generation.ImageFailureMessage(sl.result.genErr)))
		default:
			out = append(out, sl.result.cand)
		}
	}
	return out, dedupeStrings(warnings), storeErr
}

// exploreResult is one concept × variation outcome. A generation error becomes a
// warning; a storage error fails the round.
type exploreResult struct {
	cand     Candidate
	warnings []string
	genErr   error
	storeErr error
}

func (s *Service) exploreOne(ctx context.Context, in ExploreInput, info BrandInfo, reference []byte, referenceNote string, role, concept string, variation int) exploreResult {
	prompt := conceptPrompt(info, in.Brief, concept, reference != nil)
	if in.AllowLetters {
		prompt = strings.Replace(prompt, "No text, no letters, no watermark", "No watermark", 1)
	}
	seed := int64(uuid.New().ID())
	var (
		output generation.ImageOutput

		genErr error
	)
	// One submission per slot. Local models ignore cloud roles, and a lost
	// acknowledgement does not mean a durable job failed to start.
	if reference != nil {
		output, genErr = s.backend.Edit(ctx, generation.ImageEditRequest{
			Source:         reference,
			Instruction:    prompt,
			OpenRouterRole: role,
			Seed:           seed,
			AllowBYOK:      generation.BrandImageAllowBYOK(in.AllowBYOK, in.FallbackPolicy),
			QualityPolicy:  generation.BrandImageQualityPolicy(in.QualityPolicy),
			FallbackPolicy: generation.BrandImageFallbackPolicy(in.AllowBYOK, in.FallbackPolicy),
		})
	} else {
		output, genErr = s.backend.Generate(ctx, generation.ImageGenerateRequest{
			Prompt:         prompt,
			Width:          conceptEdge,
			Height:         conceptEdge,
			OpenRouterRole: role,
			Seed:           seed,
			AllowBYOK:      generation.BrandImageAllowBYOK(in.AllowBYOK, in.FallbackPolicy),
			QualityPolicy:  generation.BrandImageQualityPolicy(in.QualityPolicy),
			FallbackPolicy: generation.BrandImageFallbackPolicy(in.AllowBYOK, in.FallbackPolicy),
		})
	}
	if genErr != nil {
		return exploreResult{genErr: genErr}
	}
	warnings := append([]string(nil), output.Warnings...)
	if strings.HasPrefix(output.Tier, "local") {
		warnings = append(warnings, fmt.Sprintf("concept %q variation %d rendered on the local model %s, which ignores the logo role; allow the cloud tier for concept-quality renders", concept, variation, output.ModelID))
	}
	asset, err := s.storeOutput(ctx, in.BrandID, output)
	if err != nil {
		return exploreResult{warnings: warnings, storeErr: err}
	}
	label := strings.TrimSpace(concept)
	if label == "" {
		label = "open concept"
	}
	cand, err := s.store.Create(ctx, Candidate{
		BrandID:   in.BrandID,
		AssetID:   asset.ID,
		MediaType: output.MimeType,
		Concept:   label,
		Prompt:    prompt,
		Role:      role,
		Seed:      seed,
		Model:     output.ModelID,
		Origin:    OriginGenerated,
		Status:    StatusProposed,
		Note:      referenceNote,
	})
	if err != nil {
		return exploreResult{warnings: warnings, storeErr: err}
	}
	return exploreResult{cand: cand, warnings: warnings}
}

func exploreRole(in ExploreInput, hasReference bool) string {
	if role := strings.TrimSpace(in.Role); role != "" {
		return role
	}
	if hasReference {
		return roleReference
	}
	if in.PreferVector {
		return roleVector
	}
	return roleConcept
}
