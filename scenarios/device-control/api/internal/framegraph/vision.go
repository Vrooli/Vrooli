package framegraph

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
)

// ImageFromValue extracts the image carried by an observer.frame result.
func ImageFromValue(value any) (image.Image, error) {
	mapped, ok := value.(map[string]any)
	if !ok || mapped == nil {
		return nil, fmt.Errorf("frame input must be an observer.frame observation map")
	}
	img, ok := mapped["image"].(image.Image)
	if !ok || img == nil {
		return nil, fmt.Errorf("frame observation carries no image")
	}
	return img, nil
}

// SampleLogicalPixel samples an image at 800x600 logical coordinates.
func SampleLogicalPixel(img image.Image, x, y float64) (int, int, int, bool) {
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return 0, 0, 0, false
	}
	px := bounds.Min.X + int(x*float64(bounds.Dx())/LogicalWidth)
	py := bounds.Min.Y + int(y*float64(bounds.Dy())/LogicalHeight)
	if px < bounds.Min.X || px >= bounds.Max.X || py < bounds.Min.Y || py >= bounds.Max.Y {
		return 0, 0, 0, false
	}
	red, green, blue, _ := img.At(px, py).RGBA()
	return int(red >> 8), int(green >> 8), int(blue >> 8), true
}

// PredicateMatches reports whether an RGB sample satisfies a color predicate.
func PredicateMatches(predicate ColorPredicate, r, g, b int) bool {
	if predicate.MinRed != nil && r < *predicate.MinRed {
		return false
	}
	if predicate.MaxRed != nil && r > *predicate.MaxRed {
		return false
	}
	if predicate.MinGreen != nil && g < *predicate.MinGreen {
		return false
	}
	if predicate.MaxGreen != nil && g > *predicate.MaxGreen {
		return false
	}
	if predicate.MinBlue != nil && b < *predicate.MinBlue {
		return false
	}
	if predicate.MaxBlue != nil && b > *predicate.MaxBlue {
		return false
	}
	if predicate.MinRedOverGreen > 0 && r-g < predicate.MinRedOverGreen {
		return false
	}
	if predicate.MinRedOverBlue > 0 && r-b < predicate.MinRedOverBlue {
		return false
	}
	if predicate.MinGreenOverRed > 0 && g-r < predicate.MinGreenOverRed {
		return false
	}
	if predicate.MinGreenOverBlue > 0 && g-b < predicate.MinGreenOverBlue {
		return false
	}
	if predicate.MinBlueOverRed > 0 && b-r < predicate.MinBlueOverRed {
		return false
	}
	if predicate.MinBlueOverGreen > 0 && b-g < predicate.MinBlueOverGreen {
		return false
	}
	return true
}

// ColorDetect scans declared regions/offsets for a matching color sample.
func ColorDetect(cfg ColorDetectorConfig, img image.Image) map[string]any {
	for index, region := range cfg.Regions {
		offsets := region.Offsets
		if len(offsets) == 0 {
			offsets = [][]float64{{0, 0}}
		}
		minMatches := region.MinMatches
		if minMatches == 0 {
			minMatches = 1
		}
		matches := 0
		for _, offset := range offsets {
			r, g, b, ok := SampleLogicalPixel(img, region.Center[0]+offset[0], region.Center[1]+offset[1])
			if ok && PredicateMatches(cfg.Predicate, r, g, b) {
				matches++
			}
		}
		if matches >= minMatches {
			return map[string]any{
				"found": true, "x": region.Center[0], "y": region.Center[1],
				"region": index, "matched": matches,
			}
		}
	}
	return map[string]any{"found": false, "matched": 0}
}

type blob struct {
	x, y, minX, minY, maxX, maxY float64
	pixels                       int
}

