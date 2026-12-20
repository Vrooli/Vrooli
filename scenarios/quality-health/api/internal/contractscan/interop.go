package contractscan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/vrooli/api-core/retention"
)

// BoundaryGraph is a reproducible source index of extracted production
// inter-scenario callsites. It deliberately records dynamic targets as unknown
// so they remain visible to reviewers. InputDigest covers the source and
// configuration that define the extraction result and policy inputs.
type BoundaryGraph struct {
	Version      int           `json:"version"`
	InputDigest  string        `json:"input_digest"`
	Edges        []Edge        `json:"edges"`
	Cohorts      []Cohort      `json:"migration_cohorts"`
	CoverageGaps []CoverageGap `json:"coverage_gaps"`
}

// CoverageGap is a blocking, owner-assigned source class that the extractor
// does not yet claim to cover. It stays in the generated graph until the
// owner supplies evidence for extraction plus a negative/positive fixture.
type CoverageGap struct {
	ID                string                    `json:"id"`
	Class             string                    `json:"class"`
	Owner             string                    `json:"owner"`
	Status            string                    `json:"status"`
	Evidence          string                    `json:"evidence"`
	PositiveTest      string                    `json:"positive_test,omitempty"`
	NegativeTest      string                    `json:"negative_test,omitempty"`
	PositiveEdgeCount int                       `json:"positive_edge_count,omitempty"`
	NegativeEdgeCount *int                      `json:"negative_edge_count,omitempty"`
	ProductionEdges   []CoverageEdgeExpectation `json:"production_edges,omitempty"`
	Acceptance        []string                  `json:"acceptance"`
}

// CoverageEdgeExpectation binds a validated extractor class to production
// routes that must remain represented in the generated graph.
type CoverageEdgeExpectation struct {
	ID             string `json:"id"`
	Caller         string `json:"caller"`
	Target         string `json:"target"`
	TargetKind     string `json:"target_kind"`
	Transport      string `json:"transport"`
	AddressingMode string `json:"addressing_mode"`
}

type coverageResultWrite struct {
	position      token.Pos
	fromExtractor bool
}

type coverageTestProof struct {
	callsExtractor   bool
	shadowsExtractor bool
	positiveCount    bool
	negativeCount    bool
}

// Cohort groups related open boundaries by code owner and repair pattern.
// Cohorts are generated from findings; they do not grant exception approval.
type Cohort struct {
	ID              string   `json:"id"`
	Kind            string   `json:"kind"`
	Caller          string   `json:"caller"`
	Target          string   `json:"target"`
	Owner           string   `json:"owner"`
	WorkstreamOwner string   `json:"workstream_owner"`
	Status          string   `json:"status"`
	Acceptance      []string `json:"acceptance"`
	Edges           []string `json:"edges"`
}

// BoundaryPolicy is human-reviewed metadata kept separately from the generated
// source graph so refreshing the graph can never erase a migration decision.
type BoundaryPolicy struct {
	ID                   string `json:"id"`
	Contract             string `json:"contract"`
	Schema               string `json:"schema,omitempty"`
	Transport            string `json:"transport"`
	RESTReason           string `json:"rest_reason,omitempty"`
	Authentication       string `json:"authentication"`
	CallerAuthentication string `json:"caller_authentication,omitempty"`
	DependencyMode       string `json:"dependency_semantics"`
	RecoveryPolicy       string `json:"recovery_policy"`
	Disposition          string `json:"disposition"`
	Owner                string `json:"owner,omitempty"`
	Rationale            string `json:"rationale,omitempty"`
	Evidence             string `json:"evidence,omitempty"`
}

type boundaryPolicyDocument struct {
	Version         int                         `json:"version"`
	Policies        []BoundaryPolicy            `json:"policies"`
	ExternalTargets []ExternalTargetDisposition `json:"external_targets"`
	CoverageGaps    []CoverageGap               `json:"coverage_gaps"`
}

// ExternalTargetDisposition records why a source edge intentionally targets a
// remotely configured service rather than a scenario in this repository.
// Source extraction proves the static URL binding; dependency semantics remain
// owner-reviewed metadata and the edge still needs full contract/auth/recovery
// and disposition review.
type ExternalTargetDisposition struct {
	ID             string `json:"id"`
	ConfigEnv      string `json:"config_env"`
	DependencyMode string `json:"dependency_semantics"`
	Owner          string `json:"owner"`
	Rationale      string `json:"rationale"`
	Evidence       string `json:"evidence"`
}

type ExternalAddressing struct {
	ConfigEnv      string `json:"config_env"`
	DependencyMode string `json:"dependency_semantics"`
	Owner          string `json:"owner"`
	Rationale      string `json:"rationale"`
	Evidence       string `json:"evidence"`
}

type Edge struct {
	ID                     string              `json:"id"`
	Provenance             string              `json:"provenance,omitempty"`
	BindingID              string              `json:"binding_id,omitempty"`
	Caller                 string              `json:"caller"`
	Target                 string              `json:"target"`
	TargetKind             string              `json:"target_kind"`
	AddressingMode         string              `json:"addressing_mode"`
	Contract               string              `json:"contract"`
	Schema                 string              `json:"schema"`
	Transport              string              `json:"transport"`
	RESTReason             string              `json:"rest_reason,omitempty"`
	Authentication         string              `json:"authentication"`
	CallerAuthentication   string              `json:"caller_authentication,omitempty"`
	Dependency             string              `json:"dependency"`
	DependencyMode         string              `json:"dependency_semantics"`
	ManifestDependencyMode string              `json:"manifest_dependency_semantics"`
	StaticOverrideEnv      string              `json:"static_override_env,omitempty"`
	ExternalAddressing     *ExternalAddressing `json:"external_addressing,omitempty"`
	RecoveryPolicy         string              `json:"recovery_policy"`
	Disposition            string              `json:"disposition"`
	Owner                  string              `json:"owner,omitempty"`
	Rationale              string              `json:"rationale,omitempty"`
	Evidence               string              `json:"evidence,omitempty"`
}

var resolverMethods = map[string]bool{
	"ResolveScenarioURL": true, "ResolveScenarioURLDefault": true,
	"ResolveScenarioURLForTarget": true, "ResolveScenarioURLDefaultForTarget": true,
	"ResolveScenarioURLWithOptions": true, "ResolveScenarioURLDefaultWithOptions": true,
}

var loopbackAddressPattern = regexp.MustCompile(`(?i)(?:localhost|127\.0\.0\.1):([0-9]{4,5})`)

