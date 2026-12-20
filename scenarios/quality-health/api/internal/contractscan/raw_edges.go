package contractscan

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var scenarioCLICommand = regexp.MustCompile(`(?i)(?:^|\s)vrooli(?:\.exe)?\s+scenario\s+(?:run|start|invoke|call|port)\s+([a-z0-9]+(?:-[a-z0-9]+)*)(?:\s|$)`)

// rawEdgeExtractor finds production Go boundary calls that bypass the scenario
// URL resolver. It deliberately requires destination evidence (a literal URL
// whose port is declared by another scenario) so ordinary external API clients
// and local process execution do not become false inter-scenario edges.
// Resolver-based calls remain owned by BuildBoundaryGraph and are not emitted
// here; this component only reports directly-addressed raw calls.
func rawEdgeExtractor(root string) ([]Edge, error) {
	if _, err := os.Stat(filepath.Join(root, "scenarios")); os.IsNotExist(err) {
		return nil, nil
	}
	ports, err := declaredAPIPorts(root)
	if err != nil {
		return nil, err
	}
	var edges []Edge
	err = filepath.WalkDir(filepath.Join(root, "scenarios"), func(path string, d os.DirEntry, walkErr error) error {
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
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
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
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		staticStrings := goStringConstants(file)
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			target, kind := rawCallTarget(call, ports, file, staticStrings)
			if target == "" || target == caller {
				return true
			}
			pos := fset.Position(call.Pos())
			dep := "declared"
			if !manifestDeclares(root, caller, target) {
				dep = "missing"
			}
			mode := "static-address"
			if kind == "runner" || kind == "subprocess" {
				mode = "scenario-runner"
			}
			if kind == "event" {
				mode = "explicit-event-target"
			}
			depMode := manifestDependencyMode(root, caller, target)
			edges = append(edges, Edge{ID: boundaryID(rel, pos.Line, pos.Column), Caller: caller, Target: target, TargetKind: "scenario", AddressingMode: mode, Contract: "unknown", Schema: "unknown", Transport: kind, Authentication: "unknown", Dependency: dep, DependencyMode: depMode, ManifestDependencyMode: depMode, RecoveryPolicy: "unknown", Disposition: "unreviewed"})
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	eventEdges, err := extractEventBroadcastEdges(root)
	if err != nil {
		return nil, err
	}
	edges = append(edges, eventEdges...)
	eventSubscriptionEdges, err := extractEventSubscriptionEdges(root)
	if err != nil {
		return nil, err
	}
	edges = append(edges, eventSubscriptionEdges...)
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges, nil
}

func declaredAPIPorts(root string) (map[int]string, error) {
	ports := map[int]string{}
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
		if d.Name() != "service.json" || filepath.Base(filepath.Dir(path)) != ".vrooli" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		var doc struct {
			Ports struct {
				API struct {
					Port int `json:"port"`
				} `json:"api"`
			} `json:"ports"`
		}
		if err := json.Unmarshal(data, &doc); err != nil || doc.Ports.API.Port < 1 {
			return nil
		}
		slug := filepath.Base(filepath.Dir(filepath.Dir(path)))
		if prior := ports[doc.Ports.API.Port]; prior != "" && prior != slug {
			left, right := prior, slug
			if right < left {
				left, right = right, left
			}
			return fmt.Errorf("scenario API port %d is declared by both %s and %s; boundary destination inference is ambiguous", doc.Ports.API.Port, left, right)
		}
		ports[doc.Ports.API.Port] = slug
		return nil
	})
	return ports, err
}

// rawCallAddress recognizes only common direct URL-taking transports. Keeping
// this list narrow avoids attributing arbitrary external clients to scenarios.
func rawCallAddress(call *ast.CallExpr, resolve func(ast.Expr) (string, bool)) (transport, address string) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 {
		return "", ""
	}
	name := sel.Sel.Name
	switch name {
	case "Get", "Post", "Head", "NewRequest", "NewRequestWithContext", "Dial", "DialContext", "DialURL":
		arg := 0
		if name == "NewRequest" {
			arg = 1
		}
		if name == "NewRequestWithContext" {
			arg = 2
		}
		if len(call.Args) <= arg {
			return "", ""
		}
		value, ok := resolve(call.Args[arg])
		if ok && value != "" {
			transport = "http"
			if name == "Dial" || name == "DialContext" || name == "DialURL" {
				transport = "websocket"
			}
			return transport, value
		}
	}
	return "", ""
}

