package prose

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
)

// Asset kinds. A chart is drawn from data; an image carries its own bytes.
const (
	AssetKindChart = "chart"
	AssetKindImage = "image"
)

// maxAssetBytes bounds one image asset. A document is a document; a figure that
// needs more than a couple of megabytes belongs in the scenario's asset store,
// not inside the record a caller reads back on every fetch.
const maxAssetBytes = 2 * 1024 * 1024

// allowedImageMediaTypes is the closed set a renderer knows how to inline. It is
// a list, not a free string, so an unsupported type fails here rather than
// silently producing a deliverable whose image does not show.
var allowedImageMediaTypes = map[string]bool{
	"image/png":     true,
	"image/jpeg":    true,
	"image/gif":     true,
	"image/webp":    true,
	"image/svg+xml": true,
}

var (
	ErrAssetKindUnsupported      = errors.New("asset_kind_unsupported")
	ErrAssetIDRequired           = errors.New("asset_id_required")
	ErrAssetNotFound             = errors.New("asset_not_found")
	ErrAssetChartEmpty           = errors.New("asset_chart_has_no_points")
	ErrAssetChartSeriesMissing   = errors.New("asset_chart_series_label_required")
	ErrAssetImageEmpty           = errors.New("asset_image_content_required")
	ErrAssetImageTooLarge        = errors.New("asset_image_too_large")
	ErrAssetMediaTypeUnsupported = errors.New("asset_media_type_unsupported")
)

// ValidateAsset normalises and checks one asset before it is stored. It is the
// single gate every path (create, add, re-render) passes through, so a bad
// asset is refused at the edge rather than discovered at render time.
func ValidateAsset(a Asset) (Asset, error) {
	a.ID = strings.TrimSpace(a.ID)
	a.Kind = strings.ToLower(strings.TrimSpace(a.Kind))
	a.Caption = strings.TrimSpace(a.Caption)
	a.Alt = strings.TrimSpace(a.Alt)
	a.MediaType = strings.ToLower(strings.TrimSpace(a.MediaType))
	switch a.Kind {
	case AssetKindChart:
		if a.Chart == nil {
			return Asset{}, fmt.Errorf("%w: chart kind requires a chart spec", ErrAssetChartEmpty)
		}
		if err := validateChart(a.Chart); err != nil {
			return Asset{}, err
		}
		// A chart is data; drawing is regenerated, so no bytes travel with it.
		a.Content = nil
		a.MediaType = ""
		a.SHA256 = ""
	case AssetKindImage:
		if len(a.Content) == 0 {
			return Asset{}, ErrAssetImageEmpty
		}
		if len(a.Content) > maxAssetBytes {
			return Asset{}, fmt.Errorf("%w: %d bytes exceeds %d", ErrAssetImageTooLarge, len(a.Content), maxAssetBytes)
		}
		if a.MediaType == "" {
			a.MediaType = "image/png"
		}
		if !allowedImageMediaTypes[a.MediaType] {
			return Asset{}, fmt.Errorf("%w: %s", ErrAssetMediaTypeUnsupported, a.MediaType)
		}
		// The digest is derived, never trusted from the caller, so drift is
		// detectable later.
		sum := sha256.Sum256(a.Content)
		a.SHA256 = hex.EncodeToString(sum[:])
		a.Chart = nil
	default:
		return Asset{}, fmt.Errorf("%w: %q", ErrAssetKindUnsupported, a.Kind)
	}
	if a.Source == "" {
		if a.Kind == AssetKindChart {
			a.Source = "generated:chart"
		} else {
			a.Source = "supplied:image"
		}
	}
	return a, nil
}

func validateChart(c *Chart) error {
	if len(c.Series) == 0 {
		return ErrAssetChartEmpty
	}
	points := 0
	for _, s := range c.Series {
		if strings.TrimSpace(s.Label) == "" {
			return ErrAssetChartSeriesMissing
		}
		points += len(s.Points)
	}
	if points == 0 {
		return ErrAssetChartEmpty
	}
	return nil
}

// UpsertAsset adds an asset or replaces the one with the same ID. Identity is
// the caller's, not a generated key, so a corrected chart lands on top of its
// draft instead of beside it.
func UpsertAsset(assets []Asset, a Asset) []Asset {
	for i := range assets {
		if assets[i].ID == a.ID {
			assets[i] = a
			return assets
		}
	}
	return append(assets, a)
}

