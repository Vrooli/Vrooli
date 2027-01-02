package candidates

import (
	"context"

	"brand-manager/internal/generation"

	"brand-manager/internal/render"
)

// Refine derives a new proposed candidate from a parent without mutating it.
func (s *Service) Refine(ctx context.Context, candidateID string, action RefineAction) (Candidate, error) {
	parent, err := s.store.Get(ctx, candidateID)
	if err != nil {
		return Candidate{}, err
	}
	content, err := s.assets.Download(ctx, parent.AssetID)
	if err != nil {
		return Candidate{}, err
	}

	if action.Vectorize != nil {
		return s.traceChild(ctx, parent, content.Bytes, *action.Vectorize, "")
	}

	// The editor paints masks over a 1024px raster for vector originals.
	source, err := s.rasterIfVector(ctx, content, render.Style{})
	if err != nil {
		return Candidate{}, err
	}
	return s.refineRaster(ctx, parent, source, action)
}

func (s *Service) traceChild(ctx context.Context, parent Candidate, source []byte, options VectorizeOptions, note string) (Candidate, error) {
	svg, err := s.backend.Vectorize(ctx, source, options)
	if err != nil {
		return Candidate{}, err
	}
	asset, err := s.storeAsset(ctx, parent.BrandID, svg, "image/svg+xml", "svg")
	if err != nil {
		return Candidate{}, err
	}
	return s.store.Create(ctx, childCandidate(parent, asset, OriginVectorized, note))
}

func (s *Service) refineRaster(ctx context.Context, parent Candidate, source []byte, action RefineAction) (Candidate, error) {
	var (
		out    generation.ImageOutput
		origin Origin
		note   string
		err    error
	)
	switch {
	case action.MaskAssetID != "":
		mask, errDownload := s.assets.Download(ctx, action.MaskAssetID)
		if errDownload != nil {
			return Candidate{}, errDownload
		}
		origin = OriginObjectRemoved
		out, err = s.backend.RemoveObject(ctx, source, mask.Bytes)
	case action.RemoveBackground:
		origin = OriginBackgroundRemoved
		out, err = s.backend.RemoveBackground(ctx, generation.ImageRemoveBackgroundRequest{Source: source})
	case action.Instruction != "":
		origin, note = OriginEdited, action.Instruction
		out, err = s.backend.Edit(ctx, generation.ImageEditRequest{
			Source:         source,
			Instruction:    action.Instruction,
			OpenRouterRole: roleReference,
			AllowBYOK:      false,
			QualityPolicy:  generation.BrandImageQualityPolicy(""),
			FallbackPolicy: "local_only",
		})
	default:
		return Candidate{}, InvalidRequest("candidates: refine requires an instruction, mask, background removal or vectorize")
	}
	if err != nil {
		return Candidate{}, err
	}
	asset, err := s.storeOutput(ctx, parent.BrandID, out)
	if err != nil {
		return Candidate{}, err
	}
	return s.store.Create(ctx, childCandidate(parent, asset, origin, note))
}

// Pick promotes a candidate to the brand's canonical mark. A raster pick is
// vectorized first and the VECTORIZED child is the one actually picked.
func (s *Service) Pick(ctx context.Context, candidateID string) (Candidate, string, bool, error) {
	cand, err := s.store.Get(ctx, candidateID)
	if err != nil {
		return Candidate{}, "", false, err
	}
	if cand.Status != StatusPicked {
		if err := cand.TransitionStatus(StatusPicked); err != nil {
			return Candidate{}, "", false, err
		}
	}
	vectorized := false
	if !isVector(cand.MediaType) {
		content, derr := s.assets.Download(ctx, cand.AssetID)
		if derr != nil {
			return Candidate{}, "", false, derr
		}
		opts := markVectorizeOptions(s.markColors(ctx, cand.BrandID))
		cand, err = s.traceChild(ctx, cand, content.Bytes, opts, "auto-vectorized on pick")
		if err != nil {
			return Candidate{}, "", false, err
		}
		vectorized = true
	}

	picked, err := s.store.Pick(ctx, cand.ID)
	if err != nil {
		return Candidate{}, "", false, err
	}
	return picked, cand.AssetID, vectorized, nil
}

// markVectorizeOptions are the trace settings a picked mark is vectorized with.
// image-tools' own defaults (4 colours, min-area 40, tolerance 0.8) shattered a
// glowing star field into specks and dropped the thin constellation lines:
// measured on Rigel, the accent layer traced as 68 contours of which 57 were
// fragments under 20px. Three colours with white and the accent pinned, a 60px
// minimum area and a 0.25px tolerance trace the same mark as 11 clean contours
// with no fragments, and the thin lines survive.
func markVectorizeOptions(keep []string) VectorizeOptions {
	return VectorizeOptions{
		Colors:                     3,
		KeepColors:                 keep,
		DropBackgroundLayers:       true,
		ClipToLargestRoundedRegion: true,
		TolerancePx:                0.25,
		Smoothing:                  true,
		MinAreaPx:                  60,
	}
}

// markColors are the colours a raster pick's vectorize keeps: white line art and
// the brand's container accent.
func (s *Service) markColors(ctx context.Context, brandID string) []string {
	info := s.brandInfo(ctx, brandID)
	return []string{"#ffffff", firstNonEmpty(info.Style.AccentColor, "#22d3ee")}
}