// BuildBoundaryGraph extracts resolver-based Go callsites, generated Connect
// clients that consume resolver URLs, direct calls aimed at declared scenario
// ports, parser-backed TypeScript/JavaScript facts, and other supported
// production-language edges. Unproven TypeScript target flows remain explicit
// unknowns and the coverage gap stays open until aliases/wrappers are covered.
// Tests, generated output, examples, docs, and vendored trees are excluded by
// path/name; internal production packages remain included.
func BuildBoundaryGraph(root string) (BoundaryGraph, error) {
	before, beforeInputs, err := graphInputSnapshot(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	graph := BoundaryGraph{Version: 2, InputDigest: hex.EncodeToString(before[:])}
	base := filepath.Join(root, "scenarios")
	err = filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() {
			if skipBoundaryDir(path) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || strings.Contains(rel, "/testdata/") || strings.Contains(rel, "/generated/") {
			return nil
		}
		caller := scenarioForPath(rel)
		if caller == "" {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !resolverMethods[sel.Sel.Name] || len(call.Args) == 0 {
				return true
			}
			arg := 1 // context is arg 0 for the resolver contract.
			if len(call.Args) <= arg {
				return true
			}
			target, ok := stringLiteral(call.Args[arg])
			if ok && target == caller {
				return true
			}
			kind := "scenario"
			if !ok {
				target = "unknown"
				kind = "dynamic"
			}
			pos := fset.Position(call.Pos())
			addressing := "resolver-default"
			if strings.Contains(sel.Sel.Name, "ForTarget") {
				addressing = "target-aware"
			}
			if strings.Contains(sel.Sel.Name, "WithOptions") {
				addressing = "resolver-options"
			}
			staticOverrideEnv := resolverStaticOverrideEnv(file, call, target)
			if staticOverrideEnv != "" {
				addressing = "resolver-static-override-fallback"
			}
			contract, schema, transport := resolverConnectContract(file, call)
			if contract == "unknown" {
				if crossFileSchema, ok := resolverConnectViaPackageField(path, file, call); ok {
					contract, schema, transport = "proto", crossFileSchema, "connect"
				}
			}
			dep, depMode := "declared", manifestDependencyMode(root, caller, target)
			if !ok {
				dep = "unknown"
			} else if !manifestDeclares(root, caller, target) {
				dep = "missing"
			}
			graph.Edges = append(graph.Edges, Edge{ID: boundaryID(rel, pos.Line, pos.Column), Caller: caller, Target: target, TargetKind: kind, AddressingMode: addressing, Contract: contract, Schema: schema, Transport: transport, Authentication: "unknown", Dependency: dep, DependencyMode: depMode, ManifestDependencyMode: depMode, StaticOverrideEnv: staticOverrideEnv, RecoveryPolicy: "unknown", Disposition: "unreviewed"})
			return true
		})
		return nil
	})
	if err != nil {
		return BoundaryGraph{}, err
	}
	controlPlaneEdges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	graph.Edges = append(graph.Edges, controlPlaneEdges...)
	portClientEdges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	graph.Edges = append(graph.Edges, portClientEdges...)
	capabilityEdges, err := extractProgramRuntimeCapabilities(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	graph.Edges = append(graph.Edges, capabilityEdges...)
	rawEdges, err := rawEdgeExtractor(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	pythonEdges, err := ExtractPythonBoundaryEdges(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	pythonConfiguredEdges, err := ExtractPythonConfiguredBoundaryEdges(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	shellEdges, err := ExtractShellBoundaryEdges(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	javaEdges, err := ExtractJavaBoundaryEdges(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	typeScriptEdges, err := extractTypeScriptBoundaryEdges(root, beforeInputs)
	if err != nil {
		return BoundaryGraph{}, err
	}
	graph.Edges = append(graph.Edges, rawEdges...)
	graph.Edges = append(graph.Edges, pythonEdges...)
	graph.Edges = append(graph.Edges, pythonConfiguredEdges...)
	graph.Edges = append(graph.Edges, shellEdges...)
	graph.Edges = append(graph.Edges, javaEdges...)
	graph.Edges = append(graph.Edges, typeScriptEdges...)
	principalEdges, err := ExtractServicePrincipalBoundaryEdges(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	graph.Edges = append(graph.Edges, principalEdges...)
	sort.Slice(graph.Edges, func(i, j int) bool { return graph.Edges[i].ID < graph.Edges[j].ID })
	seen := map[string]bool{}
	for _, edge := range graph.Edges {
		if seen[edge.ID] {
			return BoundaryGraph{}, fmt.Errorf("duplicate extracted interop edge ID %q", edge.ID)
		}
		seen[edge.ID] = true
	}
	graph.Edges, err = applyBoundaryPolicies(root, graph.Edges)
	if err != nil {
		return BoundaryGraph{}, err
	}
	graph.CoverageGaps, err = loadCoverageGaps(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	if err := validateCoverageProductionEdges(graph.Edges, graph.CoverageGaps); err != nil {
		return BoundaryGraph{}, err
	}
	graph.Cohorts = buildCohorts(graph.Edges)
	after, afterInputs, err := graphInputSnapshot(root)
	if err != nil {
		return BoundaryGraph{}, err
	}
	if before != after {
		changed := changedGraphInputPaths(beforeInputs, afterInputs)
		return BoundaryGraph{}, fmt.Errorf("production source or dependency manifests changed during inter-scenario graph extraction (%s); rerun the graph check after writers finish", strings.Join(changed, ", "))
	}
	return graph, nil
}

func resolverConnectContract(file *ast.File, resolver *ast.CallExpr) (contract, schema, transport string) {
	var owner *ast.FuncDecl
	ast.Inspect(file, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if ok && fn.Body != nil && fn.Pos() <= resolver.Pos() && resolver.End() <= fn.End() {
			if owner == nil || fn.End()-fn.Pos() < owner.End()-owner.Pos() {
				owner = fn
			}
		}
		return true
	})
	if owner == nil {
		return "unknown", "unknown", "unknown"
	}
	urlNames := map[string]bool{}
	ast.Inspect(owner.Body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, rhs := range assign.Rhs {
			if call, ok := rhs.(*ast.CallExpr); ok && call == resolver {
				for _, lhs := range assign.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						urlNames[id.Name] = true
					}
				}
			}
		}
		return true
	})
	importPaths := map[string]string{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		alias := filepath.Base(path)
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		importPaths[alias] = path
	}
	found := false
	schemaRef := ""
	ast.Inspect(owner.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if call == resolver {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !strings.HasPrefix(sel.Sel.Name, "New") || !strings.HasSuffix(sel.Sel.Name, "Client") {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || !strings.Contains(strings.ToLower(pkg.Name), "connect") {
			return true
		}
		usesURL := false
		for _, arg := range call.Args {
			if id, ok := arg.(*ast.Ident); ok && urlNames[id.Name] {
				usesURL = true
			}
			if arg.Pos() <= resolver.Pos() && resolver.End() <= arg.End() {
				usesURL = true
			}
		}
		if !usesURL {
			return true
		}
		found = true
		if path := importPaths[pkg.Name]; path != "" {
			schemaRef = path + "#" + sel.Sel.Name
		}
		return false
	})
	if !found {
		if schemaRef, ok := resolverConnectViaFieldHelper(file, resolver); ok {
			return "proto", schemaRef, "connect"
		}
		return "unknown", "unknown", "unknown"
	}
	if schemaRef == "" {
		schemaRef = "generated-connect-client#unknown"
	}
	return "proto", schemaRef, "connect"
}

// resolverConnectViaFieldHelper handles a common typed Go wrapper pattern:
// a resolver closure is assigned to a struct field in a constructor, and a
// sibling method invokes that field before constructing the generated client.
// It links only when the same named field flows into the client's URL argument.
func resolverConnectViaFieldHelper(file *ast.File, resolver *ast.CallExpr) (string, bool) {
	field := ""
	ast.Inspect(file, func(n ast.Node) bool {
		literal, ok := n.(*ast.KeyValueExpr)
		if !ok || literal.Value == nil || resolver.Pos() < literal.Value.Pos() || resolver.End() > literal.Value.End() {
			return true
		}
		key, ok := literal.Key.(*ast.Ident)
		if ok {
			field = key.Name
			return false
		}
		return true
	})
	if field == "" {
		return "", false
	}
	imports := map[string]string{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		alias := filepath.Base(path)
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		imports[alias] = path
	}
	for _, declaration := range file.Decls {
		fn, ok := declaration.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		urlNames := map[string]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			assignment, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for _, rhs := range assignment.Rhs {
				ast.Inspect(rhs, func(child ast.Node) bool {
					call, ok := child.(*ast.CallExpr)
					if !ok {
						return true
					}
					selector, ok := call.Fun.(*ast.SelectorExpr)
					if ok && selector.Sel.Name == field {
						for _, lhs := range assignment.Lhs {
							if ident, ok := lhs.(*ast.Ident); ok {
								urlNames[ident.Name] = true
							}
						}
						return false
					}
					return true
				})
			}
			return true
		})
		if len(urlNames) == 0 {
			continue
		}
		var schemaRef string
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !strings.HasPrefix(selector.Sel.Name, "New") || !strings.HasSuffix(selector.Sel.Name, "Client") {
				return true
			}
			pkg, ok := selector.X.(*ast.Ident)
			if !ok || !strings.Contains(strings.ToLower(pkg.Name), "connect") {
				return true
			}
			for _, arg := range call.Args {
				if ident, ok := arg.(*ast.Ident); ok && urlNames[ident.Name] {
					if path := imports[pkg.Name]; path != "" {
						schemaRef = path + "#" + selector.Sel.Name
					} else {
						schemaRef = "generated-connect-client#" + selector.Sel.Name
					}
					return false
				}
			}
			return true
		})
		if schemaRef != "" {
			return schemaRef, true
		}
	}
	return "", false
}

