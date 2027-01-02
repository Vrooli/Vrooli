package targetpack

// A scope belongs to our vocabulary because of how it is used, not how it is
// spelled: a cloud provider's key permissions look exactly like our scopes. This
// file follows string values (words, constants and local variables) into the
// places where Vrooli code decides what a caller may do.
//
// Limit: only syntax is read, without type information. Authority passed through
// a struct field or an interface method with an unrecognised name is not seen.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	concreteScope = regexp.MustCompile("^[a-z0-9][a-z0-9-]*:(read|write|destructive|connect)$")
	// Calls that decide or declare a caller's authority. Wrappers around them
	// are found by following their parameters.
	authorityCall = regexp.MustCompile(`(?i)^(authorize\w*|(require|admit|has|match)\w*(capability|scope|operation|actor|actorforowner)|provenowner|expectidentity|owneragentoperation)$`)
	// Struct fields that state what a caller must have.
	requiredField = regexp.MustCompile(`(?i)^(required)?(capability|requiredscope)$|^requiredscopes?$`)
	// Structs whose Scopes are authority a Vrooli caller holds.
	authorityType = regexp.MustCompile(`^(Principal|Claims|Policy)$`)
	// Values being compared that are a caller's scope.
	scopeName = regexp.MustCompile(`(?i)(scope|capability)s?$`)
)

type scopeFile struct {
	rel, dir string
	syntax   *ast.File
	imports  map[string]string // local name -> repository directory
}

type scopeAnalysis struct {
	files []*scopeFile
	// declared holds package level constants and variables by directory.
	declared map[string]map[string]declaredValue
	// wrappers holds the parameters of functions that reach an authority call.
	wrappers map[string]map[int]bool
}

type declaredValue struct {
	expr ast.Expr
	file *scopeFile
}

// enforcedScopes returns, per source file under root, the concrete scopes that
// code there enforces on or declares for a caller.
func enforcedScopes(root string) map[string][]string {
	a := loadScopeAnalysis(root)
	// Wrappers of wrappers need another pass; the chain is short.
	for changed := true; changed; {
		changed = false
		for _, file := range a.files {
			for _, decl := range file.syntax.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && a.learnWrapper(file, fn) {
					changed = true
				}
			}
		}
	}
	out := map[string][]string{}
	for _, file := range a.files {
		var found []string
		for _, decl := range file.syntax.Decls {
			locals := localValues(decl)
			for _, expr := range a.authorityExpressions(file, decl) {
				found = append(found, a.values(file, locals, expr, 0)...)
			}
		}
		slices.Sort(found)
		if found = slices.Compact(found); len(found) > 0 {
			out[file.rel] = found
		}
	}
	return out
}

func loadScopeAnalysis(root string) *scopeAnalysis {
	a := &scopeAnalysis{declared: map[string]map[string]declaredValue{}, wrappers: map[string]map[int]bool{}}
	modules := map[string]string{}
	_ = filepath.WalkDir(root, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			// Only authoritative source participates in the vocabulary. Retained
			// work snapshots under .vrooli, dependency trees, and generated output
			// carry copies of Go sources whose scopes are owned elsewhere; walking
			// them made this rule take tens of seconds on a mature checkout.
			if full == root {
				return nil
			}
			if strings.HasPrefix(entry.Name(), "vrooli-build-") {
				if rel, err := filepath.Rel(root, full); err == nil && isBuildSnapshot(rel) {
					return filepath.SkipDir
				}
			}
			switch entry.Name() {
			case "node_modules", "vendor", "dist", "data", "coverage", "evidence", "testdata", "integrationfixture", "fixtures":
				return filepath.SkipDir
			}
			if strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if entry.Name() == "go.mod" {
			if raw, err := os.ReadFile(full); err == nil {
				for _, line := range strings.Split(string(raw), "\n") {
					if name, ok := strings.CutPrefix(line, "module "); ok {
						modules[strings.Trim(strings.TrimSpace(name), `"`)] = path.Dir(rel)
					}
				}
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		raw, err := os.ReadFile(full)
		if err != nil || !mentionsAuthority(string(raw)) {
			return nil
		}
		syntax, err := parser.ParseFile(token.NewFileSet(), "", raw, parser.SkipObjectResolution)
		if err != nil {
			return nil
		}
		a.files = append(a.files, &scopeFile{rel: rel, dir: path.Dir(rel), syntax: syntax})
		return nil
	})
	for _, file := range a.files {
		file.imports = map[string]string{}
		for _, spec := range file.syntax.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			dir, ok := importDir(modules, imported)
			if !ok {
				continue
			}
			name := path.Base(imported)
			if spec.Name != nil {
				name = spec.Name.Name
			}
			file.imports[name] = dir
		}
		for _, decl := range file.syntax.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range group.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range value.Names {
					if i < len(value.Values) {
						if a.declared[file.dir] == nil {
							a.declared[file.dir] = map[string]declaredValue{}
						}
						a.declared[file.dir][name.Name] = declaredValue{value.Values[i], file}
					}
				}
			}
		}
	}
	return a
}

