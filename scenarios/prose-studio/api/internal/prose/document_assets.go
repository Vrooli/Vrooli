package prose

import (
	"context"
	"fmt"
	"strings"
)

// AddDocumentAsset stores or replaces one supplemental figure on a document. It
// is the write an agent (or a UI) uses to attach a chart it drew from the
// document's figures, or an image it generated alongside it, without rewriting
// the document record by hand.
func (s *Service) AddDocumentAsset(ctx context.Context, documentID string, a Asset) (Document, error) {
	if strings.TrimSpace(documentID) == "" {
		return Document{}, ErrDocumentIDRequired
	}
	validated, err := ValidateAsset(a)
	if err != nil {
		return Document{}, err
	}
	release, err := s.beginDocumentWrite(documentID)
	if err != nil {
		return Document{}, err
	}
	defer release()
	doc, err := s.GetDocument(ctx, documentID)
	if err != nil {
		return Document{}, err
	}
	if validated.ID == "" {
		validated.ID = nextAssetID(doc.Assets, validated)
	}
	doc.Assets = UpsertAsset(doc.Assets, validated)
	if err := s.saveJSON(ctx, "prose_documents", doc.ID, doc); err != nil {
		return Document{}, err
	}
	return doc, nil
}

// RemoveDocumentAsset drops one figure and reports the document without it. A
// missing id is a refusal, not a silent success, so a caller that mistyped an
// identifier learns it did nothing.
func (s *Service) RemoveDocumentAsset(ctx context.Context, documentID, assetID string) (Document, error) {
	if strings.TrimSpace(documentID) == "" {
		return Document{}, ErrDocumentIDRequired
	}
	if strings.TrimSpace(assetID) == "" {
		return Document{}, ErrAssetIDRequired
	}
	release, err := s.beginDocumentWrite(documentID)
	if err != nil {
		return Document{}, err
	}
	defer release()
	doc, err := s.GetDocument(ctx, documentID)
	if err != nil {
		return Document{}, err
	}
	assets, found := RemoveAsset(doc.Assets, assetID)
	if !found {
		return Document{}, fmt.Errorf("%w: %s", ErrAssetNotFound, assetID)
	}
	doc.Assets = assets
	if err := s.saveJSON(ctx, "prose_documents", doc.ID, doc); err != nil {
		return Document{}, err
	}
	return doc, nil
}

// nextAssetID derives a stable, human-readable id when a caller supplies none:
// a slug of the caption, disambiguated if that slug is already taken.
func nextAssetID(existing []Asset, a Asset) string {
	base := assetSlug(a.Caption)
	if base == "" {
		base = a.Kind
	}
	if base == "" {
		base = "asset"
	}
	taken := map[string]bool{}
	for _, e := range existing {
		taken[e.ID] = true
	}
	if !taken[base] {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if !taken[candidate] {
			return candidate
		}
	}
}

func assetSlug(value string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(value) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}
