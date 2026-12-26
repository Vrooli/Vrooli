package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
)

// goSourceReferences reports actual selector expressions and direct function
// calls, including stored method values. Comments and string literals are not
// source references.
func goSourceReferences(source []byte, names ...string) ([]string, error) {
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[name] = true
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", source, 0)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(wanted))
	var references []string
	ast.Inspect(file, func(node ast.Node) bool {
		var reference string
		switch current := node.(type) {
		case *ast.SelectorExpr:
			if wanted[current.Sel.Name] {
				start := fset.Position(current.X.Pos()).Offset
				end := fset.Position(current.X.End()).Offset
				reference = string(source[start:end]) + "." + current.Sel.Name
			}
		case *ast.CallExpr:
			if function, ok := current.Fun.(*ast.Ident); ok && wanted[function.Name] {
				reference = function.Name
			}
		}
		if reference != "" && !seen[reference] {
			seen[reference] = true
			references = append(references, reference)
		}
		return true
	})
	return references, nil
}
