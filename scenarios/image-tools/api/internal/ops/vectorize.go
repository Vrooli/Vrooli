package ops

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"
)

// Vectorize turns a flat raster mark into a clean SVG. It is the native-Go
// replacement for the ad-hoc OpenCV trace the 2026-09-15 Aquila session used:
// quantize to a small palette, build one mask per palette entry, drop the
// background layer, optionally clip to the largest figure, trace each mask's
// boundaries (outer contours and holes), simplify with Ramer–Douglas–Peucker and
// emit one evenodd path per layer.
//
// It reads in.Img (decoded by Execute) and ignores in.Bytes. Output Format is
// "svg"; the result is a vector, so enforcement of the "SVG is never a generic
// convert output" rule stays in the codec — only this op emits it.
func Vectorize(in RunInput) (RunResult, error) {
	b := in.Img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return RunResult{}, fmt.Errorf("%w: vectorize needs a non-empty image", ErrDecode)
	}
	px := make([]rgb, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(in.Img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			px[y*w+x] = rgb{c.R, c.G, c.B}
		}
	}

	p := in.Params
	tolerance := p.TolerancePx
	if tolerance <= 0 {
		tolerance = 0.8
	}
	minArea := p.MinAreaPx
	if minArea <= 0 {
		minArea = 40
	}

	palette, labels, err := quantize(px, p.Colors, p.KeepColors)
	if err != nil {
		return RunResult{}, err
	}
	if len(palette) == 0 {
		return RunResult{}, fmt.Errorf("vectorize: no layers survived quantization")
	}

	masks := make([][]bool, len(palette))
	for i := range masks {
		masks[i] = make([]bool, w*h)
	}
	for i, l := range labels {
		if l >= 0 {
			masks[l][i] = true
		}
	}

	// Drop the layer(s) that touch the image border: that is the enclosing tile
	// or page background, never part of the mark. When keep_colors pins the
	// palette the caller has already said which layers matter, so the border drop
	// is skipped — otherwise a white page and a white mark share one layer and
	// the whole layer would be lost.
	var dropped []int
	kept := make([]int, 0, len(masks))
	for i, m := range masks {
		if p.DropBackgroundLayers && len(p.KeepColors) == 0 && touchesBorder(m, w, h) {
			dropped = append(dropped, i)
			continue
		}
		kept = append(kept, i)
	}
	if len(kept) == 0 {
		return RunResult{}, fmt.Errorf("vectorize: every layer was dropped as background")
	}

	if p.ClipToLargestRoundedRegion {
		regionMask := clipRegionMask(labels, masks, kept, dropped, w, h)
		inset := p.InsetPx
		if inset <= 0 {
			inset = 0.02 * float64(minInt(w, h))
		}
		if region := regionFromHull(regionMask, w, h, inset); region != nil {
			for _, i := range kept {
				m := masks[i]
				for j := range m {
					if !region[j] {
						m[j] = false
					}
				}
			}
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d">`, w, h, w, h))
	// Recover the anti-aliased edge the hard ΔE threshold leaves as background:
	// grow each kept mask by one pixel so the traced stroke matches the source
	// width rather than the fully-saturated core.
	for _, i := range kept {
		masks[i] = dilate1(masks[i], w, h)
	}
	for _, i := range kept {
		contours := traceMask(masks[i], w, h)
		var d strings.Builder
		for _, c := range contours {
			simplified := simplifyClosed(c, tolerance)
			if polygonArea(simplified) < minArea {
				continue
			}
			writePath(&d, simplified)
		}
		if d.Len() == 0 {
			continue
		}
		// fill-rule is left at the default (nonzero) deliberately: the pure-Go
		// oksvg rasterizer ignores fill-rule="evenodd", so an evenodd path would
		// render its holes filled and the SVG and its rasters would drift. The
		// square-boundary tracer emits outer contours clockwise and holes
		// counter-clockwise, which nonzero resolves correctly in every renderer.
		sb.WriteString(fmt.Sprintf(`<path fill="%s" d="%s"/>`, hexRGB(palette[i]), d.String()))
	}
	sb.WriteString("</svg>")
	out := []byte(sb.String())
	return RunResult{Bytes: out, Format: FormatSVG, Mime: MIMEFor(FormatSVG), Width: w, Height: h}, nil
}

func touchesBorder(mask []bool, w, h int) bool {
	for x := 0; x < w; x++ {
		if mask[x] || mask[(h-1)*w+x] {
			return true
		}
	}
	for y := 0; y < h; y++ {
		if mask[y*w] || mask[y*w+w-1] {
			return true
		}
	}
	return false
}

func unionMasks(masks [][]bool, kept []int) []bool {
	if len(kept) == 0 {
		return nil
	}
	n := len(masks[kept[0]])
	out := make([]bool, n)
	for _, i := range kept {
		m := masks[i]
		for j := range m {
			if m[j] {
				out[j] = true
			}
		}
	}
	return out
}

// clipRegionMask selects the pixels that represent the enclosing tile: with
// keep_colors, the pixels assigned to no listed colour (label -1); with k-means
// and a border drop, the dropped layer(s); otherwise every pixel.
func clipRegionMask(labels []int, masks [][]bool, kept, dropped []int, w, h int) []bool {
	if len(dropped) > 0 {
		return unionMasks(masks, dropped)
	}
	if len(kept) < len(masks) || labelsContainBackground(labels) {
		region := make([]bool, w*h)
		for i, l := range labels {
			if l < 0 {
				region[i] = true
			}
		}
		if countTrue(region) > 0 {
			return region
		}
	}
	all := make([]int, len(masks))
	for i := range masks {
		all[i] = i
	}
	return unionMasks(masks, all)
}

func labelsContainBackground(labels []int) bool {
	for _, l := range labels {
		if l < 0 {
			return true
		}
	}
	return false
}

func countTrue(m []bool) int {
	n := 0
	for _, v := range m {
		if v {
			n++
		}
	}
	return n
}

// regionFromHull builds the clip mask as the convex hull of the largest
// connected component of regionMask, eroded by inset pixels. The hull follows
// the rounded tile's corners (which a plain bounding box cannot), and the
// erosion removes the page margin outside it.
func regionFromHull(regionMask []bool, w, h int, inset float64) []bool {
	if regionMask == nil {
		return nil
	}
	pts := largestComponentPoints(regionMask, w, h)
	if len(pts) < 3 {
		return nil
	}
	hull := convexHull(pts)
	if len(hull) < 3 {
		return nil
	}
	mask := rasterizeHull(hull, w, h)
	erodeMask(mask, w, h, int(math.Round(inset)))
	return mask
}

// largestComponentPoints returns the pixel centres of the largest 4-connected
// component of mask.
func largestComponentPoints(mask []bool, w, h int) []point {
	seen := make([]bool, len(mask))
	best := []point{}
	for start := 0; start < len(mask); start++ {
		if !mask[start] || seen[start] {
			continue
		}
		stack := []int{start}
		seen[start] = true
		comp := []point{}
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := i%w, i/w
			comp = append(comp, point{x, y})
			if n := i - 1; n >= 0 && x > 0 && !seen[n] && mask[n] {
				seen[n] = true
				stack = append(stack, n)
			}
			if n := i + 1; n < len(mask) && x < w-1 && !seen[n] && mask[n] {
				seen[n] = true
				stack = append(stack, n)
			}
			if n := i - w; n >= 0 && !seen[n] && mask[n] {
				seen[n] = true
				stack = append(stack, n)
			}
			if n := i + w; n < len(mask) && !seen[n] && mask[n] {
				seen[n] = true
				stack = append(stack, n)
			}
		}
		if len(comp) > len(best) {
			best = comp
		}
	}
	return best
}

