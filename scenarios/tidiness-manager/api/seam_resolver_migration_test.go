package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"connectrpc.com/connect"
	repocontract "github.com/vrooli/repo-contract-go"
	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

type seamFactsSourceFunc func(context.Context, *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error)

func (f seamFactsSourceFunc) DescribeCodeFacts(ctx context.Context, request *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
	return f(ctx, request)
}

func TestCodeFactsTargetNarrowsOnlySharedLiteralScopeRoot(t *testing.T) {
	root, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		t.Fatal(err)
	}
	seams := []compiledSeam{
		{seam: Seam{Scope: SeamScope{Include: []string{"internal/**", "internal/cli/**"}}}},
		{seam: Seam{Scope: SeamScope{Include: []string{"internal/resources/**"}}}},
	}
	target, err := codeFactsTarget(root, seams)
	if err != nil {
		t.Fatal(err)
	}
	if target.GetKind() != facts.TargetKind_TARGET_KIND_PATH || target.GetPath() != filepath.Join(root, "internal") {
		t.Fatalf("common internal scope target = %+v, want internal path", target)
	}

	mixed := append(seams, compiledSeam{seam: Seam{Scope: SeamScope{Include: []string{"cmd/**"}}}})
	target, err = codeFactsTarget(root, mixed)
	if err != nil {
		t.Fatal(err)
	}
	if target.GetKind() != facts.TargetKind_TARGET_KIND_CONTROL_PLANE {
		t.Fatalf("mixed scope target = %+v, want broad control-plane target", target)
	}

	if got := commonSeamScopeRoot([]compiledSeam{{seam: Seam{Scope: SeamScope{Include: []string{"internal*/**"}}}}}); got != "" {
		t.Fatalf("wildcard root narrowed to %q, want no narrowing", got)
	}
}

func TestCodeFactsClientTimeoutLeavesProviderWriteHeadroom(t *testing.T) {
	called := false
	client := seamFactsSourceFunc(func(ctx context.Context, _ *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
		called = true
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("Code Facts client request has no deadline")
		}
		remaining := time.Until(deadline)
		if remaining < 100*time.Second || remaining > codeFactsRequestTimeout {
			t.Fatalf("client timeout remaining %s, want 100s..%s", remaining, codeFactsRequestTimeout)
		}
		return connect.NewResponse(&facts.CodeFactsReport{}), nil
	})
	if _, err := describeCodeFactsWithRetry(context.Background(), client, &facts.DescribeCodeFactsRequest{}); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("Code Facts provider was not called")
	}
}

func TestCodeFactsOwnedSeamSurfacesProviderFailureWithoutLocalFallback(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "broken.go"), []byte("package internal\nfunc broken( {"), 0o600); err != nil {
		t.Fatal(err)
	}
	seam := Seam{ID: "owned-file-write", Canonical: "shared", Bypass: SeamBypass{Kind: "call", Pattern: `^os\.Rename$`}, Scope: SeamScope{Include: []string{"internal/**"}}}
	seam.Resolver = codeFactsSeamResolver
	providerErr := errors.New("Code Facts unavailable")
	source := seamFactsSourceFunc(func(context.Context, *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
		return nil, providerErr
	})
	_, err := scanSeamsWithCodeFactsTarget(root, []Seam{seam}, source, &facts.CodeTarget{Kind: facts.TargetKind_TARGET_KIND_CONTROL_PLANE, RepoRoot: root})
	if !errors.Is(err, providerErr) {
		t.Fatalf("expected visible Code Facts error %v, got %v", providerErr, err)
	}
}

