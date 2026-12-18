package validate

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
)

const databaseImportPath = "github.com/vrooli/api-core/database"

// hasSchemaBootstrap recognizes the api-core one-call bootstrap and the
// ordered split bootstrap used when an owner must reconcile an existing
// schema before applying DDL that references the reconciled columns. The
// split form must use the same pool and schema providers in one function.
func hasSchemaBootstrap(sources []sourceFile) bool {
	for _, source := range sources {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, source.dir+"/schema.go", source.content, 0)
		if err != nil {
			continue
		}
		aliases := make(map[string]string, len(file.Imports))
		for _, imported := range file.Imports {
			path, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				continue
			}
			name := imported.Name
			if name == nil {
				name = ast.NewIdent(path[strings.LastIndex(path, "/")+1:])
			}
			aliases[name.Name] = path
		}
		if fileCallsDatabaseFunction(file, aliases, "EnsureSchemas") {
			return true
		}
		if schemaSplitBootstrapMatches(file, fset, aliases) {
			return true
		}
	}
	return false
}

func fileCallsDatabaseFunction(file *ast.File, aliases map[string]string, name string) bool {
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != name {
			return true
		}
		pkg, ok := selector.X.(*ast.Ident)
		if ok && aliases[pkg.Name] == databaseImportPath {
			found = true
		}
		return true
	})
	return found
}

func schemaSplitBootstrapMatches(file *ast.File, fset *token.FileSet, aliases map[string]string) bool {
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil {
			continue
		}
		applied := ""
		inputs := map[string]bool{}
		for _, statement := range function.Body.List {
			if _, returned := statement.(*ast.ReturnStmt); returned {
				break
			}
			if schemaBootstrapRebinds(statement, inputs) {
				applied = ""
			}
			call := schemaStatementCall(statement)
			if call == nil {
				continue
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			pkg, ok := selector.X.(*ast.Ident)
			if !ok || aliases[pkg.Name] != databaseImportPath || len(call.Args) < 3 {
				continue
			}
			key := normalizedCall(fset, call)
			switch selector.Sel.Name {
			case "ApplySchemas":
				applied = key
				inputs = map[string]bool{}
				for _, argument := range call.Args {
					ast.Inspect(argument, func(node ast.Node) bool {
						if identifier, ok := node.(*ast.Ident); ok {
							inputs[identifier.Name] = true
						}
						return true
					})
				}
			case "ReconcileDeclaredColumns", "VerifyDeclaredColumns":
				if applied != "" && applied == key {
					return true
				}
			}
		}
	}
	return false
}

func schemaBootstrapRebinds(statement ast.Stmt, inputs map[string]bool) bool {
	if conditional, ok := statement.(*ast.IfStmt); ok {
		statement = conditional.Init
	}
	assignment, ok := statement.(*ast.AssignStmt)
	if !ok {
		return false
	}
	for _, left := range assignment.Lhs {
		if identifier, ok := left.(*ast.Ident); ok && inputs[identifier.Name] {
			return true
		}
	}
	return false
}

func schemaStatementCall(statement ast.Stmt) *ast.CallExpr {
	switch typed := statement.(type) {
	case *ast.IfStmt:
		if typed.Init != nil {
			return schemaStatementCall(typed.Init)
		}
	case *ast.AssignStmt:
		if len(typed.Rhs) == 1 {
			call, _ := typed.Rhs[0].(*ast.CallExpr)
			return call
		}
	case *ast.ExprStmt:
		call, _ := typed.X.(*ast.CallExpr)
		return call
	}
	return nil
}

func normalizedCall(fset *token.FileSet, call *ast.CallExpr) string {
	var rendered bytes.Buffer
	copy := *call
	copy.Fun = ast.NewIdent("schema")
	if err := format.Node(&rendered, fset, &copy); err != nil {
		return ""
	}
	return rendered.String()
}