// DetectBlobs finds connected color-matching pixel components and returns one.
func DetectBlobs(cfg BlobDetectorConfig, img image.Image) map[string]any {
	stride := cfg.Stride
	if stride == 0 {
		stride = 8
	}
	minPixels := cfg.MinPixels
	if minPixels == 0 {
		minPixels = 4
	}
	roi := cfg.ROI
	if len(roi) == 0 {
		roi = []float64{0, 0, LogicalWidth, LogicalHeight}
	}
	type cell struct{ x, y int }
	matched := map[cell]bool{}
	for ly := roi[1] + float64(stride)/2; ly < roi[1]+roi[3]; ly += float64(stride) {
		for lx := roi[0] + float64(stride)/2; lx < roi[0]+roi[2]; lx += float64(stride) {
			r, g, b, ok := SampleLogicalPixel(img, lx, ly)
			if ok && PredicateMatches(cfg.Predicate, r, g, b) {
				matched[cell{int(lx / float64(stride)), int(ly / float64(stride))}] = true
			}
		}
	}
	components := make([]blob, 0, 4)
	for start := range matched {
		if !matched[start] {
			continue
		}
		delete(matched, start)
		queue := []cell{start}
		currentBlob := blob{minX: math.Inf(1), minY: math.Inf(1), maxX: math.Inf(-1), maxY: math.Inf(-1)}
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			x := (float64(current.x) + 0.5) * float64(stride)
			y := (float64(current.y) + 0.5) * float64(stride)
			currentBlob.x += x
			currentBlob.y += y
			currentBlob.pixels++
			currentBlob.minX, currentBlob.maxX = math.Min(currentBlob.minX, x), math.Max(currentBlob.maxX, x)
			currentBlob.minY, currentBlob.maxY = math.Min(currentBlob.minY, y), math.Max(currentBlob.maxY, y)
			for _, offset := range []cell{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				next := cell{current.x + offset.x, current.y + offset.y}
				if matched[next] {
					delete(matched, next)
					queue = append(queue, next)
				}
			}
		}
		if currentBlob.pixels >= minPixels {
			currentBlob.x /= float64(currentBlob.pixels)
			currentBlob.y /= float64(currentBlob.pixels)
			components = append(components, currentBlob)
		}
	}
	if len(components) == 0 {
		return map[string]any{"found": false, "matched": 0, "components": 0}
	}
	selectMode := strings.ToLower(strings.TrimSpace(cfg.Select))
	if selectMode == "" {
		selectMode = "largest"
	}
	better := func(candidate, current blob) bool {
		switch selectMode {
		case "leftmost":
			return candidate.x < current.x || (candidate.x == current.x && candidate.pixels > current.pixels)
		case "rightmost":
			return candidate.x > current.x || (candidate.x == current.x && candidate.pixels > current.pixels)
		case "topmost":
			return candidate.y < current.y || (candidate.y == current.y && candidate.pixels > current.pixels)
		case "bottommost":
			return candidate.y > current.y || (candidate.y == current.y && candidate.pixels > current.pixels)
		default:
			return candidate.pixels > current.pixels ||
				(candidate.pixels == current.pixels && (candidate.x < current.x || (candidate.x == current.x && candidate.y < current.y)))
		}
	}
	best := components[0]
	for _, candidate := range components[1:] {
		if better(candidate, best) {
			best = candidate
		}
	}
	return map[string]any{
		"found": true, "x": best.x, "y": best.y, "matched": best.pixels,
		"area": best.pixels, "components": len(components), "select": selectMode,
		"bbox": []float64{best.minX, best.minY, best.maxX, best.maxY},
	}
}

type gapComponent struct {
	minX, maxX, gapTop, gapBottom float64
	columns                       int
}

