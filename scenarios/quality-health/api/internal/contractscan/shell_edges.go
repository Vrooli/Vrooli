package contractscan

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	shellScenarioInvocation = regexp.MustCompile(`(?i)\bvrooli(?:\.exe)?\s+scenario\s+(?:run|start|invoke|call|port)\s+([^\s;&|]+)`)
	shellVariableTarget     = regexp.MustCompile(`^(?:\$[A-Za-z_][A-Za-z0-9_]*|\$\{[^}]+\}|\$\([^)]+\))$`)
)

// ExtractShellBoundaryEdges records direct Vrooli scenario CLI invocations in
// production scenario scripts. Literal slugs remain explicit targets;
// interpolated operands become dynamic rows rather than disappearing.
func ExtractShellBoundaryEdges(root string) ([]Edge, error) {
	base := filepath.Join(root, "scenarios")
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return nil, nil
	}
	var edges []Edge
	err := filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			if skipBoundaryDir(entry.Name()) || skipBoundaryPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".sh" && filepath.Ext(path) != ".bash" {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		caller := scenarioForPath(rel)
		if caller == "" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for lineNo, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(stripLineComment(line, "#"))
			for _, match := range shellScenarioInvocation.FindAllStringSubmatchIndex(line, -1) {
				targetValue := line[match[2]:match[3]]
				target, kind, dependency := targetValue, "scenario", "declared"
				if shellVariableTarget.MatchString(targetValue) {
					target, kind, dependency = "unknown", "dynamic", "unknown"
				} else if !validScenarioSlug(targetValue) {
					target, kind, dependency = "unknown", "dynamic", "unknown"
				} else if !manifestDeclares(root, caller, targetValue) {
					dependency = "missing"
				}
				if kind == "scenario" && target == caller {
					continue
				}
				mode := "scenario-runner"
				depMode := "unknown"
				if kind == "scenario" {
					depMode = manifestDependencyMode(root, caller, target)
				}
				edges = append(edges, Edge{ID: boundaryID(rel, lineNo+1, match[0]+1), Caller: caller, Target: target, TargetKind: kind, AddressingMode: mode, Contract: "unknown", Schema: "unknown", Transport: "subprocess", Authentication: "unknown", Dependency: dependency, DependencyMode: depMode, ManifestDependencyMode: depMode, RecoveryPolicy: "unknown", Disposition: "unreviewed"})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges, nil
}
