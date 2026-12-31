package candidates

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"brand-manager/internal/assets"

	"brand-manager/internal/render"
)

// conceptPrompt writes the render prompt for one concept. Without a reference it
// describes a finished icon in the brand's container palette. With a reference
// it asks for the reference's rendering with only the subject changed, which is
// how a product line stays one family.
func conceptPrompt(info BrandInfo, brief, concept string, withReference bool) string {
	name := strings.TrimSpace(info.Name)
	if name == "" {
		name = "the product"
	}
	about := strings.TrimSpace(brief)
	if about == "" {
		about = strings.TrimSpace(info.Description)
	}
	if about != "" {
		about = " Product: " + strings.TrimSuffix(about, ".") + "."
	}
	subject := strings.TrimSpace(concept)
	if subject == "" {
		subject = "a distinctive symbol for " + name
	}
	accent := firstNonEmpty(info.Style.AccentColor, "#22d3ee")
	if withReference {
		return fmt.Sprintf("Create a new app icon for %s that belongs to the same product family as the reference icon.%s "+
			"Keep everything about the reference's style: the same rounded-square tile and dark gradient, the same framing and margins, "+
			"the same luminous line weight, the same %s accent colour, the same level of polish. "+
			"Change only the subject, which is: %s. The subject must be a different thing from the reference's subject, not a variation of it. "+
			"Draw it as clean flat line art: solid crisp shapes, uniform stroke weight, and solid star shapes with no glow halo, no blur and no scattered sparkle. "+
			"The tile is a flat dark gradient filling the whole image edge to edge, with no bevel, no 3D button effect, no rim highlight, no inner border and no drop shadow. "+
			"Centre the subject and let it fill the tile with even margins on all four sides. "+
			"No text, no letters, no watermark, no mouse pointer.", name, about, accent, subject)
	}
	top := firstNonEmpty(info.Style.BackgroundTop, "#15243c")
	bottom := firstNonEmpty(info.Style.BackgroundBottom, "#0b1728")
	return fmt.Sprintf("A finished, premium app icon for %s.%s Subject: %s. "+
		"Render the subject centred on a rounded-square tile with a smooth dark gradient from %s to %s, "+
		"drawn in luminous white with %s accents: clean flat line art with solid crisp shapes, uniform stroke weight, "+
		"and solid star shapes with no glow halo, no blur and no scattered sparkle. "+
		"The tile fills the whole image edge to edge, with no bevel, no 3D button effect, no rim highlight, no inner border and no drop shadow. "+
		"Balance it with even margins on all four sides so it reads at small sizes. "+
		"No text, no letters, no watermark, no mouse pointer, nothing outside the tile.", name, about, subject, top, bottom, accent)
}

// brandInfo resolves a brand's prompt and style context, best effort: an
// unknown brand or a missing context yields just the id.
func (s *Service) brandInfo(ctx context.Context, brandID string) BrandInfo {
	if s.brands == nil {
		return BrandInfo{ID: brandID}
	}
	info, err := s.brands.Resolve(ctx, brandID)
	if err != nil {
		return BrandInfo{ID: brandID}
	}
	return info
}

// styleReference returns the raster the concepts are conditioned on, with a note
// recorded on each candidate, or nil when explore has no reference.
func (s *Service) styleReference(ctx context.Context, in ExploreInput) ([]byte, string, error) {
	if ref := strings.TrimSpace(in.StyleReferenceBrand); ref != "" {
		if s.brands == nil {
			return nil, "", errors.New("candidates: style references need the brand context")
		}
		info, err := s.brands.Resolve(ctx, ref)
		if err != nil {
			return nil, "", fmt.Errorf("candidates: style reference brand %q: %w", ref, err)
		}
		png, err := s.brandReference(ctx, info)
		if err != nil {
			return nil, "", fmt.Errorf("candidates: style reference brand %q: %w", ref, err)
		}
		return png, "style reference: " + info.Name + "'s approved mark", nil
	}
	if id := strings.TrimSpace(in.StyleReferenceAssetID); id != "" {
		content, err := s.assets.Download(ctx, id)
		if err != nil {
			return nil, "", fmt.Errorf("candidates: style reference asset %q: %w", id, err)
		}
		png, err := s.rasterIfVector(ctx, content, render.Style{})
		if err != nil {
			return nil, "", fmt.Errorf("candidates: style reference asset %q: %w", id, err)
		}
		return png, "style reference: asset " + id, nil
	}
	return nil, "", nil
}

// brandReference returns the truest raster of a brand's approved look: the
// nearest raster ancestor of its picked candidate (the rendered concept the
// vector was traced from), else the picked mark composed in the brand's
// container style and rasterized.
func (s *Service) brandReference(ctx context.Context, info BrandInfo) ([]byte, error) {
	picked, err := s.store.List(ctx, info.ID, StatusPicked, 1, 0)
	if err != nil {
		return nil, err
	}
	if len(picked) > 0 {
		cur := picked[0]
		for depth := 0; depth < 8; depth++ {
			if !isVector(cur.MediaType) {
				if content, derr := s.assets.Download(ctx, cur.AssetID); derr == nil {
					return content.Bytes, nil
				}
				break
			}
			if cur.ParentID == "" {
				break
			}
			parent, perr := s.store.Get(ctx, cur.ParentID)
			if perr != nil {
				break
			}
			cur = parent
		}
	}
	if strings.TrimSpace(info.MarkAssetID) == "" {
		return nil, ErrNoReferenceMark
	}
	mark, err := s.assets.Download(ctx, info.MarkAssetID)
	if err != nil {
		return nil, err
	}
	return s.rasterIfVector(ctx, mark, info.Style)
}

// rasterIfVector returns raster bytes unchanged and renders an SVG at
// referenceEdge, composed in style when a style is given.
func (s *Service) rasterIfVector(ctx context.Context, content assets.Content, style render.Style) ([]byte, error) {
	if !isVector(content.MimeType) {
		return content.Bytes, nil
	}
	svg := content.Bytes
	if style.BackgroundTop != "" {
		composed, err := render.Compose(svg, nil, style, render.Rounded, referenceEdge, false)
		if err != nil {
			return nil, err
		}
		svg = composed
	}
	return s.backend.Rasterize(ctx, svg, referenceEdge, referenceEdge, "")
}
