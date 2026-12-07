package capabilityhandlers

import (
	"bytes"
	"io"
	"testing"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
)

type testContext struct{ out bytes.Buffer }

func TestRootHandlerDelegatesHelp(t *testing.T) {
	ctx := &testContext{}
	handler := RootHandler(rootcli.HandlerDeps[*testContext]{
		Root:    func(*testContext) string { return "." },
		Globals: func(*testContext) rootcli.GlobalOptions { return rootcli.GlobalOptions{} },
		Stdin:   func(*testContext) io.Reader { return bytes.NewReader(nil) },
		Stdout:  func(ctx *testContext) io.Writer { return &ctx.out },
		Stderr:  func(ctx *testContext) io.Writer { return &ctx.out },
	})
	if err := handler(ctx, []string{"--help"}); err != nil {
		t.Fatalf("handler: %v", err)
	}
	if ctx.out.Len() == 0 {
		t.Fatal("capability handler should write help")
	}
}

func TestParseConformanceArgsModuleSelection(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantJSON   bool
		wantModule string
		wantErr    bool
	}{
		{name: "module flag", args: []string{"--module", "internal/setup", "--json"}, wantJSON: true, wantModule: "internal/setup"},
		{name: "module equals", args: []string{"--module=packages/platform-go"}, wantModule: "packages/platform-go"},
		{name: "empty module", args: []string{"--module="}, wantErr: true},
		{name: "missing module", args: []string{"--module"}, wantErr: true},
		{name: "next option is not a module", args: []string{"--module", "--json"}, wantErr: true},
		{name: "duplicate module", args: []string{"--module", "internal/setup", "--module=internal/setup"}, wantErr: true},
		{name: "declarations only with module", args: []string{"--declarations-only", "--module", "internal/setup"}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gotJSON, _, gotModule, err := parseConformanceArgs(test.args)
			if (err != nil) != test.wantErr {
				t.Fatalf("parseConformanceArgs error = %v, wantErr %t", err, test.wantErr)
			}
			if err == nil && (gotJSON != test.wantJSON || gotModule != test.wantModule) {
				t.Fatalf("parseConformanceArgs = json %t, module %q; want json %t, module %q", gotJSON, gotModule, test.wantJSON, test.wantModule)
			}
		})
	}
}