// DetectGap scans vertical columns for the nearest bounded vertical gap.
func DetectGap(cfg GapDetectorConfig, img image.Image) map[string]any {
	stride := cfg.Stride
	if stride == 0 {
		stride = 4
	}
	minPixels := cfg.MinPixels
	if minPixels == 0 {
		minPixels = 4
	}
	roi := cfg.ROI
	if len(roi) == 0 {
		roi = []float64{0, 0, LogicalWidth, LogicalHeight}
	}
	type column struct {
		x, top, bottom float64
		valid          bool
	}
	columns := make([]column, 0, int(roi[2]/float64(stride))+2)
	for lx := roi[0] + float64(stride)/2; lx < roi[0]+roi[2]; lx += float64(stride) {
		type run struct{ start, end float64 }
		runs := make([]run, 0, 4)
		runStart := -1.0
		lastY := 0.0
		for ly := roi[1] + float64(stride)/2; ly < roi[1]+roi[3]; ly += float64(stride) {
			lastY = ly
			r, g, b, ok := SampleLogicalPixel(img, lx, ly)
			matched := ok && PredicateMatches(cfg.Predicate, r, g, b)
			if matched && runStart < 0 {
				runStart = ly
			}
			if !matched && runStart >= 0 {
				runs = append(runs, run{start: runStart, end: ly - float64(stride)})
				runStart = -1
			}
		}
		if runStart >= 0 {
			runs = append(runs, run{start: runStart, end: lastY})
		}
		current := column{x: lx}
		if len(runs) >= 2 {
			gapTop, gapBottom := 0.0, 0.0
			for i := 0; i+1 < len(runs); i++ {
				top, bottom := runs[i].end, runs[i+1].start
				if bottom-top > gapBottom-gapTop {
					gapTop, gapBottom = top, bottom
				}
			}
			if gapBottom-gapTop >= float64(stride)*2 {
				current.top, current.bottom, current.valid = gapTop, gapBottom, true
			}
		}
		columns = append(columns, current)
	}
	components := make([]gapComponent, 0, 4)
	var active *gapComponent
	for _, col := range columns {
		if !col.valid {
			if active != nil {
				components = append(components, *active)
				active = nil
			}
			continue
		}
		if active == nil {
			active = &gapComponent{minX: col.x, maxX: col.x, gapTop: col.top, gapBottom: col.bottom, columns: 1}
			continue
		}
		active.maxX = col.x
		active.gapTop += col.top
		active.gapBottom += col.bottom
		active.columns++
	}
	if active != nil {
		components = append(components, *active)
	}
	filtered := make([]gapComponent, 0, len(components))
	for _, component := range components {
		if component.columns*stride < minPixels {
			continue
		}
		if cfg.AfterX > 0 && component.maxX < cfg.AfterX {
			continue
		}
		filtered = append(filtered, component)
	}
	if cfg.Skip >= len(filtered) {
		return map[string]any{"found": false, "components": len(filtered)}
	}
	candidates := filtered[cfg.Skip:]
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.minX < best.minX {
			best = candidate
		}
	}
	gapTop := best.gapTop / float64(best.columns)
	gapBottom := best.gapBottom / float64(best.columns)
	return map[string]any{
		"found": true, "x": (best.minX + best.maxX) / 2, "y": (gapTop + gapBottom) / 2,
		"gap_top": gapTop, "gap_bottom": gapBottom, "gap_height": gapBottom - gapTop,
		"width": best.maxX - best.minX, "components": len(filtered), "skip": cfg.Skip, "sampled_columns": best.columns,
		"bbox": []float64{best.minX, gapTop, best.maxX, gapBottom},
	}
}

// NumericValue coerces supported numeric JSON types.
func NumericValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	default:
		return 0, false
	}
}

