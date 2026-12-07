package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestSafetyAdmissionGate rejects API and CLI Go test sources that can reach live Git.
// The scenario's make test target runs this check before Test Genie.
func TestSafetyAdmissionGate(t *testing.T) {
	var violations []string
	for _, root := range []string{".", "../cli"} {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if parseErr != nil {
				return parseErr
			}
			execPackages := map[string]bool{}
			for _, imported := range file.Imports {
				importPath, unquoteErr := strconv.Unquote(imported.Path.Value)
				if unquoteErr != nil || importPath != "os/exec" {
					continue
				}
				alias := filepath.Base(importPath)
				if imported.Name != nil {
					alias = imported.Name.Name
				}
				execPackages[alias] = true
			}
			ast.Inspect(file, func(node ast.Node) bool {
				switch n := node.(type) {
				case *ast.CallExpr:
					if ident, ok := n.Fun.(*ast.Ident); ok {
						switch ident.Name {
						case "fixtureGit", "SetupTestRepo", "RunGitCommand", "safetyCommands", "gitRead", "execGitReadInput":
							violations = append(violations, path+": calls "+ident.Name)
						}
					}
					selector, ok := n.Fun.(*ast.SelectorExpr)
					if !ok {
						break
					}
					pkg, ok := selector.X.(*ast.Ident)
					if !ok || !execPackages[pkg.Name] || (selector.Sel.Name != "Command" && selector.Sel.Name != "CommandContext") {
						break
					}
					commandIndex := 0
					if selector.Sel.Name == "CommandContext" {
						commandIndex = 1
					}
					if len(n.Args) <= commandIndex {
						break
					}
					literal, ok := n.Args[commandIndex].(*ast.BasicLit)
					if !ok || literal.Kind != token.STRING {
						break
					}
					command, unquoteErr := strconv.Unquote(literal.Value)
					if unquoteErr == nil && (strings.EqualFold(filepath.Base(command), "git") || strings.EqualFold(filepath.Base(command), "git.exe")) {
						violations = append(violations, path+": launches git with exec."+selector.Sel.Name)
					}
				case *ast.Ident:
					switch n.Name {
					case "ExecGitRunner", "ExecReader", "gctGitRunner":
						violations = append(violations, path+": references production Git adapter "+n.Name)
					}
				case *ast.CompositeLit:
					name, ok := n.Type.(*ast.Ident)
					if !ok {
						break
					}
					if name.Name == "safetyCommands" {
						violations = append(violations, path+": constructs live-Git safetyCommands adapter")
						break
					}
					if name.Name != "GitSnapshotter" && name.Name != "GitContinuations" {
						break
					}
					hasReader := false
					for _, elt := range n.Elts {
						keyed, ok := elt.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						key, ok := keyed.Key.(*ast.Ident)
						if ok && key.Name == "Reader" {
							hasReader = true
						}
					}
					if !hasReader {
						violations = append(violations, path+": constructs "+name.Name+" without an injected reader")
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("scan Go test tree %s: %v", root, err)
		}
	}
	sort.Strings(violations)
	if len(violations) > 0 {
		t.Fatalf("unsafe Git test effects are not admitted:\n%s", strings.Join(violations, "\n"))
	}
}
