package contractscan

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// extractEventSubscriptionEdges inventories explicit HTTP control-plane calls
// to Vrooli Events' durable subscription API. The event route is a known
// boundary even when its base URL came from discovery and cannot be resolved
// statically. It records the broker hop only; webhook recipients and event
// producer/consumer relationships remain separate, unresolved facts.
func extractEventSubscriptionEdges(root string) ([]Edge, error) {
	base := filepath.Join(root, "scenarios")
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return nil, nil
	}
	var edges []Edge
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() {
			if skipBoundaryDir(d.Name()) || skipBoundaryPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || strings.Contains(filepath.ToSlash(path), "/testdata/") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		caller := scenarioForPath(rel)
		if caller == "" || caller == "vrooli-events" {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		// The REST path alone is generic. Require additional source evidence that
		// this file speaks the event subscription contract before attributing it.
		text := string(source)
		if !strings.Contains(text, `"event_pattern"`) && !strings.Contains(text, "vrooli-events") && !strings.Contains(text, "event subscription") && !strings.Contains(text, "api-core/eventbus") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		httpAliases := netHTTPAliases(file)
		eventbusNames := eventbusAliases(file)
		if len(httpAliases) == 0 && len(eventbusNames) == 0 {
			return nil
		}
		staticStrings := goStringConstants(file)
		addEdge := func(call *ast.CallExpr, addressing string) {
			pos := fset.Position(call.Pos())
			dependency := "declared"
			if !manifestDeclares(root, caller, "vrooli-events") {
				dependency = "missing"
			}
			dependencyMode := manifestDependencyMode(root, caller, "vrooli-events")
			edges = append(edges, Edge{
				ID: boundaryID(rel, pos.Line, pos.Column), Caller: caller,
				Target: "vrooli-events", TargetKind: "scenario", AddressingMode: addressing,
				Contract: "unknown", Schema: "unknown", Transport: "rest", Authentication: "unknown",
				Dependency: dependency, DependencyMode: dependencyMode, ManifestDependencyMode: dependencyMode,
				RecoveryPolicy: "unknown", Disposition: "unreviewed",
			})
		}
		for _, declaration := range file.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			hasFunctionEventEvidence := hasEventSubscriptionContractEvidence(fn.Body)
			clientVars := eventSubscriptionClientVars(fn, eventbusNames)
			urlVars := eventSubscriptionURLVars(file, fn.Body.Pos(), staticStrings)
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if isHTTPNewRequest(call, httpAliases) {
					urlIndex := 2
					if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "NewRequest" {
						urlIndex = 1
					}
					if len(call.Args) > urlIndex {
						callStrings := make(map[string]string, len(staticStrings))
						for name, value := range staticStrings {
							callStrings[name] = value
						}
						for name, value := range goFunctionStringConstants(file, call.Pos()) {
							callStrings[name] = value
						}
						if hasFunctionEventEvidence && eventSubscriptionURLExpr(call.Args[urlIndex], callStrings, urlVars) {
							addEdge(call, "event-subscription-api-base-unresolved-address-source")
						}
					}
				}
				if isEventSubscriptionClientOperation(call, eventbusNames, clientVars) {
					addEdge(call, "eventbus-subscription-client-explicit-base")
				}
				return true
			})
		}
		return nil
	})
	return edges, err
}

func hasEventSubscriptionContractEvidence(node ast.Node) bool {
	found := false
	ast.Inspect(node, func(node ast.Node) bool {
		if found {
			return false
		}
		switch current := node.(type) {
		case *ast.KeyValueExpr:
			switch key := current.Key.(type) {
			case *ast.Ident:
				if key.Name == "EventPattern" || key.Name == "SourceFilter" {
					found = true
				}
			case *ast.BasicLit:
				if key.Kind == token.STRING {
					value, err := strconv.Unquote(key.Value)
					found = err == nil && (value == "event_pattern" || value == "source_filter")
				}
			}
		case *ast.SelectorExpr:
			if current.Sel.Name == "EventPattern" || current.Sel.Name == "SourceFilter" {
				found = true
			}
		}
		return !found
	})
	return found
}

func netHTTPAliases(file *ast.File) map[string]bool {
	aliases := map[string]bool{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != "net/http" {
			continue
		}
		alias := "http"
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		aliases[alias] = true
	}
	return aliases
}

func isHTTPNewRequest(call *ast.CallExpr, aliases map[string]bool) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (selector.Sel.Name != "NewRequest" && selector.Sel.Name != "NewRequestWithContext") {
		return false
	}
	packageName, ok := selector.X.(*ast.Ident)
	return ok && aliases[packageName.Name]
}

