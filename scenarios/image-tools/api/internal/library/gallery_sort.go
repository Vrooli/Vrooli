package library

import (
	"strings"
	"time"
)

// The same key and direction drive ORDER BY and the exclusive page boundary.
// Equal timestamps, file sizes and paths always use the photo ID as a tie-break.
type galleryOrder struct {
	column     string
	descending bool
}

var galleryOrders = map[string]galleryOrder{
	"newest": {"a.imported_at", true}, "oldest": {"a.imported_at", false},
	"largest": {"a.size_bytes", true}, "smallest": {"a.size_bytes", false},
	"path_asc": {pathSQL, false}, "path_desc": {pathSQL, true},
	"capture_asc": {captureSQL, false}, "capture_desc": {captureSQL, true},
}

func normalizeAssetSort(order string) (string, error) {
	order = strings.ToLower(strings.TrimSpace(order))
	if order == "" {
		order = "newest"
	}
	if _, ok := galleryOrders[order]; !ok {
		return "", ErrInvalid
	}
	return order, nil
}

type galleryPage struct {
	order, scope string
}

func (p galleryPage) cursor(a Asset) string {
	c := assetCursor{ID: a.ID, Sort: p.order, Filter: p.scope, ImportedAt: a.ImportedAt.UTC().Format(timestampFormat), CaptureTimeUTC: a.CaptureTimeUTC, SizeBytes: a.SizeBytes}
	if galleryOrders[p.order].column == pathSQL {
		c.Path = a.RelativePath
	}
	return encodeCatalogCursor(c)
}

func (p galleryPage) accepts(c assetCursor) bool {
	// Cursors from before selectable sorting used the newest-first order.
	if c.Sort == "" {
		c.Sort = "newest"
	}
	return c.ID != "" && c.Filter == p.scope && c.Sort == p.order
}

func (o galleryOrder) anchor(c assetCursor) (any, bool) {
	switch o.column {
	case pathSQL:
		return c.Path, c.Path != ""
	case "a.size_bytes":
		return c.SizeBytes, c.SizeBytes > 0
	case captureSQL:
		// Preserve the indexed string exactly, including second-resolution metadata.
		_, err := time.Parse(time.RFC3339Nano, c.CaptureTimeUTC)
		return c.CaptureTimeUTC, err == nil
	default:
		_, err := time.Parse(timestampFormat, c.ImportedAt)
		return c.ImportedAt, err == nil
	}
}

func (p galleryPage) seek(q *galleryQuery, cursor string) error {
	order := galleryOrders[p.order]
	direction, operator := " ASC", ">"
	if order.descending {
		direction, operator = " DESC", "<"
	}
	if cursor != "" {
		var c assetCursor
		if !readCatalogCursor(cursor, 8192, &c) || !p.accepts(c) {
			return ErrInvalidCursor
		}
		value, ok := order.anchor(c)
		if !ok {
			return ErrInvalidCursor
		}
		q.where("("+order.column+",a.id)"+operator+"(?,?)", value, c.ID)
	}
	q.WriteString(" ORDER BY " + order.column + direction + ",a.id" + direction)
	return nil
}
