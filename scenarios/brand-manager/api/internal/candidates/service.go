package candidates

import (
	"context"
	"strings"

	"brand-manager/internal/assets"
	"brand-manager/internal/generation"

	"brand-manager/internal/render"

	"github.com/google/uuid"
)

// AssetStore stores and reads brand assets (satisfied by assets.Service).
type AssetStore interface {
	Upload(ctx context.Context, in assets.UploadInput) (assets.Asset, error)
	Download(ctx context.Context, id string) (assets.Content, error)
}

// Backend is the image-tools surface candidates needs (satisfied by
// imagetools.Client).
type Backend interface {
	Generate(ctx context.Context, req generation.ImageGenerateRequest) (generation.ImageOutput, error)
	Edit(ctx context.Context, req generation.ImageEditRequest) (generation.ImageOutput, error)
	RemoveBackground(ctx context.Context, req generation.ImageRemoveBackgroundRequest) (generation.ImageOutput, error)
	Vectorize(ctx context.Context, src []byte, opts VectorizeOptions) ([]byte, error)
	RemoveObject(ctx context.Context, src, mask []byte) (generation.ImageOutput, error)
	Rasterize(ctx context.Context, svg []byte, width, height int, background string) ([]byte, error)
}

// BrandInfo is what candidates needs to know about a brand: its name and
// description for prompts, its picked mark for style references, and its
// container style for rendering a reference and choosing pick colours.
type BrandInfo struct {
	ID          string
	Name        string
	Description string
	MarkAssetID string
	Style       render.Style
}

// BrandContext resolves a brand by id or slug (wired to the brands and styles
// services).
type BrandContext interface {
	Resolve(ctx context.Context, ref string) (BrandInfo, error)
}

// Service is the candidates application layer.
type Service struct {
	store   Store
	assets  AssetStore
	backend Backend
	brands  BrandContext
}

// NewService constructs the candidates service. brands may be nil: explore then
// writes a generic prompt and style references are unavailable.
func NewService(store Store, assetStore AssetStore, backend Backend, brands BrandContext) *Service {
	return &Service{store: store, assets: assetStore, backend: backend, brands: brands}
}

// Import adopts an existing asset as a proposed candidate. It is idempotent per
// (brand, asset): importing the same image again returns the existing candidate
// instead of a second record for it.
func (s *Service) Import(ctx context.Context, brandID, assetID, concept, parentID, note string) (Candidate, error) {
	if strings.TrimSpace(brandID) == "" || strings.TrimSpace(assetID) == "" {
		return Candidate{}, InvalidRequest("candidates: brand_id and asset_id are required")
	}
	content, err := s.assets.Download(ctx, assetID)
	if err != nil {
		return Candidate{}, err
	}
	existing, found, err := s.store.FindByAsset(ctx, brandID, assetID)
	if err != nil {
		return Candidate{}, err
	}
	if found {
		return existing, nil
	}
	return s.store.Create(ctx, Candidate{
		BrandID:   brandID,
		AssetID:   assetID,
		MediaType: content.MimeType,
		Concept:   concept,
		Origin:    OriginImported,
		ParentID:  parentID,
		Status:    StatusProposed,
		Note:      note,
	})
}

// List returns the brand's candidates.
func (s *Service) List(ctx context.Context, brandID string, status Status, limit, offset int) ([]Candidate, error) {
	return s.store.List(ctx, brandID, status, limit, offset)
}

// Get returns one candidate.
func (s *Service) Get(ctx context.Context, id string) (Candidate, error) {
	return s.store.Get(ctx, id)
}

// Reject marks a candidate rejected.
func (s *Service) Reject(ctx context.Context, id, note string) (Candidate, error) {
	candidate, err := s.store.Get(ctx, id)
	if err != nil {
		return Candidate{}, err
	}
	if err := candidate.TransitionStatus(StatusRejected); err != nil {
		return Candidate{}, err
	}
	return s.store.TransitionStatus(ctx, id, StatusProposed, StatusRejected, note)
}

// Restore returns a rejected/superseded candidate to proposed.
func (s *Service) Restore(ctx context.Context, id string) (Candidate, error) {
	candidate, err := s.store.Get(ctx, id)
	if err != nil {
		return Candidate{}, err
	}
	expected := candidate.Status
	if err := candidate.TransitionStatus(StatusProposed); err != nil {
		return Candidate{}, err
	}
	return s.store.TransitionStatus(ctx, id, expected, StatusProposed, "")
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func (s *Service) storeOutput(ctx context.Context, brandID string, out generation.ImageOutput) (assets.Asset, error) {
	ext := extForMime(out.MimeType)
	filename := "candidate-" + uuid.NewString()[:8] + "." + ext
	return s.assets.Upload(ctx, assets.UploadInput{BrandID: brandID, Filename: filename, MimeType: out.MimeType, Content: out.Data})
}

func (s *Service) storeAsset(ctx context.Context, brandID string, data []byte, mime, ext string) (assets.Asset, error) {
	filename := "candidate-" + uuid.NewString()[:8] + "." + ext
	return s.assets.Upload(ctx, assets.UploadInput{BrandID: brandID, Filename: filename, MimeType: mime, Content: data})
}

func childCandidate(parent Candidate, asset assets.Asset, origin Origin, note string) Candidate {
	return Candidate{
		BrandID:   parent.BrandID,
		AssetID:   asset.ID,
		MediaType: asset.MimeType,
		Concept:   parent.Concept,
		Prompt:    parent.Prompt,
		Role:      parent.Role,
		Model:     parent.Model,
		Origin:    origin,
		ParentID:  parent.ID,
		Status:    StatusProposed,
		Note:      note,
	}
}

func isVector(mediaType string) bool {
	m := strings.ToLower(mediaType)
	return strings.Contains(m, "svg")
}

func extForMime(mime string) string {
	switch strings.ToLower(mime) {
	case "image/svg+xml":
		return "svg"
	case "image/jpeg":
		return "jpg"
	case "image/webp":
		return "webp"
	default:
		return "png"
	}
}