func eventSubscriptionClientVars(fn *ast.FuncDecl, aliases map[string]bool) map[*ast.Object]bool {
	// The parser resolves each identifier to its lexical declaration. Keying by
	// that object keeps closure captures connected to their outer declaration,
	// while same-named locals and range variables remain distinct.
	vars := map[*ast.Object]bool{}
	declare := func(name *ast.Ident, known bool) {
		if name == nil || name.Name == "_" || name.Obj == nil {
			return
		}
		vars[name.Obj] = known
	}
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			for _, name := range field.Names {
				declare(name, isEventSubscriptionClientType(field.Type, aliases))
			}
		}
	}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.FuncLit:
			if current.Type.Params != nil {
				for _, field := range current.Type.Params.List {
					for _, name := range field.Names {
						declare(name, isEventSubscriptionClientType(field.Type, aliases))
					}
				}
			}
		case *ast.ValueSpec:
			for index, name := range current.Names {
				known := isEventSubscriptionClientType(current.Type, aliases)
				if index < len(current.Values) && isEventSubscriptionClientValue(current.Values[index], aliases) {
					known = true
				}
				declare(name, known)
			}
		case *ast.AssignStmt:
			for index, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				known := index < len(current.Rhs) && isEventSubscriptionClientValue(current.Rhs[index], aliases)
				if current.Tok == token.DEFINE || known || vars[name.Obj] {
					declare(name, known)
				}
			}
		case *ast.RangeStmt:
			if name, ok := current.Key.(*ast.Ident); ok {
				declare(name, false)
			}
			if name, ok := current.Value.(*ast.Ident); ok {
				declare(name, false)
			}
		}
		return true
	})
	return vars
}

func isEventSubscriptionClientOperation(call *ast.CallExpr, aliases map[string]bool, vars map[*ast.Object]bool) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !eventSubscriptionMethods[selector.Sel.Name] {
		return false
	}
	switch receiver := unparen(selector.X).(type) {
	case *ast.Ident:
		return receiver.Obj != nil && vars[receiver.Obj]
	case *ast.CallExpr:
		return isEventSubscriptionClientValue(receiver, aliases)
	default:
		return false
	}
}

var eventSubscriptionMethods = map[string]bool{
	"ListSubscriptions": true, "CreateSubscription": true,
	"UpdateSubscription": true, "DeleteSubscription": true,
	"ReconcileDelivery": true, "EnsureNamedSubscription": true, "EnsureNamedSubscriptions": true,
	"EnsureNamedSubscriptionWithExactRouteAdoption": true,
}

func isEventSubscriptionClientType(expr ast.Expr, aliases map[string]bool) bool {
	if pointer, ok := expr.(*ast.StarExpr); ok {
		expr = pointer.X
	}
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "SubscriptionClient" {
		return false
	}
	packageName, ok := selector.X.(*ast.Ident)
	return ok && aliases[packageName.Name]
}

func isEventSubscriptionClientValue(expr ast.Expr, aliases map[string]bool) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "NewSubscriptionClient" {
		return false
	}
	packageName, ok := selector.X.(*ast.Ident)
	return ok && aliases[packageName.Name]
}

func eventSubscriptionURLExpr(expr ast.Expr, values map[string]string, urlVars map[*ast.Object]bool) bool {
	if value, ok := stringLiteral(expr); ok {
		return isEventSubscriptionEndpoint(value)
	}
	switch current := expr.(type) {
	case *ast.Ident:
		if current.Obj != nil {
			if known, present := urlVars[current.Obj]; present {
				return known
			}
			if current.Obj.Kind == ast.Con {
				return isEventSubscriptionEndpoint(values[current.Name])
			}
			return urlVars[current.Obj]
		}
		return false
	case *ast.BinaryExpr:
		if current.Op != token.ADD {
			return false
		}
		if eventSubscriptionURLExpr(current.Y, values, urlVars) && !eventSubscriptionHasStaticPathPrefix(current.X, values) {
			return true
		}
		return eventSubscriptionURLExpr(current.X, values, urlVars) && isEventSubscriptionQuerySuffix(current.Y, values)
	}
	return false
}

func isEventSubscriptionEndpoint(value string) bool {
	if value == "" {
		return false
	}
	parsed, err := url.Parse(value)
	return err == nil && parsed.Path == "/api/v1/subscriptions"
}

func isEventSubscriptionQuerySuffix(expr ast.Expr, values map[string]string) bool {
	value, ok := stringLiteral(expr)
	if !ok {
		ident, identOK := unparen(expr).(*ast.Ident)
		if !identOK {
			return false
		}
		value = values[ident.Name]
	}
	return strings.HasPrefix(value, "?") || strings.HasPrefix(value, "#")
}

func eventSubscriptionHasStaticPathPrefix(expr ast.Expr, values map[string]string) bool {
	prefix := false
	ast.Inspect(expr, func(node ast.Node) bool {
		var value string
		switch current := node.(type) {
		case *ast.BasicLit:
			if current.Kind == token.STRING {
				value, _ = strconv.Unquote(current.Value)
			}
		case *ast.Ident:
			value = values[current.Name]
		}
		if value == "" {
			return true
		}
		parsed, err := url.Parse(value)
		if err == nil && parsed.Path != "" && parsed.Path != "/" {
			prefix = true
		}
		return !prefix
	})
	return prefix
}

