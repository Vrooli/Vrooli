package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strconv"
	"strings"
)

const securityHeadersCreditableMessage = "Missing security headers: "

type securityHeadersGoFile struct{ path, relative, content string }
type securityHeadersFuncKey struct{ dir, name string }
type securityHeadersSummary struct{ handler, config bool }

type securityHeadersSource struct {
	file    *ast.File
	dir     string
	imports map[string]string
}

type securityHeadersFunc struct {
	decl   *ast.FuncDecl
	source securityHeadersSource
}

type securityHeadersState struct {
	handler map[string]bool
	config  map[string]bool
}

type securityHeadersAnalysis struct {
	sources   []securityHeadersSource
	funcs     map[securityHeadersFuncKey]securityHeadersFunc
	dirs      map[string]bool
	summaries map[securityHeadersFuncKey]securityHeadersSummary
}

func isSecurityHeadersAnalysisFile(relative string) bool {
	relative = path.Clean(strings.ReplaceAll(relative, "\\", "/"))
	if !strings.HasPrefix(relative, "api/") || !strings.HasSuffix(relative, ".go") || strings.HasSuffix(relative, "_test.go") {
		return false
	}
	lower := strings.ToLower(relative)
	for _, excluded := range []string{"/testdata/", "/test/", "/testutil/", "/mocks/", "/__mocks__/"} {
		if strings.Contains(lower, excluded) {
			return false
		}
	}
	return true
}

func isCreditableSecurityHeadersViolation(v StandardsViolation) bool {
	return v.Type == "security_headers" && strings.EqualFold(v.Severity, "high") &&
		strings.HasPrefix(v.Description, securityHeadersCreditableMessage)
}

func filterCreditedSecurityHeadersViolations(violations []StandardsViolation, credited map[string]bool) []StandardsViolation {
	if len(credited) == 0 {
		return violations
	}
	filtered := make([]StandardsViolation, 0, len(violations))
	for _, violation := range violations {
		if !credited[violation.ScenarioName] || !isCreditableSecurityHeadersViolation(violation) {
			filtered = append(filtered, violation)
		}
	}
	return filtered
}

// provesCentralSecurityHeaders requires a recognized binding in main and
// proves every recognized production binding is directly wrapped.
func provesCentralSecurityHeaders(files []securityHeadersGoFile) bool {
	a, ok := newSecurityHeadersAnalysis(files)
	if !ok {
		return false
	}
	a.computeSummaries()
	var bindings []bool
	mainBindings := 0
	for _, source := range a.sources {
		for _, decl := range source.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			observed := a.scanBindings(fn, source)
			bindings = append(bindings, observed...)
			if source.file.Name.Name == "main" && fn.Name.Name == "main" {
				mainBindings += len(observed)
			}
		}
	}
	if mainBindings == 0 || len(bindings) == 0 {
		return false
	}
	for _, protected := range bindings {
		if !protected {
			return false
		}
	}
	return true
}

func newSecurityHeadersAnalysis(files []securityHeadersGoFile) (*securityHeadersAnalysis, bool) {
	a := &securityHeadersAnalysis{
		funcs: map[securityHeadersFuncKey]securityHeadersFunc{}, dirs: map[string]bool{},
		summaries: map[securityHeadersFuncKey]securityHeadersSummary{},
	}
	for _, input := range files {
		if !isSecurityHeadersAnalysisFile(input.relative) {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), input.path, input.content, 0)
		if err != nil {
			return nil, false
		}
		dir := path.Dir(path.Clean(strings.ReplaceAll(input.relative, "\\", "/")))
		source := securityHeadersSource{file: file, dir: dir, imports: map[string]string{}}
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return nil, false
			}
			alias := path.Base(importPath)
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			if alias == "." && (importPath == "net/http" || importPath == "github.com/vrooli/api-core/server") {
				return nil, false
			}
			if alias != "_" && alias != "." {
				source.imports[alias] = importPath
			}
		}
		// An http.Server value can be served elsewhere or mutated after
		// construction. We only certify direct listener and Run calls.
		unresolved := false
		ast.Inspect(file, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == "Server" {
				if id, ok := s.X.(*ast.Ident); ok && source.imports[id.Name] == "net/http" {
					unresolved = true
				}
			}
			return !unresolved
		})
		if unresolved {
			return nil, false
		}
		a.sources = append(a.sources, source)
		a.dirs[dir] = true
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil || fn.Recv != nil {
				continue
			}
			key := securityHeadersFuncKey{dir: dir, name: fn.Name.Name}
			a.funcs[key] = securityHeadersFunc{decl: fn, source: source}
		}
	}
	return a, true
}