// resolverConnectViaPackageField links a URL resolver closure stored in a
// typed struct field to a sibling method that invokes that field and passes
// its result to a generated Connect client. It is deliberately limited to
// files in the same Go package directory and the exact receiver type/field,
// avoiding name-only matches across unrelated clients.
func resolverConnectViaPackageField(sourcePath string, source *ast.File, resolver *ast.CallExpr) (string, bool) {
	field, receiverType := "", ""
	ast.Inspect(source, func(node ast.Node) bool {
		literal, ok := node.(*ast.KeyValueExpr)
		if !ok || literal.Value == nil || resolver.Pos() < literal.Value.Pos() || resolver.End() > literal.Value.End() {
			return true
		}
		key, ok := literal.Key.(*ast.Ident)
		if !ok {
			return true
		}
		var owner *ast.CompositeLit
		ast.Inspect(source, func(candidate ast.Node) bool {
			composite, ok := candidate.(*ast.CompositeLit)
			if ok && composite.Pos() <= literal.Pos() && literal.End() <= composite.End() && (owner == nil || composite.End()-composite.Pos() < owner.End()-owner.Pos()) {
				owner = composite
			}
			return true
		})
		if owner == nil {
			return true
		}
		typ := owner.Type
		if pointer, ok := typ.(*ast.StarExpr); ok {
			typ = pointer.X
		}
		if ident, ok := typ.(*ast.Ident); ok {
			field, receiverType = key.Name, ident.Name
			return false
		}
		return true
	})
	if field == "" || receiverType == "" {
		return "", false
	}
	dir := filepath.Dir(sourcePath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".go" || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil || parsed.Name.Name != source.Name.Name {
			continue
		}
		imports := map[string]string{}
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			alias := filepath.Base(importPath)
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			imports[alias] = importPath
		}
		for _, declaration := range parsed.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Body == nil || receiverBaseName(fn.Recv.List[0].Type) != receiverType {
				continue
			}
			urlNames := map[string]bool{}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				assignment, ok := node.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for _, rhs := range assignment.Rhs {
					call, ok := rhs.(*ast.CallExpr)
					if !ok {
						continue
					}
					selector, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || selector.Sel.Name != field {
						continue
					}
					for _, lhs := range assignment.Lhs {
						if ident, ok := lhs.(*ast.Ident); ok {
							urlNames[ident.Name] = true
						}
					}
				}
				return true
			})
			if len(urlNames) == 0 {
				continue
			}
			var schema string
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !strings.HasPrefix(selector.Sel.Name, "New") || !strings.HasSuffix(selector.Sel.Name, "Client") {
					return true
				}
				pkg, ok := selector.X.(*ast.Ident)
				if !ok || !strings.Contains(strings.ToLower(pkg.Name), "connect") {
					return true
				}
				for _, arg := range call.Args {
					if ident, ok := arg.(*ast.Ident); ok && urlNames[ident.Name] {
						if importPath := imports[pkg.Name]; importPath != "" {
							schema = importPath + "#" + selector.Sel.Name
						} else {
							schema = "generated-connect-client#" + selector.Sel.Name
						}
						return false
					}
				}
				return true
			})
			if schema != "" {
				return schema, true
			}
		}
	}
	return "", false
}

func receiverBaseName(expr ast.Expr) string {
	if pointer, ok := expr.(*ast.StarExpr); ok {
		expr = pointer.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

func graphInputDigest(root string) ([32]byte, error) {
	digest, _, err := graphInputSnapshot(root)
	return digest, err
}

func graphInputSnapshot(root string) ([32]byte, map[string][32]byte, error) {
	var paths []string
	err := filepath.WalkDir(filepath.Join(root, "scenarios"), func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() {
			if skipBoundaryDir(path) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		ext := strings.ToLower(filepath.Ext(rel))
		if (d.Name() == "service.json" || d.Name() == "service-principals.json" || d.Name() == "notifications.json") && filepath.Base(filepath.Dir(path)) == ".vrooli" {
			paths = append(paths, rel)
			return nil
		}
		if boundaryConfigPath(rel) && (oneOf(ext, ".json", ".yaml", ".yml", ".toml", ".ini", ".env", ".xml") || strings.HasPrefix(filepath.Base(rel), ".env")) {
			paths = append(paths, rel)
			return nil
		}
		if isBoundarySourceInput(rel, ext) {
			paths = append(paths, rel)
		}
		return nil
	})
	if err != nil {
		return [32]byte{}, nil, err
	}
	for _, sourceRoot := range []string{"cmd", "internal", "platforms", "scenario-to-desktop", "packages/api-core/discovery", "packages/api-core/endpoints", "packages/api-core/eventbus", "packages/api-core/servicetoken"} {
		base := filepath.Join(root, filepath.FromSlash(sourceRoot))
		if _, statErr := os.Stat(base); os.IsNotExist(statErr) {
			continue
		} else if statErr != nil {
			return [32]byte{}, nil, statErr
		}
		walkErr := filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				if os.IsNotExist(walkErr) {
					return nil
				}
				return walkErr
			}
			if d.IsDir() {
				if skipBoundaryDir(path) {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			ext := strings.ToLower(filepath.Ext(rel))
			if isBoundarySourceInput(rel, ext) || boundaryConfigPath(rel) && oneOf(ext, ".json", ".yaml", ".yml", ".toml", ".ini", ".env", ".xml", ".jsonc") {
				paths = append(paths, rel)
			}
			return nil
		})
		if walkErr != nil {
			return [32]byte{}, nil, walkErr
		}
	}
	protoRoot := filepath.Join(root, "packages", "proto", "schemas")
	if _, statErr := os.Stat(protoRoot); statErr == nil {
		err = filepath.WalkDir(protoRoot, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				if os.IsNotExist(walkErr) {
					return nil
				}
				return walkErr
			}
			if d.IsDir() || filepath.Ext(path) != ".proto" {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return [32]byte{}, nil, err
		}
	} else if !os.IsNotExist(statErr) {
		return [32]byte{}, nil, statErr
	}
	for _, rel := range []string{"packages/proto/buf.yaml", "packages/proto/buf.gen.yaml", "packages/proto/buf.lock", "packages/proto/Makefile", "packages/proto/gen/descriptor/image.binpb", ".vrooli/repo-contract.json", programRuntimeExportPath, "scenarios/typescript-code-graph/sidecar/package.json", "scenarios/typescript-code-graph/sidecar/pnpm-lock.yaml", "scenarios/typescript-code-graph/sidecar/tsconfig.json", "scenarios/typescript-code-graph/sidecar/scripts/build.mjs"} {
		if _, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); statErr == nil {
			paths = append(paths, rel)
		} else if !os.IsNotExist(statErr) {
			return [32]byte{}, nil, statErr
		}
	}
	// The graph's validated coverage claims depend on the extractor fixture tests.
	// Keep those sources in provenance so weakening or removing a named proof
	// invalidates the committed graph just like changing production extraction.
	coverageTestRoot := filepath.Join(root, "scenarios/quality-health/api/internal/contractscan")
	if _, statErr := os.Stat(coverageTestRoot); statErr == nil {
		err = filepath.WalkDir(coverageTestRoot, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			paths = append(paths, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return [32]byte{}, nil, err
		}
	} else if !os.IsNotExist(statErr) {
		return [32]byte{}, nil, statErr
	}
	policyPath := "docs/internal/platform/interoperability/fleet-boundary-policy.json"
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(policyPath))); err == nil {
		paths = append(paths, policyPath)
	} else if !os.IsNotExist(err) {
		return [32]byte{}, nil, err
	}
	sort.Strings(paths)
	h := sha256.New()
	fileDigests := make(map[string][32]byte, len(paths))
	for _, rel := range paths {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			if os.IsNotExist(err) {
				return [32]byte{}, nil, fmt.Errorf("graph input %s disappeared during snapshot", rel)
			}
			return [32]byte{}, nil, err
		}
		fileDigests[rel] = sha256.Sum256(data)
		_, _ = h.Write([]byte(rel))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(data)
		_, _ = h.Write([]byte{0})
	}
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest, fileDigests, nil
}

func changedGraphInputPaths(before, after map[string][32]byte) []string {
	changed := make([]string, 0)
	seen := map[string]bool{}
	for path, digest := range before {
		if current, ok := after[path]; !ok || current != digest {
			changed = append(changed, path)
			seen[path] = true
		}
	}
	for path := range after {
		if !seen[path] {
			if _, ok := before[path]; !ok {
				changed = append(changed, path)
			}
		}
	}
	sort.Strings(changed)
	if len(changed) > 12 {
		changed = append(changed[:12], fmt.Sprintf("and %d more", len(changed)-12))
	}
	if len(changed) == 0 {
		return []string{"input set or ordering changed"}
	}
	return changed
}