// eventSubscriptionURLVars follows only one-write local URL variables within
// the containing function. It deliberately does not infer helper returns or
// cross-function values.
func eventSubscriptionURLVars(file *ast.File, callPos token.Pos, values map[string]string) map[*ast.Object]bool {
	var body *ast.BlockStmt
	for _, declaration := range file.Decls {
		fn, ok := declaration.(*ast.FuncDecl)
		if ok && fn.Body != nil && callPos >= fn.Body.Pos() && callPos <= fn.Body.End() {
			body = fn.Body
		}
	}
	vars := map[*ast.Object]bool{}
	if body == nil {
		return vars
	}
	writes := map[*ast.Object]int{}
	matched := map[*ast.Object]bool{}
	knownURL := map[*ast.Object]bool{}
	knownStrings := make(map[string]string, len(values))
	for name, value := range values {
		knownStrings[name] = value
	}
	for name, value := range goFunctionStringConstants(file, callPos) {
		knownStrings[name] = value
	}
	add := func(name *ast.Ident, value ast.Expr) {
		if name == nil || name.Name == "_" || name.Obj == nil {
			return
		}
		writes[name.Obj]++
		if eventSubscriptionURLExpr(value, knownStrings, knownURL) {
			matched[name.Obj] = true
			knownURL[name.Obj] = true
		} else {
			matched[name.Obj] = false
			knownURL[name.Obj] = false
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.ValueSpec:
			for i, name := range current.Names {
				if i < len(current.Values) {
					add(name, current.Values[i])
				} else if name.Obj != nil {
					writes[name.Obj]++
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				if i < len(current.Rhs) {
					add(name, current.Rhs[i])
				} else if name.Obj != nil {
					writes[name.Obj]++
				}
			}
		}
		return true
	})
	for object, count := range writes {
		vars[object] = count == 1 && matched[object]
	}
	return vars
}

// extractEventBroadcastEdges inventories production Go eventbus publisher
// sites. The call is a known REST boundary to Vrooli Events; the async
// recipient remains unresolved because DomainEvent has no target and no static
// consumer registry is available to this source check.
func extractEventBroadcastEdges(root string) ([]Edge, error) {
	base := filepath.Join(root, "scenarios")
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return nil, nil
	}
	var edges []Edge
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() {
			if skipBoundaryDir(d.Name()) || skipBoundaryPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || strings.Contains(filepath.ToSlash(path), "/testdata/") {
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
		aliases := eventbusAliases(file)
		if (!importsEventbus(file) || !usesEventbusDomainEvent(file)) && !importsEventEnvelope(file) {
			return nil
		}
		domainAliases := eventEnvelopeAliases(file)
		httpAliases := netHTTPAliases(file)
		protoJSONAliases := protoJSONAliases(file)
		packageStrings := eventStringConstantObjects(file)
		stringAliases := importAliases(file, "strings", "strings")
		byteAliases := importAliases(file, "bytes", "bytes")
		for _, declaration := range file.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if importsEventbus(file) && usesEventbusDomainEvent(file) {
				clientVars := eventbusClientVars(fn, aliases)
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok || !isDomainEventPublish(call) || !isEventbusClientReceiver(call, aliases, clientVars) {
						return true
					}
					pos := fset.Position(call.Pos())
					edges = append(edges, eventBrokerEdge(root, rel, caller, pos.Line, pos.Column, "eventbus-api-client-unresolved-address-source"))
					return true
				})
			}
			if len(domainAliases) != 0 && len(httpAliases) != 0 && len(protoJSONAliases) != 0 {
				for _, call := range eventEnvelopeHTTPPublisherCalls(file, fn, domainAliases, httpAliases, protoJSONAliases, stringAliases, byteAliases, packageStrings) {
					pos := fset.Position(call.Pos())
					edges = append(edges, eventBrokerEdge(root, rel, caller, pos.Line, pos.Column, "event-envelope-http-publisher-unresolved-address-source"))
				}
			}
		}
		return nil
	})
	return edges, err
}

func eventBrokerEdge(root, source, caller string, line, column int, addressing string) Edge {
	dependency := "declared"
	if !manifestDeclares(root, caller, "vrooli-events") {
		dependency = "missing"
	}
	dependencyMode := manifestDependencyMode(root, caller, "vrooli-events")
	return Edge{
		ID: boundaryID(source, line, column), Caller: caller,
		Target: "vrooli-events", TargetKind: "scenario", AddressingMode: addressing,
		Contract: "unknown", Schema: "packages/proto/schemas/vrooli-events/v1/domain/envelope.proto", Transport: "rest", Authentication: "unknown",
		Dependency: dependency, DependencyMode: dependencyMode, ManifestDependencyMode: dependencyMode,
		RecoveryPolicy: "unknown", Disposition: "unreviewed",
	}
}

