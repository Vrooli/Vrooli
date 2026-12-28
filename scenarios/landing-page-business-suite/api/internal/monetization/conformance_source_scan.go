package monetization

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vrooli/api-core/retention"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func scanLocalLimitConfig(root string, declaration declaration) []*commonv1.AssessmentFinding {
	keys := make([]string, 0, len(declaration.Meters))
	for _, meter := range declaration.Meters {
		if key := strings.TrimSpace(meter.LimitKey); key != "" {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	var findings []*commonv1.AssessmentFinding
	// The billing owner's plan catalog is where a limit is defined: the lease a
	// client should read it from is signed from this file.
	catalog := filepath.Join(root, ".vrooli", "plans.json")
	forEachSourceFile(root, func(path string, source string) {
		if path == catalog {
			return
		}
		lowerPath := strings.ToLower(path)
		if !(strings.Contains(lowerPath, "config") || strings.Contains(lowerPath, ".env") || strings.Contains(lowerPath, ".vrooli")) {
			return
		}
		for _, key := range keys {
			if strings.Contains(source, key) && hardCodedNumericValue(source, key) {
				findings = append(findings, finding("money.limits_from_local_config", "Meter limit is duplicated in local configuration", path, "Read the limit from the signed entitlement lease; remove the local numeric limit."))
				return
			}
		}
	})
	return findings
}

func scanOfflineBlocking(root, manifest string, declaration declaration) []*commonv1.AssessmentFinding {
	var findings []*commonv1.AssessmentFinding
	for _, feature := range declaration.Features {
		for _, relative := range feature.EnforcementPaths {
			path := filepath.Join(root, filepath.Clean(relative))
			source, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			lower := strings.ToLower(string(source))
			if strings.Contains(lower, "offline") && strings.Contains(lower, "return false") && !strings.Contains(lower, "cache") {
				findings = append(findings, finding("money.gate_blocks_offline", "Gate denies during an offline path without a cached lease", path, "Consult a still-valid cached lease before denying; expire only when not_after passes."))
			}
		}
	}
	_ = manifest
	return findings
}

func hasDurableOutbox(root, relative string) bool {
	path := filepath.Join(root, filepath.Clean(relative))
	var durable bool
	forEachSourceFile(path, func(_ string, source string) {
		lower := strings.ToLower(source)
		if strings.Contains(lower, "outbox") && (strings.Contains(lower, "insert into") || strings.Contains(lower, "persist") || strings.Contains(lower, "sqlite")) {
			durable = true
		}
	})
	return durable
}

// Compiler snapshots contain copies of unrelated services and the module
// cache. Only skip a marked build workspace, never a similarly named source tree.
func buildSnapshot(root, path string) bool {
	return path != root && retention.IsBuildSnapshotDirectory(path)
}

func forEachSourceFile(root string, visit func(path, source string)) {
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			name := info.Name()
			if buildSnapshot(root, path) || name == ".git" || name == "node_modules" || name == "vendor" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if info.Size() > 2<<20 {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr == nil {
			visit(path, string(data))
		}
		return nil
	})
}

func hardCodedNumericValue(source, key string) bool {
	quoted := regexp.QuoteMeta(key)
	pattern := regexp.MustCompile(`(?i)["']?` + quoted + `["']?\s*[:=]\s*-?[0-9]+`)
	return pattern.MatchString(source)
}
