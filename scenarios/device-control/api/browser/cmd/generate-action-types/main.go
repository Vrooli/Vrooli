package main

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const (
	sourceRel = "api/automation/actions/types.go"
	docRel    = "docs/architecture/recording.md"
	endMarker = "<!-- END GENERATED ACTION TYPES -->"
)

type actionGroup struct {
	category string
	types    []string
}

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "--write" && os.Args[1] != "--check") {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/generate-action-types --write|--check")
		os.Exit(2)
	}
	root, err := scenarioRoot()
	if err != nil {
		fail(err)
	}
	source, err := os.ReadFile(filepath.Join(root, sourceRel))
	if err != nil {
		fail(err)
	}
	docPath := filepath.Join(root, docRel)
	doc, err := os.ReadFile(docPath)
	if err != nil {
		fail(err)
	}
	block, err := renderBlock(string(source))
	if err != nil {
		fail(err)
	}
	updated, err := replaceTable(string(doc), block)
	if err != nil {
		fail(err)
	}
	if os.Args[1] == "--write" {
		if err := os.WriteFile(docPath, []byte(updated), 0o644); err != nil {
			fail(err)
		}
		fmt.Println("updated " + docRel)
		return
	}
	if string(doc) != updated {
		fmt.Fprintln(os.Stderr, "action type table is stale; run with --write after reviewing the owner registry")
		os.Exit(1)
	}
	fmt.Println("action type table matches the API owner registry")
}

func scenarioRoot() (string, error) {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve generator source path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "../../..")), nil
}

func parseActionGroups(source string) ([]actionGroup, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, sourceRel, source, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse action owner: %w", err)
	}
	var groups []actionGroup
	groupIndex := map[string]int{}
	category := ""
	for _, declaration := range file.Decls {
		gen, ok := declaration.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		category = ""
		for _, rawSpec := range gen.Specs {
			spec, ok := rawSpec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if spec.Doc != nil {
				for _, comment := range spec.Doc.List {
					label := strings.TrimSpace(strings.TrimPrefix(comment.Text, "//"))
					if label != "" {
						category = label
					}
				}
			}
			if spec.Type == nil || !typesTypeIdent(spec.Type, "ActionType") {
				continue
			}
			if len(spec.Names) != 1 || len(spec.Values) != 1 {
				return nil, fmt.Errorf("action type owner entry at line %d must have one name and value", fset.Position(spec.Pos()).Line)
			}
			literal, ok := spec.Values[0].(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return nil, fmt.Errorf("action type %s must have a string value", spec.Names[0].Name)
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				return nil, fmt.Errorf("decode action type %s: %w", spec.Names[0].Name, err)
			}
			if category == "" || value == "" {
				return nil, fmt.Errorf("action type %s is missing its category or value", spec.Names[0].Name)
			}
			index, ok := groupIndex[category]
			if !ok {
				index = len(groups)
				groupIndex[category] = index
				groups = append(groups, actionGroup{category: category})
			}
			groups[index].types = append(groups[index].types, value)
		}
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("no ActionType constants found")
	}
	seen := map[string]struct{}{}
	for _, group := range groups {
		for _, value := range group.types {
			if _, exists := seen[value]; exists {
				return nil, fmt.Errorf("duplicate action type %q", value)
			}
			seen[value] = struct{}{}
		}
	}
	return groups, nil
}

// typesTypeIdent avoids depending on a type checker; the owner file's explicit
// ActionType annotations are the contract that distinguishes registry values.
func typesTypeIdent(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == name
}

func renderBlock(source string) (string, error) {
	groups, err := parseActionGroups(source)
	if err != nil {
		return "", err
	}
	var rows []string
	rows = append(rows, "| Category | Supported action types |", "| --- | --- |")
	for _, group := range groups {
		values := append([]string(nil), group.types...)
		sort.Strings(values)
		quoted := make([]string, 0, len(values))
		for _, value := range values {
			quoted = append(quoted, "`"+strings.ReplaceAll(value, "`", "\\`")+"`")
		}
		rows = append(rows, fmt.Sprintf("| %s | %s |", group.category, strings.Join(quoted, ", ")))
	}
	body := strings.Join(rows, "\n")
	sourceHash := sha256.Sum256(append(append([]byte("types.go\x00"), []byte(source)...), 0))
	blockHash := sha256.Sum256([]byte(body))
	marker := fmt.Sprintf("<!-- BEGIN GENERATED ACTION TYPES source=%s source_sha256=%x block_sha256=%x -->", sourceRel, sourceHash, blockHash)
	return marker + "\n" + body + "\n" + endMarker, nil
}

func replaceTable(document, block string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(document, "\r\n", "\n"), "\n")
	start := -1
	for index, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "<!-- BEGIN GENERATED ACTION TYPES") {
			start = index
			break
		}
	}
	if start >= 0 {
		end := -1
		for index := start + 1; index < len(lines); index++ {
			if strings.TrimSpace(lines[index]) == endMarker {
				end = index
				break
			}
		}
		if end < 0 {
			return "", fmt.Errorf("generated action type block has no end marker")
		}
		return withOneFinalNewline(append(append(append([]string{}, lines[:start]...), block), lines[end+1:]...)), nil
	}
	heading := -1
	for index, line := range lines {
		if strings.TrimSpace(line) == "## Supported Action Types" {
			heading = index
			break
		}
	}
	if heading < 0 {
		return "", fmt.Errorf("missing Supported Action Types section")
	}
	tableStart := -1
	for index := heading + 1; index < len(lines); index++ {
		if strings.HasPrefix(lines[index], "|") {
			tableStart = index
			break
		}
		if strings.HasPrefix(lines[index], "## ") {
			break
		}
	}
	if tableStart < 0 {
		return "", fmt.Errorf("missing current action type table")
	}
	tableEnd := tableStart
	for tableEnd+1 < len(lines) && strings.HasPrefix(lines[tableEnd+1], "|") {
		tableEnd++
	}
	return withOneFinalNewline(append(append(append([]string{}, lines[:tableStart]...), block), lines[tableEnd+1:]...)), nil
}

func withOneFinalNewline(lines []string) string {
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
