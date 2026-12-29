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
		if err := prepareImageAsset(&a); err != nil {
			return Asset{}, err
		}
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

func prepareImageAsset(a *Asset) error {
	if len(a.Content) == 0 {
		return ErrAssetImageEmpty
	}
	if len(a.Content) > maxAssetBytes {
		return fmt.Errorf("%w: %d bytes exceeds %d", ErrAssetImageTooLarge, len(a.Content), maxAssetBytes)
	}
	if a.MediaType == "" {
		a.MediaType = "image/png"
	}
	if !allowedImageMediaTypes[a.MediaType] {
		return fmt.Errorf("%w: %s", ErrAssetMediaTypeUnsupported, a.MediaType)
	}
	// The digest is derived, never trusted from the caller, so drift is
	// detectable later.
	sum := sha256.Sum256(a.Content)
	a.SHA256 = hex.EncodeToString(sum[:])
	a.Chart = nil
	return nil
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
	categories, ceiling := chartScale(c)
	b := new(strings.Builder)
	fmt.Fprintf(b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s" width="%s" height="%s" font-family="-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif" role="img">`, fmtNum(chartWidth), fmtNum(chartHeight), fmtNum(chartWidth), fmtNum(chartHeight))

	if strings.TrimSpace(c.Title) != "" {
		fmt.Fprintf(b, `<text x="%s" y="26" text-anchor="middle" font-size="18" font-weight="600" fill="#111827">%s</text>`, fmtNum(chartWidth/2), html.EscapeString(c.Title))
	}

	drawChartAxes(b, ceiling)
	drawChartBars(b, c, categories, ceiling)
	drawChartLabels(b, c)
	b.WriteString(`</svg>`)
	return b.String()
}

const (
	chartWidth, chartHeight = 720.0, 420.0
	padLeft, padTop         = 64.0, 48.0
	plotW                   = chartWidth - padLeft - 24.0
	plotH                   = chartHeight - padTop - 96.0
)

func chartScale(c Chart) ([]string, float64) {
	// Category axis: labels are unioned across series in first-seen order so a
	// grouped chart lines every series' bar up under the same category.
	var categories []string
	seen := make(map[string]bool)
	ceiling := 0.0
	for _, s := range c.Series {
		for _, p := range s.Points {
			if !seen[p.Label] {
				seen[p.Label] = true
				categories = append(categories, p.Label)
			}
			if p.Value > ceiling {
				ceiling = p.Value
			}
		}
	}
	if len(categories) == 0 {
		categories = []string{""}
	}
	if ceiling <= 0 {
		ceiling = 1
	}
	return categories, ceiling
}

func drawChartAxes(b *strings.Builder, ceiling float64) {
	// Horizontal gridlines at 0/25/50/75/100% with value labels.
	for i := 0; i <= 4; i++ {
		frac := float64(i) / 4
		y := padTop + plotH - frac*plotH
		fmt.Fprintf(b, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="#e5e7eb" stroke-width="1"/>`, fmtNum(padLeft), fmtNum(y), fmtNum(padLeft+plotW), fmtNum(y))
		fmt.Fprintf(b, `<text x="%s" y="%s" text-anchor="end" font-size="11" fill="#6b7280">%s</text>`, fmtNum(padLeft-8), fmtNum(y+4), fmtNum(ceiling*frac))
	}

	// Axes.
	fmt.Fprintf(b, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="#9ca3af" stroke-width="1.5"/>`, fmtNum(padLeft), fmtNum(padTop), fmtNum(padLeft), fmtNum(padTop+plotH))
	fmt.Fprintf(b, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="#9ca3af" stroke-width="1.5"/>`, fmtNum(padLeft), fmtNum(padTop+plotH), fmtNum(padLeft+plotW), fmtNum(padTop+plotH))
}

func drawChartBars(b *strings.Builder, c Chart, categories []string, ceiling float64) {
	// Grouped bars.
	seriesCount := len(c.Series)
	slot := plotW / float64(len(categories))
	groupW := slot * 0.7
	barW := groupW / float64(seriesCount)
	for ci, cat := range categories {
		groupX := padLeft + slot*float64(ci) + (slot-groupW)/2
		for si, s := range c.Series {
			val, ok := valueFor(s, cat)
			if !ok {
				continue
			}
			barH := (val / ceiling) * plotH
			if barH < 0 {
				barH = 0
			}
			x := groupX + float64(si)*barW
			y := padTop + plotH - barH
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="%s"/>`, fmtNum(x), fmtNum(y), fmtNum(barW), fmtNum(barH), chartPalette[si%len(chartPalette)])
		}
		labelX := padLeft + slot*float64(ci) + slot/2
		fmt.Fprintf(b, `<text x="%s" y="%s" text-anchor="end" font-size="12" fill="#374151" transform="rotate(-35 %s %s)">%s</text>`, fmtNum(labelX), fmtNum(padTop+plotH+20), fmtNum(labelX), fmtNum(padTop+plotH+20), html.EscapeString(cat))
	}
}

func drawChartLabels(b *strings.Builder, c Chart) {
	// Axis titles.
	if strings.TrimSpace(c.XLabel) != "" {
		fmt.Fprintf(b, `<text x="%s" y="%s" text-anchor="middle" font-size="12" fill="#6b7280">%s</text>`, fmtNum(padLeft+plotW/2), fmtNum(chartHeight-6), html.EscapeString(c.XLabel))
	}
	if strings.TrimSpace(c.YLabel) != "" {
		fmt.Fprintf(b, `<text x="16" y="%s" text-anchor="middle" font-size="12" fill="#6b7280" transform="rotate(-90 16 %s)">%s</text>`, fmtNum(padTop+plotH/2), fmtNum(padTop+plotH/2), html.EscapeString(c.YLabel))
	}

	// Legend, one entry per series, along the bottom.
	if len(c.Series) > 1 {
		b.WriteString(`<g font-size="12" fill="#374151">`)
		x := padLeft
		legendY := padTop + plotH + 56
		for si, s := range c.Series {
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="10" height="10" fill="%s"/>`, fmtNum(x), fmtNum(legendY-9), chartPalette[si%len(chartPalette)])
			fmt.Fprintf(b, `<text x="%s" y="%s">%s</text>`, fmtNum(x+15), fmtNum(legendY), html.EscapeString(s.Label))
			x += 15 + float64(len(s.Label))*7 + 18
		}
		b.WriteString(`</g>`)
	}
}

func valueFor(s ChartSeries, cat string) (float64, bool) {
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
