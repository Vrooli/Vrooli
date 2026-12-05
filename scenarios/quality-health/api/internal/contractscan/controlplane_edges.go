package contractscan

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ExtractControlPlaneResolverEdges keeps repository-owned command, control-plane,
// and shared-library resolver callsites in the cross-scenario denominator
// alongside scenario-owned code. These callers do not have a scenario lifecycle
// manifest, so dependency policy remains explicit unknown until their owner
// supplies that contract.
func ExtractControlPlaneResolverEdges(root string) ([]Edge, error) {
	var edges []Edge
	for _, source := range []struct{ path, caller string }{
		{path: "cmd", caller: "vrooli-control-plane"},
		{path: "internal", caller: "vrooli-control-plane"},
		{path: "packages/api-core/eventbus", caller: "api-core/eventbus"},
	} {
		base := filepath.Join(root, filepath.FromSlash(source.path))
		pathsByDir := map[string][]string{}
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
			if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || strings.Contains(filepath.ToSlash(path), "/testdata/") {
				return nil
			}
			pathsByDir[filepath.Dir(path)] = append(pathsByDir[filepath.Dir(path)], path)
			return nil
		})
		if err != nil {
			return nil, err
		}
		directories := make([]string, 0, len(pathsByDir))
		for dir := range pathsByDir {
			directories = append(directories, dir)
		}
		sort.Strings(directories)
		for _, dir := range directories {
			paths := pathsByDir[dir]
			sort.Strings(paths)
			fset := token.NewFileSet()
			files := make([]*ast.File, 0, len(paths))
			relByFile := make(map[*ast.File]string, len(paths))
			for _, path := range paths {
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return nil, err
				}
				rel = filepath.ToSlash(rel)
				file, err := parser.ParseFile(fset, path, nil, 0)
				if err != nil {
					return nil, fmt.Errorf("parse %s: %w", rel, err)
				}
				files = append(files, file)
				relByFile[file] = rel
			}
			byPackage := map[string][]*ast.File{}
			for _, file := range files {
				byPackage[file.Name.Name] = append(byPackage[file.Name.Name], file)
			}
			for _, packageFiles := range byPackage {
				var typeInfo *types.Info
				var resolverCallbacks map[*ast.FuncDecl]map[types.Object]bool
				if controlPlanePackageNeedsTypeInfo(packageFiles) {
					typeInfo = controlPlaneTypeInfo(fset, packageFiles)
					resolverCallbacks = controlPlaneResolverCallbacks(packageFiles, typeInfo)
				}
				for _, file := range packageFiles {
					ast.Inspect(file, func(node ast.Node) bool {
						call, ok := node.(*ast.CallExpr)
						if !ok || len(call.Args) < 2 {
							return true
						}
						targetIndex := 1 // context is arg 0 for both direct and callback resolvers.
						selector, isSelector := call.Fun.(*ast.SelectorExpr)
						isResolver := isSelector && isSharedScenarioResolver(typeInfo, packageFiles, selector)
						if !isResolver {
							callback := controlPlaneCallObject(typeInfo, call.Fun)
							owner := controlPlaneFunctionAt(file, call.Pos())
							isResolver = callback != nil && owner != nil && resolverCallbacks[owner][callback]
						}
						if !isResolver {
							return true
						}
						target, ok := stringLiteral(call.Args[targetIndex])
						if !ok {
							target, ok = controlPlaneStringConstant(typeInfo, call.Args[targetIndex])
						}
						kind := "scenario"
						if !ok {
							target = "unknown"
							kind = "dynamic"
						}
						position := fset.Position(call.Pos())
						contract, schema, transport := resolverConnectContract(file, call)
						addressing := "resolver-default"
						methodName := "ResolveScenarioURL"
						if isSelector {
							methodName = selector.Sel.Name
						}
						if strings.Contains(methodName, "ForTarget") {
							addressing = "target-aware"
						}
						if strings.Contains(methodName, "WithOptions") {
							addressing = "resolver-options"
						}
						edges = append(edges, Edge{
							ID:                     boundaryID(relByFile[file], position.Line, position.Column),
							Caller:                 source.caller,
							Target:                 target,
							TargetKind:             kind,
							AddressingMode:         addressing,
							Contract:               contract,
							Schema:                 schema,
							Transport:              transport,
							Authentication:         "unknown",
							Dependency:             "unknown",
							DependencyMode:         "unknown",
							ManifestDependencyMode: "unknown",
							RecoveryPolicy:         "unknown",
							Disposition:            "unreviewed",
						})
						return true
					})
				}
			}
		}
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].ID < edges[j].ID })
	return edges, nil
}