func eventEnvelopeHTTPPublisherCalls(file *ast.File, fn *ast.FuncDecl, domainAliases, httpAliases, protoJSONAliases, stringAliases, byteAliases map[string]bool, packageStrings map[*ast.Object]string) []*ast.CallExpr {
	envelopes := eventEnvelopeVars(fn, domainAliases)
	serialized := eventEnvelopeMarshalResults(fn, protoJSONAliases, envelopes)
	if len(serialized) == 0 {
		return nil
	}
	receiverObject := eventHTTPClientReceiverObject(fn)
	httpClients := eventHTTPClientVars(file, fn, httpAliases, receiverObject)
	httpClientFields := eventHTTPClientFields(file, fn, httpAliases)
	pathStrings := eventFunctionStringConstants(fn, packageStrings)
	requests := map[*ast.Object]bool{}
	requestAliases := map[*ast.Object]*ast.Object{}
	invalidRequests := map[*ast.Object]bool{}
	var calls []*ast.CallExpr
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.AssignStmt:
			for _, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok || name.Obj == nil || !requests[name.Obj] {
					if object := selectorRootObject(lhs); object != nil && requests[object] && requestFieldMutation(lhs, object) {
						invalidateEventRequest(object, requestAliases, invalidRequests)
					}
					continue
				}
				if isEventRequestAliasAssignment(current, lhs, requests) {
					if rhs, ok := unparen(current.Rhs[0]).(*ast.Ident); ok && rhs.Obj != nil {
						requestAliases[name.Obj] = eventRequestRoot(rhs.Obj, requestAliases)
					}
				} else if !isEventEnvelopeHTTPRequestAssignment(current, httpAliases, serialized, stringAliases, byteAliases, pathStrings) {
					invalidateEventRequest(name.Obj, requestAliases, invalidRequests)
					delete(requestAliases, name.Obj)
				}
			}
			// Track copies of a known *http.Request after its initial creation.
			for i, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok || name.Obj == nil || i >= len(current.Rhs) {
					continue
				}
				root, mode, ok := eventRequestDerivedRoot(current.Rhs[i], requests, requestAliases)
				if !ok {
					continue
				}
				requests[name.Obj] = true
				if mode == "clone" {
					requestAliases[name.Obj] = name.Obj
				} else {
					requestAliases[name.Obj] = root
				}
			}
			if isEventEnvelopeHTTPRequestAssignment(current, httpAliases, serialized, stringAliases, byteAliases, pathStrings) && len(current.Lhs) > 0 {
				if name, ok := current.Lhs[0].(*ast.Ident); ok && name.Obj != nil {
					requests[name.Obj] = true
					requestAliases[name.Obj] = name.Obj
				}
			}
		case *ast.CallExpr:
			selector, ok := current.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "Do" || len(current.Args) != 1 || !isEventHTTPClientReceiver(selector.X, httpClients, httpClientFields, receiverObject) {
				for _, arg := range current.Args {
					markPassedEventRequests(arg, requests, requestAliases, invalidRequests)
				}
				break
			}
			request, ok := unparen(current.Args[0]).(*ast.Ident)
			if ok && request.Obj != nil && requests[request.Obj] && !invalidRequests[eventRequestRoot(request.Obj, requestAliases)] {
				calls = append(calls, current)
			}
		}
		return true
	})
	return calls
}

func eventEnvelopeVars(fn *ast.FuncDecl, aliases map[string]bool) map[*ast.Object]bool {
	vars := map[*ast.Object]bool{}
	declare := func(name *ast.Ident, known bool) {
		if name != nil && name.Name != "_" && name.Obj != nil {
			vars[name.Obj] = known
		}
	}
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			for _, name := range field.Names {
				declare(name, isEventEnvelopeType(field.Type, aliases))
			}
		}
	}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.FuncLit:
			if current.Type.Params != nil {
				for _, field := range current.Type.Params.List {
					for _, name := range field.Names {
						declare(name, isEventEnvelopeType(field.Type, aliases))
					}
				}
			}
		case *ast.ValueSpec:
			for index, name := range current.Names {
				known := isEventEnvelopeType(current.Type, aliases)
				if index < len(current.Values) && isEventEnvelopeValue(current.Values[index], aliases, vars) {
					known = true
				}
				declare(name, known)
			}
		case *ast.AssignStmt:
			for index, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				known := index < len(current.Rhs) && isEventEnvelopeValue(current.Rhs[index], aliases, vars)
				if current.Tok == token.DEFINE || known || name.Obj != nil && vars[name.Obj] {
					declare(name, known)
				}
			}
		}
		return true
	})
	return vars
}

func isEventEnvelopeType(expr ast.Expr, aliases map[string]bool) bool {
	if pointer, ok := expr.(*ast.StarExpr); ok {
		expr = pointer.X
	}
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "EventEnvelope" {
		return false
	}
	packageName, ok := selector.X.(*ast.Ident)
	return ok && aliases[packageName.Name]
}

func isEventEnvelopeValue(expr ast.Expr, aliases map[string]bool, vars map[*ast.Object]bool) bool {
	switch value := unparen(expr).(type) {
	case *ast.UnaryExpr:
		return value.Op == token.AND && isEventEnvelopeValue(value.X, aliases, vars)
	case *ast.CompositeLit:
		return isEventEnvelopeType(value.Type, aliases)
	case *ast.Ident:
		return value.Obj != nil && vars[value.Obj]
	default:
		return false
	}
}

