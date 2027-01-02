package contractscan

import (
	"go/ast"
	"go/token"
)

// resolverStaticOverrideEnv reports an environment override only for a
// resolver local to the exact function that owns this edge, constructed by
// the shared resolver helper and used for one literal target. Unknown or
// ambiguous flows remain ordinary resolver edges for the open config class.
func resolverStaticOverrideEnv(file *ast.File, edgeCall *ast.CallExpr, target string) string {
	if target == "" || target == "unknown" {
		return ""
	}
	method, ok := edgeCall.Fun.(*ast.SelectorExpr)
	if !ok || method.Sel.Name != "ResolveScenarioURLDefault" {
		return ""
	}
	receiver, ok := method.X.(*ast.Ident)
	if !ok {
		return ""
	}
	fn := enclosingFunc(file, edgeCall.Pos())
	if fn == nil || fieldListBinds(fn.Type.Params, receiver.Name) || fieldListBinds(fn.Type.Results, receiver.Name) || fieldListBinds(fn.Recv, receiver.Name) {
		return ""
	}

	var initializer ast.Expr
	bindings := 0
	validBinding := true
	verifiedReferences := map[token.Pos]bool{}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch binding := node.(type) {
		case *ast.AssignStmt:
			for _, lhs := range binding.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok || ident.Name != receiver.Name {
					continue
				}
				bindings++
				if binding.Tok != token.DEFINE || len(binding.Lhs) != 1 || len(binding.Rhs) != 1 {
					validBinding = false
				} else {
					initializer = binding.Rhs[0]
					verifiedReferences[ident.Pos()] = true
				}
			}
		case *ast.ValueSpec:
			for _, ident := range binding.Names {
				if ident.Name == receiver.Name {
					bindings++
					validBinding = false
				}
			}
		case *ast.RangeStmt:
			for _, expr := range []ast.Expr{binding.Key, binding.Value} {
				if ident, ok := expr.(*ast.Ident); ok && ident.Name == receiver.Name {
					bindings++
					validBinding = false
				}
			}
		case *ast.FuncLit:
			if fieldListBinds(binding.Type.Params, receiver.Name) || fieldListBinds(binding.Type.Results, receiver.Name) {
				bindings++
				validBinding = false
			}
		case *ast.CallExpr:
			method, ok := binding.Fun.(*ast.SelectorExpr)
			if !ok || !resolverMethods[method.Sel.Name] {
				return true
			}
			ident, ok := method.X.(*ast.Ident)
			if ok && ident.Name == receiver.Name {
				verifiedReferences[ident.Pos()] = true
			}
		}
		return true
	})
	if bindings != 1 || !validBinding {
		return ""
	}
	validReferences := true
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if ok && ident.Name == receiver.Name && !verifiedReferences[ident.Pos()] {
			validReferences = false
		}
		return true
	})
	if !validReferences {
		return ""
	}
	factory, ok := initializer.(*ast.CallExpr)
	if !ok || !isOptionalStaticOverrideConstructor(file, fn, factory.Fun) || len(factory.Args) != 1 {
		return ""
	}
	envName := getenvEnvironmentName(file, fn, factory.Args[0])
	if envName == "" {
		return ""
	}

	// A static override resolver is target-specific because its static URL wins
	// without consulting the logical target name. Do not claim the env mapping
	// if this resolver is used for more than one target or for a dynamic target.
	usedForTarget := false
	validTargets := true
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !resolverMethods[selector.Sel.Name] {
			return true
		}
		ident, ok := selector.X.(*ast.Ident)
		if !ok || ident.Name != receiver.Name {
			return true
		}
		if len(call.Args) < 2 {
			validTargets = false
			return true
		}
		callTarget, ok := stringLiteral(call.Args[1])
		if !ok || callTarget != target {
			validTargets = false
			return true
		}
		usedForTarget = true
		return true
	})
	if !validTargets || !usedForTarget {
		return ""
	}
	return envName
}

func getenvEnvironmentName(file *ast.File, fn *ast.FuncDecl, expr ast.Expr) string {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return ""
	}
	alias, imported := importedSelector(file, call.Fun, "os", "Getenv")
	if !imported || hasLocalBinding(fn, alias) {
		return ""
	}
	name, _ := stringLiteral(call.Args[0])
	return name
}
