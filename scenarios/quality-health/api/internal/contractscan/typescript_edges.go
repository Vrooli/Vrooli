package contractscan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/envkit-go"
)

const typeScriptBoundaryFactsProtocolVersion = 1
const typeScriptParserBundleTarget = "sidecar/dist/index.js"

type typeScriptBoundaryFactsRequest struct {
	ProtocolVersion int      `json:"protocol_version"`
	RootDir         string   `json:"root_dir"`
	Files           []string `json:"files"`
}

type typeScriptBoundaryFactsResponse struct {
	ProtocolVersion int              `json:"protocol_version"`
	Facts           []typeScriptFact `json:"facts"`
}

type typeScriptFact struct {
	Version      int                 `json:"version"`
	Source       typeScriptSourcePos `json:"source"`
	BoundaryKind string              `json:"boundaryKind"`
	Target       struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"target"`
	Transport  string `json:"transport"`
	Addressing string `json:"addressing"`
	Evidence   struct {
		Syntax string `json:"syntax"`
		Text   string `json:"text"`
	} `json:"evidence"`
}

type typeScriptSourcePos struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type scenarioFreshnessReport struct {
	Checks []struct {
		Target string `json:"target"`
		Stale  bool   `json:"stale"`
		Cause  string `json:"cause"`
		File   string `json:"file"`
	} `json:"checks"`
}

// extractTypeScriptBoundaryEdges invokes the TypeScript Code Graph owner's
// bundled, one-shot parser command. It never contacts the scenario API; graph
// refresh remains an offline repository operation. sourceInputs comes from
// graphInputSnapshot so extraction and freshness use the same production-file
// selection.
func extractTypeScriptBoundaryEdges(root string, sourceInputs map[string][32]byte) ([]Edge, error) {
	files := make([]string, 0)
	for rel := range sourceInputs {
		ext := strings.ToLower(filepath.Ext(rel))
		if oneOf(ext, ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts") {
			files = append(files, rel)
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, nil
	}

	bundle := filepath.Join(root, "scenarios", "typescript-code-graph", "sidecar", "dist", "index.js")
	if _, err := os.Stat(bundle); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("TypeScript boundary facts require the owner-built parser bundle %s; run `vrooli scenario setup typescript-code-graph` before refreshing the fleet graph", filepath.ToSlash(bundle))
		}
		return nil, fmt.Errorf("inspect TypeScript boundary parser bundle: %w", err)
	}
	if err := ensureTypeScriptParserBundleFresh(root); err != nil {
		return nil, err
	}

	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve repository root for TypeScript facts: %w", err)
	}
	request := typeScriptBoundaryFactsRequest{
		ProtocolVersion: typeScriptBoundaryFactsProtocolVersion,
		RootDir:         rootAbs,
		Files:           files,
	}
	input, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode TypeScript boundary facts request: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", bundle, "--boundary-facts")
	cmd.Dir = rootAbs
	cmd.Stdin = bytes.NewReader(input)
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("TypeScript boundary parser exceeded its 2 minute bound: %w", ctx.Err())
		}
		var stderr string
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			stderr = strings.TrimSpace(string(exitErr.Stderr))
		}
		return nil, fmt.Errorf("run TypeScript Code Graph boundary parser: %w: %s", err, stderr)
	}
	var response typeScriptBoundaryFactsResponse
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, fmt.Errorf("decode TypeScript boundary parser response: %w", err)
	}
	if response.ProtocolVersion != typeScriptBoundaryFactsProtocolVersion {
		return nil, fmt.Errorf("TypeScript boundary facts protocol version %d is unsupported; expected %d", response.ProtocolVersion, typeScriptBoundaryFactsProtocolVersion)
	}
	return mapTypeScriptBoundaryFacts(root, sourceInputs, response.Facts)
}

// ensureTypeScriptParserBundleFresh delegates freshness semantics to the
// control-plane lifecycle owner instead of duplicating its input hashing here.
func ensureTypeScriptParserBundleFresh(root string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "run", "./cmd/vrooli", "scenario", "freshness", "typescript-code-graph", "--explain", "--json")
	cmd.Dir = root
	cmd.Env = envkit.Toolchain(envkit.Env(withEnvironment(os.Environ(), "GOWORK", "off")), envkit.ToolchainOptions{})
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("check TypeScript parser bundle freshness exceeded its 30 second bound: %w", ctx.Err())
		}
		var stderr string
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			stderr = strings.TrimSpace(string(exitErr.Stderr))
		}
		return fmt.Errorf("check TypeScript parser bundle freshness through the control-plane lifecycle owner: %w: %s", err, stderr)
	}
	return validateTypeScriptParserFreshness(output)
}

func validateTypeScriptParserFreshness(output []byte) error {
	var report scenarioFreshnessReport
	if err := json.Unmarshal(output, &report); err != nil {
		return fmt.Errorf("decode TypeScript parser lifecycle freshness report: %w", err)
	}
	for _, check := range report.Checks {
		if check.Target != typeScriptParserBundleTarget {
			continue
		}
		if check.Stale {
			return fmt.Errorf("TypeScript boundary parser bundle is stale (%s: %s); run `vrooli scenario setup typescript-code-graph` before refreshing the fleet graph", check.Cause, check.File)
		}
		return nil
	}
	return fmt.Errorf("control-plane lifecycle freshness report omitted TypeScript parser target %q", typeScriptParserBundleTarget)
}

func withEnvironment(environment []string, key, value string) []string {
	prefix := key + "="
	filtered := make([]string, 0, len(environment)+1)
	for _, entry := range environment {
		if !strings.HasPrefix(entry, prefix) {
			filtered = append(filtered, entry)
		}
	}
	return append(filtered, prefix+value)
}

func mapTypeScriptBoundaryFacts(root string, sourceInputs map[string][32]byte, facts []typeScriptFact) ([]Edge, error) {
	edges := make([]Edge, 0, len(facts))
	seen := make(map[string]struct{}, len(facts))
	for _, fact := range facts {
		if fact.Version != typeScriptBoundaryFactsProtocolVersion {
			return nil, fmt.Errorf("TypeScript boundary fact has version %d; expected %d", fact.Version, typeScriptBoundaryFactsProtocolVersion)
		}
		rel := filepath.ToSlash(filepath.Clean(filepath.FromSlash(fact.Source.Path)))
		if rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") {
			return nil, fmt.Errorf("TypeScript boundary fact has invalid source path %q", fact.Source.Path)
		}
		if _, ok := sourceInputs[rel]; !ok {
			return nil, fmt.Errorf("TypeScript boundary fact source %s was not in the selected production input set", rel)
		}
		caller := scenarioForPath(rel)
		if caller == "" || fact.Source.Line < 1 || fact.Source.Column < 1 {
			return nil, fmt.Errorf("TypeScript boundary fact has invalid source identity/location: %s:%d:%d", rel, fact.Source.Line, fact.Source.Column)
		}
		if fact.Transport != "rest" || fact.Evidence.Syntax == "" || fact.Evidence.Text == "" {
			return nil, fmt.Errorf("TypeScript boundary fact at %s:%d has incomplete transport or syntax evidence", rel, fact.Source.Line)
		}

		target, targetKind, dependency := "unknown", "dynamic", "unknown"
		if fact.Target.Kind == "scenario" && validScenarioSlug(fact.Target.Name) {
			target = fact.Target.Name
			if target == caller {
				return nil, fmt.Errorf("TypeScript boundary parser emitted same-scenario edge %s at %s:%d", target, rel, fact.Source.Line)
			}
			targetKind = "scenario"
			dependency = "declared"
			if !manifestDeclares(root, caller, target) {
				dependency = "missing"
			}
		} else if fact.Target.Kind != "unknown" || fact.Target.Name != "" {
			return nil, fmt.Errorf("TypeScript boundary fact has invalid target shape %q/%q at %s:%d", fact.Target.Kind, fact.Target.Name, rel, fact.Source.Line)
		}

		addressing := ""
		switch fact.Addressing {
		case "embedded_path":
			addressing = "embedded-path"
		case "dynamic_embedded_path":
			addressing = "dynamic-embedded-path"
		default:
			return nil, fmt.Errorf("TypeScript boundary fact has unsupported addressing %q at %s:%d", fact.Addressing, rel, fact.Source.Line)
		}
		if fact.BoundaryKind != "embedded_http_request" {
			return nil, fmt.Errorf("TypeScript boundary fact has unsupported kind %q at %s:%d", fact.BoundaryKind, rel, fact.Source.Line)
		}
		id := boundaryID(rel, fact.Source.Line, fact.Source.Column)
		if _, ok := seen[id]; ok {
			return nil, fmt.Errorf("duplicate TypeScript boundary fact at %s:%d:%d", rel, fact.Source.Line, fact.Source.Column)
		}
		seen[id] = struct{}{}
		depMode := "unknown"
		manifestMode := "unknown"
		if targetKind == "scenario" {
			depMode = manifestDependencyMode(root, caller, target)
			manifestMode = depMode
		}
		edges = append(edges, Edge{
			ID:                     id,
			Provenance:             fmt.Sprintf("typescript-code-graph-boundary-facts-v%d:%s:%s:%s", fact.Version, fact.BoundaryKind, fact.Evidence.Syntax, fact.Evidence.Text),
			Caller:                 caller,
			Target:                 target,
			TargetKind:             targetKind,
			AddressingMode:         addressing,
			Contract:               "unknown",
			Schema:                 "unknown",
			Transport:              fact.Transport,
			Authentication:         "unknown",
			Dependency:             dependency,
			DependencyMode:         depMode,
			ManifestDependencyMode: manifestMode,
			RecoveryPolicy:         "unknown",
			Disposition:            "unreviewed",
		})
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges, nil
}
