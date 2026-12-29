package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var uiProcessRisk = regexp.MustCompile(`(?i)(\bchild_process\b|\b(execSync|execFileSync|execFile|spawnSync|spawn)\s*\(|from\s+["'](node:)?(child_process|execa|cross-spawn|simple-git|isomorphic-git)["']|require\s*\(\s*["'](node:)?(child_process|execa|cross-spawn|simple-git|isomorphic-git)["']\s*\))`)

// TestSafetyAdmissionGate rejects test sources with undeclared subprocess or Git
// access across the API, CLI, and UI unit-test surfaces. Every permitted Go
// subprocess is tied to its audited test helper below.
func TestSafetyAdmissionGate(t *testing.T) {
	var violations []string
	for _, tree := range []struct {
		name string
		root string
	}{{name: "api", root: "."}, {name: "cli", root: "../cli"}} {
		root := tree.root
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
			processPackages := map[string]string{}
			for _, imported := range file.Imports {
				importPath, unquoteErr := strconv.Unquote(imported.Path.Value)
				if unquoteErr != nil {
					continue
				}
				if strings.Contains(importPath, "/go-git/") || strings.Contains(importPath, "simple-git") || strings.Contains(importPath, "isomorphic-git") {
					violations = append(violations, path+": imports Git implementation "+importPath)
				}
				if importPath == "os" || importPath == "syscall" {
					alias := filepath.Base(importPath)
					if imported.Name != nil {
						alias = imported.Name.Name
					}
					processPackages[alias] = importPath
				}
				if importPath != "os/exec" {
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
					if selector, ok := n.Fun.(*ast.SelectorExpr); ok {
						if pkg, ok := selector.X.(*ast.Ident); ok {
							importPath := processPackages[pkg.Name]
							if importPath == "os" && selector.Sel.Name == "StartProcess" || importPath == "syscall" && (selector.Sel.Name == "Exec" || selector.Sel.Name == "ForkExec" || selector.Sel.Name == "StartProcess") {
								violations = append(violations, path+": uses undeclared process launch API "+importPath+"."+selector.Sel.Name)
							}
						}
					}
					name := ""
					switch function := n.Fun.(type) {
					case *ast.Ident:
						name = function.Name
					case *ast.SelectorExpr:
						name = function.Sel.Name
					}
					if name != "" {
						switch name {
						case "fixtureGit", "SetupTestRepo", "RunGitCommand", "safetyCommands", "gitRead", "gitReadInput", "execGitReadInput",
							"gitObjectFormat", "captureWorktreeSnapshot", "readSelectedIndex", "worktreeSelectionApplicable",
							"worktreeSelectionStagedApplicable", "worktreeSelectionCommittedAtHead":
							violations = append(violations, path+": calls "+name)
						case "InstallHook", "UninstallHook", "ReadInstalledHook", "resolveHooksDir", "readCoreHooksPath",
							"CaptureWorktreeSnapshot", "WorktreeSelectionApplicable", "WorktreeSelectionUnstagedApplicable",
							"WorktreeSelectionStagedApplicable", "WorktreeSelectionCommittedAtHead":
							violations = append(violations, path+": calls Git-backed default "+name+"; inject a fake reader or runner")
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
				case *ast.Ident:
					switch n.Name {
					case "ExecReader", "execGitCommandReader":
						violations = append(violations, path+": references production Git adapter "+n.Name)
					case "readCoreHooksPath":
						violations = append(violations, path+": references the production hooks-path Git reader")
					}
				case *ast.CompositeLit:
					typeName := ""
					switch typ := n.Type.(type) {
					case *ast.Ident:
						typeName = typ.Name
					case *ast.SelectorExpr:
						typeName = typ.Sel.Name
					}
					if typeName == "" {
						break
					}
					if typeName == "safetyCommands" {
						violations = append(violations, path+": constructs live-Git safetyCommands adapter")
						break
					}
					if typeName != "GitSnapshotter" && typeName != "GitContinuations" {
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
							if value, isNil := keyed.Value.(*ast.Ident); isNil && value.Name == "nil" {
								violations = append(violations, path+": constructs "+typeName+" with a nil reader")
							} else {
								hasReader = true
							}
						}
					}
					if !hasReader {
						violations = append(violations, path+": constructs "+typeName+" without an injected reader")
					}
				}
				return true
			})
			sourcePath := filepath.ToSlash(filepath.Clean(filepath.Join(tree.name, path)))
			for _, declaration := range file.Decls {
				function, ok := declaration.(*ast.FuncDecl)
				if !ok || function.Body == nil {
					continue
				}
				adapterReference := false
				ast.Inspect(function.Body, func(node ast.Node) bool {
					if ident, ok := node.(*ast.Ident); ok && ident.Name == "ExecGitRunner" {
						adapterReference = true
					}
					call, ok := node.(*ast.CallExpr)
					if !ok {
						return true
					}
					selector, ok := call.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					pkg, ok := selector.X.(*ast.Ident)
					if !ok || !execPackages[pkg.Name] || (selector.Sel.Name != "Command" && selector.Sel.Name != "CommandContext") {
						return true
					}
					commandIndex := 0
					if selector.Sel.Name == "CommandContext" {
						commandIndex = 1
					}
					if len(call.Args) <= commandIndex || !approvedTestProcess(sourcePath, function.Name.Name, call.Args[commandIndex]) {
						violations = append(violations, sourcePath+":"+function.Name.Name+": undeclared subprocess launch via exec."+selector.Sel.Name)
					}
					return true
				})
				if adapterReference && !approvedFakeGitAdapterTest(sourcePath, function) {
					violations = append(violations, sourcePath+":"+function.Name.Name+": references production Git adapter ExecGitRunner outside an audited fake-Git test")
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scan Go test tree %s: %v", tree.name, err)
		}
	}
	if err := filepath.Walk("../ui", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !isUITestSource(path) {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if uiProcessRisk.Match(data) {
			violations = append(violations, filepath.ToSlash(path)+": UI test imports or calls a process/Git-capable API")
		}
		return nil
	}); err != nil {
		t.Fatalf("scan UI unit-test sources: %v", err)
	}
	sort.Strings(violations)
	if len(violations) > 0 {
		t.Fatalf("unsafe Git test effects are not admitted:\n%s", strings.Join(violations, "\n"))
	}
}

// approvedFakeGitAdapterTest admits only tests that bind ExecGitRunner to a
// test-owned executable under t.TempDir, plus a pure command-builder test that
// uses a non-existent fixture name and never executes it. These exercise the
// adapter protocol without invoking a real Git binary or touching a real repo.
func approvedFakeGitAdapterTest(sourcePath string, function *ast.FuncDecl) bool {
	allowed := map[string]map[string]string{
		"api/git_index_snapshot_test.go": {
			"TestCandidateSelectionRetainsCachedStatsAndResetsPrivateCopy": "script",
			"TestStagedPathsIncludeRenameSourceAndPreserveWhitespace":      "script",
		},
		"api/git_queue_stage_index_test.go": {
			"TestApplyCapturedWorktreeToIndexWithFakeGit": "script",
		},
		"api/git_queue_stage_worker_test.go": {
			"TestStageWorkerReopensAndApplies75FileGrantWithFakeGit": "script",
		},
		"api/git_runner_core_test.go": {
			"TestStageAndUnstageKeepPrivateIndexThroughDeletionFallback":     "recorder",
			"TestIndexMutationPreservesLiteralPathsAndBindsTheSelectedIndex": "fixture-git",
		},
	}
	wantPath, ok := allowed[sourcePath][function.Name.Name]
	if !ok {
		return false
	}
	found := 0
	validPath := false
	usesTempDir := false
	writesPath := false
	usesBuilderOnly := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.CallExpr:
			selector, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if receiver, ok := selector.X.(*ast.Ident); ok && receiver.Name == "t" && selector.Sel.Name == "TempDir" {
				usesTempDir = true
			}
			if receiver, ok := selector.X.(*ast.Ident); ok && receiver.Name == "os" && selector.Sel.Name == "WriteFile" && len(n.Args) > 0 {
				if path, ok := n.Args[0].(*ast.Ident); ok && path.Name == wantPath {
					writesPath = true
				}
			}
			if selector.Sel.Name == "indexMutationCommand" {
				usesBuilderOnly = true
			}
		case *ast.CompositeLit:
			name, ok := n.Type.(*ast.Ident)
			if !ok || name.Name != "ExecGitRunner" {
				return true
			}
			found++
			for _, element := range n.Elts {
				field, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := field.Key.(*ast.Ident)
				if !ok || key.Name != "GitPath" {
					continue
				}
				switch value := field.Value.(type) {
				case *ast.Ident:
					validPath = validPath || value.Name == wantPath
				case *ast.BasicLit:
					if value.Kind == token.STRING {
						literal, err := strconv.Unquote(value.Value)
						validPath = validPath || err == nil && literal == wantPath
					}
				}
			}
		}
		return true
	})
	if !validPath || found == 0 {
		return false
	}
	if wantPath == "fixture-git" {
		return usesBuilderOnly && !usesTempDir && !writesPath
	}
	return usesTempDir && writesPath
}

