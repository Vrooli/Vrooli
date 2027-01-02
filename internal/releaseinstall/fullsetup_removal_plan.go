package releaseinstall

import (
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

// FullSetupRemovalPlanMatches reports whether one frozen cliinstall uninstall
// plan carries the canonical full local setup removal footprint for this
// account. It reads only the plan's frozen entries and requires no receipt,
// source tree or installation evidence to remain on disk, so it can identify
// the exact previously authorized removal after completion. It proves plan
// ownership only; cliinstall remains the planning, removal and observation
// owner and all paths still come from that frozen plan.
func FullSetupRemovalPlanMatches(home string, plan cliinstall.UninstallPlan) bool {
	home = strings.TrimSpace(home)
	if home == "" || !filepath.IsAbs(home) || plan.Scope != cliinstall.ScopeAll || !plan.KeepData {
		return false
	}
	home = filepath.Clean(home)
	required := map[string]bool{
		filepath.Clean(ReceiptPath(home)):                        false,
		filepath.Clean(repocontract.SourceRootPointerPath(home)): false,
		filepath.Clean(fullSetupEvidenceDir(home)):               false,
	}
	sourceCacheRoot := filepath.Clean(repocontract.SourceCacheRoot(home))
	sourceCacheOwned := false
	for _, entry := range plan.Remove {
		if strings.TrimSpace(entry.Path) == "" {
			continue
		}
		clean := filepath.Clean(entry.Path)
		if seen, ok := required[clean]; ok {
			required[clean] = seen || entry.Kind == cliinstall.EntryFile || entry.Kind == cliinstall.EntryDirectory
			continue
		}
		if entry.Kind == cliinstall.EntryDirectory && filepath.Dir(clean) == sourceCacheRoot && isHexSHA256(filepath.Base(clean)) {
			sourceCacheOwned = true
		}
	}
	if !sourceCacheOwned {
		return false
	}
	for _, found := range required {
		if !found {
			return false
		}
	}
	return true
}
