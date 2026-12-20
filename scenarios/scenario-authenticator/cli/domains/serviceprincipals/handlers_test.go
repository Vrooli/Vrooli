package serviceprincipals

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"scenario-authenticator/cli/internal/operatortoken"
	"scenario-authenticator/cli/internal/principalsync"
	"scenario-authenticator/cli/internal/testutil"
)

type store map[string]bool

func (s store) Issued(name, resource string) (bool, error) { return s[name+"/"+resource], nil }

type recordingIssuer struct{ issued []string }

func (r *recordingIssuer) Issue(_ context.Context, name string) (principalsync.Issued, error) {
	r.issued = append(r.issued, name)
	return principalsync.Issued{}, nil
}

type lifecycle struct{ restarts int }

func (l *lifecycle) Restart(context.Context) error { l.restarts++; return nil }

// repo lays out a repository root with the authenticator's manifest and one
// scenario that declares a principal.
func repo(t *testing.T) string {
	t.Helper()
	// These tests may themselves run inside an agent run; the ambient identity
	// must not decide whether apply is allowed.
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "")
	root := t.TempDir()
	write := func(path, content string) {
		full := filepath.Join(root, path)
		testutil.WriteFixture(t, full, content)
	}
	write("scenarios/scenario-authenticator/.vrooli/service.json", `{"environment":{
	  "VROOLI_AUTH_RESOURCE_AUDIENCES":"web-console=scenario-authenticator:web-console",
	  "VROOLI_AUTH_SERVICE_PRINCIPALS":"[{\"name\":\"agent-manager\",\"resource\":\"web-console\",\"scopes\":[\"web-console:read\"],\"issuers\":[\"op\"]}]"}}`)
	write("scenarios/research-desk/.vrooli/service-principals.json", `{"principals":[{"name":"research-desk","resource":"web-console","audience":"scenario-authenticator:web-console","scopes":["web-console:read","web-console:write"]}]}`)
	return root
}

// run parses args with the command's own schema, as the CLI does, and returns
// what the command printed.
func run(t *testing.T, h *handlers, args ...string) (string, error) {
	t.Helper()
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := cliapp.LoadFromManifest(manifest, GroupName, map[string]func(cliapp.RunContext) error{"sync": h.sync})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(group.Subcommands[0].Args, args, nil, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	err = group.Subcommands[0].RunCtx(ctx)
	return out.String(), err
}

func host() (*handlers, *recordingIssuer, *lifecycle) {
	issuer, life := &recordingIssuer{}, &lifecycle{}
	return &handlers{store: store{"agent-manager/web-console": true}, lifecycle: life, issuer: func(string) principalsync.Issuer { return issuer }}, issuer, life
}

func TestRetainedApplyRequiresAReviewFingerprint(t *testing.T) {
	root := repo(t)
	h, issuer, life := host()
	release := strings.Repeat("a", 64)
	out, err := run(t, h, "--root", root, "--retain-runtime", release)
	if err != nil || !strings.Contains(out, "--retain-runtime '"+release+"' --expected-plan-digest") {
		t.Fatalf("preview did not provide the reviewed command: %s (%v)", out, err)
	}
	_, err = run(t, h, "--root", root, "--apply", "--retain-runtime", release)
	if err == nil || !strings.Contains(err.Error(), "reviewed --expected-plan-digest") || life.restarts != 0 || len(issuer.issued) != 0 {
		t.Fatalf("unreviewed apply was accepted: %v", err)
	}
}

func TestTheDryRunNamesEverythingTheApplyWouldGrantAndIssueAndChangesNothing(t *testing.T) {
	root := repo(t)
	h, issuer, life := host()
	config := filepath.Join(root, "scenarios", "scenario-authenticator", ".vrooli", "service.json")
	before, _ := os.ReadFile(config)
	out, err := run(t, h, "--root", root)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	after, _ := os.ReadFile(config)
	if string(before) != string(after) || life.restarts != 0 || len(issuer.issued) != 0 {
		t.Fatal("a dry run changes nothing")
	}
	for _, want := range []string{
		"DRY RUN",
		"add principal research-desk: resource web-console, scopes [web-console:read web-console:write], issuers [op] (declared by research-desk)",
		"would rewrite the two settings",
		"credential research-desk: missing; would be issued (scenario-authenticator/service-principal/research-desk/web-console)",
		"scenario-authenticator service-principals sync --apply",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the dry run lacks %q:\n%s", want, out)
		}
	}
}