func mentionsAuthority(source string) bool {
	for _, mark := range []string{":read", ":write", ":destructive", ":connect", "Scope", "Capability", "authn.", "scopecatalog"} {
		if strings.Contains(source, mark) {
			return true
		}
	}
	return false
}

// importDir maps an import path to a directory of the longest matching module.
func importDir(modules map[string]string, imported string) (string, bool) {
	for prefix := imported; prefix != "." && prefix != "/"; prefix = path.Dir(prefix) {
		if dir, ok := modules[prefix]; ok {
			return path.Join(dir, strings.TrimPrefix(imported, prefix)), true
		}
	}
	return "", false
}

// callee names the called function and the key its wrapper entry would have.
func callee(file *scopeFile, call *ast.CallExpr) (name, key string) {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name, file.dir + "." + fn.Name
	case *ast.SelectorExpr:
		if pkg, ok := fn.X.(*ast.Ident); ok {
			if dir, imported := file.imports[pkg.Name]; imported {
				return fn.Sel.Name, dir + "." + fn.Sel.Name
			}
		}
		// A method: only methods of this package are followed.
		return fn.Sel.Name, file.dir + "." + fn.Sel.Name
	}
	return "", ""
}

func (a *scopeAnalysis) callArguments(file *scopeFile, call *ast.CallExpr) []ast.Expr {
	name, key := callee(file, call)
	catalogResolve := false
	if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
		pkg, isIdent := selector.X.(*ast.Ident)
		catalogResolve = isIdent && pkg.Name == "scopecatalog" && name == "Resolve"
		if name == "Contains" && len(call.Args) == 2 && scopeName.MatchString(exprName(call.Args[0])) {
			return call.Args[1:]
		}
	} else {
		catalogResolve = name == "Resolve"
	}
	if catalogResolve || authorityCall.MatchString(name) {
		return call.Args
	}
	var out []ast.Expr
	for index := range a.wrappers[key] {
		if index < len(call.Args) {
			out = append(out, call.Args[index])
		}
	}
	return out
}

// authorityExpressions lists the expressions in node that state authority.
func (a *scopeAnalysis) authorityExpressions(file *scopeFile, node ast.Node) []ast.Expr {
	var out []ast.Expr
	ast.Inspect(node, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CallExpr:
			out = append(out, a.callArguments(file, v)...)
		case *ast.CompositeLit:
			authority := v.Type != nil && authorityType.MatchString(exprName(v.Type))
			for i, element := range v.Elts {
				if pair, ok := element.(*ast.KeyValueExpr); ok {
					if key := exprName(pair.Key); requiredField.MatchString(key) || authority && key == "Scopes" {
						out = append(out, pair.Value)
					}
				} else if authority && i == 0 {
					out = append(out, element)
				}
			}
		case *ast.AssignStmt:
			for i, left := range v.Lhs {
				field, ok := left.(*ast.SelectorExpr)
				if ok && i < len(v.Rhs) && (requiredField.MatchString(field.Sel.Name) || field.Sel.Name == "Scopes") {
					out = append(out, v.Rhs[i])
				}
			}
		case *ast.BinaryExpr:
			if v.Op == token.EQL || v.Op == token.NEQ {
				if isScopeVariable(v.X) {
					out = append(out, v.Y)
				}
				if isScopeVariable(v.Y) {
					out = append(out, v.X)
				}
			}
		case *ast.SwitchStmt:
			if v.Tag != nil && isScopeVariable(v.Tag) {
				for _, clause := range v.Body.List {
					out = append(out, clause.(*ast.CaseClause).List...)
				}
			}
		}
		return true
	})
	return out
}