// rawCallTarget extends direct-address detection with only explicit destination
// signals: scenario ports in literal URLs, scenario execution commands, named
// scenario runner methods, and publish calls carrying TargetScenario metadata.
// Generic subprocesses and generic event publishing are intentionally omitted.
func rawCallTarget(call *ast.CallExpr, ports map[int]string, file *ast.File, globals map[string]string) (target, transport string) {
	// Most calls have no destination. Only inspect lexical scope when a
	// supported transport actually takes an identifier as an address.
	var locals map[string]string
	resolve := func(expr ast.Expr) (string, bool) {
		id, ok := expr.(*ast.Ident)
		if !ok {
			return stringLiteral(expr)
		}
		if locals == nil {
			locals = goFunctionStringConstants(file, call.Pos())
		}
		if value, local := locals[id.Name]; local {
			return value, true
		}
		value, ok := globals[id.Name]
		return value, ok
	}
	if kind, addr := rawCallAddress(call, resolve); kind != "" {
		parsed, err := url.Parse(addr)
		if err == nil {
			if port, err := strconv.Atoi(parsed.Port()); err == nil {
				if scenario := ports[port]; scenario != "" {
					return scenario, kind
				}
			}
		}
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	name := sel.Sel.Name
	if name == "Command" || name == "CommandContext" {
		start := 0
		if name == "CommandContext" {
			start = 1
		}
		if len(call.Args) <= start {
			return "", ""
		}
		// A directly addressed URL is stronger evidence than an embedded CLI invocation.
		var commandTarget string
		for _, arg := range call.Args[start:] {
			text, ok := resolve(arg)
			if !ok {
				continue
			}
			if strings.Contains(text, "://") {
				if parsed, err := url.Parse(text); err == nil {
					if port, err := strconv.Atoi(parsed.Port()); err == nil {
						if scenario := ports[port]; scenario != "" {
							return scenario, "subprocess"
						}
					}
				}
			}
			if commandTarget == "" {
				if match := scenarioCLICommand.FindStringSubmatch(text); len(match) == 2 {
					commandTarget = match[1]
				}
			}
		}
		if commandTarget != "" {
			return commandTarget, "subprocess"
		}
		if len(call.Args) < start+4 {
			return "", ""
		}
		bin, okBin := stringLiteral(call.Args[start])
		op, okOp := stringLiteral(call.Args[start+1])
		action, okAction := stringLiteral(call.Args[start+2])
		if okBin && (bin == "vrooli" || bin == "vrooli.exe") && okOp && op == "scenario" && okAction && oneOf(action, "run", "start", "invoke", "call", "port") {
			if slug, ok := stringLiteral(call.Args[start+3]); ok && validScenarioSlug(slug) {
				return slug, "subprocess"
			}
		}
		return "", ""
	}
	if name == "RunScenario" || name == "InvokeScenario" || name == "CallScenario" || name == "StartScenario" {
		for _, arg := range call.Args {
			if slug, ok := stringLiteral(arg); ok && validScenarioSlug(slug) {
				return slug, "runner"
			}
		}
	}
	if name == "Publish" || name == "PublishEvent" || name == "Emit" || name == "EmitEvent" {
		for _, arg := range call.Args {
			if slug := targetScenarioField(arg); validScenarioSlug(slug) {
				return slug, "event"
			}
		}
	}
	return "", ""
}

func goStringConstants(file *ast.File) map[string]string {
	values := map[string]string{}
	for _, declaration := range file.Decls {
		current, ok := declaration.(*ast.GenDecl)
		if !ok || current.Tok != token.CONST {
			continue
		}
		for _, spec := range current.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range valueSpec.Names {
				if i < len(valueSpec.Values) {
					if value, ok := stringLiteral(valueSpec.Values[i]); ok {
						values[name.Name] = value
					}
				}
			}
		}
	}
	return values
}