// isBoundarySourceInput hashes both extracted languages and known unextracted
// production source classes. This makes coverage debt reproducible: changing
// a Java, shell, or other candidate caller cannot leave a falsely fresh graph.
func isBoundarySourceInput(rel, ext string) bool {
	if strings.Contains(rel, "/verification/") || strings.Contains(rel, "/__tests__/") || strings.Contains(rel, "/test/") || strings.Contains(rel, "/tests/") || strings.Contains(rel, "/testdata/") || strings.Contains(rel, "/fixtures/") || strings.Contains(rel, "/examples/") {
		return false
	}
	base := strings.ToLower(filepath.Base(rel))
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") || strings.Contains(base, ".e2e.") || strings.HasPrefix(base, "test-") || strings.HasPrefix(base, "test_") || strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_test.py") || strings.HasSuffix(base, "_test.java") || strings.HasSuffix(base, ".d.ts") || strings.HasSuffix(base, ".d.mts") || strings.HasSuffix(base, ".d.cts") {
		return false
	}
	return oneOf(ext, ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", ".py", ".sh", ".bash", ".java", ".kt", ".kts", ".rs", ".rb", ".php", ".cs", ".swift", ".dart", ".gradle", ".sql", ".xml")
}

func boundaryConfigPath(rel string) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/")
	for _, part := range parts {
		if part == "config" || part == "deploy" || part == "deployment" || part == "platforms" {
			return true
		}
	}
	return strings.HasPrefix(filepath.Base(rel), ".env")
}

// The edge extractors and input digest must walk the same authored tree.
// Exclude the packaged Electron renderer and the browser closure (including
// the temporary staging sibling). Both duplicate application and vendor code.
func skipBoundaryDir(path string) bool {
	name := filepath.Base(path)
	switch name {
	case ".git", "node_modules", ".venv", "venv", "vendor", "dist", "build", "generated", "gen", "test", "tests", "__tests__", "verification", "testdata", "fixtures", "examples", "docs", "coverage", ".cache", "tmp", "snapshots":
		return true
	}
	if retention.IsBuildSnapshotTemporaryName(name) {
		// The scenario root reserves the compiler's temporary names. Other
		// components can stage at a deeper level and carry an explicit marker.
		if filepath.Base(filepath.Dir(filepath.Dir(path))) == "scenarios" {
			return true
		}
		info, err := os.Lstat(filepath.Join(path, retention.BuildSnapshotTemporaryMarker))
		return err == nil && info.Mode().IsRegular()
	}
	if strings.HasPrefix(name, ".vrooli-artifact-stage-") {
		return true
	}
	slash := "/" + filepath.ToSlash(path)
	if name == "assets" {
		return strings.HasSuffix(slash, "/platforms/electron/renderer/assets")
	}
	return (name == "managed-browser" || strings.HasPrefix(name, ".build-driver-")) &&
		filepath.Base(filepath.Dir(path)) == "resources"
}

func boundaryID(rel string, line, column int) string {
	return fmt.Sprintf("%s:%d:%d", rel, line, column)
}

func applyBoundaryPolicies(root string, edges []Edge) ([]Edge, error) {
	path := filepath.Join(root, "docs/internal/platform/interoperability/fleet-boundary-policy.json")
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if os.IsNotExist(err) {
		return edges, nil
	}
	var doc boundaryPolicyDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode interop policy overlay %s: %w", path, err)
	}
	if doc.Version != 2 {
		return nil, fmt.Errorf("interop policy overlay %s: unsupported version %d; expected 2", path, doc.Version)
	}
	byID := make(map[string]int, len(edges))
	for i, edge := range edges {
		if prior, exists := byID[edge.ID]; exists {
			return nil, fmt.Errorf("duplicate interop edge ID %q at rows %d and %d", edge.ID, prior, i)
		}
		byID[edge.ID] = i
	}
	seenExternal := map[string]bool{}
	for _, policy := range doc.ExternalTargets {
		if policy.ID == "" || seenExternal[policy.ID] {
			return nil, fmt.Errorf("interop external-target overlay contains an empty or duplicate edge ID %q", policy.ID)
		}
		seenExternal[policy.ID] = true
		index, exists := byID[policy.ID]
		if !exists {
			return nil, fmt.Errorf("interop external-target entry %q has no current source edge; remove it or refresh its identity", policy.ID)
		}
		if !oneOf(policy.DependencyMode, "required", "optional") || !externalEnvPattern.MatchString(policy.ConfigEnv) || policy.Owner == "" || policy.Rationale == "" || policy.Evidence == "" {
			return nil, fmt.Errorf("interop external-target entry %q requires a valid config_env, required/optional dependency semantics, owner, rationale, and evidence", policy.ID)
		}
		if edges[index].Dependency != "missing" || edges[index].TargetKind != "scenario" {
			return nil, fmt.Errorf("interop external-target entry %q does not match an undeclared literal scenario edge", policy.ID)
		}
		if err := proveExternalConfigBinding(root, policy.ID, edges[index].Target, policy.ConfigEnv); err != nil {
			return nil, fmt.Errorf("interop external-target entry %q lacks source proof: %w", policy.ID, err)
		}
		edges[index].TargetKind = "external"
		edges[index].AddressingMode = "configurable-static"
		edges[index].Dependency = "external"
		edges[index].DependencyMode = policy.DependencyMode
		edges[index].ManifestDependencyMode = "not_applicable"
		edges[index].ExternalAddressing = &ExternalAddressing{ConfigEnv: policy.ConfigEnv, DependencyMode: policy.DependencyMode, Owner: policy.Owner, Rationale: policy.Rationale, Evidence: policy.Evidence}
	}
	seen := map[string]bool{}
	for _, policy := range doc.Policies {
		if policy.ID == "" {
			return nil, fmt.Errorf("interop policy overlay contains an empty edge ID")
		}
		if seen[policy.ID] {
			return nil, fmt.Errorf("interop policy overlay duplicates edge ID %q", policy.ID)
		}
		seen[policy.ID] = true
		index, exists := byID[policy.ID]
		if !exists {
			return nil, fmt.Errorf("interop policy overlay entry %q has no current source edge; remove it or refresh its identity", policy.ID)
		}
		edge := &edges[index]
		if err := validateBoundaryPolicy(policy); err != nil {
			return nil, fmt.Errorf("interop policy overlay entry %q: %w", policy.ID, err)
		}
		edge.Contract, edge.Schema, edge.Transport, edge.RESTReason = policy.Contract, policy.Schema, policy.Transport, policy.RESTReason
		edge.Authentication, edge.CallerAuthentication, edge.RecoveryPolicy = policy.Authentication, policy.CallerAuthentication, policy.RecoveryPolicy
		edge.DependencyMode = policy.DependencyMode
		edge.Disposition, edge.Owner, edge.Rationale, edge.Evidence = policy.Disposition, policy.Owner, policy.Rationale, policy.Evidence
	}
	return edges, nil
}