// isScopeVariable reports a plain variable holding a caller's scope. A field of
// a record (a permission descriptor's Scope) describes the record instead.
func isScopeVariable(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && scopeName.MatchString(ident.Name)
}

// learnWrapper records the parameters of fn that reach an authority position.
func (a *scopeAnalysis) learnWrapper(file *scopeFile, fn *ast.FuncDecl) bool {
	if fn.Body == nil {
		return false
	}
	params := map[string]int{}
	index := 0
	for _, field := range fn.Type.Params.List {
		for _, name := range field.Names {
			params[name.Name] = index
			index++
		}
		if len(field.Names) == 0 {
			index++
		}
	}
	changed := false
	key := file.dir + "." + fn.Name.Name
	for _, expr := range a.authorityExpressions(file, fn.Body) {
		ident, ok := expr.(*ast.Ident)
		if !ok {
			continue
		}
		if i, isParam := params[ident.Name]; isParam && !a.wrappers[key][i] {
			if a.wrappers[key] == nil {
				a.wrappers[key] = map[int]bool{}
			}
			a.wrappers[key][i] = true
			changed = true
		}
	}
	return changed
}

// localValues collects every value assigned to each plain name inside decl.
func localValues(decl ast.Decl) map[string][]ast.Expr {
	out := map[string][]ast.Expr{}
	fn, ok := decl.(*ast.FuncDecl)
	if !ok {
		return out
	}
	ast.Inspect(fn, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.AssignStmt:
			for i, left := range v.Lhs {
				if name, ok := left.(*ast.Ident); ok && len(v.Lhs) == len(v.Rhs) {
					out[name.Name] = append(out[name.Name], v.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			for i, name := range v.Names {
				if i < len(v.Values) {
					out[name.Name] = append(out[name.Name], v.Values[i])
				}
			}
		}
		return true
	})
	return out
}

// values resolves expr to the concrete scopes it can hold.
func (a *scopeAnalysis) values(file *scopeFile, locals map[string][]ast.Expr, expr ast.Expr, depth int) []string {
	if depth > 6 {
		return nil
	}
	var out []string
	follow := func(next ...ast.Expr) {
		for _, e := range next {
			out = append(out, a.values(file, locals, e, depth+1)...)
		}
	}
	declared := func(dir, name string) {
		if value, ok := a.declared[dir][name]; ok {
			out = append(out, a.values(value.file, nil, value.expr, depth+1)...)
		}
	}
	switch v := expr.(type) {
	case *ast.BasicLit:
		if value, err := strconv.Unquote(v.Value); err == nil && concreteScope.MatchString(value) && !strings.HasPrefix(value, "effect:") {
			out = append(out, value)
		}
	case *ast.Ident:
		if assigned, ok := locals[v.Name]; ok {
			follow(assigned...)
		} else {
			declared(file.dir, v.Name)
		}
	case *ast.SelectorExpr:
		if pkg, ok := v.X.(*ast.Ident); ok {
			if dir, imported := file.imports[pkg.Name]; imported {
				declared(dir, v.Sel.Name)
			}
		}
	case *ast.CompositeLit:
		follow(v.Elts...)
	case *ast.CallExpr:
		if name := exprName(v.Fun); name == "append" || name == "string" {
			follow(v.Args...)
		}
	}
	return out
}

func exprName(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	case *ast.StarExpr:
		return exprName(v.X)
	}
	return ""
}
