package tools_test

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/deployability"
	"github.com/vrooli/vrooli/internal/tools"
	"github.com/vrooli/vrooli/packages/setup-contract"
)

// TestFullToolFloorURLTargetsDeclareCompleteCapacityBudgets holds every URL
// target of every full-profile bootstrap tool to bounded acquisition capacity:
// exact positive download_bytes for every URL target, and positive
// max_expanded_bytes/max_entries for archive targets. Raw URL targets carry
// download_bytes only. Package-only tools such as Git are skipped because they
// declare no URL acquisition.
func TestFullToolFloorURLTargetsDeclareCompleteCapacityBudgets(t *testing.T) {
	checked := 0
	for _, name := range setupcontract.FullToolFloor() {
		data, err := fs.ReadFile(tools.Manifests, name+"/tool.json")
		if err != nil {
			t.Fatalf("read bootstrap tool %q manifest: %v", name, err)
		}
		declaration, err := deployability.ToolManifestAcquisitionCoverage(data)
		if err != nil {
			t.Fatalf("decode bootstrap tool %q manifest: %v", name, err)
		}
		if declaration.Acquisition == nil {
			continue
		}
		if err := declaration.Acquisition.Validate(); err != nil {
			t.Errorf("bootstrap tool %q acquisition: %v", name, err)
			continue
		}
		claimed := make(map[deployability.HostOS]struct{}, len(declaration.Platforms))
		if declaration.Platforms == nil {
			for _, platform := range []deployability.HostOS{deployability.HostOSLinux, deployability.HostOSMacOS, deployability.HostOSWindows} {
				claimed[platform] = struct{}{}
			}
		} else {
			for _, platform := range declaration.Platforms {
				claimed[platform] = struct{}{}
			}
		}
		for index, target := range declaration.Acquisition.Targets {
			if strings.TrimSpace(target.Unsupported) != "" || declaration.Acquisition.EffectiveKind(target) != "url" {
				continue
			}
			if rawOS, ok := target.When["os"]; ok {
				if _, claimedPlatform := claimed[deployability.HostOSFromGOOS(rawOS)]; !claimedPlatform {
					continue
				}
			}
			checked++
			scope := fmt.Sprintf("%s target[%d] %s/%s", name, index, target.When["os"], target.When["arch"])
			if target.DownloadBytes <= 0 {
				t.Errorf("%s: download_bytes must be positive, got %d", scope, target.DownloadBytes)
			}
			if target.Archive != "" && target.Archive != "none" {
				if target.MaxExpandedBytes <= 0 {
					t.Errorf("%s: archive max_expanded_bytes must be positive, got %d", scope, target.MaxExpandedBytes)
				}
				if target.MaxEntries <= 0 {
					t.Errorf("%s: archive max_entries must be positive, got %d", scope, target.MaxEntries)
				}
				if _, _, err := binaryfetch.PlanArchivedManagedData(target.DownloadBytes, target.MaxExpandedBytes, target.MaxEntries, target.IsDir()); err != nil {
					t.Errorf("%s: archive capacity plan: %v", scope, err)
				}
				continue
			}
			if target.MaxExpandedBytes != 0 || target.MaxEntries != 0 {
				t.Errorf("%s: raw URL target must declare download_bytes only, got max_expanded_bytes=%d max_entries=%d", scope, target.MaxExpandedBytes, target.MaxEntries)
			}
			if _, err := binaryfetch.PlanRawManagedDataFile(target.DownloadBytes); err != nil {
				t.Errorf("%s: raw file capacity plan: %v", scope, err)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no full-profile bootstrap URL targets were checked; the capacity guard is vacuous")
	}
}