func TestCodeFactsOwnedFileWriteSeamMatchesLocalCallDetection(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "internal", "writer.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package internal\nimport \"os\"\nfunc move(from, to string) error {\n\treturn os.Rename(from, to)\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	seam := Seam{
		ID: "owned-file-write", Canonical: "config.WriteOwnedFileAtomic", Why: "Managed files must preserve ownership and use atomic replacement.", Remediation: "Call config.WriteOwnedFileAtomic instead of os.Rename.",
		Bypass:   SeamBypass{Kind: "call", Pattern: `^os\.Rename$`},
		Scope:    SeamScope{Include: []string{"internal/**"}, Exclude: []string{"internal/config/**", "internal/**/*_test.go"}},
		Severity: "high", Budget: 1,
	}
	target := &facts.CodeTarget{Kind: facts.TargetKind_TARGET_KIND_CONTROL_PLANE, RepoRoot: root}
	localHits, err := scanSeamsWithCodeFactsTarget(root, []Seam{seam}, nil, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(localHits) != 1 {
		t.Fatalf("local call resolver hits = %#v, want one os.Rename call", localHits)
	}
	seam.Resolver = codeFactsSeamResolver
	source := seamFactsSourceFunc(func(_ context.Context, request *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
		if request.Msg.GetTarget().GetRepoRoot() != root || request.Msg.GetTarget().GetKind() != facts.TargetKind_TARGET_KIND_CONTROL_PLANE {
			t.Fatalf("wrong Code Facts target: %+v", request.Msg.GetTarget())
		}
		if !reflect.DeepEqual(request.Msg.GetInclude(), []facts.FactFamily{facts.FactFamily_FACT_FAMILY_CALLS}) || !request.Msg.GetUseCache() || request.Msg.GetMaxDepth() != 0 || request.Msg.GetPageSize() != 1000 {
			t.Fatalf("wrong provider contract: %+v", request.Msg)
		}
		fact := &facts.GenericFact{
			Family:     facts.FactFamily_FACT_FAMILY_CALLS,
			Kind:       "call",
			Subject:    "os.Rename",
			Attributes: map[string]string{"callee": "os.Rename"},
			Evidence: []*facts.Evidence{{
				Range:    &facts.SourceRange{File: "internal/writer.go", StartLine: 4, EndLine: 4},
				Symbol:   "os.Rename",
				Analyzer: "go-graph",
			}},
		}
		return connect.NewResponse(&facts.CodeFactsReport{Facts: []*facts.GenericFact{fact}}), nil
	})
	providerHits, err := scanSeamsWithCodeFactsTarget(root, []Seam{seam}, source, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(providerHits) != 1 {
		t.Fatalf("Code Facts seam resolver hits = %#v, want one os.Rename call", providerHits)
	}
	local, provider := localHits[0], providerHits[0]
	if local.SeamID != provider.SeamID || local.Path != provider.Path || local.Symbol != provider.Symbol || local.Line != provider.Line {
		t.Fatalf("local/provider call evidence differs: local=%+v provider=%+v", local, provider)
	}
}

func TestCodeFactsOwnedBinderSeamMatchesLocalDeclarationDetection(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "internal", "binder.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package internal\nfunc bindService() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	seam := Seam{
		ID: "private-binder-dialects", Canonical: "one binder layer", Why: "Keep service registration in one binder layer.", Remediation: "Use the canonical binder.",
		Bypass: SeamBypass{Kind: "declaration", Pattern: `^bind(Command|Service|Runtime|Credential|Host|Resource|Scenario|Project)[A-Za-z]*$`, DeclKind: "func"},
		Scope:  SeamScope{Include: []string{"internal/**"}}, Severity: "high",
	}
	target := &facts.CodeTarget{Kind: facts.TargetKind_TARGET_KIND_CONTROL_PLANE, RepoRoot: root}
	localHits, err := scanSeamsWithCodeFactsTarget(root, []Seam{seam}, nil, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(localHits) != 1 {
		t.Fatalf("local declaration resolver hits = %#v, want one binder", localHits)
	}
	seam.Resolver = codeFactsSeamResolver
	source := seamFactsSourceFunc(func(_ context.Context, request *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
		if !reflect.DeepEqual(request.Msg.GetInclude(), []facts.FactFamily{facts.FactFamily_FACT_FAMILY_SYMBOLS}) || !request.Msg.GetUseCache() {
			t.Fatalf("wrong symbols provider contract: %+v", request.Msg)
		}
		fact := &facts.GenericFact{
			Family: facts.FactFamily_FACT_FAMILY_SYMBOLS, Kind: "go_function", Subject: "bindService",
			Attributes: map[string]string{"kind": "func"},
			Evidence:   []*facts.Evidence{{Range: &facts.SourceRange{File: "internal/binder.go", StartLine: 2}, Symbol: "bindService", Analyzer: "go-graph"}},
		}
		return connect.NewResponse(&facts.CodeFactsReport{Facts: []*facts.GenericFact{fact}}), nil
	})
	providerHits, err := scanSeamsWithCodeFactsTarget(root, []Seam{seam}, source, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(providerHits) != 1 || providerHits[0].Path != localHits[0].Path || providerHits[0].Symbol != localHits[0].Symbol || providerHits[0].Line != localHits[0].Line {
		t.Fatalf("local/provider declaration evidence differs: local=%+v provider=%+v", localHits, providerHits)
	}
}
