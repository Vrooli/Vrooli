package flows

import (
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// DPadMove is one deterministic focus edge and its required post-move
// observation. Callers must verify ExpectedControl before issuing the next key.
type DPadMove struct {
	Key             string `json:"key"`
	ExpectedControl string `json:"expected_control"`
}

// PlanDPadPath builds a shortest cardinal path over currently visible,
// enabled, focusable controls. It never actuates and rejects ambiguous labels.
func PlanDPadPath(snapshot strategy.SemanticSnapshot, target string) ([]DPadMove, error) {
	target = strings.TrimSpace(target)
	if target == "" || snapshot.Truncated {
		return nil, fmt.Errorf("complete semantics and a target label are required")
	}
	start, goal := -1, -1
	labels := map[string]int{}
	for _, el := range snapshot.Elements {
		if !el.Enabled || !el.Focusable {
			continue
		}
		label := semanticElementLabel(el)
		if label == "" {
			continue
		}
		if el.Bounds[0] < 0 || el.Bounds[1] < 0 || el.Bounds[2] <= el.Bounds[0] || el.Bounds[3] <= el.Bounds[1] {
			return nil, fmt.Errorf("focusable control %q has invalid bounds", label)
		}
		labels[label]++
	}
	if labels[target] > 1 {
		return nil, fmt.Errorf("target control %q is ambiguous", target)
	}
	var eligible []int
	for i, el := range snapshot.Elements {
		if !el.Enabled || !el.Focusable {
			continue
		}
		label := semanticElementLabel(el)
		if label == "" || labels[label] != 1 {
			continue
		}
		eligible = append(eligible, i)
		if el.Focused {
			if start >= 0 {
				return nil, fmt.Errorf("focused control is ambiguous")
			}
			start = i
		}
		if label == target {
			if goal >= 0 {
				return nil, fmt.Errorf("target control %q is ambiguous", target)
			}
			goal = i
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("focused control is not observed")
	}
	if goal < 0 {
		return nil, fmt.Errorf("target control %q is not observed", target)
	}
	if start == goal {
		return []DPadMove{}, nil
	}
	type edge struct {
		to  int
		key string
	}
	adjacency := map[int][]edge{}
	for _, from := range eligible {
		for _, direction := range []struct {
			key  string
			axis byte
			sign int
		}{{"KEYCODE_DPAD_UP", 'y', -1}, {"KEYCODE_DPAD_LEFT", 'x', -1}, {"KEYCODE_DPAD_RIGHT", 'x', 1}, {"KEYCODE_DPAD_DOWN", 'y', 1}} {
			best := -1
			for _, to := range eligible {
				if to == from {
					continue
				}
				// Overlapping controls can be nested accessibility nodes for one
				// hit area. Do not infer a directional focus edge between them.
				if boundsOverlap(snapshot.Elements[from].Bounds, snapshot.Elements[to].Bounds) {
					continue
				}
				if !isFocusCandidate(snapshot.Elements[from].Bounds, snapshot.Elements[to].Bounds, direction.axis, direction.sign) {
					continue
				}
				if best < 0 || betterFocusCandidate(snapshot.Elements[from].Bounds, snapshot.Elements[to].Bounds, snapshot.Elements[best].Bounds, direction.axis, direction.sign) ||
					(!betterFocusCandidate(snapshot.Elements[from].Bounds, snapshot.Elements[best].Bounds, snapshot.Elements[to].Bounds, direction.axis, direction.sign) && semanticElementLabel(snapshot.Elements[to]) < semanticElementLabel(snapshot.Elements[best])) {
					best = to
				}
			}
			if best >= 0 {
				adjacency[from] = append(adjacency[from], edge{best, direction.key})
			}
		}
	}
	queue := []int{start}
	prev := map[int]edge{}
	seen := map[int]bool{start: true}
	for len(queue) > 0 && !seen[goal] {
		here := queue[0]
		queue = queue[1:]
		for _, e := range adjacency[here] {
			if seen[e.to] {
				continue
			}
			seen[e.to] = true
			prev[e.to] = edge{to: here, key: e.key}
			queue = append(queue, e.to)
		}
	}
	if !seen[goal] {
		return nil, fmt.Errorf("no cardinal focus path to %q", target)
	}
	var reversed []DPadMove
	for at := goal; at != start; {
		e := prev[at]
		reversed = append(reversed, DPadMove{Key: e.key, ExpectedControl: semanticElementLabel(snapshot.Elements[at])})
		at = e.to
	}
	path := make([]DPadMove, len(reversed))
	for i := range reversed {
		path[len(reversed)-1-i] = reversed[i]
	}
	return path, nil
}

// isFocusCandidate and betterFocusCandidate follow Android FocusFinder's
// directional-beam and weighted-distance rules. We only have rectangles and
// semantic labels here, so explicit nextFocus links and view-tree order remain
// unavailable; the caller still verifies every transition on the device.
func isFocusCandidate(src, dst [4]int, axis byte, sign int) bool {
	if axis == 'x' {
		if sign < 0 {
			return (src[2] > dst[2] || src[0] >= dst[2]) && src[0] > dst[0]
		}
		return (src[0] < dst[0] || src[2] <= dst[0]) && src[2] < dst[2]
	}
	if sign < 0 {
		return (src[3] > dst[3] || src[1] >= dst[3]) && src[1] > dst[1]
	}
	return (src[1] < dst[1] || src[3] <= dst[1]) && src[3] < dst[3]
}

func betterFocusCandidate(src, first, second [4]int, axis byte, sign int) bool {
	firstBeam := beamsOverlap(src, first, axis)
	secondBeam := beamsOverlap(src, second, axis)
	if firstBeam != secondBeam {
		beam, offBeam := first, second
		if secondBeam {
			beam, offBeam = second, first
		}
		beamWins := true
		if axis == 'x' {
			beamWins = true
		} else {
			// For vertical movement, an in-beam candidate beats an out-of-beam
			// candidate unless the latter's far edge is completely closer.
			beamWins = majorAxisDistance(src, beam, axis, sign) < majorAxisFarEdgeDistance(src, offBeam, axis, sign)
		}
		return (firstBeam && beamWins) || (!firstBeam && !beamWins)
	}
	return focusWeightedDistance(src, first, axis, sign) < focusWeightedDistance(src, second, axis, sign)
}

func beamsOverlap(src, dst [4]int, axis byte) bool {
	if axis == 'x' {
		return dst[3] >= src[1] && dst[1] <= src[3]
	}
	return dst[2] >= src[0] && dst[0] <= src[2]
}

func majorAxisDistance(src, dst [4]int, axis byte, sign int) int64 {
	var raw int
	if axis == 'x' {
		if sign < 0 {
			raw = src[0] - dst[2]
		} else {
			raw = dst[0] - src[2]
		}
	} else if sign < 0 {
		raw = src[1] - dst[3]
	} else {
		raw = dst[1] - src[3]
	}
	if raw < 0 {
		return 0
	}
	return int64(raw)
}

func majorAxisFarEdgeDistance(src, dst [4]int, axis byte, sign int) int64 {
	var distance int
	if axis == 'x' {
		if sign < 0 {
			distance = src[0] - dst[0]
		} else {
			distance = dst[2] - src[2]
		}
	} else if sign < 0 {
		distance = src[1] - dst[1]
	} else {
		distance = dst[3] - src[3]
	}
	if distance < 1 {
		return 1
	}
	return int64(distance)
}

func focusWeightedDistance(src, dst [4]int, axis byte, sign int) int64 {
	major := majorAxisDistance(src, dst, axis, sign)
	var srcCenter, dstCenter int64
	if axis == 'x' {
		srcCenter = (int64(src[1]) + int64(src[3])) / 2
		dstCenter = (int64(dst[1]) + int64(dst[3])) / 2
	} else {
		srcCenter = (int64(src[0]) + int64(src[2])) / 2
		dstCenter = (int64(dst[0]) + int64(dst[2])) / 2
	}
	minor := srcCenter - dstCenter
	if minor < 0 {
		minor = -minor
	}
	return 13*major*major + minor*minor
}

func semanticElementLabel(el strategy.SemanticElement) string {
	if value := strings.TrimSpace(el.Text); value != "" && !el.TextRedacted {
		return value
	}
	if value := strings.TrimSpace(el.Description); value != "" {
		return value
	}
	return strings.TrimSpace(el.ResourceID)
}

func elementCenter(el strategy.SemanticElement) (float64, float64) {
	return (float64(el.Bounds[0]) + float64(el.Bounds[2])) / 2, (float64(el.Bounds[1]) + float64(el.Bounds[3])) / 2
}

func boundsOverlap(a, b [4]int) bool {
	return a[0] < b[2] && b[0] < a[2] && a[1] < b[3] && b[1] < a[3]
}