// convexHull is Andrew's monotone chain, returning hull vertices in order.
func convexHull(pts []point) []point {
	if len(pts) < 3 {
		return pts
	}
	sorted := append([]point(nil), pts...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].X != sorted[j].X {
			return sorted[i].X < sorted[j].X
		}
		return sorted[i].Y < sorted[j].Y
	})
	cross := func(o, a, b point) int {
		return (a.X-o.X)*(b.Y-o.Y) - (a.Y-o.Y)*(b.X-o.X)
	}
	lower := make([]point, 0, len(sorted))
	for _, p := range sorted {
		for len(lower) >= 2 && cross(lower[len(lower)-2], lower[len(lower)-1], p) <= 0 {
			lower = lower[:len(lower)-1]
		}
		lower = append(lower, p)
	}
	upper := make([]point, 0, len(sorted))
	for i := len(sorted) - 1; i >= 0; i-- {
		p := sorted[i]
		for len(upper) >= 2 && cross(upper[len(upper)-2], upper[len(upper)-1], p) <= 0 {
			upper = upper[:len(upper)-1]
		}
		upper = append(upper, p)
	}
	return append(lower[:len(lower)-1], upper[:len(upper)-1]...)
}

// rasterizeHull marks every pixel centre inside the hull polygon.
func rasterizeHull(hull []point, w, h int) []bool {
	mask := make([]bool, w*h)
	fx := make([]float64, len(hull))
	fy := make([]float64, len(hull))
	for i, p := range hull {
		fx[i] = float64(p.X) + 0.5
		fy[i] = float64(p.Y) + 0.5
	}
	for y := 0; y < h; y++ {
		py := float64(y) + 0.5
		for x := 0; x < w; x++ {
			px := float64(x) + 0.5
			if pointInConvex(fx, fy, px, py) {
				mask[y*w+x] = true
			}
		}
	}
	return mask
}

func pointInConvex(fx, fy []float64, px, py float64) bool {
	n := len(fx)
	sign := 0
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		cr := (fx[j]-fx[i])*(py-fy[i]) - (fy[j]-fy[i])*(px-fx[i])
		if cr > 1e-9 {
			if sign == -1 {
				return false
			}
			sign = 1
		} else if cr < -1e-9 {
			if sign == 1 {
				return false
			}
			sign = -1
		}
	}
	return true
}

// erodeMask shrinks mask by a Chebyshev-radius box erosion.
func erodeMask(mask []bool, w, h, radius int) {
	if radius <= 0 {
		return
	}
	rowMin := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ok := true
			for dx := -radius; dx <= radius && ok; dx++ {
				xx := x + dx
				if xx < 0 || xx >= w || !mask[y*w+xx] {
					ok = false
				}
			}
			rowMin[y*w+x] = ok
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ok := true
			for dy := -radius; dy <= radius && ok; dy++ {
				yy := y + dy
				if yy < 0 || yy >= h || !rowMin[yy*w+x] {
					ok = false
				}
			}
			mask[y*w+x] = ok
		}
	}
}

// --- contour tracing ---