// TrackerUpdate updates tracker state from one detector result.
func TrackerUpdate(state map[string]any, cfg TrackerConfig, detector map[string]any, nowNS int64) map[string]any {
	found, _ := detector["found"].(bool)
	if !found {
		missed, _ := state["missed"].(int)
		state["missed"] = missed + 1
		return map[string]any{"found": false, "reason": "not_found", "missed": missed + 1}
	}
	x, xOK := NumericValue(detector["x"])
	y, yOK := NumericValue(detector["y"])
	if !xOK || !yOK || !ValidLogicalPoint(x, y) {
		return map[string]any{"found": false, "reason": "invalid_target"}
	}
	lastNS, _ := state["last_ns"].(int64)
	lastX, _ := NumericValue(state["last_x"])
	lastY, _ := NumericValue(state["last_y"])
	vx, _ := NumericValue(state["vx"])
	vy, _ := NumericValue(state["vy"])
	resetDistance := cfg.ResetDistance
	if resetDistance == 0 {
		resetDistance = 120
	}
	staleMS := cfg.StaleMS
	if staleMS == 0 {
		staleMS = 500
	}
	// A repeated detector result usually means the observation source returned
	// the same frame again (for example a slow compositor behind a faster poll
	// loop). Treating it as fresh zero-motion data would halve velocity on
	// every stale poll and collapse prediction. Ignore unchanged points while
	// they are fresh, and decay velocity only after the stale window expires.
	unchanged := lastNS > 0 && math.Abs(x-lastX) <= 1e-6 && math.Abs(y-lastY) <= 1e-6
	if unchanged {
		if nowNS-lastNS > int64(staleMS)*int64(time.Millisecond) {
			vx, vy = 0, 0
			state["vx"] = vx
			state["vy"] = vy
			state["last_ns"] = nowNS
		}
	} else {
		if lastNS > 0 {
			dt := float64(nowNS-lastNS) / float64(time.Second)
			if nowNS <= lastNS || dt*1000 > float64(staleMS) || math.Hypot(x-lastX, y-lastY) > resetDistance {
				vx, vy = 0, 0
			} else {
				rawVX, rawVY := (x-lastX)/dt, (y-lastY)/dt
				weight := 0.5
				if cfg.Smoothing != nil {
					weight = *cfg.Smoothing
				}
				if weight <= 0 {
					weight = 1
				}
				vx = weight*rawVX + (1-weight)*vx
				vy = weight*rawVY + (1-weight)*vy
			}
		}
		samples, _ := state["samples"].(int)
		samples++
		state["last_ns"] = nowNS
		state["last_x"] = x
		state["last_y"] = y
		state["vx"] = vx
		state["vy"] = vy
		state["samples"] = samples
	}
	samples, _ := state["samples"].(int)
	state["missed"] = 0
	lead := float64(cfg.HorizonMS) / 1000.0
	predictedX := math.Max(0, math.Min(LogicalWidth, x+vx*lead))
	predictedY := math.Max(0, math.Min(LogicalHeight, y+vy*lead))
	output := make(map[string]any, len(detector)+9)
	for key, value := range detector {
		output[key] = value
	}
	output["found"] = true
	output["x"], output["y"] = x, y
	output["vx"], output["vy"] = vx, vy
	output["predicted_x"], output["predicted_y"] = predictedX, predictedY
	output["samples"] = samples
	output["missed"] = 0
	return output
}

// TrackerDecision turns a tracker result into a click or wait action.
func TrackerDecision(call agentgraph.Call, cfg TrackerPolicyConfig, tracker map[string]any) agentgraph.Result {
	found, _ := tracker["found"].(bool)
	if !found {
		reason := "not_found"
		if raw, _ := tracker["reason"].(string); strings.TrimSpace(raw) != "" {
			reason = strings.TrimSpace(raw)
		}
		return agentgraph.Result{Value: map[string]any{"action": "wait", "found": false, "reason": reason}}
	}
	minSamples := cfg.MinSamples
	if minSamples == 0 {
		minSamples = 1
	}
	samples, _ := NumericValue(tracker["samples"])
	if int(samples) < minSamples {
		return agentgraph.Result{Value: map[string]any{"action": "wait", "found": true, "reason": "warming", "samples": int(samples)}}
	}
	keyX, keyY := "x", "y"
	predicted := false
	if strings.ToLower(strings.TrimSpace(cfg.Target)) == "predicted" {
		keyX, keyY, predicted = "predicted_x", "predicted_y", true
	}
	x, xOK := NumericValue(tracker[keyX])
	y, yOK := NumericValue(tracker[keyY])
	if !xOK || !yOK || !ValidLogicalPoint(x, y) {
		return agentgraph.Result{Value: map[string]any{"action": "wait", "found": false, "reason": "invalid_target"}}
	}
	if cfg.CooldownMS > 0 {
		now := time.Now().UnixNano()
		last, _ := call.State["last_click_ns"].(int64)
		if last > 0 && now-last < int64(cfg.CooldownMS)*int64(time.Millisecond) {
			return agentgraph.Result{Value: map[string]any{"action": "wait", "found": true, "reason": "cooldown"}}
		}
		call.State["last_click_ns"] = now
	}
	return agentgraph.Result{Value: map[string]any{
		"action": "click", "x": x, "y": y, "found": true, "source": "tracker",
		"predicted": predicted, "samples": int(samples),
	}}
}

