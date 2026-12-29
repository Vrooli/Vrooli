package ai

import (
	"fmt"
	"strconv"
	"strings"
)

// Only the sidecar's fixed stage vocabulary reaches jobs. Library logs may
// contain paths, prompts and unrelated progress bars. Fractions are landmarks
// within this variation, never time estimates or a promise of job success.
func scanDiffusersProgress(line string) (float64, string, bool) {
	stage, ok := strings.CutPrefix(line, "IMAGE_TOOLS_PROGRESS ")
	if !ok {
		return 0, "", false
	}
	switch stage {
	case "runtime":
		return .03, "Loading image engine", true
	case "model":
		return .10, "Loading model", true
	case "encoder":
		return .10, "Loading text encoder", true
	case "encode":
		return .18, "Encoding prompt", true
	case "denoiser":
		return .30, "Loading image model", true
	case "sample":
		return .42, "Starting sampling", true
	case "finish":
		return .96, "Finishing image", true
	case "saved":
		return .99, "Releasing image model", true
	}
	stageName, counts, _ := strings.Cut(stage, " ")
	switch stageName {
	case "encoder-load", "denoiser-load":
		i, n, ok := progressCount(counts)
		if ok {
			label, start, span := "Loading text encoder", .10, .08
			if stageName == "denoiser-load" {
				label, start, span = "Loading image model", .30, .12
			}
			return start + span*float64(i)/float64(n+1), fmt.Sprintf("%s · layer %d of %d", label, i, n), true
		}
	case "encode-layer":
		i, n, ok := progressCount(counts)
		if ok {
			return .18 + .12*float64(i-1)/float64(n), fmt.Sprintf("Encoding prompt · layer %d of %d", i, n), true
		}
	case "sample-layer":
		step, layer, _ := strings.Cut(counts, " ")
		k, steps, valid := progressCount(step)
		i, n, ok := progressCount(layer)
		if valid && ok {
			completed := float64(k-1) + float64(i-1)/float64(n)
			return .42 + .48*completed/float64(steps), fmt.Sprintf("Sampling step %d of %d · layer %d of %d", k, steps, i, n), true
		}
	case "step":
		done, total, ok := progressCount(counts)
		if ok {
			return .42 + .48*float64(done)/float64(total), fmt.Sprintf("Sampling step %d of %d", done, total), true
		}
	}
	return 0, "", false
}

func progressCount(counts string) (uint64, uint64, bool) {
	n, d, _ := strings.Cut(counts, "/")
	i, errN := strconv.ParseUint(n, 10, 16)
	total, errD := strconv.ParseUint(d, 10, 16)
	return i, total, errN == nil && errD == nil && i > 0 && i <= total
}
