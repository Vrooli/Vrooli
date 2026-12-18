package validation

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
)

const (
	routerContextUnversioned uint8 = 1 << iota
	routerContextVersioned
)

type httpSourceUnit struct {
	path string
	file *ast.File
	fset *token.FileSet
}

type routeFunction struct {
	decl       *ast.FuncDecl
	packageDir string
	packageID  string
	key        string
	returnType string
}

type routePackageIndex struct {
	fields      map[string]map[string]map[string]string
	functions   map[string]routeFunction
	returnTypes map[string]string
}

func discoverVersionedRouterParams(units []httpSourceUnit) map[string]map[int]uint8 {
	index := indexRoutePackages(units)
	contexts := map[string]map[int]uint8{}
	maxIterations := len(index.functions) + 1
	for iteration := 0; iteration < maxIterations; iteration++ {
		changed := false
		for _, function := range index.functions {
			local := versionedRouterContexts(function.decl, contexts[function.key], function.packageDir, function.packageID)
			ast.Inspect(function.decl.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				targetKey := routeCallTarget(call, function, index)
				target, exists := index.functions[targetKey]
				if !exists {
					return true
				}
				for argumentIndex, argument := range call.Args {
					if !functionParamIsRouter(target.decl, argumentIndex) {
						continue
					}
					context := routerContextForExpr(argument, local)
					if context == 0 {
						continue
					}
					if contexts[targetKey] == nil {
						contexts[targetKey] = map[int]uint8{}
					}
					previous := contexts[targetKey][argumentIndex]
					contexts[targetKey][argumentIndex] |= context
					changed = changed || contexts[targetKey][argumentIndex] != previous
				}
				return true
			})
		}
		if !changed {
			break
		}
	}
	return contexts
}

func indexRoutePackages(units []httpSourceUnit) routePackageIndex {
	index := routePackageIndex{
		fields:      map[string]map[string]map[string]string{},
		functions:   map[string]routeFunction{},
		returnTypes: map[string]string{},
	}
	for _, unit := range units {
		packageDir := filepath.Dir(unit.path)
		packageID := unit.file.Name.Name
		packageKey := routePackageKey(packageDir, packageID)
		if index.fields[packageKey] == nil {
			index.fields[packageKey] = map[string]map[string]string{}
		}
		for _, declaration := range unit.file.Decls {
			general, ok := declaration.(*ast.GenDecl)
			if !ok || general.Tok.String() != "type" {
				continue
			}
			for _, spec := range general.Specs {
				typeSpec, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				structure, ok := typeSpec.Type.(*ast.StructType)
				if !ok || structure.Fields == nil {
					continue
				}
				fields := map[string]string{}
				for _, field := range structure.Fields.List {
					fieldType := routeTypeName(field.Type)
					for _, name := range field.Names {
						fields[name.Name] = fieldType
					}
				}
				index.fields[packageKey][typeSpec.Name.Name] = fields
			}
		}
	}
	for _, unit := range units {
		packageDir := filepath.Dir(unit.path)
		packageID := unit.file.Name.Name
		for _, declaration := range unit.file.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			key := httpFunctionKey(packageDir, packageID, fn)
			function := routeFunction{decl: fn, packageDir: packageDir, packageID: packageID, key: key}
			if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
				function.returnType = routeTypeName(fn.Type.Results.List[0].Type)
			}
			index.functions[key] = function
			index.returnTypes[key] = function.returnType
		}
	}
	return index
}

func httpFunctionKey(packageDir, packageID string, fn *ast.FuncDecl) string {
	receiver := ""
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		receiver = routeTypeName(fn.Recv.List[0].Type)
	}
	return routePackageKey(packageDir, packageID) + "|" + receiver + "|" + fn.Name.Name
}

func routePackageKey(packageDir, packageID string) string {
	return filepath.Clean(packageDir) + "|" + packageID
}

func routeTypeName(expr ast.Expr) string {
	switch typed := expr.(type) {
	case *ast.StarExpr:
		return routeTypeName(typed.X)
	case *ast.Ident:
		return typed.Name
	case *ast.SelectorExpr:
		return typed.Sel.Name
	case *ast.ParenExpr:
		return routeTypeName(typed.X)
	default:
		return ""
	}
}

func functionParamIsRouter(fn *ast.FuncDecl, target int) bool {
	if fn.Type == nil || fn.Type.Params == nil {
		return false
	}
	position := 0
	for _, field := range fn.Type.Params.List {
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		if target >= position && target < position+count {
			name := routeTypeName(field.Type)
			return name == "Router" || name == "ServeMux" || name == "Engine"
		}
		position += count
	}
	return false
}

func routeCallTarget(call *ast.CallExpr, caller routeFunction, index routePackageIndex) string {
	switch function := call.Fun.(type) {
	case *ast.Ident:
		return routePackageKey(caller.packageDir, caller.packageID) + "||" + function.Name
	case *ast.SelectorExpr:
		receiverType := routeExpressionType(function.X, caller, index)
		if receiverType == "" {
			return ""
		}
		return routePackageKey(caller.packageDir, caller.packageID) + "|" + receiverType + "|" + function.Sel.Name
	default:
		return ""
	}
}

func routeExpressionType(expr ast.Expr, function routeFunction, index routePackageIndex) string {
	vars := routeFunctionVariableTypes(function, index)
	return routeExpressionTypeWithVars(expr, function, vars, index)
}