func (a *securityHeadersAnalysis) computeSummaries() {
	for pass := 0; pass < 4; pass++ {
		changed := false
		for key, entry := range a.funcs {
			if entry.decl.Body == nil {
				continue
			}
			summary := a.summarizeFunction(entry.decl, entry.source)
			if a.summaries[key] != summary {
				a.summaries[key] = summary
				changed = true
			}
		}
		if !changed {
			return
		}
	}
}

func (a *securityHeadersAnalysis) summarizeFunction(fn *ast.FuncDecl, source securityHeadersSource) securityHeadersSummary {
	state := securityHeadersState{handler: map[string]bool{}, config: map[string]bool{}}
	var summary securityHeadersSummary
	name := resultTypeName(fn)
	if !strings.HasSuffix(name, "Config") && !resultIsHandlerType(name) {
		return summary
	}
	for _, stmt := range fn.Body.List {
		if state.invalidateBranches(stmt) {
			return summary
		}
		if assign, ok := stmt.(*ast.AssignStmt); ok {
			a.applyAssignment(assign, source, &state)
			continue
		}
		result, ok := stmt.(*ast.ReturnStmt)
		if !ok {
			continue
		}
		results := result.Results
		if len(results) == 0 && fn.Type.Results != nil && len(fn.Type.Results.List) == 1 && len(fn.Type.Results.List[0].Names) == 1 {
			results = []ast.Expr{ast.NewIdent(fn.Type.Results.List[0].Names[0].Name)}
		}
		if len(results) != 1 {
			return summary
		}
		if strings.HasSuffix(name, "Config") {
			summary.config = a.configWrapped(results[0], source, &state)
		} else if resultIsHandlerType(name) {
			summary.handler = a.handlerWrapped(results[0], source, &state)
		}
		return summary
	}
	return summary
}

// Never use a previous unconditional assignment to vouch for a value that
// a nested statement may replace. A nested return also defeats a summary
// based only on the final return. Closure returns belong to the closure.
func (state *securityHeadersState) invalidateBranches(stmt ast.Stmt) (earlyReturn bool) {
	ast.Inspect(stmt, func(n ast.Node) bool {
		if n == stmt {
			return true
		}
		switch v := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			earlyReturn = true
		case *ast.AssignStmt:
			for _, lhs := range v.Lhs {
				if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "Handler" {
					lhs = sel.X
				}
				if id, ok := lhs.(*ast.Ident); ok {
					delete(state.config, id.Name)
					delete(state.handler, id.Name)
				}
			}
		}
		return true
	})
	return earlyReturn
}

func resultTypeName(fn *ast.FuncDecl) string {
	if fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		return ""
	}
	return typeName(fn.Type.Results.List[0].Type)
}

func resultIsHandlerType(name string) bool {
	return strings.Contains(name, "Handler") || strings.HasPrefix(name, "func(")
}

func typeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return t.Sel.Name
	case *ast.FuncType:
		return "func("
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.ParenExpr:
		return typeName(t.X)
	}
	return ""
}

func (a *securityHeadersAnalysis) scanBindings(fn *ast.FuncDecl, source securityHeadersSource) []bool {
	state := securityHeadersState{handler: map[string]bool{}, config: map[string]bool{}}
	var bindings []bool
	for _, stmt := range fn.Body.List {
		state.invalidateBranches(stmt)
		ast.Inspect(stmt, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if recognized, protected := a.classifyBinding(call, source, &state); recognized {
				bindings = append(bindings, protected)
				return false
			}
			return true
		})
		if assign, ok := stmt.(*ast.AssignStmt); ok {
			a.applyAssignment(assign, source, &state)
		}
	}
	return bindings
}

func (a *securityHeadersAnalysis) classifyBinding(call *ast.CallExpr, source securityHeadersSource, state *securityHeadersState) (bool, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false, false
	}
	target, ok := sel.X.(*ast.Ident)
	if !ok {
		return false, false
	}
	importPath, imported := source.imports[target.Name]
	if !imported {
		return false, false
	}
	if importPath == "github.com/vrooli/api-core/server" {
		if sel.Sel.Name != "Run" {
			return false, false
		}
		if len(call.Args) != 1 {
			return true, false
		}
		return true, a.configWrapped(call.Args[0], source, state)
	}
	if importPath != "net/http" {
		return false, false
	}
	switch sel.Sel.Name {
	case "ListenAndServe", "Serve":
		if len(call.Args) != 2 || identNamed(call.Args[1], "nil") {
			return true, false
		}
		return true, a.handlerWrapped(call.Args[1], source, state)
	case "ListenAndServeTLS":
		if len(call.Args) != 4 || identNamed(call.Args[3], "nil") {
			return true, false
		}
		return true, a.handlerWrapped(call.Args[3], source, state)
	}
	return false, false
}

