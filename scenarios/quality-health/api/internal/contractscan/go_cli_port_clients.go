package contractscan

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ExtractCLIPortResolvedClientEdges recognizes the shared cli-core scenario
// API-base primitive when its result is passed to a generated Connect client.
// It emits one edge per proven target/client flow and leaves ambiguous or
// disconnected values unclassified.
func ExtractCLIPortResolvedClientEdges(root string) ([]Edge, error) {
	var edges []Edge
	base := filepath.Join(root, "scenarios")
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	// Run the independent net/http pass first. Connect-only files may be
	// skipped below without affecting REST edge coverage.
	restEdges, err := extractCLIPortResolvedRESTEdges(root)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if skipBoundaryDir(entry.Name()) || skipBoundaryPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || !strings.Contains(rel, "/cli/") {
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
			return err
		}
		imports := map[string]string{}
		for _, spec := range file.Imports {
			p, e := strconv.Unquote(spec.Path.Value)
			if e != nil {
				continue
			}
			alias := filepath.Base(p)
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			imports[alias] = p
		}
		cliAlias := ""
		for alias, p := range imports {
			if p == "github.com/vrooli/cli-core/cliutil" {
				cliAlias = alias
			}
		}
		if cliAlias == "" {
			return nil
		}
		connectImports := map[string]string{}
		for alias, p := range imports {
			if strings.Contains(p, "/gen/go/") && strings.HasSuffix(p, "_v1connect") {
				connectImports[alias] = p
			}
		}
		// Connect extraction is conditional on generated client imports. REST
		// extraction runs in a separate pass after this walk and must also see
		// files that have no generated Connect imports.
		if len(connectImports) == 0 {
			return nil
		}
		type resolvedBase struct {
			variable    string
			target      string
			overrideEnv string
			call        *ast.CallExpr
			owner       ast.Node
		}
		var bases []resolvedBase
		var clients []struct {
			receiver    string
			urlVariable string
			call        *ast.CallExpr
			owner       ast.Node
		}
		ast.Inspect(file, func(node ast.Node) bool {
			assignment, ok := node.(*ast.AssignStmt)
			if !ok || len(assignment.Rhs) != 1 {
				return true
			}
			call, ok := assignment.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			receiver, ok := selector.X.(*ast.Ident)
			if !ok || receiver.Name != cliAlias || selector.Sel.Name != "ResolveScenarioAPIBaseURL" {
				return true
			}
			if len(assignment.Lhs) != 2 || len(call.Args) < 2 {
				return true
			}
			variable, ok := assignment.Lhs[0].(*ast.Ident)
			if !ok {
				return true
			}
			target, overrideEnv := scenarioTargetOption(call.Args[1])
			if target == "" || target == caller {
				return true
			}
			bases = append(bases, resolvedBase{variable: variable.Name, target: target, overrideEnv: overrideEnv, call: call, owner: blockOwner(file, call)})
			return true
		})
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			receiver, ok := selector.X.(*ast.Ident)
			if !ok || connectImports[receiver.Name] == "" || !strings.HasPrefix(selector.Sel.Name, "New") || len(call.Args) < 2 {
				return true
			}
			urlVariable, ok := call.Args[1].(*ast.Ident)
			if !ok {
				return true
			}
			clients = append(clients, struct {
				receiver    string
				urlVariable string
				call        *ast.CallExpr
				owner       ast.Node
			}{receiver: receiver.Name, urlVariable: urlVariable.Name, call: call, owner: blockOwner(file, call)})
			return true
		})
		for _, resolved := range bases {
			for _, client := range clients {
				resolverCalls := make([]*ast.CallExpr, 0, len(bases))
				for _, base := range bases {
					resolverCalls = append(resolverCalls, base.call)
				}
				if resolved.variable != client.urlVariable || resolved.owner == nil || resolved.owner != client.owner || resolved.call.Pos() >= client.call.Pos() || !constructorArgsSafe(client.call, resolved.variable) || unsafeFlowBetween(resolved.owner, resolved.variable, resolved.call.Pos(), resolved.call.End(), client.call.Pos(), cliAlias, connectImports, resolverCalls) {
					continue
				}
				position := fset.Position(client.call.Pos())
				connectPath := connectImports[client.receiver]
				contractPath := strings.TrimSuffix(strings.TrimPrefix(connectPath, "github.com/vrooli/vrooli/packages/proto/gen/go/"), "/"+filepath.Base(connectPath))
				clientScenario := strings.SplitN(contractPath, "/", 2)[0]
				if clientScenario != strings.SplitN(resolved.target, "@", 2)[0] {
					continue
				}
				dependencyTarget := strings.SplitN(resolved.target, "@", 2)[0]
				dep := "declared"
				depMode := manifestDependencyMode(root, caller, dependencyTarget)
				if !manifestDeclares(root, caller, dependencyTarget) {
					dep = "missing"
				}
				edges = append(edges, Edge{ID: boundaryID(rel, position.Line, position.Column), Provenance: "go-cli-port-client", Caller: caller, Target: resolved.target, TargetKind: "scenario", AddressingMode: "cli-core-scenario-api-base", Contract: "proto", Schema: contractPath, Transport: "connect", Authentication: "unknown", Dependency: dep, DependencyMode: depMode, ManifestDependencyMode: depMode, StaticOverrideEnv: resolved.overrideEnv, RecoveryPolicy: "unknown", Disposition: "unreviewed"})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return append(edges, restEdges...), nil
}

// extractCLIPortResolvedRESTEdges recognizes the shared cli-core resolver
// flowing through the standard URL and net/http request construction path.
// It deliberately requires each stage to be present in the same function and
// the generated edge target to be a literal scenario identity.
func extractCLIPortResolvedRESTEdges(root string) ([]Edge, error) {
	var edges []Edge
	base := filepath.Join(root, "scenarios")
	err := filepath.WalkDir(base, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if skipBoundaryDir(entry.Name()) || skipBoundaryPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || !strings.Contains(rel, "/cli/") {
			return nil
		}
		caller := scenarioForPath(rel)
		if caller == "" {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		aliases := map[string]string{}
		for _, spec := range file.Imports {
			p, e := strconv.Unquote(spec.Path.Value)
			if e != nil {
				continue
			}
			a := filepath.Base(p)
			if spec.Name != nil {
				a = spec.Name.Name
			}
			aliases[a] = p
		}
		cliAlias, urlAlias, httpAlias := "", "", ""
		for a, p := range aliases {
			switch p {
			case "github.com/vrooli/cli-core/cliutil":
				cliAlias = a
			case "net/url":
				urlAlias = a
			case "net/http":
				httpAlias = a
			}
		}
		if cliAlias == "" || urlAlias == "" || httpAlias == "" {
			return nil
		}
		type assignmentCall struct {
			name  string
			call  *ast.CallExpr
			owner ast.Node
		}
		type requestCall struct {
			name, url string
			call      *ast.CallExpr
			owner     ast.Node
		}
		type doCall struct {
			request  string
			receiver ast.Expr
			call     *ast.CallExpr
			owner    ast.Node
		}
		ast.Inspect(file, func(node ast.Node) bool {
			fn, ok := node.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				return true
			}
			var resolvers, joins, parses, stringsFrom []assignmentCall
			var requests []requestCall
			var dos []doCall
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch value := n.(type) {
				case *ast.AssignStmt:
					for i, rhs := range value.Rhs {
						call, ok := rhs.(*ast.CallExpr)
						if !ok || i >= len(value.Lhs) {
							continue
						}
						lhs, ok := value.Lhs[i].(*ast.Ident)
						if !ok {
							continue
						}
						sel, ok := call.Fun.(*ast.SelectorExpr)
						if !ok {
							continue
						}
						recv, recvOK := sel.X.(*ast.Ident)
						if recvOK && recv.Name == cliAlias && sel.Sel.Name == "ResolveScenarioAPIBaseURL" && len(call.Args) >= 2 {
							resolvers = append(resolvers, assignmentCall{lhs.Name, call, blockOwner(file, call)})
						}
						if recvOK && recv.Name == urlAlias && sel.Sel.Name == "JoinPath" && len(call.Args) > 0 {
							joins = append(joins, assignmentCall{lhs.Name, call, blockOwner(file, call)})
						}
						if recvOK && recv.Name == urlAlias && sel.Sel.Name == "Parse" && len(call.Args) > 0 {
							parses = append(parses, assignmentCall{lhs.Name, call, blockOwner(file, call)})
						}
						if sel.Sel.Name == "String" && len(call.Args) == 0 {
							stringsFrom = append(stringsFrom, assignmentCall{lhs.Name, call, blockOwner(file, call)})
						}
						if recvOK && recv.Name == httpAlias && sel.Sel.Name == "NewRequestWithContext" && len(call.Args) >= 3 {
							requests = append(requests, requestCall{lhs.Name, expressionRootIdentifier(call.Args[2]), call, blockOwner(file, call)})
						}
					}
				case *ast.CallExpr:
					sel, ok := value.Fun.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != "Do" || len(value.Args) == 0 {
						return true
					}
					id, ok := value.Args[0].(*ast.Ident)
					if ok {
						dos = append(dos, doCall{id.Name, sel.X, value, blockOwner(file, value)})
					}
				}
				return true
			})
			for _, resolver := range resolvers {
				target, overrideEnv := scenarioTargetOption(resolver.call.Args[1])
				if target == "" || target == caller || resolver.owner != fn.Body {
					continue
				}
				baseName := resolver.name
				for _, join := range joins {
					if join.owner != resolver.owner || join.call.Pos() <= resolver.call.Pos() || len(join.call.Args) == 0 || expressionRootIdentifier(join.call.Args[0]) != baseName {
						continue
					}
					for _, parse := range parses {
						if parse.owner != resolver.owner || parse.call.Pos() <= join.call.Pos() || len(parse.call.Args) == 0 || expressionRootIdentifier(parse.call.Args[0]) != join.name {
							continue
						}
						for _, request := range requests {
							if request.owner != resolver.owner || request.call.Pos() <= parse.call.Pos() {
								continue
							}
							urlFollowsParse := request.url == parse.name
							var stringStage *assignmentCall
							for _, stringCall := range stringsFrom {
								if stringCall.owner == resolver.owner && stringCall.call.Pos() > parse.call.Pos() && stringCall.call.Pos() < request.call.Pos() && expressionRootIdentifier(stringCall.call.Fun.(*ast.SelectorExpr).X) == parse.name && stringCall.name == request.url {
									urlFollowsParse = true
									stringStage = &stringCall
								}
							}
							if !urlFollowsParse {
								continue
							}
							for _, do := range dos {
								unsafe := do.owner != resolver.owner || do.call.Pos() <= request.call.Pos() || do.request != request.name || !standardHTTPClientReceiver(file, resolver.owner, httpAlias, do.receiver, do.call.Pos()) || hasInterveningWrite(file, resolver.owner, resolver.name, resolver.call.End(), join.call.Pos()) || hasInterveningWrite(file, resolver.owner, join.name, join.call.End(), parse.call.Pos()) || hasInterveningWrite(file, resolver.owner, parse.name, parse.call.End(), request.call.Pos()) || hasInterveningWrite(file, resolver.owner, request.name, request.call.End(), do.call.Pos())
								var stringCall *ast.CallExpr
								if stringStage != nil {
									stringCall = stringStage.call
									unsafe = unsafe || hasInterveningWrite(file, resolver.owner, stringStage.name, stringStage.call.End(), request.call.Pos())
								}
								unsafe = unsafe || !restFlowIsSafe(file, resolver.owner, resolver.call, join.call, parse.call, stringCall, request.call, do.call, resolver.name, join.name, parse.name, request.url, request.name)
								if unsafe {
									continue
								}
								pos := fset.Position(do.call.Pos())
								depTarget := strings.SplitN(target, "@", 2)[0]
								depMode := manifestDependencyMode(root, caller, depTarget)
								dep := "declared"
								if !manifestDeclares(root, caller, depTarget) {
									dep = "missing"
								}
								edges = append(edges, Edge{ID: boundaryID(rel, pos.Line, pos.Column), Provenance: "go-cli-resolved-net-http", Caller: caller, Target: target, TargetKind: "scenario", AddressingMode: "cli-core-scenario-api-base", Contract: "unknown", Schema: "unknown", Transport: "rest", Authentication: "unknown", Dependency: dep, DependencyMode: depMode, ManifestDependencyMode: depMode, StaticOverrideEnv: overrideEnv, RecoveryPolicy: "unknown", Disposition: "unreviewed"})
								return true
							}
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("extract Go CLI net/http edges: %w", err)
	}
	return edges, nil
}

func standardHTTPClientReceiver(file *ast.File, owner ast.Node, httpAlias string, receiver ast.Expr, before token.Pos) bool {
	name, ok := receiver.(*ast.Ident)
	if !ok {
		return false
	}
	var initializer *ast.AssignStmt
	ast.Inspect(owner, func(node ast.Node) bool {
		assignment, ok := node.(*ast.AssignStmt)
		if !ok || assignment.Pos() >= before || blockOwner(file, assignment) != owner {
			return true
		}
		for i, lhs := range assignment.Lhs {
			id, ok := lhs.(*ast.Ident)
			if !ok || id.Name != name.Name || i >= len(assignment.Rhs) {
				continue
			}
			unary, ok := assignment.Rhs[i].(*ast.UnaryExpr)
			if !ok || unary.Op != token.AND {
				continue
			}
			literal, ok := unary.X.(*ast.CompositeLit)
			if !ok {
				continue
			}
			typeSelector, ok := literal.Type.(*ast.SelectorExpr)
			if !ok || typeSelector.Sel.Name != "Client" {
				continue
			}
			pkg, ok := typeSelector.X.(*ast.Ident)
			if !ok || pkg.Name != httpAlias || !standardHTTPClientLiteral(literal) {
				continue
			}
			if initializer == nil || assignment.Pos() > initializer.Pos() {
				initializer = assignment
			}
		}
		return true
	})
	return initializer != nil && !clientReceiverMutatedOrUsed(owner, name.Name, initializer.End(), before)
}

func clientReceiverMutatedOrUsed(owner ast.Node, name string, after, before token.Pos) bool {
	unsafe := false
	ast.Inspect(owner, func(node ast.Node) bool {
		if id, ok := node.(*ast.Ident); ok && id.Name == name && id.Pos() > after && id.Pos() < before {
			unsafe = true
			return false
		}
		return !unsafe
	})
	return unsafe
}

// A custom Transport can route, rewrite, or discard the request. Accept only
// keyed Client literals with default transport behavior; Timeout is the only
// field currently used by the proven repository flow.
func standardHTTPClientLiteral(literal *ast.CompositeLit) bool {
	for _, element := range literal.Elts {
		field, ok := element.(*ast.KeyValueExpr)
		if !ok {
			return false
		}
		name, ok := field.Key.(*ast.Ident)
		if !ok || name.Name != "Timeout" {
			return false
		}
	}
	return true
}

// restFlowIsSafe rejects unclassified writes and helper calls that could alter
// a URL or request after the resolver binding is established. The one URL
// mutation used by scenario-to-cloud is the standard Query/Set/Encode/RawQuery
// sequence; other tracked-object mutation remains unsupported.
func restFlowIsSafe(file *ast.File, owner ast.Node, resolver, join, parse, stringCall, request, do *ast.CallExpr, baseName, joinedName, parsedName, endpointName, requestName string) bool {
	tracked := map[string]bool{baseName: true, joinedName: true, parsedName: true, endpointName: true, requestName: true}
	allowedCalls := map[*ast.CallExpr]bool{resolver: true, join: true, parse: true, request: true, do: true}
	if stringCall != nil {
		allowedCalls[stringCall] = true
	}
	ast.Inspect(request, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "String" {
			return true
		}
		receiver, ok := selector.X.(*ast.Ident)
		if ok && receiver.Name == parsedName {
			allowedCalls[call] = true
		}
		return true
	})
	queryNames := map[string]bool{}
	queryCalls := map[*ast.CallExpr]bool{}
	encodeCalls := map[*ast.CallExpr]bool{}
	assignments := []*ast.AssignStmt{}
	ast.Inspect(owner, func(node ast.Node) bool {
		assignment, ok := node.(*ast.AssignStmt)
		if !ok || assignment.Pos() < resolver.Pos() || assignment.Pos() > do.End() {
			return true
		}
		assignments = append(assignments, assignment)
		for i, rhs := range assignment.Rhs {
			if i >= len(assignment.Lhs) {
				continue
			}
			lhs, ok := assignment.Lhs[i].(*ast.Ident)
			if !ok {
				continue
			}
			call, ok := rhs.(*ast.CallExpr)
			if !ok {
				continue
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Query" {
				continue
			}
			receiver, ok := sel.X.(*ast.Ident)
			if ok && receiver.Name == parsedName && blockOwner(file, assignment) == owner {
				queryNames[lhs.Name] = true
				queryCalls[call] = true
			}
		}
		return true
	})
	// A RawQuery update is safe only when it encodes a value returned by this
	// parsed URL's Query method, with exactly one field destination.
	allowedRawQuery := map[*ast.AssignStmt]bool{}
	for _, assignment := range assignments {
		if len(assignment.Lhs) != 1 || len(assignment.Rhs) != 1 {
			continue
		}
		field, ok := assignment.Lhs[0].(*ast.SelectorExpr)
		if !ok || field.Sel.Name != "RawQuery" || expressionRootIdentifier(field.X) != parsedName || blockOwner(file, assignment) != owner {
			continue
		}
		call, ok := assignment.Rhs[0].(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Encode" {
			continue
		}
		query, ok := sel.X.(*ast.Ident)
		if ok && queryNames[query.Name] {
			allowedRawQuery[assignment] = true
			encodeCalls[call] = true
		}
	}
	validAssignments := map[*ast.AssignStmt]bool{}
	for _, assignment := range assignments {
		if allowedRawQuery[assignment] {
			validAssignments[assignment] = true
			continue
		}
		if len(assignment.Rhs) != 1 {
			continue
		}
		call, ok := assignment.Rhs[0].(*ast.CallExpr)
		if !ok {
			continue
		}
		if queryCalls[call] {
			if len(assignment.Lhs) == 1 {
				if id, ok := assignment.Lhs[0].(*ast.Ident); ok && queryNames[id.Name] {
					validAssignments[assignment] = true
				}
			}
			continue
		}
		if !allowedCalls[call] {
			continue
		}
		switch call {
		case resolver, join, parse, request:
			want := map[*ast.CallExpr]string{resolver: baseName, join: joinedName, parse: parsedName, request: requestName}[call]
			if len(assignment.Lhs) == 2 {
				first, firstOK := assignment.Lhs[0].(*ast.Ident)
				_, secondOK := assignment.Lhs[1].(*ast.Ident)
				if firstOK && secondOK && first.Name == want {
					validAssignments[assignment] = true
				}
			}
		case stringCall:
			if len(assignment.Lhs) == 1 {
				if id, ok := assignment.Lhs[0].(*ast.Ident); ok && id.Name == endpointName {
					validAssignments[assignment] = true
				}
			}
		case do:
			if len(assignment.Lhs) == 2 {
				_, firstOK := assignment.Lhs[0].(*ast.Ident)
				_, secondOK := assignment.Lhs[1].(*ast.Ident)
				if firstOK && secondOK {
					validAssignments[assignment] = true
				}
			}
		}
	}
	for _, assignment := range assignments {
		for _, lhs := range assignment.Lhs {
			if tracked[expressionRootIdentifier(lhs)] && !validAssignments[assignment] {
				return false
			}
		}
	}
	unsafe := false
	ast.Inspect(owner, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || call.Pos() < resolver.Pos() || call.End() > do.End() {
			return !unsafe
		}
		if allowedCalls[call] || queryCalls[call] || encodeCalls[call] {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			receiver, receiverOK := sel.X.(*ast.Ident)
			if receiverOK && queryNames[receiver.Name] && sel.Sel.Name == "Set" {
				return true
			}
		}
		for name := range tracked {
			if expressionHasIdentifier(call, name) {
				unsafe = true
				return false
			}
		}
		return true
	})
	return !unsafe
}

// hasInterveningWrite limits inference to straight-line flows. Writes inside
// nested blocks are outside the supported pattern because their branch state
// is not proven by this source-only extractor.
func hasInterveningWrite(file *ast.File, owner ast.Node, name string, after, before token.Pos) bool {
	unsafe := false
	ast.Inspect(owner, func(node ast.Node) bool {
		assignment, ok := node.(*ast.AssignStmt)
		if !ok || assignment.Pos() <= after || assignment.Pos() >= before || blockOwner(file, assignment) != owner {
			return true
		}
		for _, lhs := range assignment.Lhs {
			if id, ok := lhs.(*ast.Ident); ok && id.Name == name {
				unsafe = true
			}
		}
		return !unsafe
	})
	return unsafe
}

func expressionRootIdentifier(expression ast.Expr) string {
	switch value := expression.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.SelectorExpr:
		return expressionRootIdentifier(value.X)
	case *ast.CallExpr:
		if selector, ok := value.Fun.(*ast.SelectorExpr); ok {
			return expressionRootIdentifier(selector.X)
		}
	}
	return ""
}

func constructorArgsSafe(call *ast.CallExpr, resolvedVariable string) bool {
	if len(call.Args) < 2 {
		return false
	}
	// The URL is the second constructor argument. Calls or address-taking in
	// earlier arguments can mutate the URL before Go evaluates that argument.
	for _, argument := range call.Args[:1] {
		unsafe := false
		ast.Inspect(argument, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.CallExpr:
				unsafe = true
			case *ast.UnaryExpr:
				if value.Op == token.AND && expressionHasIdentifier(value.X, resolvedVariable) {
					unsafe = true
				}
			}
			return !unsafe
		})
		if unsafe {
			return false
		}
	}
	return true
}