// ReactiveDecision turns a detector result into a click or wait action.
func ReactiveDecision(call agentgraph.Call, cfg ReactivePolicyConfig, detector map[string]any) agentgraph.Result {
	found, _ := detector["found"].(bool)
	if !found {
		reason := "not_found"
		if raw, _ := detector["reason"].(string); strings.TrimSpace(raw) != "" {
			reason = strings.TrimSpace(raw)
		}
		return agentgraph.Result{Value: map[string]any{"action": "wait", "found": false, "reason": reason}}
	}
	x, xOK := NumericValue(detector["x"])
	y, yOK := NumericValue(detector["y"])
	if len(cfg.Click) == 2 {
		x, y, xOK, yOK = cfg.Click[0], cfg.Click[1], true, true
	}
	if !xOK || !yOK || !ValidLogicalPoint(x, y) {
		return agentgraph.Result{Value: map[string]any{"action": "wait", "found": false, "reason": "invalid_target"}}
	}
	if cfg.CooldownMS > 0 {
		now := time.Now().UnixNano()
		last, _ := call.State["last_click_ns"].(int64)
		if last > 0 && now-last < int64(cfg.CooldownMS)*int64(time.Millisecond) {
			return agentgraph.Result{Value: map[string]any{"action": "wait", "found": true, "reason": "cooldown"}}
		}
		call.State["last_click_ns"] = now
	}
	return agentgraph.Result{Value: map[string]any{"action": "click", "x": x, "y": y, "found": true, "source": "reactive"}}
}

