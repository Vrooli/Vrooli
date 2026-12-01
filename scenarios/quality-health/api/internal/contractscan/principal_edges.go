package contractscan

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// servicePrincipalDeclaration is the source-owned identity that api-core's
// servicetoken exchanges at scenario-authenticator. The remote resource named
// in the declaration is a separate boundary and is extracted from its caller.
type servicePrincipalDeclaration struct {
	Name string `json:"name"`
}

type servicePrincipalDocument struct {
	Principals []servicePrincipalDeclaration `json:"principals"`
}

var principalNameLine = regexp.MustCompile(`"name"\s*:\s*"([^"]+)"`)

// ExtractServicePrincipalBoundaryEdges accounts for credential exchange peers
// that are declared as identity configuration rather than as a callsite in
// each scenario. api-core/servicetoken owns the shared Connect exchange to
// scenario-authenticator; each declared principal is one independently
// exchangeable identity and therefore gets a stable config-backed edge.
func ExtractServicePrincipalBoundaryEdges(root string) ([]Edge, error) {
	base := filepath.Join(root, "scenarios")
	var edges []Edge
	err := filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			if skipBoundaryDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() != "service-principals.json" || filepath.Base(filepath.Dir(path)) != ".vrooli" {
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
		var doc servicePrincipalDocument
		if err := json.Unmarshal(data, &doc); err != nil {
			return fmt.Errorf("decode service principals %s: %w", rel, err)
		}
		locations := principalNameLine.FindAllSubmatchIndex(data, -1)
		if len(locations) != len(doc.Principals) {
			return fmt.Errorf("service principal declarations in %s do not match name locations", rel)
		}
		for index, principal := range doc.Principals {
			if strings.TrimSpace(principal.Name) == "" {
				return fmt.Errorf("service principal in %s has an empty name", rel)
			}
			start := locations[index][0]
			prefix := data[:start]
			line := strings.Count(string(prefix), "\n") + 1
			lastNewline := strings.LastIndex(string(prefix), "\n")
			column := start - lastNewline
			depMode := manifestDependencyMode(root, caller, "scenario-authenticator")
			dependency := "missing"
			if manifestDeclares(root, caller, "scenario-authenticator") {
				dependency = "declared"
			}
			edges = append(edges, Edge{
				ID:                     boundaryID(rel, line, column),
				Caller:                 caller,
				Target:                 "scenario-authenticator",
				TargetKind:             "scenario",
				AddressingMode:         "resolver-default",
				Contract:               "proto",
				Schema:                 "scenario-authenticator.accounts.v1.ExchangeServiceCredential",
				Transport:              "connect",
				Authentication:         "service_token",
				Dependency:             dependency,
				DependencyMode:         depMode,
				ManifestDependencyMode: depMode,
				RecoveryPolicy:         "unknown",
				Disposition:            "unreviewed",
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return edges, nil
}
