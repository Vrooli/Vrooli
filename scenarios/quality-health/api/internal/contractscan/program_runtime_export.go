package contractscan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	repocontract "github.com/vrooli/repo-contract-go"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const programRuntimeExportPath = "scenarios/program-runtime/.vrooli/generated/interoperability-boundaries.json"

type admittedBoundary struct {
	ID           string `json:"id"`
	Provenance   string `json:"provenance"`
	Caller       string `json:"caller"`
	Target       string `json:"target"`
	Service      string `json:"service"`
	Method       string `json:"method"`
	RequestType  string `json:"request_type"`
	ResponseType string `json:"response_type"`
	Signature    string `json:"signature"`
}
type admittedExport struct {
	Version        int                `json:"version"`
	Provenance     string             `json:"provenance"`
	InputDigest    string             `json:"input_digest"`
	RowsDigest     string             `json:"rows_digest"`
	SourceDigests  map[string]string  `json:"source_digests"`
	Rows           []admittedBoundary `json:"rows"`
	Targets        []admittedTarget   `json:"targets"`
	ContractDigest string             `json:"contract_digest"`
	TargetDigest   string             `json:"target_digest"`
}
type admittedTarget struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Root        string `json:"root"`
	RuntimeName string `json:"runtime_name"`
}

func extractProgramRuntimeCapabilities(root string) ([]Edge, error) {
	path := filepath.Join(root, filepath.FromSlash(programRuntimeExportPath))
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if _, runtimeErr := os.Stat(filepath.Join(root, "scenarios/program-runtime/.vrooli")); os.IsNotExist(runtimeErr) {
			return nil, nil
		}
		return nil, fmt.Errorf("Program Runtime admitted boundary export missing: from scenarios/program-runtime/api run `go run ./cmd/boundary-inventory --output ../.vrooli/generated/interoperability-boundaries.json`")
	}
	if err != nil {
		return nil, err
	}
	var doc admittedExport
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("malformed Program Runtime boundary export: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("malformed Program Runtime boundary export: trailing JSON value")
	}
	if doc.Version != 1 || doc.Provenance != "program-runtime-admitted-capability" || len(doc.SourceDigests) == 0 {
		return nil, fmt.Errorf("invalid Program Runtime boundary export envelope")
	}
	rowsBytes, _ := json.Marshal(doc.Rows)
	rowsHash := sha256.Sum256(rowsBytes)
	if doc.RowsDigest != "sha256:"+hex.EncodeToString(rowsHash[:]) {
		return nil, fmt.Errorf("Program Runtime boundary export rows digest mismatch")
	}
	sourceBytes, _ := json.Marshal(doc.SourceDigests)
	sourceHash := sha256.Sum256(sourceBytes)
	if doc.InputDigest != "sha256:"+hex.EncodeToString(sourceHash[:]) {
		return nil, fmt.Errorf("Program Runtime boundary export input digest mismatch")
	}
	targetBytes, _ := json.Marshal(doc.Targets)
	targetSum := sha256.Sum256(targetBytes)
	if doc.TargetDigest != "sha256:"+hex.EncodeToString(targetSum[:]) {
		return nil, fmt.Errorf("Program Runtime target inventory digest mismatch")
	}
	contractPath := filepath.Join(root, ".vrooli", "repo-contract.json")
	if _, statErr := os.Stat(contractPath); statErr == nil {
		contractData, readErr := os.ReadFile(contractPath)
		if readErr != nil {
			return nil, readErr
		}
		contractSum := sha256.Sum256(contractData)
		currentTargets, targetErr := currentProgramRuntimeTargets(root)
		if targetErr != nil {
			return nil, targetErr
		}
		if doc.ContractDigest != "sha256:"+hex.EncodeToString(contractSum[:]) {
			return nil, fmt.Errorf("stale Program Runtime boundary export: repo-contract digest changed")
		}
		if !sameAdmittedTargets(doc.Targets, currentTargets) {
			return nil, fmt.Errorf("stale Program Runtime boundary export: repo-contract target inventory differs (export=%d current=%d; first mismatch: %s)", len(doc.Targets), len(currentTargets), firstTargetMismatch(doc.Targets, currentTargets))
		}
		for _, target := range currentTargets {
			var manifestPath string
			switch target.Kind {
			case string(repocontract.TargetKindScenario):
				manifestPath, targetErr = repocontract.ScenarioCLIManifestPath(root, target.ID)
			case string(repocontract.TargetKindProject):
				manifestPath, targetErr = repocontract.ScenarioCLIManifestRel(root)
			}
			if targetErr != nil {
				return nil, targetErr
			}
			if manifestPath == "" {
				continue
			}
			rel := manifestPath
			if filepath.IsAbs(rel) {
				rel, targetErr = filepath.Rel(root, rel)
				if targetErr != nil {
					return nil, targetErr
				}
			}
			rel = filepath.ToSlash(rel)
			if _, ok := doc.SourceDigests[rel]; !ok {
				return nil, fmt.Errorf("stale Program Runtime boundary export: required CLI manifest input missing: %s", rel)
			}
		}
		expected, expectErr := expectedProgramRuntimeInputs(root, currentTargets)
		if expectErr != nil {
			return nil, expectErr
		}
		if err := validateProgramRuntimeInputSet(expected, doc.SourceDigests); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(statErr) {
		return nil, statErr
	} else if _, markerErr := os.Stat(filepath.Join(root, "scenarios", "program-runtime", ".vrooli", "service.json")); markerErr == nil {
		return nil, fmt.Errorf("Program Runtime repo-contract is required to validate exported target inventory")
	} else if !os.IsNotExist(markerErr) {
		return nil, markerErr
	}
	paths := make([]string, 0, len(doc.SourceDigests))
	for rel, want := range doc.SourceDigests {
		paths = append(paths, rel)
		if want != "missing" && !strings.HasPrefix(want, "sha256:") {
			return nil, fmt.Errorf("invalid Program Runtime source digest for %s", rel)
		}
	}
	sort.Strings(paths)
	for _, rel := range paths {
		sourcePath, e := resolveExportInput(root, rel)
		if e != nil {
			return nil, e
		}
		if doc.SourceDigests[rel] == "missing" {
			if _, e := os.Stat(sourcePath); e == nil {
				return nil, fmt.Errorf("stale Program Runtime boundary export: previously missing input appeared: %s", rel)
			} else if !os.IsNotExist(e) {
				return nil, e
			}
			continue
		}
		if !strings.HasPrefix(doc.SourceDigests[rel], "sha256:") {
			return nil, fmt.Errorf("invalid Program Runtime source digest for %s", rel)
		}
		src, e := os.ReadFile(sourcePath)
		if e != nil {
			return nil, fmt.Errorf("Program Runtime source input %s unavailable: %w", rel, e)
		}
		sum := sha256.Sum256(src)
		if doc.SourceDigests[rel] != "sha256:"+hex.EncodeToString(sum[:]) {
			return nil, fmt.Errorf("stale Program Runtime boundary export: source changed: %s", rel)
		}
	}
	seen := map[string]bool{}
	declaredTargets := make(map[string]string, len(doc.Targets))
	for _, target := range doc.Targets {
		if target.Kind == string(repocontract.TargetKindScenario) || target.Kind == string(repocontract.TargetKindProject) {
			declaredTargets[target.RuntimeName] = target.Kind
		}
	}
	edges := make([]Edge, 0, len(doc.Rows))
	for _, row := range doc.Rows {
		if row.ID == "" || seen[row.ID] {
			return nil, fmt.Errorf("invalid or duplicate Program Runtime binding ID %q", row.ID)
		}
		seen[row.ID] = true
		if row.Provenance != doc.Provenance || row.Caller != "program-runtime" || row.Target == "" || row.Service == "" || row.Method == "" {
			return nil, fmt.Errorf("invalid Program Runtime capability row %q", row.ID)
		}
		targetKind, declared := declaredTargets[row.Target]
		if !declared {
			return nil, fmt.Errorf("Program Runtime capability %q targets undeclared scenario/project %q", row.ID, row.Target)
		}
		h := sha256.Sum256([]byte(row.ID))
		id := fmt.Sprintf("program-runtime:admitted:%x", h[:12])
		edges = append(edges, Edge{ID: id, BindingID: row.ID, Provenance: row.Provenance, Caller: row.Caller, Target: row.Target, TargetKind: targetKind, AddressingMode: "program-runtime-binding", Contract: "proto", Schema: row.Service, Transport: "unknown", Authentication: "unknown", Dependency: "unknown", DependencyMode: "unknown", ManifestDependencyMode: manifestDependencyMode(root, row.Caller, row.Target), RecoveryPolicy: "unknown", Disposition: "unreviewed"})
	}
	return edges, nil
}

