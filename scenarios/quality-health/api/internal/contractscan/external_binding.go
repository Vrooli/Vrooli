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

// proveExternalConfigBinding verifies the narrow Go pattern used for a
// configurable static target: the resolver call named by edgeID must receive
// a resolver factory whose static resolver consumes the declared environment
// variable. Policy metadata alone cannot turn a local-discovery edge into a
// configurable deployment edge.
func proveExternalConfigBinding(root, edgeID, target, configEnv string) error {
	rel, line, column, ok := splitBoundaryID(edgeID)
	if !ok || filepath.Ext(rel) != ".go" {
		return fmt.Errorf("external target %q must identify a Go resolver call", edgeID)
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("parse external target source %s: %w", rel, err)
	}
	if hasBuildSelection(path, file) {
		return fmt.Errorf("external target %q is in a build-selected Go file whose cross-platform implementation is not proven", edgeID)
	}

	var edgeCall *ast.CallExpr
	var edgeOwner *ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			position := fset.Position(call.Pos())
			if position.Line != line || position.Column != column {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !resolverMethods[sel.Sel.Name] || len(call.Args) < 2 {
				return true
			}
			literal, ok := stringLiteral(call.Args[1])
			if ok && literal == target {
				edgeCall, edgeOwner = call, fn
			}
			return true
		})
	}
	if edgeCall == nil || edgeOwner == nil {
		return fmt.Errorf("external target %q does not resolve logical target %q at its source location", edgeID, target)
	}
	selector := edgeCall.Fun.(*ast.SelectorExpr)
	receiver, ok := selector.X.(*ast.Ident)
	if !ok {
		return fmt.Errorf("external target %q uses a resolver receiver that cannot be proven", edgeID)
	}
	if hasBodyBinding(edgeOwner, receiver.Name) {
		return fmt.Errorf("external target %q shadows resolver parameter %q before the boundary call", edgeID, receiver.Name)
	}
	paramIndex := parameterIndex(edgeOwner.Type.Params, receiver.Name)
	if paramIndex < 0 {
		return fmt.Errorf("external target %q receiver %q is not a function parameter", edgeID, receiver.Name)
	}

	// Inspect every direct call to this boundary function in its package. A
	// single unrelated configured call must not certify a different call path
	// that still uses local discovery.
	directory := filepath.Dir(path)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("read external target package %s: %w", directory, err)
	}
	files := []*ast.File{file}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") || filepath.Join(directory, name) == path {
			continue
		}
		otherSet := token.NewFileSet()
		otherPath := filepath.Join(directory, name)
		other, parseErr := parser.ParseFile(otherSet, otherPath, nil, parser.ParseComments)
		if parseErr != nil {
			return fmt.Errorf("parse external target package file %s: %w", name, parseErr)
		}
		if hasBuildSelection(otherPath, other) {
			return fmt.Errorf("external target %q package contains build-selected file %s; resolver behavior is not proven across build targets", edgeID, name)
		}
		files = append(files, other)
	}

	callSites := 0
	invalidCallSite := false
	factoryNames := map[string]bool{}
	knownFunctionReferences := map[token.Pos]bool{edgeOwner.Name.Pos(): true}
	for _, source := range files {
		ast.Inspect(source, func(node ast.Node) bool {
			ident, isIdent := node.(*ast.Ident)
			if isIdent && ident.Name == edgeOwner.Name.Name {
				if parentCall, ok := enclosingCallArgument(source, ident.Pos()); ok && callTargets(parentCall.Fun, edgeOwner.Name.Name) {
					knownFunctionReferences[ident.Pos()] = true
				}
			}
			call, ok := node.(*ast.CallExpr)
			if !ok || !callTargets(call.Fun, edgeOwner.Name.Name) {
				return true
			}
			callSites++
			caller := enclosingFunc(source, call.Pos())
			if caller == nil || hasLocalBinding(caller, edgeOwner.Name.Name) {
				invalidCallSite = true
				return true
			}
			if len(call.Args) <= paramIndex {
				invalidCallSite = true
				return true
			}
			factory, ok := call.Args[paramIndex].(*ast.CallExpr)
			if !ok || !callTargets(factory.Fun, calledName(factory.Fun)) {
				invalidCallSite = true
				return true
			}
			factoryName := calledName(factory.Fun)
			if hasLocalBinding(caller, factoryName) {
				invalidCallSite = true
				return true
			}
			factoryNames[factoryName] = true
			return true
		})
	}
	for _, source := range files {
		ast.Inspect(source, func(node ast.Node) bool {
			ident, ok := node.(*ast.Ident)
			if ok && ident.Name == edgeOwner.Name.Name && !knownFunctionReferences[ident.Pos()] {
				invalidCallSite = true
			}
			return true
		})
	}
	if callSites == 0 || invalidCallSite || len(factoryNames) != 1 {
		return fmt.Errorf("external target %q has no unique direct resolver factory at every boundary callsite", edgeID)
	}
	factoryName := ""
	for name := range factoryNames {
		factoryName = name
	}
	for _, source := range files {
		for _, decl := range source.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != factoryName || fn.Body == nil {
				continue
			}
			if resolverFactoryUsesConfig(source, fn, configEnv) {
				return nil
			}
		}
	}
	return fmt.Errorf("external target %q does not pass a static resolver built from %s into every boundary callsite", edgeID, configEnv)
}