func routeExpressionTypeWithVars(expr ast.Expr, function routeFunction, vars map[string]string, index routePackageIndex) string {
	packageKey := routePackageKey(function.packageDir, function.packageID)
	switch typed := expr.(type) {
	case *ast.Ident:
		return vars[typed.Name]
	case *ast.StarExpr:
		return routeExpressionTypeWithVars(typed.X, function, vars, index)
	case *ast.ParenExpr:
		return routeExpressionTypeWithVars(typed.X, function, vars, index)
	case *ast.UnaryExpr:
		return routeExpressionTypeWithVars(typed.X, function, vars, index)
	case *ast.CompositeLit:
		return routeTypeName(typed.Type)
	case *ast.SelectorExpr:
		base := routeExpressionTypeWithVars(typed.X, function, vars, index)
		return index.fields[packageKey][base][typed.Sel.Name]
	case *ast.CallExpr:
		switch call := typed.Fun.(type) {
		case *ast.Ident:
			return index.returnTypes[packageKey+"||"+call.Name]
		case *ast.SelectorExpr:
			base := routeExpressionTypeWithVars(call.X, function, vars, index)
			return index.returnTypes[packageKey+"|"+base+"|"+call.Sel.Name]
		}
	}
	return ""
}

func routeFunctionVariableTypes(function routeFunction, index routePackageIndex) map[string]string {
	vars := map[string]string{}
	if function.decl.Recv != nil {
		for _, field := range function.decl.Recv.List {
			for _, name := range field.Names {
				vars[name.Name] = routeTypeName(field.Type)
			}
		}
	}
	if function.decl.Type.Params != nil {
		for _, field := range function.decl.Type.Params.List {
			for _, name := range field.Names {
				vars[name.Name] = routeTypeName(field.Type)
			}
		}
	}
	ast.Inspect(function.decl.Body, func(node ast.Node) bool {
		switch statement := node.(type) {
		case *ast.ValueSpec:
			for i, name := range statement.Names {
				typeName := routeTypeName(statement.Type)
				if i < len(statement.Values) {
					if inferred := routeExpressionTypeWithVars(statement.Values[i], function, vars, index); inferred != "" {
						typeName = inferred
					}
				}
				if typeName != "" {
					vars[name.Name] = typeName
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range statement.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok || i >= len(statement.Rhs) {
					continue
				}
				if inferred := routeExpressionTypeWithVars(statement.Rhs[i], function, vars, index); inferred != "" {
					vars[ident.Name] = inferred
				}
			}
		}
		return true
	})
	return vars
}

func routerContextForExpr(expr ast.Expr, variables map[string]uint8) uint8 {
	switch typed := expr.(type) {
	case *ast.Ident:
		return variables[typed.Name]
	case *ast.ParenExpr:
		return routerContextForExpr(typed.X, variables)
	case *ast.UnaryExpr:
		return routerContextForExpr(typed.X, variables)
	case *ast.CallExpr:
		selector, ok := typed.Fun.(*ast.SelectorExpr)
		if !ok {
			return 0
		}
		switch selector.Sel.Name {
		case "PathPrefix", "Group":
			if len(typed.Args) > 0 {
				if path, ok := stringLiteral(typed.Args[0]); ok && strings.HasPrefix(path, "/api/v") {
					return routerContextVersioned
				}
			}
			return routerContextForExpr(selector.X, variables)
		case "Subrouter":
			return routerContextForExpr(selector.X, variables)
		case "NewRouter":
			return routerContextUnversioned
		}
	}
	return 0
}

func versionedRouterContexts(fn *ast.FuncDecl, params map[int]uint8, packageDir, packageID string) map[string]uint8 {
	variables := map[string]uint8{}
	if fn.Type.Params != nil {
		position := 0
		for _, field := range fn.Type.Params.List {
			count := len(field.Names)
			if count == 0 {
				count = 1
			}
			for i, name := range field.Names {
				variables[name.Name] |= params[position+i]
			}
			position += count
		}
	}
	assignments := 0
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch node.(type) {
		case *ast.AssignStmt, *ast.ValueSpec:
			assignments++
		}
		return true
	})
	for iteration := 0; iteration <= assignments; iteration++ {
		changed := false
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			var lhs []ast.Expr
			var rhs []ast.Expr
			switch statement := node.(type) {
			case *ast.AssignStmt:
				lhs, rhs = statement.Lhs, statement.Rhs
			case *ast.ValueSpec:
				for _, name := range statement.Names {
					lhs = append(lhs, name)
				}
				rhs = statement.Values
			}
			for i, left := range lhs {
				ident, ok := left.(*ast.Ident)
				if !ok || i >= len(rhs) {
					continue
				}
				context := routerContextForExpr(rhs[i], variables)
				previous := variables[ident.Name]
				variables[ident.Name] |= context
				changed = changed || previous != variables[ident.Name]
			}
			return true
		})
		if !changed {
			break
		}
	}
	return variables
}

func versionedRouterNames(fn *ast.FuncDecl, params map[int]uint8, packageDir, packageID string) map[string]bool {
	contexts := versionedRouterContexts(fn, params, packageDir, packageID)
	versioned := map[string]bool{}
	for name, context := range contexts {
		versioned[name] = context == routerContextVersioned
	}
	return versioned
}