func identNamed(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

func (a *securityHeadersAnalysis) applyAssignment(stmt *ast.AssignStmt, source securityHeadersSource, state *securityHeadersState) {
	if len(stmt.Lhs) == 0 || len(stmt.Lhs) != len(stmt.Rhs) {
		return
	}
	for i := range stmt.Lhs {
		switch target := stmt.Lhs[i].(type) {
		case *ast.Ident:
			if target.Name == "_" {
				continue
			}
			state.handler[target.Name] = a.handlerWrapped(stmt.Rhs[i], source, state)
			state.config[target.Name] = a.configWrapped(stmt.Rhs[i], source, state)
		case *ast.SelectorExpr:
			if target.Sel.Name == "Handler" {
				if base, ok := target.X.(*ast.Ident); ok {
					state.config[base.Name] = a.handlerWrapped(stmt.Rhs[i], source, state)
				}
			}
		}
	}
}

func compositeHandler(literal *ast.CompositeLit) (ast.Expr, bool) {
	if literal == nil {
		return nil, false
	}
	for _, elt := range literal.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "Handler" {
			return kv.Value, true
		}
	}
	return nil, false
}

func (a *securityHeadersAnalysis) configWrapped(expr ast.Expr, source securityHeadersSource, state *securityHeadersState) bool {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return a.configWrapped(e.X, source, state)
	case *ast.Ident:
		return state.config[e.Name]
	case *ast.CompositeLit:
		if !strings.HasSuffix(typeName(e.Type), "Config") {
			return false
		}
		handler, ok := compositeHandler(e)
		return ok && a.handlerWrapped(handler, source, state)
	case *ast.CallExpr:
		key, ok := a.resolveLocalFunc(e, source)
		return ok && a.summaries[key].config
	}
	return false
}

func (a *securityHeadersAnalysis) handlerWrapped(expr ast.Expr, source securityHeadersSource, state *securityHeadersState) bool {
	switch e := expr.(type) {
	case *ast.ParenExpr:
		return a.handlerWrapped(e.X, source, state)
	case *ast.Ident:
		return state.handler[e.Name]
	case *ast.CallExpr:
		if a.isSecurityWrapperCall(e, source) {
			return true
		}
		key, ok := a.resolveLocalFunc(e, source)
		return ok && a.summaries[key].handler
	}
	return false
}

func (a *securityHeadersAnalysis) isSecurityWrapperCall(call *ast.CallExpr, source securityHeadersSource) bool {
	if len(call.Args) != 1 {
		return false
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "SecurityHeaders" {
		if target, ok := sel.X.(*ast.Ident); ok && target.Obj == nil {
			if importPath, imported := source.imports[target.Name]; imported && importPath == "github.com/vrooli/api-core/apihttp" {
				return true
			}
		}
	}
	return false
}

func (a *securityHeadersAnalysis) resolveLocalFunc(call *ast.CallExpr, source securityHeadersSource) (securityHeadersFuncKey, bool) {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		key := securityHeadersFuncKey{dir: source.dir, name: fun.Name}
		_, ok := a.funcs[key]
		return key, ok
	case *ast.SelectorExpr:
		target, ok := fun.X.(*ast.Ident)
		if !ok {
			return securityHeadersFuncKey{}, false
		}
		importPath, imported := source.imports[target.Name]
		if !imported {
			return securityHeadersFuncKey{}, false
		}
		dir, ok := a.localDirForImport(importPath)
		if !ok {
			return securityHeadersFuncKey{}, false
		}
		key := securityHeadersFuncKey{dir: dir, name: fun.Sel.Name}
		_, ok = a.funcs[key]
		return key, ok
	}
	return securityHeadersFuncKey{}, false
}

func (a *securityHeadersAnalysis) localDirForImport(importPath string) (string, bool) {
	matched := ""
	for dir := range a.dirs {
		suffix := strings.TrimPrefix(dir, "api/")
		if suffix == "" || suffix == dir {
			continue
		}
		if importPath == suffix || strings.HasSuffix(importPath, "/"+suffix) {
			if matched != "" {
				return "", false
			}
			matched = dir
		}
	}
	return matched, matched != ""
}