func validateProgramRuntimeInputSet(expected map[string]bool, actual map[string]string) error {
	if len(expected) != len(actual) {
		return fmt.Errorf("stale Program Runtime boundary export: watched input set changed")
	}
	for rel, required := range expected {
		value, ok := actual[rel]
		if !ok {
			return fmt.Errorf("stale Program Runtime boundary export: required watched input missing: %s", rel)
		}
		if required && value == "missing" {
			return fmt.Errorf("invalid Program Runtime boundary export: required input is missing: %s", rel)
		}
	}
	return nil
}

func expectedProgramRuntimeInputs(root string, targets []admittedTarget) (map[string]bool, error) {
	inputs := map[string]bool{"packages/proto/gen/descriptor/image.binpb": true}
	for _, target := range targets {
		var rel string
		var err error
		switch target.Kind {
		case string(repocontract.TargetKindScenario):
			var p string
			p, err = repocontract.ScenarioCLIManifestPath(root, target.ID)
			if err == nil {
				rel, err = filepath.Rel(root, p)
			}
		case string(repocontract.TargetKindProject):
			rel, err = repocontract.ScenarioCLIManifestRel(root)
		}
		if err != nil {
			return nil, err
		}
		if rel != "" {
			inputs[filepath.ToSlash(rel)] = false
		}
		if target.Kind == string(repocontract.TargetKindScenario) {
			projection := filepath.Join(root, "scenarios", target.ID, ".vrooli", "generated", "runtime-measures.json")
			if _, statErr := os.Stat(projection); statErr == nil {
				inputs[filepath.ToSlash(filepath.Join("scenarios", target.ID, ".vrooli", "generated", "runtime-measures.json"))] = true
				inputs[filepath.ToSlash(filepath.Join("scenarios", target.ID, "api", "internal", "measures", "measures.go"))] = true
			} else if !os.IsNotExist(statErr) {
				return nil, statErr
			}
		}
	}
	return inputs, nil
}

