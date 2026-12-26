package vroolicli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/topcli"
	"github.com/vrooli/vrooli/internal/shell"
)

func uxReportFixture(t *testing.T, exitCode int) (string, string) {
	t.Helper()
	root := t.TempDir()
	owner := filepath.Join(root, filepath.FromSlash(uxReportOwner))
	if err := os.MkdirAll(filepath.Dir(owner), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(owner, []byte("// exact owner entry placeholder\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(root, "node-fixture")
	script := fmt.Sprintf("#!/bin/sh\nprintf 'owner stdout\\n'\nprintf 'owner stderr\\n' >&2\nprintf 'owner argv:'\nprintf ' <%s>' \"$@\"\nprintf '\\nowner stdin:'\ncat\nexit %d\n", "%s", exitCode)
	if err := os.WriteFile(node, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, node
}

func uxCommandContext(app *App, root string, input string, stdout, stderr *bytes.Buffer) *AppContext {
	ctx := app.NewCommandContext(root, rootcli.GlobalOptions{}, stdout, stderr)
	ctx.Context = context.Background()
	ctx.Stdin = strings.NewReader(input)
	return ctx
}

func TestUXReportForwardsExactOwnerOutputArgumentsAndInput(t *testing.T) {
	root, node := uxReportFixture(t, 0)
	lookups := 0
	app := New(Config{
		LookPathFn: func(name string) (string, error) {
			lookups++
			if name != "node" {
				t.Fatalf("LookPath(%q), want node", name)
			}
			return node, nil
		},
		RunScenarioSubprocess: func(spec shell.Spec) error {
			return shell.CommandWithDefaults(spec).Run()
		},
	})
	var stdout, stderr bytes.Buffer
	ctx := uxCommandContext(app, root, "fixture input\n", &stdout, &stderr)
	args := []string{"report", "--scenario", "web-console", "--window-days", "2", "--build", "served-abc", "--help"}
	if err := app.runUXCommand(ctx, args); err != nil {
		t.Fatalf("runUXCommand() error = %v", err)
	}
	owner := filepath.Join(root, filepath.FromSlash(uxReportOwner))
	wantStdout := "owner stdout\nowner argv: <" + owner + "> <report> <--scenario> <web-console> <--window-days> <2> <--build> <served-abc> <--help>\nowner stdin:fixture input\n"
	if stdout.String() != wantStdout {
		t.Fatalf("stdout = %q, want %q", stdout.String(), wantStdout)
	}
	if stderr.String() != "owner stderr\n" {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if lookups != 1 {
		t.Fatalf("node lookup count = %d, want 1", lookups)
	}
}

func TestUXReportForwardsOwnerExitCode(t *testing.T) {
	root, node := uxReportFixture(t, 23)
	app := New(Config{
		LookPathFn: func(name string) (string, error) { return node, nil },
		RunScenarioSubprocess: func(spec shell.Spec) error {
			return shell.CommandWithDefaults(spec).Run()
		},
	})
	var stdout, stderr bytes.Buffer
	ctx := uxCommandContext(app, root, "", &stdout, &stderr)
	err := app.runUXCommand(ctx, []string{"report", "--scenario", "broken-fixture"})
	if got := rootcli.ExitCode(err); got != 23 {
		t.Fatalf("exit code = %d, want 23 (error %v)", got, err)
	}
	if stdout.String() != "owner stdout\nowner argv: <"+filepath.Join(root, filepath.FromSlash(uxReportOwner))+"> <report> <--scenario> <broken-fixture>\nowner stdin:" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if stderr.String() != "owner stderr\n" {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestUXReportPreservesRootJSONAndQuietFlagsForOwner(t *testing.T) {
	root, node := uxReportFixture(t, 0)
	app := newRuntimeTestApp(t, root)
	app.LookPathFn = func(name string) (string, error) { return node, nil }
	app.RunScenarioSubprocess = func(spec shell.Spec) error {
		return shell.CommandWithDefaults(spec).Run()
	}
	var stdout, stderr bytes.Buffer
	args := []string{"ux", "report", "--scenario", "fixture", "--json", "--quiet"}
	if exit := app.Runner().Run(args, &stdout, &stderr); exit != 0 {
		t.Fatalf("Runner.Run() exit = %d, stderr = %q", exit, stderr.String())
	}
	owner := filepath.Join(root, filepath.FromSlash(uxReportOwner))
	want := "owner stdout\nowner argv: <" + owner + "> <report> <--json> <--quiet> <--scenario> <fixture>\nowner stdin:"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
	if stderr.String() != "owner stderr\n" {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestUXDoctorForwardsToExperienceOwner(t *testing.T) {
	root, node := uxReportFixture(t, 0)
	app := newRuntimeTestApp(t, root)
	app.LookPathFn = func(name string) (string, error) { return node, nil }
	app.RunScenarioSubprocess = func(spec shell.Spec) error {
		return shell.CommandWithDefaults(spec).Run()
	}
	var stdout, stderr bytes.Buffer
	if exit := app.Runner().Run([]string{"ux", "doctor", "--scenario", "fixture"}, &stdout, &stderr); exit != 0 {
		t.Fatalf("Runner.Run() exit = %d, stderr = %q", exit, stderr.String())
	}
	owner := filepath.Join(root, filepath.FromSlash(uxReportOwner))
	want := "owner stdout\nowner argv: <" + owner + "> <doctor> <--scenario> <fixture>\nowner stdin:"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestUXTraceForwardsToExperienceOwner(t *testing.T) {
	root, node := uxReportFixture(t, 0)
	app := newRuntimeTestApp(t, root)
	app.LookPathFn = func(name string) (string, error) { return node, nil }
	app.RunScenarioSubprocess = func(spec shell.Spec) error {
		return shell.CommandWithDefaults(spec).Run()
	}
	var stdout, stderr bytes.Buffer
	args := []string{"ux", "trace", "--scenario", "fixture", "--selection", "selection-id", "--operation", "queue-admission"}
	if exit := app.Runner().Run(args, &stdout, &stderr); exit != 0 {
		t.Fatalf("Runner.Run() exit = %d, stderr = %q", exit, stderr.String())
	}
	owner := filepath.Join(root, filepath.FromSlash(uxReportOwner))
	want := "owner stdout\nowner argv: <" + owner + "> <trace> <--scenario> <fixture> <--selection> <selection-id> <--operation> <queue-admission>\nowner stdin:"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestUXHelpKeepsCaptureRouteAndUnsupportedSubcommandsFail(t *testing.T) {
	app := New(Config{})
	var stdout, stderr bytes.Buffer
	ctx := uxCommandContext(app, t.TempDir(), "", &stdout, &stderr)
	if err := app.runUXCommand(ctx, nil); err != nil {
		t.Fatalf("no-argument UX help error = %v", err)
	}
	if got, want := stdout.String(), topcli.UXHelpText()+"\n"; got != want {
		t.Fatalf("no-argument help = %q, want %q", got, want)
	}
	for _, subcommand := range []string{"unknown"} {
		stdout.Reset()
		err := app.runUXCommand(ctx, []string{subcommand})
		if err == nil || !strings.Contains(err.Error(), "unsupported subcommand") || !strings.Contains(err.Error(), subcommand) || !strings.Contains(err.Error(), "ux --help") {
			t.Fatalf("subcommand %q error = %v", subcommand, err)
		}
	}
}

func TestUXCorrectionsHelpIsOffline(t *testing.T) {
	app := newRuntimeTestApp(t, t.TempDir())
	app.LookPathFn = func(name string) (string, error) {
		t.Fatalf("offline help looked up %q", name)
		return "", nil
	}
	var stdout, stderr bytes.Buffer
	if exit := app.Runner().Run([]string{"ux", "corrections", "--help"}, &stdout, &stderr); exit != 0 {
		t.Fatalf("exit=%d stderr=%q", exit, stderr.String())
	}
	for _, fragment := range []string{"corrections list --owner", "corrections read --owner", "corrections ack", "--event-sha256"} {
		if !strings.Contains(stdout.String(), fragment) {
			t.Fatalf("help omitted %q: %s", fragment, stdout.String())
		}
	}
}

func TestUXCheckHelpIsOfflineAndExplainsEvidence(t *testing.T) {
	app := newRuntimeTestApp(t, t.TempDir())
	app.LookPathFn = func(name string) (string, error) {
		t.Fatalf("offline check help looked up %q", name)
		return "", nil
	}
	var stdout, stderr bytes.Buffer
	if exit := app.Runner().Run([]string{"ux", "check", "--help"}, &stdout, &stderr); exit != 0 {
		t.Fatalf("exit=%d stderr=%q", exit, stderr.String())
	}
	for _, fragment := range []string{"check packet", "check workspace", "check contract", "active capture admission", "visibility in the served Studio"} {
		if !strings.Contains(stdout.String(), fragment) {
			t.Fatalf("help omitted %q: %s", fragment, stdout.String())
		}
	}
}

func TestUXRoutesToExactOwnerOperation(t *testing.T) {
	for _, test := range []struct{ verb, owner, prefix string }{
		{"capture", "react-component-library", "<page> <capture>"},
		{"render", "react-component-library", "<page> <render>"},
		{"critique", "ui-health", "<visual> <analyze-artifacts>"},
		{"compare", "ui-health", "<visual> <compare-artifacts>"},
		{"propose", "react-component-library", "<sketch> <propose>"},
		{"corrections", "ui-health", "<corrections> <list>"},
		{"corrections read", "ui-health", "<corrections> <read>"},
		{"corrections ack", "ui-health", "<corrections> <ack>"},
		{"check", "notification-hub", "<pages> <check>"},
		{"check packet", "notification-hub", "<pages> <check>"},
		{"check workspace", "react-component-library", "<workspaces> <get>"},
		{"check asset", "react-component-library", "<asset> <check>"},
		{"check adoption", "react-component-library", "<adoptions> <preflight>"},
		{"check adoption-evidence", "react-component-library", "<adoptions> <obligations>"},
		{"check contract", "experience-manager", "<spec> <list> <--check>"},
		{"check contract-evidence", "experience-manager", "<spec> <evidence>"},
		{"check live-contract", "experience-manager", "<spec> <validate>"},
	} {
		t.Run(test.verb, func(t *testing.T) {
			root, stub := uxReportFixture(t, 23)
			app := newRuntimeTestApp(t, root)
			app.LookPathFn = func(name string) (string, error) {
				if name != test.owner {
					t.Fatalf("lookup = %s, want %s", name, test.owner)
				}
				return stub, nil
			}
			app.RunScenarioSubprocess = func(spec shell.Spec) error { return shell.CommandWithDefaults(spec).Run() }
			var stdout, stderr bytes.Buffer
			args := append([]string{"ux"}, strings.Fields(test.verb)...)
			exit := app.Runner().Run(append(args, "local argument", "--json"), &stdout, &stderr)
			if exit != 23 || !strings.Contains(stdout.String(), test.prefix+" <local argument> <--json>") ||
				stderr.String() != "owner stderr\n" {
				t.Fatalf("exit=%d stdout=%q stderr=%q", exit, stdout.String(), stderr.String())
			}
		})
	}
}

func TestUXRegionsOfflineDiscoveryAndRelativeInputs(t *testing.T) {
	root := t.TempDir()
	app := newRuntimeTestApp(t, root)
	app.LookPathFn = func(name string) (string, error) {
		t.Fatalf("offline region help looked up %q", name)
		return "", nil
	}
	var stdout, stderr bytes.Buffer
	for _, args := range [][]string{{"ux", "--help"}, {"ux", "check", "--help"}, {"ux", "check", "regions", "--help"}} {
		stdout.Reset()
		if exit := app.Runner().Run(args, &stdout, &stderr); exit != 0 || !strings.Contains(stdout.String(), "ux check regions") {
			t.Fatalf("args=%v exit=%d stdout=%q stderr=%q", args, exit, stdout.String(), stderr.String())
		}
	}
	for _, term := range []string{"MessagesPane", "readOnly=true", "children=brief", "--fixture=scenarios/web-console/ui/tests/e2e/archive-reader.sample.js"} {
		if !strings.Contains(stdout.String(), term) {
			t.Fatalf("offline extraction example missing %q", term)
		}
	}
	app.LookPathFn = func(name string) (string, error) {
		if name != "node" {
			t.Fatalf("unexpected owner %s", name)
		}
		return "node", nil
	}
	var invocation shell.Spec
	app.RunScenarioSubprocess = func(spec shell.Spec) error { invocation = spec; return nil }
	args := []string{"ux", "check", "regions", "views/Session reader.tsx", "--all", "--json"}
	if exit := app.Runner().Run(args, &stdout, &stderr); exit != 0 {
		t.Fatalf("exit=%d stderr=%q", exit, stderr.String())
	}
	want := filepath.Join(root, "packages", "ux-feature-audit-tools", "component-region.mjs")
	if invocation.Dir != "" || len(invocation.Args) != 4 || invocation.Args[0] != want ||
		invocation.Args[1] != args[3] || invocation.Args[2] != "--all" || invocation.Args[3] != "--json" {
		t.Fatalf("dir=%q args=%q want script %q and intact caller arguments", invocation.Dir, invocation.Args, want)
	}
}