func buildCohorts(edges []Edge) []Cohort {
	type key struct{ kind, caller, target string }
	groups := map[key]*Cohort{}
	acceptance := map[string][]string{
		"target_resolution":    {"Resolve the target to one declared scenario or a reviewed target mapping; add a focused resolution test."},
		"dependency_parity":    {"Declare the runtime peer dependency with required/optional semantics, or remove the stale call; verify manifest parity."},
		"dependency_semantics": {"Classify the peer as required or optional and verify the matching failure behavior."},
		"contract_transport":   {"Link the schema and generated Connect client, or record a governed REST exception with a valid reason."},
		"authentication":       {"Record token propagation or an explicitly public operation and verify the boundary behavior."},
		"recovery_policy":      {"Record bounded retry/re-resolution/degrade behavior and test peer restart or unavailability."},
		"disposition":          {"Complete migration or record a reviewed exception with owner, rationale, and evidence."},
	}
	for _, edge := range edges {
		kinds := []string{}
		if edge.TargetKind == "dynamic" || edge.Target == "unknown" {
			kinds = append(kinds, "target_resolution")
		}
		if edge.Dependency == "missing" {
			kinds = append(kinds, "dependency_parity")
		}
		if edge.DependencyMode == "" || edge.DependencyMode == "unknown" || edge.DependencyMode == "unreviewed" || edge.ManifestDependencyMode == "" || edge.ManifestDependencyMode == "unknown" || edge.ManifestDependencyMode == "unreviewed" || edge.DependencyMode != edge.ManifestDependencyMode {
			kinds = append(kinds, "dependency_semantics")
		}
		if !validBoundaryContract(edge) {
			kinds = append(kinds, "contract_transport")
		}
		if edge.Authentication == "" || edge.Authentication == "unknown" || edge.Authentication == "unreviewed" {
			kinds = append(kinds, "authentication")
		}
		if edge.RecoveryPolicy == "" || edge.RecoveryPolicy == "unknown" || edge.RecoveryPolicy == "unreviewed" {
			kinds = append(kinds, "recovery_policy")
		}
		if edge.Disposition != "migrated" && edge.Disposition != "reviewed_exception" {
			kinds = append(kinds, "disposition")
		}
		for _, kind := range kinds {
			k := key{kind, edge.Caller, edge.Target}
			cohort := groups[k]
			if cohort == nil {
				id := kind + ":" + edge.Caller + ":" + edge.Target
				cohort = &Cohort{ID: id, Kind: kind, Caller: edge.Caller, Target: edge.Target, Owner: edge.Caller, WorkstreamOwner: workstreamOwner(kind), Status: "open", Acceptance: acceptance[kind]}
				groups[k] = cohort
			}
			cohort.Edges = append(cohort.Edges, edge.ID)
		}
	}
	out := make([]Cohort, 0, len(groups))
	for _, cohort := range groups {
		sort.Strings(cohort.Edges)
		out = append(out, *cohort)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func workstreamOwner(kind string) string {
	switch kind {
	case "target_resolution":
		return "E02/discovery-owner"
	case "contract_transport":
		return "E04/connect-migration-owner"
	case "dependency_parity", "dependency_semantics", "recovery_policy":
		return "E05/lifecycle-recovery-owner"
	default:
		return "E01/fleet-graph-owner"
	}
}

// BoundaryGraphFreshness returns a finding when the checked-in auto-generated
// graph is missing or no longer matches source. The comparison uses the same
// stable serializer as cmd/interop-graph.
func BoundaryGraphFreshness(root string, graph BoundaryGraph) (Finding, bool, error) {
	if _, err := os.Stat(filepath.Join(root, ".vrooli", "repo-contract.json")); err != nil {
		return Finding{}, false, nil // focused temporary fixtures have no repository authority
	}
	want, err := json.MarshalIndent(graph, "", "  ")
	if err != nil {
		return Finding{}, false, err
	}
	want = append(want, '\n')
	path := filepath.Join(root, "docs/internal/platform/interoperability/fleet-graph.json")
	got, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Finding{"INTEROP_FLEET_GRAPH_MISSING", "generated inter-scenario fleet graph is missing", "docs/internal/platform/interoperability/fleet-graph.json", "Run `cd scenarios/quality-health/api && GOWORK=off go run ./cmd/interop-graph`, review the diff, and commit the refreshed graph."}, true, nil
		}
		return Finding{}, false, err
	}
	if !bytes.Equal(got, want) {
		return Finding{"INTEROP_FLEET_GRAPH_STALE", "generated inter-scenario fleet graph does not match production source", "docs/internal/platform/interoperability/fleet-graph.json", "Run `cd scenarios/quality-health/api && GOWORK=off go run ./cmd/interop-graph`, review additions/removals and dispositions, then commit the refreshed graph."}, true, nil
	}
	return Finding{}, false, nil
}

// hardcodedScenarioAddressFindings detects loopback literals aimed at another
// scenario's declared API port. Same-scenario UI-to-API URLs are excluded.
func hardcodedScenarioAddressFindings(root string) ([]Finding, error) {
	ports, err := declaredAPIPorts(root)
	if err != nil {
		return nil, err
	}
	var findings []Finding
	err = filepath.WalkDir(filepath.Join(root, "scenarios"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.IsDir() {
			if skipBoundaryDir(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if !scannable(filepath.ToSlash(path)) || strings.HasSuffix(path, "_test.go") || strings.Contains(filepath.ToSlash(path), "/test/") || strings.Contains(filepath.ToSlash(path), "/tests/") {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		caller := scenarioForPath(rel)
		ext := strings.ToLower(filepath.Ext(path))
		comment := "//"
		if ext == ".py" || ext == ".sh" || ext == ".bash" || ext == ".yaml" || ext == ".yml" || ext == ".toml" {
			comment = "#"
		}
		for lineNo, line := range strings.Split(string(data), "\n") {
			line = stripLineComment(line, comment)
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			for _, match := range loopbackAddressPattern.FindAllStringSubmatch(line, -1) {
				port, _ := strconv.Atoi(match[1])
				target, ok := ports[port]
				if ok && target != caller {
					findings = append(findings, Finding{"INTEROP_HARDCODED_SCENARIO_ADDRESS", "hard-coded loopback address points at another scenario API port", relLine(rel, lineNo+1), "Resolve the target through the shared discovery contract; do not capture a scenario port in source."})
				}
			}
		}
		return nil
	})
	return findings, err
}

// BoundaryFindings applies transport, dependency, recovery, and disposition
// policy to graph rows. REST uses the endpoint-generation reasons plus the
// narrowly reviewed externally_owned_contract reason for outbound calls to a
// separately deployed Vrooli-owned capability with no local contract package.
func BoundaryFindings(edges []Edge) []Finding {
	var findings []Finding
	allowedREST := map[string]bool{"multipart_upload": true, "webhook_receiver": true, "third_party_shape": true, "ops_probe": true, "externally_owned_contract": true}
	for _, edge := range edges {
		if edge.TargetKind == "dynamic" || edge.Target == "unknown" {
			findings = append(findings, Finding{"INTEROP_DYNAMIC_TARGET_UNKNOWN", "production inter-scenario target cannot be resolved statically", edge.ID, "Use a literal scenario slug or add an explicit reviewed target mapping to the fleet graph."})
		}
		if edge.Dependency == "missing" {
			findings = append(findings, Finding{"INTEROP_UNDECLARED_SCENARIO_DEPENDENCY", "outbound scenario call has no matching .vrooli/service.json dependency", edge.ID, "Declare the target under dependencies.scenarios or remove the stale callsite."})
		}
		if edge.TargetKind == "external" {
			if edge.Dependency != "external" || edge.ManifestDependencyMode != "not_applicable" || edge.ExternalAddressing == nil || edge.ExternalAddressing.ConfigEnv == "" || edge.ExternalAddressing.DependencyMode != edge.DependencyMode || edge.ExternalAddressing.Owner == "" || edge.ExternalAddressing.Rationale == "" || edge.ExternalAddressing.Evidence == "" {
				findings = append(findings, Finding{"INTEROP_EXTERNAL_TARGET_REVIEW_MISSING", "external scenario target lacks a reviewed configurable-address disposition", edge.ID, "Record the configuration variable, owner, rationale, and evidence in fleet-boundary-policy.json; keep contract/auth/recovery disposition separate."})
			}
		}
		if !oneOf(edge.Transport, "connect", "rest") {
			findings = append(findings, Finding{"INTEROP_TRANSPORT_INVALID", "outbound boundary uses an unrecognized transport label", edge.ID, "Use generated Connect or record a governed REST exception."})
		}
		if edge.TargetKind == "external" {
			if !oneOf(edge.DependencyMode, "required", "optional") || edge.ManifestDependencyMode != "not_applicable" {
				findings = append(findings, Finding{"INTEROP_DEPENDENCY_SEMANTICS_UNKNOWN", "external target does not declare required/optional behavior separately from local lifecycle dependencies", edge.ID, "Record required/optional semantics and classify the target as external with owner evidence."})
			}
		} else if !oneOf(edge.DependencyMode, "required", "optional") || !oneOf(edge.ManifestDependencyMode, "required", "optional") {
			findings = append(findings, Finding{"INTEROP_DEPENDENCY_SEMANTICS_UNKNOWN", "outbound scenario dependency is not classified as required or optional", edge.ID, "Record dependency_semantics as required or optional and align failure behavior with that choice."})
		} else if edge.DependencyMode != edge.ManifestDependencyMode {
			findings = append(findings, Finding{"INTEROP_DEPENDENCY_SEMANTICS_MISMATCH", "reviewed required/optional behavior differs from the service manifest", edge.ID, "Align the service manifest and reviewed dependency_semantics, then verify unavailable-peer behavior."})
		}
		switch edge.Contract {
		case "proto":
			if edge.Schema == "" || edge.Schema == "unknown" || edge.Schema == "unreviewed" {
				findings = append(findings, Finding{"INTEROP_CONTRACT_SCHEMA_MISSING", "proto-owned boundary does not identify its service or operation schema", edge.ID, "Set schema to the owning fully qualified proto service/method or schema path."})
			}
			if edge.Transport != "connect" && !(edge.Transport == "rest" && allowedREST[edge.RESTReason]) {
				findings = append(findings, Finding{"INTEROP_PROTO_TRANSPORT_UNTYPED", "proto-owned scenario operation does not use generated Connect transport or a justified REST exception", edge.ID, "Use the generated Connect client, or set a governed REST reason; externally_owned_contract requires an external target review."})
			}
		case "rest_exception":
			if edge.Transport != "rest" || !allowedREST[edge.RESTReason] {
				findings = append(findings, Finding{"INTEROP_REST_REASON_INVALID", "REST exception does not use a governed reason", edge.ID, "Use a governed REST reason; externally_owned_contract requires a separately reviewed external target."})
			}
			if edge.RESTReason == "externally_owned_contract" && edge.TargetKind != "external" {
				findings = append(findings, Finding{"INTEROP_EXTERNAL_CONTRACT_TARGET_INVALID", "externally_owned_contract is only valid for a reviewed external target", edge.ID, "Use the target's local proto contract, or add a complete external target disposition with owner, rationale, configuration, and evidence."})
			}
		default:
			findings = append(findings, Finding{"INTEROP_CONTRACT_UNKNOWN", "outbound boundary lacks a recognized typed contract or reviewed REST exception", edge.ID, "Set contract to proto with schema identity, or rest_exception with a governed reason and reviewed evidence."})
		}
		if !oneOf(edge.RecoveryPolicy, "bounded_retry_reresolve", "fail_fast", "degrade", "no_retry") {
			findings = append(findings, Finding{"INTEROP_RECOVERY_POLICY_MISSING", "outbound boundary has no reviewed bounded recovery policy", edge.ID, "Record required/optional behavior and bounded retry, re-resolution, or degrade policy with owner evidence."})
		}
		if edge.Authentication == "external_requirement_unknown" && edge.TargetKind == "external" && edge.CallerAuthentication == "no_credentials_sent" {
			findings = append(findings, Finding{"INTEROP_AUTH_POLICY_MISSING", "external service authentication requirement is unverified; source evidence records that the caller sends no credentials", edge.ID, "Verify the upstream authentication contract. Keep caller_authentication=no_credentials_sent separate from the peer's requirement."})
		} else if !oneOf(edge.Authentication, "service_token", "public", "third_party", "none") {
			findings = append(findings, Finding{"INTEROP_AUTH_POLICY_MISSING", "outbound boundary has no reviewed authentication policy", edge.ID, "Record service-token propagation, explicit public access, or another reviewed authentication policy."})
		}
		if edge.Disposition != "migrated" && edge.Disposition != "reviewed_exception" {
			findings = append(findings, Finding{"INTEROP_BOUNDARY_UNREVIEWED", "outbound boundary lacks migration or reviewed-exception disposition", edge.ID, "Migrate this caller or record a reviewed exception, owner, rationale, and review evidence."})
		}
		if edge.Disposition == "reviewed_exception" && (edge.Owner == "" || edge.Rationale == "" || edge.Evidence == "") {
			findings = append(findings, Finding{"INTEROP_EXCEPTION_EVIDENCE_MISSING", "reviewed exception lacks owner, rationale, or evidence", edge.ID, "Record the reviewing owner, reason this boundary remains exceptional, and a durable evidence path."})
		}
		if edge.Disposition == "migrated" && (edge.Owner == "" || edge.Evidence == "") {
			findings = append(findings, Finding{"INTEROP_MIGRATION_EVIDENCE_MISSING", "migrated boundary lacks an owner or verification evidence", edge.ID, "Record the accountable owner and durable evidence that validates this boundary migration."})
		}
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Code != findings[j].Code {
			return findings[i].Code < findings[j].Code
		}
		return findings[i].Location < findings[j].Location
	})
	return findings
}

var externalEnvPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// BoundaryReadinessFindings combines row policy validation with the address
// drift guard so the owner command cannot mistake a fresh graph for a safe
// boundary inventory.
func BoundaryReadinessFindings(root string, edges []Edge) ([]Finding, error) {
	findings := BoundaryFindings(edges)
	coverageFindings, err := BoundaryCoverageFindings(root)
	if err != nil {
		return nil, err
	}
	findings = append(findings, coverageFindings...)
	addresses, err := hardcodedScenarioAddressFindings(root)
	if err != nil {
		return nil, err
	}
	findings = append(findings, addresses...)
	notifications, err := NotificationManifestFindings(root)
	if err != nil {
		return nil, err
	}
	findings = append(findings, notifications...)
	appDelivery, err := NotificationAppDeliveryFindings(root)
	if err != nil {
		return nil, err
	}
	findings = append(findings, appDelivery...)
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].Code != findings[j].Code {
			return findings[i].Code < findings[j].Code
		}
		return findings[i].Location < findings[j].Location
	})
	return findings, nil
}