func scenarioTargetOption(expression ast.Expr) (string, string) {
	literal, ok := expression.(*ast.CompositeLit)
	if !ok {
		return "", ""
	}
	target := ""
	var overrideEnv []string
	envIsAddressingSource := true
	for _, element := range literal.Elts {
		kv, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if key.Name == "Target" {
			value, ok := kv.Value.(*ast.BasicLit)
			if !ok || value.Kind != token.STRING {
				return "", ""
			}
			name, err := strconv.Unquote(value.Value)
			if err != nil {
				return "", ""
			}
			target = name
		}
		if key.Name == "Override" || key.Name == "ConfigBase" {
			value, ok := kv.Value.(*ast.BasicLit)
			if !ok || value.Kind != token.STRING {
				envIsAddressingSource = false
				continue
			}
			static, err := strconv.Unquote(value.Value)
			if err != nil || strings.TrimSpace(static) != "" {
				envIsAddressingSource = false
			}
		}
		if key.Name == "EnvVars" {
			list, ok := kv.Value.(*ast.CompositeLit)
			if !ok {
				envIsAddressingSource = false
				continue
			}
			for _, valueExpr := range list.Elts {
				value, ok := valueExpr.(*ast.BasicLit)
				if !ok || value.Kind != token.STRING {
					envIsAddressingSource = false
					continue
				}
				env, err := strconv.Unquote(value.Value)
				if err != nil {
					envIsAddressingSource = false
					continue
				}
				overrideEnv = append(overrideEnv, env)
			}
		}
	}
	if !envIsAddressingSource || len(overrideEnv) != 1 {
		overrideEnv = nil
	}
	return target, strings.Join(overrideEnv, ",")
}