func eventEnvelopeMarshalResults(fn *ast.FuncDecl, aliases map[string]bool, envelopes map[*ast.Object]bool) map[*ast.Object]bool {
	results := map[*ast.Object]bool{}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.ValueSpec:
			for index, name := range current.Names {
				known := index < len(current.Values) && isEventEnvelopeMarshalCall(current.Values[index], aliases, envelopes)
				if known || name.Obj != nil && results[name.Obj] {
					results[name.Obj] = known
				}
			}
		case *ast.AssignStmt:
			for index, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok || name.Obj == nil {
					continue
				}
				known := index < len(current.Rhs) && isEventEnvelopeMarshalCall(current.Rhs[index], aliases, envelopes)
				if known || results[name.Obj] {
					results[name.Obj] = known
				}
			}
		}
		return true
	})
	return results
}

func isEventEnvelopeMarshalCall(expr ast.Expr, aliases map[string]bool, envelopes map[*ast.Object]bool) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Marshal" || !isProtoJSONMarshalSelector(selector.X, aliases) {
		return false
	}
	envelope, ok := unparen(call.Args[0]).(*ast.Ident)
	return ok && envelope.Obj != nil && envelopes[envelope.Obj]
}

func isProtoJSONMarshalSelector(expr ast.Expr, aliases map[string]bool) bool {
	switch receiver := unparen(expr).(type) {
	case *ast.Ident:
		return aliases[receiver.Name]
	case *ast.CompositeLit:
		selector, ok := receiver.Type.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "MarshalOptions" {
			return false
		}
		packageName, ok := selector.X.(*ast.Ident)
		return ok && aliases[packageName.Name]
	default:
		return false
	}
}

func isEventEnvelopeHTTPRequestAssignment(assignment *ast.AssignStmt, httpAliases map[string]bool, serialized map[*ast.Object]bool, stringAliases, byteAliases map[string]bool, pathStrings map[*ast.Object]string) bool {
	if len(assignment.Lhs) < 2 || len(assignment.Rhs) != 1 {
		return false
	}
	request, ok := assignment.Rhs[0].(*ast.CallExpr)
	if !ok || !isHTTPNewRequest(request, httpAliases) {
		return false
	}
	methodIndex, urlIndex, bodyIndex := 0, 1, 2
	if selector, ok := request.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "NewRequestWithContext" {
		methodIndex, urlIndex, bodyIndex = 1, 2, 3
	}
	if len(request.Args) <= bodyIndex || !isHTTPPostMethod(request.Args[methodIndex], httpAliases) || !isEventsIngestPath(request.Args[urlIndex], pathStrings) {
		return false
	}
	return eventEnvelopeHTTPBody(request.Args[bodyIndex], serialized, stringAliases, byteAliases)
}

func isEventsIngestPath(expr ast.Expr, constants map[*ast.Object]string) bool {
	switch value := unparen(expr).(type) {
	case *ast.BasicLit:
		path, err := strconv.Unquote(value.Value)
		return value.Kind == token.STRING && err == nil && eventURLHasPath(path, "/api/v1/events")
	case *ast.Ident:
		return value.Obj != nil && eventURLHasPath(constants[value.Obj], "/api/v1/events")
	case *ast.BinaryExpr:
		if value.Op != token.ADD {
			return false
		}
		if eventURLHasPath(eventStaticString(value.Y, constants), "/api/v1/events") && !eventURLHasStaticPathPrefix(value.X, constants) {
			return true
		}
		return isEventsIngestPath(value.X, constants) && eventURLQuerySuffix(eventStaticString(value.Y, constants))
	default:
		return false
	}
}

func eventURLHasPath(value, expectedPath string) bool {
	if value == "" {
		return false
	}
	parsed, err := url.Parse(value)
	return err == nil && parsed.Path == expectedPath
}

func eventURLQuerySuffix(value string) bool {
	return strings.HasPrefix(value, "?") || strings.HasPrefix(value, "#")
}

func eventURLHasStaticPathPrefix(expr ast.Expr, constants map[*ast.Object]string) bool {
	prefix := false
	ast.Inspect(expr, func(node ast.Node) bool {
		var value string
		switch current := node.(type) {
		case *ast.BasicLit:
			if current.Kind == token.STRING {
				value, _ = strconv.Unquote(current.Value)
			}
		case *ast.Ident:
			value = constants[current.Obj]
		}
		if value == "" {
			return true
		}
		parsed, err := url.Parse(value)
		if err == nil && parsed.Path != "" && parsed.Path != "/" {
			prefix = true
		}
		return !prefix
	})
	return prefix
}

func eventStaticString(expr ast.Expr, constants map[*ast.Object]string) string {
	switch value := unparen(expr).(type) {
	case *ast.BasicLit:
		if value.Kind != token.STRING {
			return ""
		}
		decoded, err := strconv.Unquote(value.Value)
		if err == nil {
			return decoded
		}
	case *ast.Ident:
		return constants[value.Obj]
	case *ast.BinaryExpr:
		if value.Op == token.ADD {
			left, right := eventStaticString(value.X, constants), eventStaticString(value.Y, constants)
			if left != "" && right != "" {
				return left + right
			}
			return right
		}
	}
	return ""
}