// controlPlaneResolverCallbacks finds callback parameters that are actually
// supplied a shared scenario URL resolver in this package. Identifier objects
// come from Go's type checker so local shadowing and cross-file helper wiring
// cannot borrow a boundary by reusing names.
func controlPlaneResolverCallbacks(files []*ast.File, info *types.Info) map[*ast.FuncDecl]map[types.Object]bool {
	parameters := map[*ast.FuncDecl]map[int]types.Object{}
	for _, file := range files {
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Type.Params == nil {
				continue
			}
			index := 0
			for _, field := range function.Type.Params.List {
				if scenarioURLResolverType(info, field.Type) {
					for nameOffset, name := range field.Names {
						if parameters[function] == nil {
							parameters[function] = map[int]types.Object{}
						}
						parameters[function][index+nameOffset] = info.Defs[name]
					}
				}
				if len(field.Names) == 0 {
					index++
				} else {
					index += len(field.Names)
				}
			}
		}
	}
	resolved := map[*ast.FuncDecl]map[types.Object]bool{}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			callee := controlPlaneCallObject(info, call.Fun)
			if callee == nil {
				return true
			}
			for function, functionParameters := range parameters {
				if callee != info.Defs[function.Name] {
					continue
				}
				for index, callback := range functionParameters {
					if index >= len(call.Args) {
						continue
					}
					resolver, ok := call.Args[index].(*ast.SelectorExpr)
					if ok && isSharedScenarioResolver(info, files, resolver) && callback != nil {
						if resolved[function] == nil {
							resolved[function] = map[types.Object]bool{}
						}
						resolved[function][callback] = true
					}
				}
			}
			return true
		})
	}
	return resolved
}

func controlPlaneTypeInfo(fset *token.FileSet, files []*ast.File) *types.Info {
	info := &types.Info{
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
		Types: map[ast.Expr]types.TypeAndValue{},
	}
	config := types.Config{Importer: importer.Default(), Error: func(error) {}}
	_, _ = config.Check("controlplane/"+files[0].Name.Name, fset, files, info)
	return info
}

func controlPlanePackageNeedsTypeInfo(files []*ast.File) bool {
	for _, file := range files {
		found := false
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if ok && resolverMethods[selector.Sel.Name] {
				found = true
				return false
			}
			for _, argument := range call.Args {
				resolver, ok := argument.(*ast.SelectorExpr)
				if !ok || !resolverMethods[resolver.Sel.Name] {
					continue
				}
				packageName, ok := resolver.X.(*ast.Ident)
				if ok && importedPackagePath(file, packageName.Name) == "github.com/vrooli/api-core/discovery" {
					found = true
					return false
				}
			}
			return true
		})
		if found {
			return true
		}
	}
	return false
}

func controlPlaneCallObject(info *types.Info, expression ast.Expr) types.Object {
	if info == nil {
		return nil
	}
	switch call := expression.(type) {
	case *ast.Ident:
		return info.Uses[call]
	case *ast.SelectorExpr:
		return info.Uses[call.Sel]
	default:
		return nil
	}
}

func isSharedScenarioResolver(info *types.Info, files []*ast.File, resolver *ast.SelectorExpr) bool {
	if !resolverMethods[resolver.Sel.Name] {
		return false
	}
	if info == nil {
		return false
	}
	if packageName, ok := resolver.X.(*ast.Ident); ok {
		if imported, ok := info.Uses[packageName].(*types.PkgName); ok && imported.Imported().Path() == "github.com/vrooli/api-core/discovery" {
			return true
		}
	}
	method, ok := info.Uses[resolver.Sel].(*types.Func)
	if ok && method.Pkg() != nil && method.Pkg().Path() == "github.com/vrooli/api-core/discovery" {
		return true
	}
	return controlPlaneReceiverIsSharedResolver(info, files, resolver.X)
}

