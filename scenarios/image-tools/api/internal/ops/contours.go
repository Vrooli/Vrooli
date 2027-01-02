package ops

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type point struct{ X, Y int }

// traceMask returns every boundary loop of a binary mask using square-boundary
// ("crack") following: each foreground pixel contributes the sides adjacent to
// background, and the directed unit edges are chained into closed loops. Outer
// boundaries and holes both come out as loops; fill-rule evenodd makes their
// direction irrelevant.
func traceMask(mask []bool, w, h int) [][]point {
	edges := map[point][]point{}
	add := func(from, to point) { edges[from] = append(edges[from], to) }
	at := func(x, y int) bool {
		if x < 0 || y < 0 || x >= w || y >= h {
			return false
		}
		return mask[y*w+x]
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !at(x, y) {
				continue
			}
			if !at(x, y-1) {
				add(point{x, y}, point{x + 1, y})
			}
			if !at(x+1, y) {
				add(point{x + 1, y}, point{x + 1, y + 1})
			}
			if !at(x, y+1) {
				add(point{x + 1, y + 1}, point{x, y + 1})
			}
			if !at(x-1, y) {
				add(point{x, y + 1}, point{x, y})
			}
		}
	}
	used := map[[2]point]bool{}
	var loops [][]point
	// Deterministic start order.
	starts := make([]point, 0, len(edges))
	for p := range edges {
		starts = append(starts, p)
	}
	sort.Slice(starts, func(i, j int) bool {
		if starts[i].Y != starts[j].Y {
			return starts[i].Y < starts[j].Y
		}
		return starts[i].X < starts[j].X
	})
	for _, start := range starts {
		for {
			next := nextUnused(edges, used, start)
			if next == nil {
				break
			}
			cur := start
			loop := []point{cur}
			used[[2]point{cur, *next}] = true
			cur = *next
			for cur != start {
				loop = append(loop, cur)
				n := nextUnused(edges, used, cur)
				if n == nil {
					break
				}
				used[[2]point{cur, *n}] = true
				cur = *n
			}
			if len(loop) >= 3 {
				loops = append(loops, loop)
			}
		}
	}
	return loops
}

func nextUnused(edges map[point][]point, used map[[2]point]bool, from point) *point {
	for _, to := range edges[from] {
		if !used[[2]point{from, to}] {
			cp := to
			return &cp
		}
	}
	return nil
}

// --- simplification ---

// simplifyClosed applies Ramer–Douglas–Peucker to a closed polygon. The polygon
// is treated as a cycle anchored at its first vertex.
func simplifyClosed(pts []point, tolerance float64) []point {
	if len(pts) < 4 {
		return pts
	}
	closed := append(append([]point(nil), pts...), pts[0])
	keep := make([]bool, len(closed))
	keep[0] = true
	keep[len(closed)-1] = true
	rdp(closed, 0, len(closed)-1, tolerance, keep)
	out := make([]point, 0, len(pts))
	for i := 0; i < len(closed)-1; i++ {
		if keep[i] {
			out = append(out, closed[i])
		}
	}
	return out
}

func rdp(pts []point, start, end int, tolerance float64, keep []bool) {
	if end <= start+1 {
		return
	}
	maxD := 0.0
	maxIdx := -1
	for i := start + 1; i < end; i++ {
		d := perpendicularDistance(pts[i], pts[start], pts[end])
		if d > maxD {
			maxD = d
			maxIdx = i
		}
	}
	if maxD > tolerance && maxIdx > 0 {
		keep[maxIdx] = true
		rdp(pts, start, maxIdx, tolerance, keep)
		rdp(pts, maxIdx, end, tolerance, keep)
	}
}

func perpendicularDistance(p, a, b point) float64 {
	dx := float64(b.X - a.X)
	dy := float64(b.Y - a.Y)
	if dx == 0 && dy == 0 {
		return math.Hypot(float64(p.X-a.X), float64(p.Y-a.Y))
	}
	num := math.Abs(dy*float64(p.X-a.X) - dx*float64(p.Y-a.Y))
	return num / math.Hypot(dx, dy)
}

func polygonArea(pts []point) float64 {
	if len(pts) < 3 {
		return 0
	}
	var area float64
	for i := range pts {
		j := (i + 1) % len(pts)
		area += float64(pts[i].X)*float64(pts[j].Y) - float64(pts[j].X)*float64(pts[i].Y)
	}
	return math.Abs(area) / 2
}

func writePath(sb *strings.Builder, pts []point) {
	if len(pts) < 3 {
		return
	}
	for i, p := range pts {
		if i == 0 {
			fmt.Fprintf(sb, "M%d %d", p.X, p.Y)
		} else {
			fmt.Fprintf(sb, "L%d %d", p.X, p.Y)
		}
	}
	sb.WriteString("Z")
}

// dilate1 grows a binary mask by one pixel in the 4-connected neighbourhood.
func dilate1(mask []bool, w, h int) []bool {
	out := make([]bool, len(mask))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if !mask[i] {
				continue
			}
			out[i] = true
			if x > 0 {
				out[i-1] = true
			}
			if x < w-1 {
				out[i+1] = true
			}
			if y > 0 {
				out[i-w] = true
			}
			if y < h-1 {
				out[i+w] = true
			}
		}
	}
	return out
}
