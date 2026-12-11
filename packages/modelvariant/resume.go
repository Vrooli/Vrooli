package modelvariant

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// FindResumeCheckpoint returns the newest checkpoint directory a training
// engine left under the plan's output path. The trainer owns the checkpoint
// layout; this function only discovers it and never modifies it.
func FindResumeCheckpoint(plan Plan) (string, error) {
	candidates := []string{
		filepath.Join(plan.Output.Path, ".checkpoints"),
		filepath.Join(plan.Output.Path, "checkpoints"),
	}
	for _, dir := range candidates {
		checkpoint, err := latestCheckpoint(dir)
		if err != nil {
			return "", err
		}
		if checkpoint != "" {
			return checkpoint, nil
		}
	}
	return "", fmt.Errorf("no checkpoint found under %s; a resumable run must write .checkpoints/checkpoint-*", plan.Output.Path)
}

func latestCheckpoint(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read checkpoint directory: %w", err)
	}
	type candidate struct {
		path   string
		number int
		mod    int64
	}
	var candidates []candidate
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		// Accept the diffusers/PEFT "checkpoint-N" convention and the reference
		// trainer's "step-N" convention. Both are step-numbered directories.
		prefix := ""
		for _, candidate := range []string{"checkpoint-", "step-"} {
			if strings.HasPrefix(entry.Name(), candidate) {
				prefix = candidate
				break
			}
		}
		if prefix == "" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		number := -1
		if parsed, err := strconv.Atoi(strings.TrimPrefix(entry.Name(), prefix)); err == nil {
			number = parsed
		}
		candidates = append(candidates, candidate{
			path: filepath.Join(dir, entry.Name()), number: number, mod: info.ModTime().UnixNano(),
		})
	}
	if len(candidates) == 0 {
		return "", nil
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].number == candidates[j].number {
			return candidates[i].mod > candidates[j].mod
		}
		return candidates[i].number > candidates[j].number
	})
	return candidates[0].path, nil
}