func eventStringConstantObjects(file *ast.File) map[*ast.Object]string {
	values := map[*ast.Object]string{}
	for _, declaration := range file.Decls {
		group, ok := declaration.(*ast.GenDecl)
		if !ok || group.Tok != token.CONST {
			continue
		}
		for _, spec := range group.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for index, name := range valueSpec.Names {
				if name.Obj == nil || index >= len(valueSpec.Values) {
					continue
				}
				if value, ok := stringLiteral(valueSpec.Values[index]); ok {
					values[name.Obj] = value
				}
			}
		}
	}
	return values
}

func eventFunctionStringConstants(fn *ast.FuncDecl, packageValues map[*ast.Object]string) map[*ast.Object]string {
	values := make(map[*ast.Object]string, len(packageValues))
	for object, value := range packageValues {
		values[object] = value
	}
	assignments := map[*ast.Object]int{}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.ValueSpec:
			for index, name := range current.Names {
				if name.Obj == nil || index >= len(current.Values) {
					continue
				}
				value, ok := stringLiteral(current.Values[index])
				if ok {
					values[name.Obj] = value
					assignments[name.Obj] = 1
				}
			}
		case *ast.AssignStmt:
			for index, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok || name.Obj == nil {
					continue
				}
				assignments[name.Obj]++
				value, known := "", false
				if index < len(current.Rhs) {
					value = eventStaticString(current.Rhs[index], values)
					known = value != ""
				}
				if assignments[name.Obj] == 1 && known {
					values[name.Obj] = value
				} else {
					delete(values, name.Obj)
				}
			}
		}
		return true
	})
	return values
}

func eventEnvelopeHTTPBody(expr ast.Expr, serialized map[*ast.Object]bool, stringAliases, byteAliases map[string]bool) bool {
	switch value := unparen(expr).(type) {
	case *ast.Ident:
		return value.Obj != nil && serialized[value.Obj]
	case *ast.CallExpr:
		if len(value.Args) != 1 {
			return false
		}
		switch function := value.Fun.(type) {
		case *ast.Ident:
			return function.Name == "string" && eventEnvelopeHTTPBody(value.Args[0], serialized, stringAliases, byteAliases)
		case *ast.SelectorExpr:
			packageName, ok := function.X.(*ast.Ident)
			if !ok || function.Sel.Name != "NewReader" && function.Sel.Name != "NewBuffer" {
				return false
			}
			return (stringAliases[packageName.Name] || byteAliases[packageName.Name]) && eventEnvelopeHTTPBody(value.Args[0], serialized, stringAliases, byteAliases)
		}
	}
	return false
}

func selectorRootObject(expr ast.Expr) *ast.Object {
	for {
		switch current := unparen(expr).(type) {
		case *ast.SelectorExpr:
			expr = current.X
		case *ast.StarExpr:
			expr = current.X
		case *ast.UnaryExpr:
			if current.Op != token.MUL {
				goto done
			}
			expr = current.X
		default:
			goto done
		}
	}
done:
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok {
		return nil
	}
	return ident.Obj
}

func eventRequestRoot(object *ast.Object, aliases map[*ast.Object]*ast.Object) *ast.Object {
	seen := map[*ast.Object]bool{}
	for object != nil && aliases[object] != nil && aliases[object] != object && !seen[object] {
		seen[object] = true
		object = aliases[object]
	}
	return object
}

func invalidateEventRequest(object *ast.Object, aliases map[*ast.Object]*ast.Object, invalid map[*ast.Object]bool) {
	root := eventRequestRoot(object, aliases)
	if root != nil {
		invalid[root] = true
	}
}

func eventRequestDerivedRoot(expr ast.Expr, requests map[*ast.Object]bool, aliases map[*ast.Object]*ast.Object) (*ast.Object, string, bool) {
	switch value := unparen(expr).(type) {
	case *ast.Ident:
		if value.Obj != nil && requests[value.Obj] {
			return eventRequestRoot(value.Obj, aliases), "alias", true
		}
	case *ast.UnaryExpr:
		if value.Op == token.MUL {
			if ident, ok := unparen(value.X).(*ast.Ident); ok && ident.Obj != nil && requests[ident.Obj] {
				return eventRequestRoot(ident.Obj, aliases), "alias", true
			}
		}
	case *ast.StarExpr:
		if ident, ok := unparen(value.X).(*ast.Ident); ok && ident.Obj != nil && requests[ident.Obj] {
			return eventRequestRoot(ident.Obj, aliases), "alias", true
		}
	case *ast.CallExpr:
		selector, ok := value.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "WithContext" && selector.Sel.Name != "Clone" {
			return nil, "", false
		}
		object := selectorRootObject(selector.X)
		if object == nil || !requests[object] {
			return nil, "", false
		}
		if selector.Sel.Name == "Clone" {
			return object, "clone", true
		}
		return eventRequestRoot(object, aliases), "alias", true
	}
	return nil, "", false
}