// goFunctionStringConstants returns only unambiguous literal assignments from
// the function containing callPos. Function-local values must never be pooled
// across the file: doing so can attribute one helper's unrelated URL to another
// function's network call.
func goFunctionStringConstants(file *ast.File, callPos token.Pos) map[string]string {
	var body *ast.BlockStmt
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil || callPos < function.Body.Pos() || callPos > function.Body.End() {
			continue
		}
		body = function.Body
	}
	if body == nil {
		return nil
	}
	for {
		var nested *ast.BlockStmt
		ast.Inspect(body, func(node ast.Node) bool {
			literal, ok := node.(*ast.FuncLit)
			if ok && literal.Body != nil && callPos >= literal.Body.Pos() && callPos <= literal.Body.End() {
				nested = literal.Body
			}
			return true
		})
		if nested == nil || nested == body {
			break
		}
		body = nested
	}

	writes := map[string][]string{}
	const unknownWrite = "\x00unknown"
	addWrite := func(name, value string) {
		if name != "" && name != "_" {
			writes[name] = append(writes[name], value)
		}
	}
	addFields := func(fields *ast.FieldList) {
		if fields == nil {
			return
		}
		for _, field := range fields.List {
			for _, name := range field.Names {
				addWrite(name.Name, unknownWrite)
			}
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		// Only enclosing declarations, functions and ranges can shadow the call.
		if node == nil || node.Pos() > callPos || node.End() < callPos {
			return false
		}
		switch function := node.(type) {
		case *ast.FuncDecl:
			if function.Body == body {
				addFields(function.Type.Params)
				addFields(function.Type.Results)
			}
		case *ast.FuncLit:
			if function.Body == body {
				addFields(function.Type.Params)
				addFields(function.Type.Results)
			}
		case *ast.RangeStmt:
			if function.Body != nil && callPos >= function.Body.Pos() && callPos <= function.Body.End() {
				if name, ok := function.Key.(*ast.Ident); ok {
					addWrite(name.Name, unknownWrite)
				}
				if name, ok := function.Value.(*ast.Ident); ok {
					addWrite(name.Name, unknownWrite)
				}
			}
		}
		return true
	})
	ast.Inspect(body, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.AssignStmt:
			if current.Pos() >= callPos {
				return false
			}
			for index, left := range current.Lhs {
				name, ok := left.(*ast.Ident)
				if !ok {
					continue
				}
				value := unknownWrite
				if len(current.Lhs) == len(current.Rhs) && index < len(current.Rhs) {
					if literal, ok := stringLiteral(current.Rhs[index]); ok {
						value = literal
					}
				}
				addWrite(name.Name, value)
			}
		case *ast.ValueSpec:
			if current.Pos() >= callPos {
				return false
			}
			for index, name := range current.Names {
				value := unknownWrite
				if len(current.Names) == len(current.Values) && index < len(current.Values) {
					if literal, ok := stringLiteral(current.Values[index]); ok {
						value = literal
					}
				}
				addWrite(name.Name, value)
			}
		}
		return true
	})
	values := make(map[string]string, len(writes))
	for name, candidates := range writes {
		if len(candidates) == 1 && candidates[0] != unknownWrite {
			values[name] = candidates[0]
		} else {
			// An unresolved local still shadows a package-level string with the
			// same name. Keep the shadow explicit so the global value cannot leak
			// into this callsite.
			values[name] = ""
		}
	}
	return values
}

func validScenarioSlug(slug string) bool {
	if slug == "" || slug[0] == '-' || slug[len(slug)-1] == '-' {
		return false
	}
	for _, r := range slug {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return true
}

func targetScenarioField(expr ast.Expr) string {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return ""
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || (key.Name != "TargetScenario" && key.Name != "Target") {
			continue
		}
		if slug, ok := stringLiteral(kv.Value); ok {
			return slug
		}
		if nested, ok := kv.Value.(*ast.CompositeLit); ok {
			for _, child := range nested.Elts {
				pair, ok := child.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				field, ok := pair.Key.(*ast.Ident)
				if !ok || (field.Name != "Scenario" && field.Name != "ScenarioSlug") {
					continue
				}
				if slug, ok := stringLiteral(pair.Value); ok {
					return slug
				}
			}
		}
	}
	return ""
}
