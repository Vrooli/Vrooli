package principalsync

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/hubsender"
	"scenario-authenticator/cli/internal/testutil"
)

const (
	issuerID      = "9022b304-9a76-4e72-829c-1f5bc101359a"
	webAudience   = "scenario-authenticator:web-console"
	askAudience   = "scenario-authenticator:notification-hub-ask-reader"
	managerAccess = "scenario-authenticator:agent-manager"
)

// A manifest laid out the way the real one is: the two settings are long
// JSON strings among other settings and a trailing section the sync must leave
// byte for byte as it is.
func manifestText(audiences, profiles string) string {
	a, _ := json.Marshal(audiences)
	p, _ := json.Marshal(profiles)
	return "{\n  \"service\": {\"name\": \"scenario-authenticator\"},\n  \"environment\": {\n    \"OTHER\": \"keep <this> & that\",\n    \"" +
		EnvAudiences + "\": " + string(a) + ",\n    \"" + EnvProfiles + "\":    " + string(p) + ",\n    \"LAST\": \"x\"\n  },\n  \"lifecycle\": {\"restart\": true}\n}\n"
}

const (
	baseAudiences = "web-console=" + webAudience + ",agent-manager=" + managerAccess
	baseProfiles  = `[{"name":"agent-manager","resource":"web-console","scopes":["web-console:read","web-console:write"],"issuers":["` + issuerID + `"]}]`
)

type fixture struct {
	root   string
	config string
	store  *fakeStore
	issuer *fakeIssuer
	life   *fakeLife
}

type fakeStore struct {
	issued map[string]bool
	err    error
}

func (s *fakeStore) Issued(name, resource string) (bool, error) {
	return s.issued[name+"/"+resource], s.err
}

type fakeIssuer struct {
	issued []string
	fail   map[string]error
	store  *fakeStore
}

func (i *fakeIssuer) Issue(_ context.Context, name string) (Issued, error) {
	if err := i.fail[name]; err != nil {
		return Issued{}, err
	}
	i.issued = append(i.issued, name)
	return Issued{}, nil
}

type fakeLife struct {
	restarts int
	err      error
}

func (l *fakeLife) Restart(context.Context) error { l.restarts++; return l.err }

type activationFunc func(context.Context, PolicyChange) (Activation, error)

func (fn activationFunc) Activate(ctx context.Context, change PolicyChange) (Activation, error) {
	return fn(ctx, change)
}

func TestRetainedActivationPrecedesIssuance(t *testing.T) {
	f := newFixture(t)
	deps := f.deps()
	opts := Options{Apply: true, Only: []string{"research-desk-ask-reader"}}
	before := f.read(t)
	failed := errors.New("retained activation failed")
	deps.Retained = activationFunc(func(_ context.Context, change PolicyChange) (Activation, error) {
		if change.Path != f.config || change.Before != before || change.After == before || len(f.issuer.issued) != 0 {
			t.Fatal("activation did not receive the exact reviewed policy before issuance")
		}
		return Activation{RecoveryFile: "previous-policy.json"}, failed
	})
	report, err := Run(context.Background(), deps, opts)
	if !errors.Is(err, failed) || report.RecoveryFile != "previous-policy.json" || f.life.restarts != 0 || len(f.issuer.issued) != 0 {
		t.Fatalf("unsuccessful activation tried to issue or restart: %+v, %v", report, err)
	}
	deps.Retained = activationFunc(func(_ context.Context, change PolicyChange) (Activation, error) {
		return Activation{Written: true, Restarted: true, Release: "verified-release"}, change.Write()
	})
	report, err = Run(context.Background(), deps, opts)
	if err != nil || !report.Restarted || report.Release != "verified-release" || f.life.restarts != 0 || len(f.issuer.issued) != 1 {
		t.Fatalf("successful activation did not issue after restart: %+v, %v", report, err)
	}
}

func declare(t *testing.T, root, scenario, content string) {
	t.Helper()
	path := filepath.Join(root, "scenarios", scenario, ".vrooli", "service-principals.json")
	testutil.WriteFixture(t, path, content)
}