func isEventRequestAliasAssignment(assign *ast.AssignStmt, lhs ast.Expr, requests map[*ast.Object]bool) bool {
	if len(assign.Lhs) != 1 || len(assign.Rhs) != 1 || assign.Lhs[0] != lhs {
		return false
	}
	_, _, ok := eventRequestDerivedRoot(assign.Rhs[0], requests, nil)
	return ok
}

func markPassedEventRequests(expr ast.Expr, requests map[*ast.Object]bool, aliases map[*ast.Object]*ast.Object, invalid map[*ast.Object]bool) {
	ast.Inspect(expr, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if ok && ident.Obj != nil && requests[ident.Obj] {
			invalidateEventRequest(ident.Obj, aliases, invalid)
		}
		return true
	})
}

func requestFieldMutation(expr ast.Expr, object *ast.Object) bool {
	var selectors []string
	for {
		switch current := unparen(expr).(type) {
		case *ast.SelectorExpr:
			selectors = append([]string{current.Sel.Name}, selectors...)
			expr = current.X
		case *ast.StarExpr:
			expr = current.X
		case *ast.UnaryExpr:
			if current.Op != token.MUL {
				goto done
			}
			expr = current.X
		default:
			goto done
		}
	}
done:
	ident, ok := unparen(expr).(*ast.Ident)
	if !ok || ident.Obj != object || len(selectors) == 0 {
		return false
	}
	return selectors[0] == "URL" || selectors[0] == "Method" || selectors[0] == "Body"
}

func eventHTTPClientVars(file *ast.File, fn *ast.FuncDecl, aliases map[string]bool, receiverObject *ast.Object) map[*ast.Object]bool {
	vars := map[*ast.Object]bool{}
	fields := eventHTTPClientFields(file, fn, aliases)
	declare := func(name *ast.Ident, known bool) {
		if name != nil && name.Name != "_" && name.Obj != nil {
			vars[name.Obj] = known
		}
	}
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			for _, name := range field.Names {
				declare(name, isHTTPClientType(field.Type, aliases))
			}
		}
	}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.FuncLit:
			if current.Type.Params != nil {
				for _, field := range current.Type.Params.List {
					for _, name := range field.Names {
						declare(name, isHTTPClientType(field.Type, aliases))
					}
				}
			}
		case *ast.ValueSpec:
			for index, name := range current.Names {
				known := isHTTPClientType(current.Type, aliases)
				if index < len(current.Values) && isHTTPClientValue(current.Values[index], aliases, vars, fields, receiverObject) {
					known = true
				}
				declare(name, known)
			}
		case *ast.AssignStmt:
			for index, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				known := index < len(current.Rhs) && isHTTPClientValue(current.Rhs[index], aliases, vars, fields, receiverObject)
				if current.Tok == token.DEFINE || known || name.Obj != nil && vars[name.Obj] {
					declare(name, known)
				}
			}
		}
		return true
	})
	return vars
}

func eventHTTPClientReceiverObject(fn *ast.FuncDecl) *ast.Object {
	if fn.Recv == nil || len(fn.Recv.List) == 0 || len(fn.Recv.List[0].Names) == 0 {
		return nil
	}
	return fn.Recv.List[0].Names[0].Obj
}

func eventHTTPClientFields(file *ast.File, fn *ast.FuncDecl, aliases map[string]bool) map[string]bool {
	fields := map[string]bool{}
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fields
	}
	receiverType := fn.Recv.List[0].Type
	if pointer, ok := receiverType.(*ast.StarExpr); ok {
		receiverType = pointer.X
	}
	name, ok := receiverType.(*ast.Ident)
	if !ok {
		return fields
	}
	for _, declaration := range file.Decls {
		group, ok := declaration.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range group.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok || typeSpec.Name.Name != name.Name {
				continue
			}
			structure, ok := typeSpec.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range structure.Fields.List {
				if !isHTTPClientType(field.Type, aliases) {
					continue
				}
				for _, fieldName := range field.Names {
					fields[fieldName.Name] = true
				}
			}
		}
	}
	return fields
}

func isEventHTTPClientReceiver(expr ast.Expr, vars map[*ast.Object]bool, fields map[string]bool, receiverObject *ast.Object) bool {
	switch receiver := unparen(expr).(type) {
	case *ast.Ident:
		return receiver.Obj != nil && vars[receiver.Obj]
	case *ast.SelectorExpr:
		base, ok := unparen(receiver.X).(*ast.Ident)
		return ok && base.Obj != nil && base.Obj == receiverObject && fields[receiver.Sel.Name]
	default:
		return false
	}
}

func isHTTPClientType(expr ast.Expr, aliases map[string]bool) bool {
	if pointer, ok := expr.(*ast.StarExpr); ok {
		expr = pointer.X
	}
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Client" {
		return false
	}
	packageName, ok := selector.X.(*ast.Ident)
	return ok && aliases[packageName.Name]
}