// RemoveAsset drops the asset with id, reporting whether it was present.
func RemoveAsset(assets []Asset, id string) ([]Asset, bool) {
	for i := range assets {
		if assets[i].ID == id {
			return append(assets[:i], assets[i+1:]...), true
		}
	}
	return assets, false
}

// chartPalette is a fixed, colour-blind-safe-enough palette. It is fixed so the
// same chart always looks the same, which is what makes a figure reproducible.
var chartPalette = []string{"#3b82f6", "#ef4444", "#10b981", "#f59e0b", "#8b5cf6", "#ec4899"}

// ChartSVG draws a chart spec as a self-contained SVG string. It is pure and
// deterministic: no fonts, no external files, no randomness. Two calls with the
// same spec produce byte-identical output.
func ChartSVG(c Chart) string {
	const (
		width, height = 720.0, 420.0
		padLeft       = 64.0
		padRight      = 24.0
		padTop        = 48.0
		padBottom     = 96.0
	)
	plotW := width - padLeft - padRight
	plotH := height - padTop - padBottom

	// Category axis: labels are unioned across series in first-seen order so a
	// grouped chart lines every series' bar up under the same category.
	var categories []string
	categoryIndex := map[string]int{}
	for _, s := range c.Series {
		for _, p := range s.Points {
			if _, ok := categoryIndex[p.Label]; !ok {
				categoryIndex[p.Label] = len(categories)
				categories = append(categories, p.Label)
			}
		}
	}
	if len(categories) == 0 {
		categories = []string{""}
	}

	max := 0.0
	for _, s := range c.Series {
		for _, p := range s.Points {
			if p.Value > max {
				max = p.Value
			}
		}
	}
	if max <= 0 {
		max = 1
	}

	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `)
	b.WriteString(fmtNum(width))
	b.WriteString(" ")
	b.WriteString(fmtNum(height))
	b.WriteString(`" width="`)
	b.WriteString(fmtNum(width))
	b.WriteString(`" height="`)
	b.WriteString(fmtNum(height))
	b.WriteString(`" font-family="-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif" role="img">`)

	if strings.TrimSpace(c.Title) != "" {
		b.WriteString(`<text x="`)
		b.WriteString(fmtNum(width / 2))
		b.WriteString(`" y="26" text-anchor="middle" font-size="18" font-weight="600" fill="#111827">`)
		b.WriteString(html.EscapeString(c.Title))
		b.WriteString(`</text>`)
	}

	// Horizontal gridlines at 0/25/50/75/100% with value labels.
	for i := 0; i <= 4; i++ {
		frac := float64(i) / 4
		y := padTop + plotH - frac*plotH
		b.WriteString(`<line x1="`)
		b.WriteString(fmtNum(padLeft))
		b.WriteString(`" y1="`)
		b.WriteString(fmtNum(y))
		b.WriteString(`" x2="`)
		b.WriteString(fmtNum(padLeft + plotW))
		b.WriteString(`" y2="`)
		b.WriteString(fmtNum(y))
		b.WriteString(`" stroke="#e5e7eb" stroke-width="1"/>`)
		b.WriteString(`<text x="`)
		b.WriteString(fmtNum(padLeft - 8))
		b.WriteString(`" y="`)
		b.WriteString(fmtNum(y + 4))
		b.WriteString(`" text-anchor="end" font-size="11" fill="#6b7280">`)
		b.WriteString(fmtNum(max * frac))
		b.WriteString(`</text>`)
	}

	// Axes.
	b.WriteString(`<line x1="`)
	b.WriteString(fmtNum(padLeft))
	b.WriteString(`" y1="`)
	b.WriteString(fmtNum(padTop))
	b.WriteString(`" x2="`)
	b.WriteString(fmtNum(padLeft))
	b.WriteString(`" y2="`)
	b.WriteString(fmtNum(padTop + plotH))
	b.WriteString(`" stroke="#9ca3af" stroke-width="1.5"/>`)
	b.WriteString(`<line x1="`)
	b.WriteString(fmtNum(padLeft))
	b.WriteString(`" y1="`)
	b.WriteString(fmtNum(padTop + plotH))
	b.WriteString(`" x2="`)
	b.WriteString(fmtNum(padLeft + plotW))
	b.WriteString(`" y2="`)
	b.WriteString(fmtNum(padTop + plotH))
	b.WriteString(`" stroke="#9ca3af" stroke-width="1.5"/>`)

	// Grouped bars.
	seriesCount := len(c.Series)
	slot := plotW / float64(len(categories))
	groupW := slot * 0.7
	barW := groupW / float64(seriesCount)
	for ci, cat := range categories {
		groupX := padLeft + slot*float64(ci) + (slot-groupW)/2
		for si, s := range c.Series {
			val, ok := valueFor(s, cat, categoryIndex)
			if !ok {
				continue
			}
			barH := (val / max) * plotH
			if barH < 0 {
				barH = 0
			}
			x := groupX + float64(si)*barW
			y := padTop + plotH - barH
			b.WriteString(`<rect x="`)
			b.WriteString(fmtNum(x))
			b.WriteString(`" y="`)
			b.WriteString(fmtNum(y))
			b.WriteString(`" width="`)
			b.WriteString(fmtNum(barW))
			b.WriteString(`" height="`)
			b.WriteString(fmtNum(barH))
			b.WriteString(`" fill="`)
			b.WriteString(chartPalette[si%len(chartPalette)])
			b.WriteString(`"/>`)
		}
		labelX := padLeft + slot*float64(ci) + slot/2
		b.WriteString(`<text x="`)
		b.WriteString(fmtNum(labelX))
		b.WriteString(`" y="`)
		b.WriteString(fmtNum(padTop + plotH + 20))
		b.WriteString(`" text-anchor="end" font-size="12" fill="#374151" transform="rotate(-35 `)
		b.WriteString(fmtNum(labelX))
		b.WriteString(" ")
		b.WriteString(fmtNum(padTop + plotH + 20))
		b.WriteString(`)">`)
		b.WriteString(html.EscapeString(cat))
		b.WriteString(`</text>`)
	}

	// Axis titles.
	if strings.TrimSpace(c.XLabel) != "" {
		b.WriteString(`<text x="`)
		b.WriteString(fmtNum(padLeft + plotW/2))
		b.WriteString(`" y="`)
		b.WriteString(fmtNum(height - 6))
		b.WriteString(`" text-anchor="middle" font-size="12" fill="#6b7280">`)
		b.WriteString(html.EscapeString(c.XLabel))
		b.WriteString(`</text>`)
	}
	if strings.TrimSpace(c.YLabel) != "" {
		b.WriteString(`<text x="16" y="`)
		b.WriteString(fmtNum(padTop + plotH/2))
		b.WriteString(`" text-anchor="middle" font-size="12" fill="#6b7280" transform="rotate(-90 16 `)
		b.WriteString(fmtNum(padTop + plotH/2))
		b.WriteString(`)">`)
		b.WriteString(html.EscapeString(c.YLabel))
		b.WriteString(`</text>`)
	}

	// Legend, one entry per series, along the bottom.
	if seriesCount > 1 {
		b.WriteString(`<g font-size="12" fill="#374151">`)
		x := padLeft
		legendY := padTop + plotH + 56
		for si, s := range c.Series {
			b.WriteString(`<rect x="`)
			b.WriteString(fmtNum(x))
			b.WriteString(`" y="`)
			b.WriteString(fmtNum(legendY - 9))
			b.WriteString(`" width="10" height="10" fill="`)
			b.WriteString(chartPalette[si%len(chartPalette)])
			b.WriteString(`"/>`)
			b.WriteString(`<text x="`)
			b.WriteString(fmtNum(x + 15))
			b.WriteString(`" y="`)
			b.WriteString(fmtNum(legendY))
			b.WriteString(`">`)
			b.WriteString(html.EscapeString(s.Label))
			b.WriteString(`</text>`)
			x += 15 + float64(len(s.Label))*7 + 18
		}
		b.WriteString(`</g>`)
	}

	b.WriteString(`</svg>`)
	return b.String()
}

func valueFor(s ChartSeries, cat string, index map[string]int) (float64, bool) {
	for _, p := range s.Points {
		if p.Label == cat {
			return p.Value, true
		}
	}
	return 0, false
}

// fmtNum renders a float the same way everywhere, trimming trailing zeros so two
// runs of the same spec produce the same bytes.
func fmtNum(v float64) string {
	if math.Abs(v-math.Round(v)) < 1e-9 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	return strconv.FormatFloat(v, 'f', 2, 64)
}