func controlPlaneReceiverIsSharedResolver(info *types.Info, files []*ast.File, receiver ast.Expr) bool {
	constructor := func(expression ast.Expr) bool {
		call, ok := expression.(*ast.CallExpr)
		if !ok {
			return false
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (selector.Sel.Name != "NewResolver" && selector.Sel.Name != "DefaultResolver") {
			return false
		}
		packageName, ok := selector.X.(*ast.Ident)
		if !ok {
			return false
		}
		imported, ok := info.Uses[packageName].(*types.PkgName)
		return ok && imported.Imported().Path() == "github.com/vrooli/api-core/discovery"
	}
	if constructor(receiver) {
		return true
	}
	identifier, ok := receiver.(*ast.Ident)
	if !ok || info == nil {
		return false
	}
	object := info.Uses[identifier]
	if object == nil {
		return false
	}
	definedByResolver := false
	reassigned := false
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			switch declaration := node.(type) {
			case *ast.AssignStmt:
				for index, left := range declaration.Lhs {
					name, ok := left.(*ast.Ident)
					if !ok {
						continue
					}
					if declaration.Tok == token.DEFINE && info.Defs[name] == object && index < len(declaration.Rhs) && constructor(declaration.Rhs[index]) {
						definedByResolver = true
					} else if info.Uses[name] == object {
						reassigned = true
					}
				}
			case *ast.ValueSpec:
				for index, name := range declaration.Names {
					if info.Defs[name] == object && index < len(declaration.Values) && constructor(declaration.Values[index]) {
						definedByResolver = true
					}
				}
			}
			return true
		})
	}
	return definedByResolver && !reassigned
}

func controlPlaneFunctionAt(file *ast.File, position token.Pos) *ast.FuncDecl {
	var owner *ast.FuncDecl
	ast.Inspect(file, func(node ast.Node) bool {
		function, ok := node.(*ast.FuncDecl)
		if ok && function.Body != nil && position >= function.Body.Pos() && position <= function.Body.End() {
			if owner == nil || function.End()-function.Pos() < owner.End()-owner.Pos() {
				owner = function
			}
		}
		return true
	})
	return owner
}

func scenarioURLResolverType(info *types.Info, expression ast.Expr) bool {
	if info == nil {
		return false
	}
	typeAndValue, ok := info.Types[expression]
	if !ok || typeAndValue.Type == nil {
		return false
	}
	signature, ok := types.Unalias(typeAndValue.Type).Underlying().(*types.Signature)
	if !ok || signature.Params().Len() != 2 || signature.Results().Len() != 2 {
		return false
	}
	contextType, ok := types.Unalias(signature.Params().At(0).Type()).(*types.Named)
	if !ok || contextType.Obj().Name() != "Context" || contextType.Obj().Pkg() == nil || contextType.Obj().Pkg().Path() != "context" {
		return false
	}
	if !types.Identical(signature.Params().At(1).Type(), types.Typ[types.String]) || !types.Identical(signature.Results().At(0).Type(), types.Typ[types.String]) {
		return false
	}
	return types.Identical(signature.Results().At(1).Type(), types.Universe.Lookup("error").Type())
}

func importedPackagePath(file *ast.File, localName string) string {
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := filepath.Base(path)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == localName {
			return path
		}
	}
	return ""
}

func controlPlaneStringConstant(info *types.Info, expression ast.Expr) (string, bool) {
	if info == nil {
		return "", false
	}
	var object types.Object
	switch value := expression.(type) {
	case *ast.Ident:
		object = info.Uses[value]
	case *ast.SelectorExpr:
		object = info.Uses[value.Sel]
	}
	value, ok := object.(*types.Const)
	if !ok || value.Val().Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(value.Val()), true
}