func isHTTPClientValue(expr ast.Expr, aliases map[string]bool, vars map[*ast.Object]bool, fields map[string]bool, receiverObject *ast.Object) bool {
	switch value := unparen(expr).(type) {
	case *ast.UnaryExpr:
		if value.Op == token.AND {
			return isHTTPClientValue(value.X, aliases, vars, fields, receiverObject)
		}
	case *ast.CompositeLit:
		return isHTTPClientType(value.Type, aliases)
	case *ast.Ident:
		return value.Obj != nil && vars[value.Obj]
	case *ast.SelectorExpr:
		if value.Sel.Name == "DefaultClient" {
			packageName, ok := value.X.(*ast.Ident)
			return ok && aliases[packageName.Name]
		}
		base, ok := unparen(value.X).(*ast.Ident)
		return ok && base.Obj != nil && base.Obj == receiverObject && fields[value.Sel.Name]
	}
	return false
}

func isHTTPPostMethod(expr ast.Expr, aliases map[string]bool) bool {
	if value, ok := stringLiteral(expr); ok {
		return value == http.MethodPost
	}
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "MethodPost" {
		return false
	}
	packageName, ok := selector.X.(*ast.Ident)
	return ok && aliases[packageName.Name]
}

func importsEventEnvelope(file *ast.File) bool {
	return len(eventEnvelopeAliases(file)) != 0
}

func eventEnvelopeAliases(file *ast.File) map[string]bool {
	return importAliases(file, "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain", "domain")
}

func protoJSONAliases(file *ast.File) map[string]bool {
	return importAliases(file, "google.golang.org/protobuf/encoding/protojson", "protojson")
}

func importAliases(file *ast.File, importPath, defaultName string) map[string]bool {
	aliases := map[string]bool{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != importPath {
			continue
		}
		alias := defaultName
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		aliases[alias] = true
	}
	return aliases
}

func importsEventbus(file *ast.File) bool {
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err == nil && path == "github.com/vrooli/api-core/eventbus" {
			return true
		}
	}
	return false
}

func eventbusAliases(file *ast.File) map[string]bool {
	aliases := map[string]bool{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != "github.com/vrooli/api-core/eventbus" {
			continue
		}
		alias := "eventbus"
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		aliases[alias] = true
	}
	return aliases
}

func eventbusClientVars(fn *ast.FuncDecl, aliases map[string]bool) map[string]bool {
	vars := map[string]bool{}
	declare := func(name string, known bool) {
		if name == "" || name == "_" {
			return
		}
		if prior, exists := vars[name]; exists {
			// The extractor does not model lexical scopes. If the same spelling
			// has any non-client declaration in this function, suppress it rather
			// than attributing a shadowed custom receiver to eventbus.Client.
			vars[name] = prior && known
			return
		}
		vars[name] = known
	}
	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			for _, name := range field.Names {
				declare(name.Name, isEventbusClientType(field.Type, aliases))
			}
		}
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch current := n.(type) {
		case *ast.FuncLit:
			if current.Type.Params != nil {
				for _, field := range current.Type.Params.List {
					for _, name := range field.Names {
						declare(name.Name, isEventbusClientType(field.Type, aliases))
					}
				}
			}
		case *ast.ValueSpec:
			for i, name := range current.Names {
				known := isEventbusClientType(current.Type, aliases)
				if i < len(current.Values) && isEventbusClientValue(current.Values[i], aliases) {
					known = true
				}
				declare(name.Name, known)
			}
		case *ast.AssignStmt:
			for i, lhs := range current.Lhs {
				name, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				known := i < len(current.Rhs) && isEventbusClientValue(current.Rhs[i], aliases)
				if current.Tok == token.DEFINE {
					declare(name.Name, known)
				} else if known {
					declare(name.Name, true)
				}
			}
		case *ast.RangeStmt:
			if name, ok := current.Key.(*ast.Ident); ok {
				declare(name.Name, false)
			}
			if name, ok := current.Value.(*ast.Ident); ok {
				declare(name.Name, false)
			}
		}
		return true
	})
	return vars
}

func isEventbusClientReceiver(call *ast.CallExpr, aliases, vars map[string]bool) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch receiver := unparen(sel.X).(type) {
	case *ast.Ident:
		return vars[receiver.Name]
	case *ast.CompositeLit:
		return isEventbusClientType(receiver.Type, aliases)
	case *ast.CallExpr:
		return isEventbusClientValue(receiver, aliases)
	default:
		return false
	}
}

func unparen(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

func isEventbusClientType(expr ast.Expr, aliases map[string]bool) bool {
	if pointer, ok := expr.(*ast.StarExpr); ok {
		expr = pointer.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Client" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && aliases[pkg.Name]
}

func isEventbusClientValue(expr ast.Expr, aliases map[string]bool) bool {
	switch current := unparen(expr).(type) {
	case *ast.CompositeLit:
		return isEventbusClientType(current.Type, aliases)
	case *ast.CallExpr:
		sel, ok := current.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "NewDiscoveredClient" {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && aliases[pkg.Name]
	default:
		return false
	}
}

func usesEventbusDomainEvent(file *ast.File) bool {
	aliases := eventbusAliases(file)
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "DomainEvent" {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if ok && aliases[pkg.Name] {
			found = true
			return false
		}
		return true
	})
	return found
}

func isDomainEventPublish(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "PublishDomainEvent"
}