// ControlDecision compares target and actuator trackers and emits a bounded key action.
func ControlDecision(call agentgraph.Call, cfg ControlPolicyConfig, target, actuator map[string]any, preview ...map[string]any) agentgraph.Result {
	targetFound, _ := target["found"].(bool)
	actuatorFound, _ := actuator["found"].(bool)
	if !targetFound || !actuatorFound {
		reason := "target_missing"
		source := target
		if targetFound {
			reason = "actuator_missing"
			source = actuator
		}
		if raw, _ := source["reason"].(string); strings.TrimSpace(raw) != "" {
			reason = strings.TrimSpace(raw)
		}
		return agentgraph.Result{Value: map[string]any{"action": "wait", "found": false, "reason": reason}}
	}
	axis := strings.ToLower(strings.TrimSpace(cfg.Axis))
	if axis == "" {
		axis = "y"
	}
	targetXKey, targetYKey := "x", "y"
	if _, okX := NumericValue(target["predicted_x"]); okX {
		if _, okY := NumericValue(target["predicted_y"]); okY {
			targetXKey, targetYKey = "predicted_x", "predicted_y"
		}
	}
	targetX, xOK := NumericValue(target[targetXKey])
	targetY, yOK := NumericValue(target[targetYKey])
	actuatorXKey, actuatorYKey := "x", "y"
	if strings.ToLower(strings.TrimSpace(cfg.Actuator)) == "predicted" {
		if _, okX := NumericValue(actuator["predicted_x"]); okX {
			if _, okY := NumericValue(actuator["predicted_y"]); okY {
				actuatorXKey, actuatorYKey = "predicted_x", "predicted_y"
			}
		}
	}
	actuatorX, axOK := NumericValue(actuator[actuatorXKey])
	actuatorY, ayOK := NumericValue(actuator[actuatorYKey])
	if !xOK || !yOK || !axOK || !ayOK {
		return agentgraph.Result{Value: map[string]any{"action": "wait", "found": false, "reason": "invalid_coordinates"}}
	}
	var targetPosition, actuatorPosition float64
	if axis == "x" {
		targetPosition, actuatorPosition = targetX, actuatorX
	} else {
		targetPosition, actuatorPosition = targetY, actuatorY
	}
	previewFound, previewTarget, previewOffset := false, 0.0, 0.0
	if len(preview) > 0 && preview[0] != nil && cfg.PreviewBias > 0 {
		if found, _ := preview[0]["found"].(bool); found {
			previewXKey, previewYKey := "x", "y"
			if _, okX := NumericValue(preview[0]["predicted_x"]); okX {
				if _, okY := NumericValue(preview[0]["predicted_y"]); okY {
					previewXKey, previewYKey = "predicted_x", "predicted_y"
				}
			}
			previewPositionKey := previewYKey
			if axis == "x" {
				previewPositionKey = previewXKey
			}
			if position, ok := NumericValue(preview[0][previewPositionKey]); ok {
				previewFound, previewTarget = true, position
				previewOffset = math.Max(-cfg.PreviewBias, math.Min(cfg.PreviewBias, previewTarget-targetPosition))
				targetPosition += previewOffset
			}
		}
	}
	extra := func(value map[string]any) map[string]any {
		if previewFound {
			value["preview"] = previewTarget
			value["preview_offset"] = previewOffset
		}
		return value
	}
	delta := targetPosition - actuatorPosition
	deadband := cfg.Deadband
	if deadband == 0 {
		deadband = 14
	}
	absDelta := math.Abs(delta)
	if absDelta <= deadband {
		return agentgraph.Result{Value: extra(map[string]any{
			"action": "wait", "found": true, "reason": "aligned",
			"axis": axis, "delta": delta, "target": targetPosition, "actuator": actuatorPosition,
		})}
	}
	if cfg.MaxDelta > 0 && absDelta > cfg.MaxDelta {
		return agentgraph.Result{Value: extra(map[string]any{
			"action": "wait", "found": true, "reason": "out_of_range",
			"axis": axis, "delta": delta, "target": targetPosition, "actuator": actuatorPosition, "max_delta": cfg.MaxDelta,
		})}
	}
	direction := "positive"
	if delta < 0 {
		direction = "negative"
	}
	trigger := strings.ToLower(strings.TrimSpace(cfg.Trigger))
	if trigger == "" {
		trigger = "both"
	}
	if trigger != "both" && trigger != direction {
		return agentgraph.Result{Value: extra(map[string]any{
			"action": "wait", "found": true, "reason": "direction",
			"axis": axis, "delta": delta, "target": targetPosition, "actuator": actuatorPosition, "trigger": trigger,
		})}
	}
	negativeKey, _ := NormalizeFrameKey(cfg.NegativeKey)
	positiveKey, _ := NormalizeFrameKey(cfg.PositiveKey)
	if negativeKey == "" {
		if axis == "x" {
			negativeKey = "ArrowLeft"
		} else {
			negativeKey = "ArrowUp"
		}
	}
	if positiveKey == "" {
		if axis == "x" {
			positiveKey = "ArrowRight"
		} else {
			positiveKey = "ArrowDown"
		}
	}
	key := positiveKey
	if direction == "negative" {
		key = negativeKey
	}
	if cfg.CooldownMS > 0 {
		now := time.Now().UnixNano()
		last, _ := call.State["last_action_ns"].(int64)
		if last > 0 && now-last < int64(cfg.CooldownMS)*int64(time.Millisecond) {
			return agentgraph.Result{Value: extra(map[string]any{
				"action": "wait", "found": true, "reason": "cooldown", "axis": axis,
				"delta": delta, "target": targetPosition, "actuator": actuatorPosition,
			})}
		}
		call.State["last_action_ns"] = now
	}
	return agentgraph.Result{Value: extra(map[string]any{
		"action": "key", "key": key, "found": true, "source": "control",
		"axis": axis, "trigger": trigger, "delta": delta, "target": targetPosition, "actuator": actuatorPosition,
	})}
}
