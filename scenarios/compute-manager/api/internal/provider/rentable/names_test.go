package rentable

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// A new provider is one folder and one catalogue row. That stays true only while
// nothing else decides by a provider's name.
func TestConcreteProvidersStayAtCompositionBoundary(t *testing.T) { // [REQ:COMPUTEM-P0-001]
	root := filepath.Join("..", "..", "..")
	home := []string{"internal/provider/", "internal/pretend/", "internal/accounts/catalogue.go", "rehearsal/"}
	seen := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() || !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		for _, allowed := range home {
			if strings.HasPrefix(rel, allowed) {
				return nil
			}
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		seen++
		ast.Inspect(file, func(n ast.Node) bool {
			text, ok := n.(*ast.BasicLit)
			if !ok || text.Kind != token.STRING {
				return true
			}
			for _, row := range All() {
				if strings.Contains(strings.ToLower(text.Value), row.ID) {
					t.Errorf("%s names %s in %s", rel, row.Name, text.Value)
				}
			}
			return true
		})
		return nil
	})
	if err != nil || seen < 50 {
		t.Fatalf("looked at %d files, %v", seen, err)
	}
}