func TestScopedDryRunPreservesSelectionInApplyCommand(t *testing.T) {
	root := repo(t)
	h, _, _ := host()
	out, err := run(t, h, "--root", root, "--only", "research-desk")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "--only 'research-desk'") || !strings.Contains(out, "--root '"+root+"'") {
		t.Fatalf("apply command lost its scope: %s", out)
	}
	if strings.Contains(out, "configured but declared by no scenario") {
		t.Fatalf("filtered principals were misclassified: %s", out)
	}
}

func TestApplyWritesRestartsOnceAndIssues(t *testing.T) {
	root := repo(t)
	h, issuer, life := host()
	out, err := run(t, h, "--root", root, "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if life.restarts != 1 || strings.Join(issuer.issued, ",") != "research-desk" {
		t.Fatalf("restarts %d issued %v", life.restarts, issuer.issued)
	}
	if !strings.Contains(out, "credential research-desk: issued") {
		t.Fatalf("output:\n%s", out)
	}
	config, _ := os.ReadFile(filepath.Join(root, "scenarios", "scenario-authenticator", ".vrooli", "service.json"))
	if !strings.Contains(string(config), `research-desk`) {
		t.Fatal("the principal must be in the written configuration")
	}
}

func TestAnAgentRunAppliesByDefaultAndRefusesWhenDelegationIsOff(t *testing.T) {
	root := repo(t)
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "run-token")

	// Delegation off: an agent's --apply is refused, in plain words that name the
	// policy switch and the command.
	t.Setenv(operatortoken.AgentAdminEnv, "0")
	h, issuer, life := host()
	if out, err := run(t, h, "--root", root); err != nil {
		t.Fatalf("a dry run is read-only and is how an agent shows the operator the diff: %v\n%s", err, out)
	}
	if _, err := run(t, h, "--root", root, "--apply"); err == nil || !strings.Contains(err.Error(), operatortoken.AgentAdminEnv) || !strings.Contains(err.Error(), "service-principals sync") {
		t.Fatalf("apply inside an agent run with delegation off must be refused in plain words: %v", err)
	}
	if life.restarts != 0 || len(issuer.issued) != 0 {
		t.Fatal("nothing may happen with delegation off")
	}

	// Default delegation: the agent applies — it writes, restarts once and issues
	// the declared credential, with no operator in the loop.
	t.Setenv(operatortoken.AgentAdminEnv, "")
	h, issuer, life = host()
	if out, err := run(t, h, "--root", root, "--apply"); err != nil {
		t.Fatalf("a delegated agent run may apply: %v\n%s", err, out)
	}
	if life.restarts != 1 || len(issuer.issued) == 0 {
		t.Fatalf("delegated apply must write, restart once and issue: restarts=%d issued=%v", life.restarts, issuer.issued)
	}
}

func TestRotateAndIssuerFlagsReachTheEngine(t *testing.T) {
	root := repo(t)
	h, issuer, _ := host()
	if _, err := run(t, h, "--root", root, "--apply", "--rotate", "agent-manager", "--issuer", "someone"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(issuer.issued, ",") != "research-desk,agent-manager" && strings.Join(issuer.issued, ",") != "agent-manager,research-desk" {
		t.Fatalf("issued = %v", issuer.issued)
	}
	config, _ := os.ReadFile(filepath.Join(root, "scenarios", "scenario-authenticator", ".vrooli", "service.json"))
	var manifest struct {
		Environment map[string]string `json:"environment"`
	}
	if err := json.Unmarshal(config, &manifest); err != nil || !strings.Contains(manifest.Environment["VROOLI_AUTH_SERVICE_PRINCIPALS"], `"issuers":["someone"]`) {
		t.Fatalf("--issuer must be the new principal's issuer: %v %s", err, manifest.Environment)
	}
}

func TestADelegationOffAgentOnlyConfirmsConvergedState(t *testing.T) {
	root := repo(t)
	h, issuer, life := host()
	if _, err := run(t, h, "--root", root, "--apply"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "run-token")
	t.Setenv(operatortoken.AgentAdminEnv, "0")
	h.store = store{"research-desk/web-console": true}
	h.issuer = func(string) principalsync.Issuer { t.Fatal("a delegation-off agent constructed issuer"); return nil }
	before, issued := life.restarts, len(issuer.issued)
	out, err := run(t, h, "--root", root, "--apply")
	if err != nil || !strings.Contains(out, "nothing to do") {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := run(t, h, "--root", root, "--apply", "--rotate", "research-desk"); err == nil {
		t.Fatal("rotation accepted")
	}
	h.store = store{}
	if _, err := run(t, h, "--root", root, "--apply"); err == nil {
		t.Fatal("missing credential accepted")
	}
	if life.restarts != before || len(issuer.issued) != issued {
		t.Fatal("agent changed state")
	}
}