func BoundaryCoverageFindings(root string) ([]Finding, error) {
	gaps, err := loadCoverageGaps(root)
	if err != nil {
		return nil, err
	}
	findings := make([]Finding, 0, len(gaps))
	for _, gap := range gaps {
		if gap.Status != "validated" {
			code := "INTEROP_EDGE_CLASS_COVERAGE_OPEN"
			if gap.Owner == "E03/notification-owner" {
				code = "INTEROP_NOTIFICATION_PUBLISHER_COVERAGE_OPEN"
			}
			findings = append(findings, Finding{code, "production edge class is not yet validated by the source extractor", gap.ID, fmt.Sprintf("Owner %s must add extraction for %s and attach positive/negative fixtures before closing this gap.", gap.Owner, gap.Class)})
		}
	}
	return findings, nil
}

func loadCoverageGaps(root string) ([]CoverageGap, error) {
	ownerSource := filepath.Join(root, "scenarios/quality-health/api/internal/contractscan/interop.go")
	_, ownerErr := os.Stat(ownerSource)
	realOwnerRoot := ownerErr == nil
	if ownerErr != nil && !os.IsNotExist(ownerErr) {
		return nil, ownerErr
	}
	path := filepath.Join(root, "docs/internal/platform/interoperability/fleet-boundary-policy.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if realOwnerRoot {
				return nil, fmt.Errorf("interop coverage policy %s is required and must list all required coverage gaps", path)
			}
			return nil, nil
		}
		return nil, err
	}
	var doc boundaryPolicyDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode interop coverage gaps %s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, gap := range doc.CoverageGaps {
		if gap.ID == "" || gap.Class == "" || gap.Owner == "" || gap.Evidence == "" || len(gap.Acceptance) == 0 || !oneOf(gap.Status, "open", "validated") {
			return nil, fmt.Errorf("coverage gap requires id, class, owner, open/validated status, evidence, and acceptance: %+v", gap)
		}
		if seen[gap.ID] {
			return nil, fmt.Errorf("duplicate interop coverage gap ID %q", gap.ID)
		}
		if gap.Status == "validated" {
			if len(gap.ProductionEdges) == 0 {
				return nil, fmt.Errorf("validated evidence must declare at least one expected production edge")
			}
			seenEdges := map[string]bool{}
			for _, expected := range gap.ProductionEdges {
				if expected.ID == "" || expected.Caller == "" || expected.Target == "" || expected.TargetKind == "" || expected.Transport == "" || expected.AddressingMode == "" {
					return nil, fmt.Errorf("validated production edge requires id, caller, target, target_kind, transport, and addressing_mode")
				}
				if seenEdges[expected.ID] {
					return nil, fmt.Errorf("validated evidence repeats production edge %q", expected.ID)
				}
				seenEdges[expected.ID] = true
			}
			if err := validateCoverageGapEvidence(root, gap); err != nil {
				return nil, fmt.Errorf("coverage gap %q is marked validated without verifiable extractor/test evidence: %w", gap.ID, err)
			}
		}
		seen[gap.ID] = true
	}
	// The owner implementation path identifies the real repository. Fixture
	// roots intentionally do not need to carry its incomplete-class ledger.
	if realOwnerRoot {
		missing := []string{}
		for _, required := range requiredCoverageGapIDs {
			if !seen[required] {
				missing = append(missing, required)
			}
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("interop coverage overlay omits required gap IDs: %s", strings.Join(missing, ", "))
		}
	}
	return doc.CoverageGaps, nil
}

func validateCoverageProductionEdges(edges []Edge, gaps []CoverageGap) error {
	byID := make(map[string]Edge, len(edges))
	for _, edge := range edges {
		byID[edge.ID] = edge
	}
	for _, gap := range gaps {
		if gap.Status != "validated" {
			continue
		}
		for _, expected := range gap.ProductionEdges {
			actual, ok := byID[expected.ID]
			if !ok {
				return fmt.Errorf("validated coverage gap %q expects production edge %q, but extraction did not produce it", gap.ID, expected.ID)
			}
			if actual.Caller != expected.Caller || actual.Target != expected.Target || actual.TargetKind != expected.TargetKind || actual.Transport != expected.Transport || actual.AddressingMode != expected.AddressingMode {
				return fmt.Errorf("validated coverage gap %q production edge %q changed: got caller=%q target=%q target_kind=%q transport=%q addressing_mode=%q", gap.ID, expected.ID, actual.Caller, actual.Target, actual.TargetKind, actual.Transport, actual.AddressingMode)
			}
		}
	}
	return nil
}