func hasBuildSelection(path string, file *ast.File) bool {
	for _, group := range file.Comments {
		for _, comment := range group.List {
			text := strings.TrimSpace(comment.Text)
			if strings.HasPrefix(text, "//go:build") || strings.HasPrefix(text, "// +build") || strings.HasPrefix(text, "//+build") {
				return true
			}
		}
	}
	name := strings.TrimSuffix(filepath.Base(path), ".go")
	underscore := strings.LastIndexByte(name, '_')
	if underscore < 0 {
		return false
	}
	suffix := name[underscore+1:]
	return oneOf(suffix,
		"aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js", "linux", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows", "zos",
		"386", "amd64", "amd64p32", "arm", "arm64", "loong64", "mips", "mipsle", "mips64", "mips64le", "mips64p32", "mips64p32le", "ppc", "ppc64", "ppc64le", "riscv", "riscv64", "s390", "s390x", "sparc", "sparc64", "wasm")
}

// enclosingCallArgument returns a CallExpr only when ident is the direct
// function expression of that call. It intentionally rejects method values,
// aliases, and function-value assignments that the source proof cannot follow.
func enclosingCallArgument(file *ast.File, position token.Pos) (*ast.CallExpr, bool) {
	var match *ast.CallExpr
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if ok && ident.Pos() == position {
			match = call
		}
		return true
	})
	return match, match != nil
}

func enclosingFunc(file *ast.File, position token.Pos) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Body != nil && fn.Body.Pos() <= position && position <= fn.Body.End() {
			return fn
		}
	}
	return nil
}

// hasLocalBinding conservatively rejects identifiers that are locally bound
// anywhere in a caller or factory function. This keeps same-spelled local
// closures and imported-package shadows from masquerading as package functions.
func hasLocalBinding(fn *ast.FuncDecl, name string) bool {
	if fn == nil || name == "" {
		return false
	}
	if fieldListBinds(fn.Type.Params, name) || fieldListBinds(fn.Type.Results, name) || fieldListBinds(fn.Recv, name) {
		return true
	}
	return hasBodyBinding(fn, name)
}

func fieldListBinds(fields *ast.FieldList, name string) bool {
	if fields == nil {
		return false
	}
	for _, field := range fields.List {
		for _, ident := range field.Names {
			if ident.Name == name {
				return true
			}
		}
	}
	return false
}

func hasBodyBinding(fn *ast.FuncDecl, name string) bool {
	if fn == nil || name == "" {
		return false
	}
	found := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if found {
			return false
		}
		switch binding := node.(type) {
		case *ast.AssignStmt:
			if binding.Tok == token.DEFINE {
				for _, lhs := range binding.Lhs {
					if ident, ok := lhs.(*ast.Ident); ok && ident.Name == name {
						found = true
					}
				}
			}
		case *ast.ValueSpec:
			for _, ident := range binding.Names {
				if ident.Name == name {
					found = true
				}
			}
		case *ast.RangeStmt:
			if binding.Tok == token.DEFINE {
				for _, expr := range []ast.Expr{binding.Key, binding.Value} {
					if ident, ok := expr.(*ast.Ident); ok && ident.Name == name {
						found = true
					}
				}
			}
		case *ast.FuncLit:
			if fieldListBinds(binding.Type.Params, name) || fieldListBinds(binding.Type.Results, name) {
				found = true
			}
		}
		return !found
	})
	return found
}

func splitBoundaryID(id string) (path string, line, column int, ok bool) {
	last := strings.LastIndexByte(id, ':')
	if last < 0 {
		return "", 0, 0, false
	}
	previous := strings.LastIndexByte(id[:last], ':')
	if previous < 0 {
		return "", 0, 0, false
	}
	line, err1 := strconv.Atoi(id[previous+1 : last])
	column, err2 := strconv.Atoi(id[last+1:])
	if err1 != nil || err2 != nil || line < 1 || column < 1 {
		return "", 0, 0, false
	}
	return id[:previous], line, column, true
}

func parameterIndex(fields *ast.FieldList, name string) int {
	if fields == nil {
		return -1
	}
	index := 0
	for _, field := range fields.List {
		if len(field.Names) == 0 {
			index++
			continue
		}
		for _, ident := range field.Names {
			if ident.Name == name {
				return index
			}
			index++
		}
	}
	return -1
}

func calledName(expr ast.Expr) string {
	switch fun := expr.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	default:
		return ""
	}
}

