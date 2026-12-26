package ops

import (
	"math"
	"sort"
	"strconv"
)

type rgb struct{ R, G, B uint8 }

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func hexRGB(c rgb) string {
	return "#" + hex2(c.R) + hex2(c.G) + hex2(c.B)
}

func hex2(v uint8) string {
	s := strconv.FormatUint(uint64(v), 16)
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

// quantize resolves the palette and per-pixel labels. keep_colors, when
// non-empty, pins the palette and assigns a pixel only when it is within ΔE 12
// of one of the colours (otherwise it is background); otherwise k-means finds
// `colors` (default 4) clusters. The zero label is the first palette entry.
func quantize(px []rgb, colors int, keep []string) ([]rgb, []int, error) {
	if len(keep) > 0 {
		palette := make([]rgb, 0, len(keep))
		lab := make([]labColor, 0, len(keep))
		for _, h := range keep {
			c, err := parseHexColor(h)
			if err != nil {
				return nil, nil, err
			}
			r := rgb{c.R, c.G, c.B}
			palette = append(palette, r)
			lab = append(lab, toLab(r))
		}
		labels := make([]int, len(px))
		for i, c := range px {
			lc := toLab(c)
			best, bestD := -1, math.Inf(1)
			for j := range palette {
				if d := deltaE76(lc, lab[j]); d < bestD {
					best, bestD = j, d
				}
			}
			if best >= 0 && bestD <= 12 {
				labels[i] = best
			} else {
				labels[i] = -1
			}
		}
		return palette, labels, nil
	}

	if colors <= 0 {
		colors = 4
	}
	if colors > 16 {
		colors = 16
	}
	if colors > len(px) {
		colors = len(px)
	}
	palette, centroids := kmeans(px, colors)
	labels := make([]int, len(px))
	for i, c := range px {
		best, bestD := 0, math.Inf(1)
		for j, cc := range centroids {
			d := sqDist(c, cc)
			if d < bestD {
				best, bestD = j, d
			}
		}
		labels[i] = best
	}
	return palette, labels, nil
}

// kmeans is deterministic: pixels are pre-sorted, centroids seeded at evenly
// spaced positions, ties broken by lowest index, and the iteration order is
// stable. Two runs on the same image produce the same palette.
func kmeans(px []rgb, k int) ([]rgb, []rgb) {
	sorted := append([]rgb(nil), px...)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.R != b.R {
			return a.R < b.R
		}
		if a.G != b.G {
			return a.G < b.G
		}
		return a.B < b.B
	})
	centroids := make([]rgb, k)
	for i := 0; i < k; i++ {
		idx := 0
		if k > 1 {
			idx = i * (len(sorted) - 1) / (k - 1)
		}
		centroids[i] = sorted[idx]
	}
	for iter := 0; iter < 12; iter++ {
		sums := make([][3]float64, k)
		counts := make([]int, k)
		for _, c := range px {
			best, bestD := 0, math.Inf(1)
			for j, cc := range centroids {
				d := sqDist(c, cc)
				if d < bestD {
					best, bestD = j, d
				}
			}
			sums[best][0] += float64(c.R)
			sums[best][1] += float64(c.G)
			sums[best][2] += float64(c.B)
			counts[best]++
		}
		changed := false
		for j := range centroids {
			if counts[j] == 0 {
				continue
			}
			next := rgb{
				R: uint8(math.Round(sums[j][0] / float64(counts[j]))),
				G: uint8(math.Round(sums[j][1] / float64(counts[j]))),
				B: uint8(math.Round(sums[j][2] / float64(counts[j]))),
			}
			if next != centroids[j] {
				changed = true
			}
			centroids[j] = next
		}
		if !changed {
			break
		}
	}
	return append([]rgb(nil), centroids...), centroids
}

func sqDist(a, b rgb) float64 {
	dr := float64(a.R) - float64(b.R)
	dg := float64(a.G) - float64(b.G)
	db := float64(a.B) - float64(b.B)
	return dr*dr + dg*dg + db*db
}

// --- Lab / deltaE ---

type labColor struct{ L, A, B float64 }

func toLab(c rgb) labColor {
	r := linearize(float64(c.R) / 255)
	g := linearize(float64(c.G) / 255)
	b := linearize(float64(c.B) / 255)
	// sRGB D65 -> XYZ
	x := r*0.4124564 + g*0.3575761 + b*0.1804375
	y := r*0.2126729 + g*0.7151522 + b*0.0721750
	z := r*0.0193339 + g*0.1191920 + b*0.9503041
	// normalize for D65 white
	x /= 0.95047
	z /= 1.08883
	fx, fy, fz := labF(x), labF(y), labF(z)
	return labColor{116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)}
}

func linearize(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func labF(t float64) float64 {
	if t > 0.008856 {
		return math.Cbrt(t)
	}
	return 7.787*t + 16.0/116.0
}

func deltaE76(a, b labColor) float64 {
	dl := a.L - b.L
	da := a.A - b.A
	db := a.B - b.B
	return math.Sqrt(dl*dl + da*da + db*db)
}

// --- masks ---