func blockOwner(file *ast.File, target ast.Node) ast.Node {
	var owner ast.Node
	var shortest token.Pos = token.Pos(1 << 62)
	ast.Inspect(file, func(node ast.Node) bool {
		block, ok := node.(*ast.BlockStmt)
		if ok && block.Pos() <= target.Pos() && target.End() <= block.End() && block.End()-block.Pos() < shortest {
			owner, shortest = block, block.End()-block.Pos()
		}
		return true
	})
	return owner
}

func unsafeFlowBetween(owner ast.Node, name string, start, resolverEnd, end token.Pos, cliAlias string, connectImports map[string]string, resolverCalls []*ast.CallExpr) bool {
	block, ok := owner.(*ast.BlockStmt)
	if !ok {
		return true
	}
	unsafe := false
	ast.Inspect(block, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.AssignStmt:
			if value.Pos() <= start || value.Pos() >= end || value.Pos() <= end && end <= value.End() {
				return true
			}
			for _, left := range value.Lhs {
				if id, ok := left.(*ast.Ident); ok && id.Name == name {
					unsafe = true
				}
			}
			for _, right := range value.Rhs {
				if expressionHasIdentifier(right, name) {
					unsafe = true
				}
			}
		case *ast.CallExpr:
			if value.Pos() >= resolverEnd && value.Pos() < end {
				nestedInResolver := false
				for _, resolver := range resolverCalls {
					if resolver.Pos() <= value.Pos() && value.End() <= resolver.End() {
						nestedInResolver = true
						break
					}
				}
				if nestedInResolver {
					return true
				}
				selector, ok := value.Fun.(*ast.SelectorExpr)
				receiver, isIdent := ast.Expr(nil), false
				if ok {
					receiver, isIdent = selector.X, true
				}
				id, isIdentifier := receiver.(*ast.Ident)
				knownResolver := isIdentifier && isIdent && id.Name == cliAlias && selector.Sel.Name == "ResolveScenarioAPIBaseURL"
				knownGeneratedClient := isIdentifier && isIdent && connectImports[id.Name] != "" && strings.HasPrefix(selector.Sel.Name, "New")
				if !knownResolver && !knownGeneratedClient {
					unsafe = true
				}
			}
		case *ast.UnaryExpr:
			if value.Op == token.AND && value.Pos() >= resolverEnd && value.Pos() < end && expressionHasIdentifier(value.X, name) {
				unsafe = true
			}
		}
		return true
	})
	return unsafe
}

func expressionHasIdentifier(expression ast.Expr, name string) bool {
	found := false
	ast.Inspect(expression, func(node ast.Node) bool {
		if id, ok := node.(*ast.Ident); ok && id.Name == name {
			found = true
		}
		return !found
	})
	return found
}