func callTargets(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == name
}

func resolverFactoryUsesConfig(file *ast.File, fn *ast.FuncDecl, configEnv string) bool {
	constants := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range value.Names {
				if i < len(value.Values) {
					if literal, ok := stringLiteral(value.Values[i]); ok {
						constants[name.Name] = literal
					}
				}
			}
		}
	}
	for _, stmt := range fn.Body.List {
		ret, ok := stmt.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			continue
		}
		factory, ok := ret.Results[0].(*ast.CallExpr)
		if ok && isOptionalStaticOverrideConstructor(file, fn, factory.Fun) && len(factory.Args) == 1 && readsConfigEnv(file, fn, factory.Args[0], configEnv, constants) {
			return true
		}
	}

	for _, stmt := range fn.Body.List {
		branch, ok := stmt.(*ast.IfStmt)
		if !ok || branch.Init == nil || branch.Else != nil || len(branch.Body.List) != 1 {
			continue
		}
		assignment, ok := branch.Init.(*ast.AssignStmt)
		if !ok || len(assignment.Lhs) != 1 || len(assignment.Rhs) != 1 {
			continue
		}
		configuredVar, ok := assignment.Lhs[0].(*ast.Ident)
		if !ok || !readsConfigEnv(file, fn, assignment.Rhs[0], configEnv, constants) || !nonEmptyGuard(branch.Cond, configuredVar.Name) {
			continue
		}
		ret, ok := branch.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			continue
		}
		constructor, ok := ret.Results[0].(*ast.CallExpr)
		if !ok || !isStaticResolverConstructor(file, fn, constructor.Fun) || len(constructor.Args) != 1 {
			continue
		}
		argument, ok := constructor.Args[0].(*ast.Ident)
		if ok && argument.Name == configuredVar.Name {
			return true
		}
	}
	return false
}

func isOptionalStaticOverrideConstructor(file *ast.File, fn *ast.FuncDecl, expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "NewResolverWithOptionalStaticOverride" {
		return false
	}
	qualifier, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || !strings.HasSuffix(path, "/api-core/discovery") {
			continue
		}
		name := filepath.Base(path)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		return name == qualifier.Name && !hasLocalBinding(fn, name)
	}
	return false
}

func nonEmptyGuard(expr ast.Expr, name string) bool {
	comparison, ok := expr.(*ast.BinaryExpr)
	if !ok || comparison.Op != token.NEQ {
		return false
	}
	left, leftOK := comparison.X.(*ast.Ident)
	leftName, leftIsName := "", false
	if leftOK {
		leftName, leftIsName = left.Name, true
	}
	right, rightOK := comparison.Y.(*ast.Ident)
	rightName, rightIsName := "", false
	if rightOK {
		rightName, rightIsName = right.Name, true
	}
	leftEmpty, leftEmptyOK := stringLiteral(comparison.X)
	rightEmpty, rightEmptyOK := stringLiteral(comparison.Y)
	return (leftIsName && leftName == name && rightEmptyOK && rightEmpty == "") || (rightIsName && rightName == name && leftEmptyOK && leftEmpty == "")
}

func readsConfigEnv(file *ast.File, fn *ast.FuncDecl, expr ast.Expr, configEnv string, constants map[string]string) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if alias, imported := importedSelector(file, call.Fun, "os", "Getenv"); imported {
		if len(call.Args) != 1 || hasLocalBinding(fn, alias) {
			return false
		}
		if literal, ok := stringLiteral(call.Args[0]); ok && literal == configEnv {
			return true
		}
		if ident, ok := call.Args[0].(*ast.Ident); ok && constants[ident.Name] == configEnv && !hasLocalBinding(fn, ident.Name) {
			return true
		}
		return false
	}
	if alias, imported := importedSelector(file, call.Fun, "strings", "TrimSpace"); imported {
		return len(call.Args) == 1 && !hasLocalBinding(fn, alias) && readsConfigEnv(file, fn, call.Args[0], configEnv, constants)
	}
	return false
}

func importedSelector(file *ast.File, expr ast.Expr, importPath, selector string) (string, bool) {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != selector {
		return "", false
	}
	qualifier, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != importPath {
			continue
		}
		name := filepath.Base(path)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		return name, name == qualifier.Name
	}
	return "", false
}

func isStaticResolverConstructor(file *ast.File, fn *ast.FuncDecl, expr ast.Expr) bool {
	qualifier, ok := expr.(*ast.SelectorExpr)
	if !ok || qualifier.Sel.Name != "NewStaticResolver" {
		return false
	}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || !strings.HasSuffix(path, "/api-core/discovery") {
			continue
		}
		name := filepath.Base(path)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		pkg, ok := qualifier.X.(*ast.Ident)
		return ok && name == pkg.Name && !hasLocalBinding(fn, name)
	}
	return false
}