func validateCoverageGapEvidence(root string, gap CoverageGap) error {
	const extractorRoot = "scenarios/quality-health/api/internal/contractscan/"
	ownerStart := strings.Index(gap.Evidence, extractorRoot)
	if ownerStart < 0 {
		return fmt.Errorf("evidence must identify the owning contractscan extractor")
	}
	ownerReference := gap.Evidence[ownerStart:]
	ownerEnd := strings.Index(ownerReference, ".go")
	if ownerEnd < 0 {
		return fmt.Errorf("evidence must identify a source file for the owning extractor")
	}
	ownerPath := filepath.Join(root, filepath.FromSlash(ownerReference[:ownerEnd+3]))
	ownerData, err := os.ReadFile(ownerPath)
	if err != nil {
		return fmt.Errorf("owning extractor source does not exist: %w", err)
	}
	ownerFile, err := parser.ParseFile(token.NewFileSet(), ownerPath, ownerData, 0)
	if err != nil {
		return fmt.Errorf("parse owning extractor source: %w", err)
	}
	referenceTail := ownerReference[ownerEnd+3:]
	if !strings.HasPrefix(referenceTail, ":") {
		return fmt.Errorf("evidence must name the extractor function after the source path")
	}
	extractorName := strings.TrimSpace(strings.SplitN(strings.TrimPrefix(referenceTail, ":"), ";", 2)[0])
	if extractorName == "" || !fileDeclaresFunction(ownerFile, extractorName) {
		return fmt.Errorf("evidence extractor %q is not declared in the referenced source", extractorName)
	}
	if gap.PositiveTest == "" || gap.NegativeTest == "" || gap.PositiveTest == gap.NegativeTest {
		return fmt.Errorf("validated evidence must name distinct positive_test and negative_test functions")
	}
	if gap.PositiveEdgeCount < 1 || gap.NegativeEdgeCount == nil || *gap.NegativeEdgeCount != 0 {
		return fmt.Errorf("validated evidence must declare a positive nonzero and negative zero edge count")
	}
	if !strings.Contains(gap.Evidence, gap.PositiveTest) || !strings.Contains(gap.Evidence, gap.NegativeTest) {
		return fmt.Errorf("positive_test and negative_test must also be listed in evidence")
	}
	tests := map[string]coverageTestProof{}
	testRoot := filepath.Join(root, filepath.FromSlash(extractorRoot))
	err = filepath.WalkDir(testRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if ok && function.Recv == nil {
				shadowsExtractor := fileShadowsIdentifier(file, extractorName) || functionShadowsIdentifier(function, extractorName)
				calls := map[string]bool{}
				resultNames := map[string]bool{}
				resultWrites := map[string][]coverageResultWrite{}
				testT := testingTName(function)
				inspectTestBody(function.Body, func(node ast.Node) bool {
					assignment, ok := node.(*ast.AssignStmt)
					if !ok {
						return true
					}
					fromExtractorLHS := map[int]bool{}
					if len(assignment.Rhs) == 1 {
						call, ok := assignment.Rhs[0].(*ast.CallExpr)
						callee, isIdentifier := callCalleeIdentifier(call)
						if ok && isIdentifier && callee == extractorName {
							for index := range assignment.Lhs {
								fromExtractorLHS[index] = true
							}
						}
					} else {
						for index, value := range assignment.Rhs {
							call, ok := value.(*ast.CallExpr)
							callee, isIdentifier := callCalleeIdentifier(call)
							if ok && isIdentifier && callee == extractorName && index < len(assignment.Lhs) {
								fromExtractorLHS[index] = true
							}
						}
					}
					for index, lhs := range assignment.Lhs {
						result, ok := lhs.(*ast.Ident)
						if !ok {
							continue
						}
						if fromExtractorLHS[index] {
							resultNames[result.Name] = true
							resultWrites[result.Name] = append(resultWrites[result.Name], coverageResultWrite{position: assignment.Pos(), fromExtractor: true})
						} else if resultNames[result.Name] {
							resultWrites[result.Name] = append(resultWrites[result.Name], coverageResultWrite{position: assignment.Pos()})
						}
					}
					return true
				})
				inspectTestBody(function.Body, func(node ast.Node) bool {
					call, ok := node.(*ast.CallExpr)
					if !ok {
						return true
					}
					if callee, ok := call.Fun.(*ast.Ident); ok {
						calls[callee.Name] = true
					}
					return true
				})
				assertionForCount := func(expected int) bool {
					found := false
					inspectTestBody(function.Body, func(node ast.Node) bool {
						branch, ok := node.(*ast.IfStmt)
						if !ok {
							return true
						}
						resultName, countMatches := edgeCountMismatchResultName(branch.Cond, resultNames, expected)
						if !countMatches || testT == "" || !extractorResultIsFresh(resultWrites[resultName], branch.Pos()) {
							return true
						}
						for _, statement := range branch.Body.List {
							expression, ok := statement.(*ast.ExprStmt)
							if !ok {
								continue
							}
							call, ok := expression.X.(*ast.CallExpr)
							if !ok {
								continue
							}
							selector, ok := call.Fun.(*ast.SelectorExpr)
							if !ok {
								continue
							}
							receiver, ok := selector.X.(*ast.Ident)
							if ok && receiver.Name == testT && oneOf(selector.Sel.Name, "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow") {
								found = true
							}
						}
						return true
					})
					return found
				}
				tests[function.Name.Name] = coverageTestProof{callsExtractor: calls[extractorName] && !shadowsExtractor, shadowsExtractor: shadowsExtractor, positiveCount: assertionForCount(gap.PositiveEdgeCount), negativeCount: assertionForCount(*gap.NegativeEdgeCount)}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("read owning fixture tests: %w", err)
	}
	for index, testName := range []string{gap.PositiveTest, gap.NegativeTest} {
		test, ok := tests[testName]
		if !ok {
			return fmt.Errorf("evidence test %s does not exist in owning fixture sources", testName)
		}
		if test.shadowsExtractor {
			return fmt.Errorf("evidence test %s shadows extractor %s instead of resolving the owning function", testName, extractorName)
		}
		if !test.callsExtractor {
			return fmt.Errorf("evidence test %s does not call extractor %s", testName, extractorName)
		}
		assertsExpectedCount := test.positiveCount
		if index == 1 {
			assertsExpectedCount = test.negativeCount
		}
		if !assertsExpectedCount {
			return fmt.Errorf("evidence test %s does not assert the expected %s edge count from the extractor result", testName, map[bool]string{true: "positive", false: "negative"}[index == 0])
		}
	}
	return nil
}

func testingTName(function *ast.FuncDecl) string {
	if function.Type.Params == nil {
		return ""
	}
	for _, field := range function.Type.Params.List {
		typ := field.Type
		if pointer, ok := typ.(*ast.StarExpr); ok {
			typ = pointer.X
		}
		selector, ok := typ.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "T" {
			continue
		}
		pkg, ok := selector.X.(*ast.Ident)
		if ok && pkg.Name == "testing" && len(field.Names) == 1 {
			return field.Names[0].Name
		}
	}
	return ""
}

func fileShadowsIdentifier(file *ast.File, name string) bool {
	for _, declaration := range file.Imports {
		importName := ""
		if declaration.Name != nil {
			importName = declaration.Name.Name
			if importName == "." {
				return true
			}
		} else if importPath, err := strconv.Unquote(declaration.Path.Value); err == nil {
			if separator := strings.LastIndex(importPath, "/"); separator >= 0 {
				importPath = importPath[separator+1:]
			}
			importName = importPath
		}
		if importName == name {
			return true
		}
	}
	for _, declaration := range file.Decls {
		switch current := declaration.(type) {
		case *ast.FuncDecl:
			if current.Name.Name == name {
				return true
			}
		case *ast.GenDecl:
			for _, spec := range current.Specs {
				switch typed := spec.(type) {
				case *ast.TypeSpec:
					if typed.Name.Name == name {
						return true
					}
				case *ast.ValueSpec:
					for _, declared := range typed.Names {
						if declared.Name == name {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

func functionShadowsIdentifier(function *ast.FuncDecl, name string) bool {
	fieldsContain := func(fields *ast.FieldList) bool {
		if fields == nil {
			return false
		}
		for _, field := range fields.List {
			for _, fieldName := range field.Names {
				if fieldName.Name == name {
					return true
				}
			}
		}
		return false
	}
	if fieldsContain(function.Type.Params) || fieldsContain(function.Type.Results) {
		return true
	}
	shadowed := false
	inspectTestBody(function.Body, func(node ast.Node) bool {
		if shadowed {
			return false
		}
		switch current := node.(type) {
		case *ast.TypeSpec:
			if current.Name.Name == name {
				shadowed = true
				return false
			}
		case *ast.ValueSpec:
			for _, declared := range current.Names {
				if declared.Name == name {
					shadowed = true
					return false
				}
			}
		case *ast.AssignStmt:
			if current.Tok == token.DEFINE {
				for _, lhs := range current.Lhs {
					if declared, ok := lhs.(*ast.Ident); ok && declared.Name == name {
						shadowed = true
						return false
					}
				}
			}
		case *ast.RangeStmt:
			if current.Tok == token.DEFINE {
				for _, lhs := range []ast.Expr{current.Key, current.Value} {
					if declared, ok := lhs.(*ast.Ident); ok && declared.Name == name {
						shadowed = true
						return false
					}
				}
			}
		}
		return true
	})
	return shadowed
}

func inspectTestBody(body *ast.BlockStmt, visit func(ast.Node) bool) {
	ast.Inspect(body, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if _, nestedFunction := node.(*ast.FuncLit); nestedFunction {
			return false
		}
		return visit(node)
	})
}

func fileDeclaresFunction(file *ast.File, name string) bool {
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if ok && function.Name.Name == name {
			return true
		}
	}
	return false
}

func callCalleeIdentifier(call *ast.CallExpr) (string, bool) {
	if call == nil {
		return "", false
	}
	identifier, ok := call.Fun.(*ast.Ident)
	if !ok {
		return "", false
	}
	return identifier.Name, true
}

func edgeCountMismatchResultName(expression ast.Expr, resultNames map[string]bool, expected int) (string, bool) {
	comparison, ok := expression.(*ast.BinaryExpr)
	if !ok || comparison.Op != token.NEQ {
		return "", false
	}
	check := func(countExpr, expectedExpr ast.Expr) (string, bool) {
		call, ok := countExpr.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return "", false
		}
		callee, ok := call.Fun.(*ast.Ident)
		if !ok || callee.Name != "len" {
			return "", false
		}
		result, ok := call.Args[0].(*ast.Ident)
		if !ok || !resultNames[result.Name] {
			return "", false
		}
		literal, ok := expectedExpr.(*ast.BasicLit)
		if !ok || literal.Kind != token.INT {
			return "", false
		}
		value, err := strconv.Atoi(literal.Value)
		return result.Name, err == nil && value == expected
	}
	if name, ok := check(comparison.X, comparison.Y); ok {
		return name, true
	}
	return check(comparison.Y, comparison.X)
}

func extractorResultIsFresh(writes []coverageResultWrite, assertion token.Pos) bool {
	var source token.Pos
	for _, write := range writes {
		if write.fromExtractor && write.position < assertion {
			if source.IsValid() {
				return false
			}
			source = write.position
		}
	}
	if !source.IsValid() {
		return false
	}
	for _, write := range writes {
		if !write.fromExtractor && write.position > source && write.position < assertion {
			return false
		}
	}
	return true
}

var requiredCoverageGapIDs = []string{
	"go-wrapper-dataflow",
	"typescript-alias-dataflow",
	"python-client-and-wrapper",
	"python-other-configured-clients",
	"android-java-and-other-scenario-languages",
	"event-queue-targets",
	"general-scenario-cli-subprocess",
	"static-deployed-remote-desktop-config",
	"notification-publisher-language-alias",
	"service-principal-runtime-targets",
	"control-plane-scenario-callers",
	"go-cli-port-resolved-clients",
}

func oneOf(value string, values ...string) bool {
	for _, candidate := range values {
		if value == candidate {
			return true
		}
	}
	return false
}

func validateBoundaryPolicy(policy BoundaryPolicy) error {
	if policy.Contract != "proto" && policy.Contract != "rest_exception" {
		return fmt.Errorf("contract must be proto or rest_exception")
	}
	if !oneOf(policy.Transport, "connect", "rest") {
		return fmt.Errorf("transport must be connect or rest")
	}
	if policy.RESTReason != "" && !oneOf(policy.RESTReason, "multipart_upload", "webhook_receiver", "third_party_shape", "ops_probe", "externally_owned_contract") {
		return fmt.Errorf("REST reason is not recognized")
	}
	if policy.Contract == "proto" && (policy.Schema == "" || policy.Schema == "unknown" || policy.Schema == "unreviewed") {
		return fmt.Errorf("proto contract requires a schema identity")
	}
	if policy.Contract == "proto" && policy.Transport != "connect" && !(policy.Transport == "rest" && oneOf(policy.RESTReason, "multipart_upload", "webhook_receiver", "third_party_shape", "ops_probe", "externally_owned_contract")) {
		return fmt.Errorf("proto contract requires Connect or a governed REST reason")
	}
	if policy.Contract == "rest_exception" && (policy.Transport != "rest" || !oneOf(policy.RESTReason, "multipart_upload", "webhook_receiver", "third_party_shape", "ops_probe", "externally_owned_contract")) {
		return fmt.Errorf("REST exception requires REST transport and a governed reason")
	}
	if policy.Authentication == "external_requirement_unknown" {
		if policy.CallerAuthentication != "no_credentials_sent" {
			return fmt.Errorf("external_requirement_unknown requires caller_authentication=no_credentials_sent")
		}
	} else if !oneOf(policy.Authentication, "service_token", "public", "third_party", "none") {
		return fmt.Errorf("authentication must use a recognized taxonomy value")
	}
	if !oneOf(policy.DependencyMode, "required", "optional") {
		return fmt.Errorf("dependency_semantics must be required or optional")
	}
	if !oneOf(policy.RecoveryPolicy, "bounded_retry_reresolve", "fail_fast", "degrade", "no_retry") {
		return fmt.Errorf("recovery_policy must use a recognized taxonomy value")
	}
	if policy.Disposition != "migrated" && policy.Disposition != "reviewed_exception" {
		return fmt.Errorf("disposition must be migrated or reviewed_exception")
	}
	if policy.Owner == "" || policy.Evidence == "" || (policy.Disposition == "reviewed_exception" && policy.Rationale == "") {
		return fmt.Errorf("completed disposition requires an owner and evidence; exceptions also require rationale")
	}
	return nil
}

func validBoundaryContract(edge Edge) bool {
	allowedREST := edge.Transport == "rest" && (edge.RESTReason == "multipart_upload" || edge.RESTReason == "webhook_receiver" || edge.RESTReason == "third_party_shape" || edge.RESTReason == "ops_probe" || edge.RESTReason == "externally_owned_contract")
	switch edge.Contract {
	case "proto":
		return edge.Schema != "" && edge.Schema != "unknown" && edge.Schema != "unreviewed" && (edge.Transport == "connect" || allowedREST)
	case "rest_exception":
		return allowedREST
	default:
		return false
	}
}

func scenarioForPath(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) < 3 || parts[0] != "scenarios" {
		return ""
	}
	return parts[1]
}

func stringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconvUnquote(lit.Value)
	return value, err == nil
}

func manifestDeclares(root, caller, target string) bool {
	path := filepath.Join(root, "scenarios", caller, ".vrooli", "service.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var doc struct {
		Dependencies struct {
			Scenarios map[string]json.RawMessage `json:"scenarios"`
		} `json:"dependencies"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return false
	}
	if _, ok := doc.Dependencies.Scenarios[target]; ok {
		return true
	}
	for _, raw := range doc.Dependencies.Scenarios {
		var slug string
		if json.Unmarshal(raw, &slug) == nil && slug == target {
			return true
		}
	}
	return false
}

func manifestDependencyMode(root, caller, target string) string {
	path := filepath.Join(root, "scenarios", caller, ".vrooli", "service.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "unknown"
	}
	var doc struct {
		Dependencies struct {
			Scenarios map[string]json.RawMessage `json:"scenarios"`
		} `json:"dependencies"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return "unknown"
	}
	if raw, ok := doc.Dependencies.Scenarios[target]; ok {
		var dependency struct {
			Required *bool `json:"required"`
		}
		if json.Unmarshal(raw, &dependency) == nil && dependency.Required != nil {
			if *dependency.Required {
				return "required"
			}
			return "optional"
		}
		return "unknown"
	}
	for _, raw := range doc.Dependencies.Scenarios {
		var slug string
		if json.Unmarshal(raw, &slug) == nil && slug == target {
			return "unknown"
		}
	}
	return "unknown"
}

func strconvUnquote(s string) (string, error) { return strconv.Unquote(s) }
