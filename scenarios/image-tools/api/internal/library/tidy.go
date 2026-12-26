package library

import "context"

// Buckets use the shared perceptual hash of an oriented thumbnail. This finds
// visually similar files across encodings without a quadratic pairwise join.
// The owner reviews every suggestion and decides what to keep.
type TidyGroup struct {
	Reason string  `json:"reason"`
	Assets []Asset `json:"assets"`
}
type TidyPage struct {
	Groups []TidyGroup `json:"groups"`
	Next   string      `json:"next_cursor"`
}
type tidyCursor struct{ Reason, Hash, ID string }

func (r *SQLRepository) Tidy(ctx context.Context, owner, lib, cursor string, limit int) (TidyPage, error) {
	page := TidyPage{Groups: []TidyGroup{}}
	if err := r.requireOwnedLibrary(ctx, owner, lib); err != nil {
		return page, err
	}
	if limit <= 0 {
		limit = 60
	}
	limit = min(limit, maxPageSize)
	var anchor tidyCursor
	if !anchor.decode(cursor) {
		return page, ErrInvalidCursor
	}
	for _, reason := range []string{"similar", "blurry"} {
		if reason == "similar" && anchor.Reason == "blurry" {
			continue
		}
		matches, err := anchor.matches(ctx, r.read, owner, lib, reason, limit+1)
		if err != nil {
			return page, err
		}
		anchor = page.group(reason, matches[:min(len(matches), limit)], anchor)
		if len(matches) > limit {
			page.Next = encodeCatalogCursor(anchor)
			break
		}
		limit -= len(matches)
	}
	return page, nil
}

func (page *TidyPage) group(reason string, matches []Asset, anchor tidyCursor) tidyCursor {
	for i, a := range matches {
		if i == 0 || reason == "similar" && a.VisualHash != anchor.Hash {
			page.Groups = append(page.Groups, TidyGroup{Reason: reason})
		}
		group := &page.Groups[len(page.Groups)-1]
		group.Assets = append(group.Assets, a)
		anchor = tidyCursor{Reason: reason, ID: a.ID, Hash: a.VisualHash}
	}
	return anchor
}

func (c *tidyCursor) decode(raw string) bool {
	if raw == "" {
		return true
	}
	if !readCatalogCursor(raw, 683, c) {
		return false
	}
	return c.ID != "" && (c.Reason == "blurry" || c.Reason == "similar" && c.Hash != "")
}

func (anchor tidyCursor) matches(ctx context.Context, db SQLReader, owner, lib, reason string, limit int) ([]Asset, error) {
	query := selectMedia + " AND a.private=0 AND a.lifecycle_state='active'"
	args := []any{owner, lib}
	if reason == "similar" {
		query += ` AND a.visual_hash<>'' AND EXISTS(SELECT 1 FROM photo_asset b WHERE b.library_id=a.library_id AND b.visual_hash=a.visual_hash AND b.visual_hash<>'' AND b.lifecycle_state='active' AND b.private=0 AND b.id<>a.id)`
		if anchor.Reason == reason {
			query += " AND (a.visual_hash,a.id)>(?,?)"
			args = append(args, anchor.Hash, anchor.ID)
		}
		query += " ORDER BY a.visual_hash,a.id"
	} else {
		query += " AND a.sharpness<100"
		if anchor.Reason == reason {
			query += " AND a.id>?"
			args = append(args, anchor.ID)
		}
		query += " ORDER BY a.id"
	}
	return libraryRows(ctx, db, scanAsset, query+" LIMIT ?", append(args, limit)...)
}
