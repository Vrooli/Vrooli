package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"audio-tools/internal/modelcatalog"
)

// verifyNumericRanking submits candidates after provenance gates. Lean
// recomputes the effective disk bound, primary and secondary quality, disk eligibility, and order.
func verifyNumericRanking(lean, root string, req modelcatalog.ShortlistRequest, entries []modelcatalog.ShortlistEntry) error {
	proof := filepath.Join(root, "scenarios", "audio-tools", "api", "internal", "modelcatalog", "Shortlist.lean")
	args := []string{"--run", proof, strconv.FormatUint(*req.MaxQualityCost, 10), strconv.FormatUint(req.DiskBudgetBytes, 10)}
	metrics := make([]string, 0, len(req.QualityGuardCeilings))
	for metric := range req.QualityGuardCeilings {
		metrics = append(metrics, metric)
	}
	slices.Sort(metrics)
	var expected strings.Builder
	for _, entry := range entries {
		if entry.Rank > 0 {
			fmt.Fprintf(&expected, "%s:%d\n", entry.ModelID, entry.EffectivePeakDiskBytes)
		}
		if entry.ArtifactVerified && entry.Evidence.UpperQualityCost != nil {
			row := fmt.Sprintf("%s:%d:%d:%d", entry.ModelID, *entry.Evidence.UpperQualityCost,
				entry.Evidence.PeakDiskBytes, max(entry.OwnerMinimumPeakDiskBytes, entry.PublishedGraphBytes))
			var guards strings.Builder
			for _, metric := range metrics {
				cost, known := entry.Evidence.GuardCosts[metric]
				value := "-"
				if known {
					value = strconv.FormatUint(cost, 10)
				}
				fmt.Fprintf(&guards, ":%s/%d", value, req.QualityGuardCeilings[metric])
			}
			args = append(args, row+guards.String())
		}
	}
	// Replay in reverse input order to exercise ties independently of Go.
	slices.Reverse(args[4:])
	stdout, err := exec.Command(lean, args...).Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return fmt.Errorf("Lean replay failed: %w\n%s%s", err, stdout, exit.Stderr)
		}
		return fmt.Errorf("run Lean replay: %w", err)
	}
	if string(stdout) != expected.String() {
		return fmt.Errorf("Lean numeric replay disagrees with Go\nGo: %q\nLean: %q", expected.String(), stdout)
	}
	return nil
}