func currentProgramRuntimeTargets(root string) ([]admittedTarget, error) {
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		return nil, err
	}
	targets, err := contract.EnumerateTargets(root)
	if err != nil {
		return nil, err
	}
	out := make([]admittedTarget, 0, len(targets))
	for _, target := range targets {
		runtimeName := target.ID
		if target.Kind == repocontract.TargetKindProject {
			runtimeName = "vrooli"
		}
		out = append(out, admittedTarget{Kind: string(target.Kind), ID: target.ID, Root: target.Root, RuntimeName: runtimeName})
	}
	return out, nil
}
func sameAdmittedTargets(a, b []admittedTarget) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func firstTargetMismatch(exported, current []admittedTarget) string {
	limit := len(exported)
	if len(current) < limit {
		limit = len(current)
	}
	for index := 0; index < limit; index++ {
		if exported[index] != current[index] {
			return fmt.Sprintf("index %d export=%+v current=%+v", index, exported[index], current[index])
		}
	}
	if len(exported) != len(current) {
		return fmt.Sprintf("first unmatched index %d", limit)
	}
	return "none"
}

func resolveExportInput(root, rel string) (string, error) {
	normalized := strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(normalized, "/") || len(normalized) >= 2 && normalized[1] == ':' || path.IsAbs(normalized) {
		return "", fmt.Errorf("invalid Program Runtime source path %q", rel)
	}
	clean := path.Clean(normalized)
	if clean == ".." || strings.HasPrefix(clean, "../") || clean == "." {
		return "", fmt.Errorf("invalid Program Runtime source path %q", rel)
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", err
	}
	target := filepath.Join(rootReal, filepath.FromSlash(clean))
	parent := filepath.Dir(target)
	suffix := []string{filepath.Base(target)}
	var parentReal string
	for {
		parentReal, err = filepath.EvalSymlinks(parent)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if parent == rootReal {
			return "", err
		}
		suffix = append(suffix, filepath.Base(parent))
		parent = filepath.Dir(parent)
	}
	for i, j := 0, len(suffix)-1; i < j; i, j = i+1, j-1 {
		suffix[i], suffix[j] = suffix[j], suffix[i]
	}
	resolved := filepath.Join(append([]string{parentReal}, suffix...)...)
	if _, statErr := os.Lstat(resolved); statErr == nil {
		leafReal, evalErr := filepath.EvalSymlinks(resolved)
		if evalErr != nil {
			return "", evalErr
		}
		resolved = leafReal
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	}
	relCheck, err := filepath.Rel(rootReal, resolved)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("Program Runtime source path escapes repository: %q", rel)
	}
	return resolved, nil
}