func TestDiscoverIncludesControlPlaneDeclarationsAndRejectsConflicts(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(f.root, ".vrooli", "service-principals.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const declaration = `{"principals":[{"name":"root-rebaseline","resource":"notification-hub-root-rebaseline","audience":"scenario-authenticator:notification-hub-root-rebaseline","scopes":["notification-hub:root-rebaseline"]}]}`
	if err := os.WriteFile(path, []byte(declaration), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Discover(f.root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range got {
		if d.Name == "root-rebaseline" {
			found = len(d.Sources) == 1 && d.Sources[0] == "control-plane"
		}
	}
	if !found {
		t.Fatalf("control-plane declaration missing: %+v", got)
	}
	declare(t, f.root, "other", `{"principals":[{"name":"root-rebaseline","resource":"other","audience":"scenario-authenticator:other","scopes":["other:write"]}]}`)
	if _, err := Discover(f.root); err == nil || !strings.Contains(err.Error(), "control-plane") {
		t.Fatalf("conflicting declaration: %v", err)
	}
}

func TestApplyOnlyTouchesNamedPrincipal(t *testing.T) {
	f := newFixture(t)
	report, err := Run(context.Background(), f.deps(), Options{Apply: true, Only: []string{"research-desk-ask-reader"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Principals) != 1 || report.Principals[0].Name != "research-desk-ask-reader" || len(f.issuer.issued) != 1 || f.issuer.issued[0] != "research-desk-ask-reader" {
		t.Fatalf("unscoped issuance: %+v %v", report.Principals, f.issuer.issued)
	}
	if _, err := Run(context.Background(), f.deps(), Options{Only: []string{"missing"}}); err == nil {
		t.Fatal("unknown principal accepted")
	}
	if _, err := Run(context.Background(), f.deps(), Options{Only: []string{"research-desk"}, Rotate: []string{"agent-manager"}}); err == nil {
		t.Fatal("rotation outside scope accepted")
	}
}

func TestExpectedPlanDigestRefusesDriftBeforeAnyApplyEffect(t *testing.T) {
	f := newFixture(t)
	dryRun, err := Run(context.Background(), f.deps(), Options{Only: []string{"research-desk-ask-reader"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(dryRun.PlanDigest) != 64 {
		t.Fatalf("plan digest = %q, want SHA-256", dryRun.PlanDigest)
	}
	before := f.read(t)
	if _, err := Run(context.Background(), f.deps(), Options{Apply: true, Only: []string{"research-desk-ask-reader"}, ExpectedPlanDigest: strings.Repeat("0", 64)}); err == nil || !strings.Contains(err.Error(), "changed after review") {
		t.Fatalf("stale plan apply error = %v", err)
	}
	if f.read(t) != before || f.life.restarts != 0 || len(f.issuer.issued) != 0 {
		t.Fatal("stale plan changed configuration, restarted the owner, or issued a credential")
	}
	if _, err := Run(context.Background(), f.deps(), Options{Apply: true, Only: []string{"research-desk-ask-reader"}, ExpectedPlanDigest: dryRun.PlanDigest}); err != nil {
		t.Fatalf("current plan apply: %v", err)
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	config := filepath.Join(root, "scenarios", "scenario-authenticator", ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(manifestText(baseAudiences, baseProfiles)), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fixture{root: root, config: config, store: &fakeStore{issued: map[string]bool{}}, life: &fakeLife{}}
	f.issuer = &fakeIssuer{fail: map[string]error{}, store: f.store}
	declare(t, root, "agent-manager", `{"principals":[{"name":"agent-manager","resource":"web-console","audience":"`+webAudience+`","scopes":["web-console:write","web-console:read"]}]}`)
	declare(t, root, "research-desk", `{"principals":[
	  {"name":"research-desk","resource":"web-console","audience":"`+webAudience+`","scopes":["web-console:read","web-console:write"]},
	  {"name":"research-desk-ask-reader","resource":"notification-hub-ask-reader","audience":"`+askAudience+`","scopes":["notification-hub:ask-read"]}]}`)
	return f
}

func (f *fixture) deps() Deps {
	return Deps{Root: f.root, ConfigPath: f.config, Store: f.store, Issuer: f.issuer, Lifecycle: f.life}
}

func (f *fixture) read(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(f.config)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func state(t *testing.T, r Report, name string) PrincipalState {
	t.Helper()
	for _, s := range r.Principals {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no state for %s in %+v", name, r.Principals)
	return PrincipalState{}
}

func TestADryRunShowsEverythingAnApplyWouldDoAndChangesNothing(t *testing.T) {
	f := newFixture(t)
	f.store.issued["agent-manager/web-console"] = true
	before := f.read(t)
	report, err := Run(context.Background(), f.deps(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if f.read(t) != before || f.life.restarts != 0 || len(f.issuer.issued) != 0 || report.Wrote || report.Restarted {
		t.Fatal("a dry run must change nothing")
	}
	if len(report.Plan.Audiences) != 1 || report.Plan.Audiences[0] != (Audience{"notification-hub-ask-reader", askAudience}) {
		t.Fatalf("audiences to register = %+v", report.Plan.Audiences)
	}
	if len(report.Plan.Profiles) != 2 || report.Plan.Profiles[0].Name != "research-desk" || report.Plan.Profiles[0].Kind != "added" ||
		strings.Join(report.Plan.Profiles[0].After.Scopes, ",") != "web-console:read,web-console:write" {
		t.Fatalf("profiles to add = %+v", report.Plan.Profiles)
	}
	if got := report.Plan.Profiles[0].After.Issuers; len(got) != 1 || got[0] != issuerID {
		t.Fatalf("a new profile takes the agent-manager issuers: %v", got)
	}
	if got := report.Plan.Unchanged; len(got) != 1 || got[0] != "agent-manager" {
		t.Fatalf("unchanged = %v (declaring a configured principal in another order of scopes changes nothing)", got)
	}
	if a, d := state(t, report, "research-desk"), state(t, report, "agent-manager"); a.Credential != CredentialMissing || a.Action != "issue" || a.Config != "added" || d.Credential != CredentialIssued || d.Action != "" {
		t.Fatalf("states: %+v %+v", a, d)
	}
}

func TestApplyRewritesOnlyTheTwoSettingsRestartsOnceAndIssuesWhatIsMissing(t *testing.T) {
	f := newFixture(t)
	f.store.issued["agent-manager/web-console"] = true
	before := f.read(t)
	report, err := Run(context.Background(), f.deps(), Options{Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	after := f.read(t)
	if !report.Wrote || !report.Restarted || f.life.restarts != 1 {
		t.Fatalf("wrote %v restarted %v restarts %d", report.Wrote, report.Restarted, f.life.restarts)
	}
	for _, keep := range []string{"\"service\": {\"name\": \"scenario-authenticator\"}", "\"OTHER\": \"keep <this> & that\"", "\"LAST\": \"x\"", "\"lifecycle\": {\"restart\": true}", "\":    \""} {
		if !strings.Contains(after, keep) {
			t.Fatalf("the rewrite must leave everything else as it was; lost %q:\n%s", keep, after)
		}
	}
	cfg, err := parseConfig(f.config, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Profiles) != 3 || cfg.Profiles[0].Name != "agent-manager" || len(cfg.Audiences) != 3 {
		t.Fatalf("configuration after: %+v %+v", cfg.Profiles, cfg.Audiences)
	}
	if strings.Join(f.issuer.issued, ",") != "research-desk,research-desk-ask-reader" {
		t.Fatalf("issued = %v: only the missing credentials, agent-manager's stays", f.issuer.issued)
	}
	if state(t, report, "research-desk").Result != "issued" {
		t.Fatalf("result: %+v", report.Principals)
	}
	_ = before
}

func TestARunWithNothingToChangeDoesNotRestartAndIsIdempotent(t *testing.T) {
	f := newFixture(t)
	if _, err := Run(context.Background(), f.deps(), Options{Apply: true}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agent-manager/web-console", "research-desk/web-console", "research-desk-ask-reader/notification-hub-ask-reader"} {
		f.store.issued[name] = true
	}
	configured := f.read(t)
	f.issuer.issued, f.life.restarts = nil, 0
	report, err := Run(context.Background(), f.deps(), Options{Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if f.read(t) != configured || f.life.restarts != 0 || len(f.issuer.issued) != 0 || report.Wrote || report.Restarted || report.Plan.Changed() {
		t.Fatalf("a second apply must do nothing: wrote %v restarts %d issued %v", report.Wrote, f.life.restarts, f.issuer.issued)
	}
}

func TestRotateReplacesAnIssuedCredentialOfADeclaredOrConfiguredPrincipalOnly(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"agent-manager/web-console", "research-desk/web-console", "research-desk-ask-reader/notification-hub-ask-reader"} {
		f.store.issued[name] = true
	}
	// Configured by hand, declared by no scenario.
	profiles := strings.TrimSuffix(baseProfiles, "]") + `,{"name":"hand-made","resource":"web-console","scopes":["web-console:read"],"issuers":["` + issuerID + `"]}]`
	if err := os.WriteFile(f.config, []byte(manifestText(baseAudiences, profiles)), 0o644); err != nil {
		t.Fatal(err)
	}
	f.store.issued["hand-made/web-console"] = true
	if _, err := Run(context.Background(), f.deps(), Options{Apply: true, Rotate: []string{"research-desk", "hand-made"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.issuer.issued, ",") != "research-desk,hand-made" {
		t.Fatalf("rotated = %v", f.issuer.issued)
	}
	if _, err := Run(context.Background(), f.deps(), Options{Rotate: []string{"nobody"}}); err == nil || !strings.Contains(err.Error(), "--rotate nobody") || !strings.Contains(err.Error(), "agent-manager") {
		t.Fatalf("rotating an unknown principal must say what is known: %v", err)
	}
}

func TestAChangedDeclarationShowsBeforeAndAfterAndKeepsTheOperatorsIssuers(t *testing.T) {
	f := newFixture(t)
	declare(t, f.root, "agent-manager", `{"principals":[{"name":"agent-manager","resource":"web-console","audience":"`+webAudience+`","scopes":["web-console:read","web-console:write","web-console:admin"]}]}`)
	report, err := Run(context.Background(), f.deps(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var change ProfileChange
	for _, c := range report.Plan.Profiles {
		if c.Name == "agent-manager" {
			change = c
		}
	}
	if change.Kind != "changed" || change.Before == nil || len(change.Before.Scopes) != 2 || len(change.After.Scopes) != 3 || len(change.After.Issuers) != 1 {
		t.Fatalf("a widened scope list must show as a change with before and after: %+v", change)
	}
}

func TestDeclarationsThatContradictTheConfigurationOrEachOtherAreRefused(t *testing.T) {
	f := newFixture(t)
	declare(t, f.root, "research-desk", `{"principals":[{"name":"research-desk","resource":"web-console","audience":"scenario-authenticator:elsewhere","scopes":["web-console:read"]}]}`)
	if _, err := Run(context.Background(), f.deps(), Options{Apply: true}); err == nil || !strings.Contains(err.Error(), "registered as "+webAudience) {
		t.Fatalf("an audience that contradicts the registry must be refused: %v", err)
	}
	if f.life.restarts != 0 {
		t.Fatal("nothing may happen when a declaration is refused")
	}

	f = newFixture(t)
	declare(t, f.root, "other-scenario", `{"principals":[{"name":"research-desk","resource":"web-console","audience":"`+webAudience+`","scopes":["web-console:read"]}]}`)
	if _, err := Discover(f.root); err == nil || !strings.Contains(err.Error(), "declared differently") {
		t.Fatalf("one name declared two ways must be refused: %v", err)
	}
	declare(t, f.root, "other-scenario", `{"principals":[{"name":"research-desk","resource":"web-console","audience":"`+webAudience+`","scopes":["web-console:write","web-console:read"]}]}`)
	declared, err := Discover(f.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range declared {
		if d.Name == "research-desk" && strings.Join(d.Sources, ",") != "other-scenario,research-desk" {
			t.Fatalf("the same declaration made twice is one principal with both sources: %v", d.Sources)
		}
	}

	f = newFixture(t)
	declare(t, f.root, "bad", `{"principals":[{"name":"ai-gateway","resource":"r","audience":"scenario-authenticator:r","scopes":["r:x"]}]}`)
	if _, err := Discover(f.root); err == nil || !strings.Contains(err.Error(), filepath.Join("bad", ".vrooli", "service-principals.json")) {
		t.Fatalf("an invalid declaration must name its file: %v", err)
	}
}

func TestANewProfileNeedsIssuersFromTheOperator(t *testing.T) {
	f := newFixture(t)
	if err := os.WriteFile(f.config, []byte(manifestText(baseAudiences, "[]")), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), f.deps(), Options{}); err == nil || !strings.Contains(err.Error(), "--issuer") {
		t.Fatalf("no issuers to take must be an error naming --issuer: %v", err)
	}
	deps := f.deps()
	deps.Issuers = []string{"someone"}
	report, err := Run(context.Background(), deps, Options{})
	if err != nil || report.Plan.Profiles[0].After.Issuers[0] != "someone" {
		t.Fatalf("explicit issuers: %+v %v", report.Plan.Profiles, err)
	}
}

func TestTheRestartIsOnlyForAChangedConfigurationAndAFailedOneIsSaidPlainly(t *testing.T) {
	f := newFixture(t)
	f.life.err = errors.New("did not become healthy")
	report, err := Run(context.Background(), f.deps(), Options{Apply: true})
	if err == nil || !strings.Contains(err.Error(), "configuration is written") || !strings.Contains(err.Error(), "run this command again") || !report.Wrote || report.Restarted {
		t.Fatalf("err = %v report = %+v", err, report)
	}
	if len(f.issuer.issued) != 0 {
		t.Fatal("nothing is issued against a configuration the authenticator has not loaded")
	}
}

func TestOneFailedIssueDoesNotStopTheOthersAndIsReported(t *testing.T) {
	f := newFixture(t)
	f.issuer.fail["research-desk"] = errors.New("custody unavailable")
	report, err := Run(context.Background(), f.deps(), Options{Apply: true})
	if err == nil || !strings.Contains(err.Error(), "research-desk: custody unavailable") || len(report.Failures) != 1 {
		t.Fatalf("err = %v failures = %v", err, report.Failures)
	}
	if strings.Join(f.issuer.issued, ",") != "agent-manager,research-desk-ask-reader" {
		t.Fatalf("issued = %v", f.issuer.issued)
	}
}

func TestAnUnreadableCredentialAuthorityIsReportedNotTreatedAsMissing(t *testing.T) {
	f := newFixture(t)
	f.store.err = errors.New("keyring locked")
	report, err := Run(context.Background(), f.deps(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if s := state(t, report, "research-desk"); s.Credential != CredentialUnknown || s.Action != "" || !strings.Contains(s.Detail, "keyring locked") {
		t.Fatalf("state = %+v: an authority that cannot be read says nothing about what is issued", s)
	}
	if _, err := Run(context.Background(), f.deps(), Options{Apply: true}); err == nil || !strings.Contains(err.Error(), "cannot tell whether it is issued") {
		t.Fatalf("an apply must not pretend: %v", err)
	}
}

func TestTheManifestIsNotWrittenIfItChangedUnderTheRun(t *testing.T) {
	f := newFixture(t)
	deps := f.deps()
	deps.Lifecycle = &fakeLife{}
	cfg, err := ReadConfig(f.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.config, []byte(cfg.Text+" "), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeIfUnchanged(f.config, cfg.Text, "x"); err == nil || !strings.Contains(err.Error(), "changed while the sync was running") {
		t.Fatalf("err = %v", err)
	}
}

func TestRewriteKeepsFileModeAndSurvivesEscapedOldValues(t *testing.T) {
	f := newFixture(t)
	if err := os.Chmod(f.config, 0o640); err != nil {
		t.Fatal(err)
	}
	// An old value escaped another way (here "=" and ":" as \u003d and \u003a) is
	// still found by position.
	text := strings.Replace(f.read(t), `web-console=scenario-authenticator:web-console`, `web-console\u003dscenario-authenticator\u003aweb-console`, 1)
	if err := os.WriteFile(f.config, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadConfig(f.config); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), f.deps(), Options{Apply: true}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(f.config)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v %v", info.Mode(), err)
	}
}

func TestAManifestWithoutTheSettingsIsRefusedNotInvented(t *testing.T) {
	f := newFixture(t)
	if err := os.WriteFile(f.config, []byte(`{"environment":{"OTHER":"x"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), f.deps(), Options{}); err == nil || !strings.Contains(err.Error(), EnvAudiences) {
		t.Fatalf("err = %v", err)
	}
}

// A scenario that sends notices or asks to Notification Hub as itself declares a
// "<source>-notification-hub" principal. The sync registers the Hub's sender
// audience and issues the credential like any other declared principal.
func TestASenderDeclarationRegistersTheHubAudienceAndIssuesItsCredential(t *testing.T) {
	f := newFixture(t)
	declare(t, f.root, "token-economy", `{"principals":[{"name":"`+hubsender.Principal("token-economy")+`","resource":"`+hubsender.Resource+`","audience":"`+hubsender.Audience+`","scopes":["`+hubsender.Scope+`"]}]}`)

	dry, err := Run(context.Background(), f.deps(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var registers bool
	for _, a := range dry.Plan.Audiences {
		registers = registers || a == (Audience{hubsender.Resource, hubsender.Audience})
	}
	if !registers {
		t.Fatalf("the sender audience is not registered: %+v", dry.Plan.Audiences)
	}
	sender := state(t, dry, "token-economy-notification-hub")
	if sender.Config != "added" || sender.Credential != CredentialMissing || sender.Action != "issue" {
		t.Fatalf("sender state = %+v", sender)
	}

	if _, err := Run(context.Background(), f.deps(), Options{Apply: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.read(t), hubsender.Resource+"="+hubsender.Audience) || !strings.Contains(f.read(t), hubsender.Principal("token-economy")) {
		t.Fatalf("the sender audience and profile were not written:\n%s", f.read(t))
	}
	if !strings.Contains(strings.Join(f.issuer.issued, ","), "token-economy-notification-hub") {
		t.Fatalf("the sender credential was not issued: %v", f.issuer.issued)
	}
}