func isUITestSource(path string) bool {
	name := filepath.Base(path)
	return strings.Contains(name, ".test.") || strings.Contains(name, ".spec.")
}

func approvedTestProcess(sourcePath, function string, executable ast.Expr) bool {
	approved := map[string]map[string]string{
		"api/precommit_hook_test.go":                    {"TestGeneratedHookRunsFromActiveWorktree": "/bin/sh"},
		"api/git_index_lock_retry_test.go":              {"dummyCmd": "true"},
		"api/integrations_journey_test.go":              {"TestJ14_SecondAppAdoptsIt": "python3"},
		"api/push_recovery_http_test.go":                {"exerciseRecoveryBrowser": "device-control"},
		"api/repo_status_browser_consumer_test.go":      {"TestRepoStatusBrowserConsumerTraversesRetriesAndShowsError": "python3"},
		"api/repo_status_browser_consumer_test.go#vite": {"startStatusBrowserVite": "viteBin"},
	}
	key := sourcePath
	if function == "startStatusBrowserVite" {
		key += "#vite"
	}
	want, ok := approved[key][function]
	if !ok {
		return false
	}
	if ident, ok := executable.(*ast.Ident); ok {
		return ident.Name == want
	}
	literal, ok := executable.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return false
	}
	command, err := strconv.Unquote(literal.Value)
	return err == nil && command == want
}
