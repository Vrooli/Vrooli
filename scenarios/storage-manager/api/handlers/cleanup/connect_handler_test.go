package cleanup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cleanupcore "storage-manager/internal/cleanup"
	"storage-manager/internal/orchestrator"
	"storage-manager/internal/policy"
	"storage-manager/internal/providers"

	"connectrpc.com/connect"
	corestorage "github.com/vrooli/api-core/storage"
	cleanupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/storage-manager/v1/cleanup"
)

func TestConnectHandlerListsProviderMetadataAndPolicy(t *testing.T) {
	t.Parallel()

	svc := &fakeCleanupService{policy: samplePolicy()}
	svc.catalog = []cleanupcore.ProviderMetadata{sampleProvider("tmp")}
	handler := NewConnectHandler(svc)

	providers, err := handler.ListProviders(context.Background(), connect.NewRequest(&cleanupv1.ListProvidersRequest{}))
	if err != nil {
		t.Fatalf("ListProviders() error = %v", err)
	}
	if got := providers.Msg.GetProviders()[0]; got.GetId() != "tmp" || got.GetSafetyTier() != "safe" {
		t.Fatalf("provider proto = %#v, want tmp safe", got)
	}

	pol, err := handler.GetPolicy(context.Background(), connect.NewRequest(&cleanupv1.GetPolicyRequest{}))
	if err != nil {
		t.Fatalf("GetPolicy() error = %v", err)
	}
	if pol.Msg.GetPolicy().GetVersion() != "policy-test" || len(pol.Msg.GetPolicy().GetProviders()) != 1 {
		t.Fatalf("policy proto = %#v", pol.Msg.GetPolicy())
	}
}

func TestRuntimeHomeProviderConfigsRegisterOnlyContractEligibleEntries(t *testing.T) {
	repoRoot, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	configs := runtimeHomeProviderConfigs(repoRoot, t.TempDir())
	for _, cfg := range configs {
		if cfg.ID == "runtime-home-processes" {
			t.Fatal("live process ownership authority registered for generic directory cleanup")
		}
		if cfg.ProtectActive != true || cfg.RetentionMaxAge <= 0 {
			t.Fatalf("runtime-home provider config = %#v, want active protection and age floor", cfg)
		}
		// protect_active must be a live open-handle check: name markers alone
		// let recovery unlink every running scenario's stdout log.
		if cfg.LeaseCheck != "open_handle" || !cfg.OpenHandleSkipsNonDumpable {
			t.Fatalf("runtime-home provider %s lease check = %q, want open_handle", cfg.ID, cfg.LeaseCheck)
		}
		if cfg.ID == "runtime-home-bin" {
			t.Fatalf("control-plane install root registered for generic cleanup: %#v", cfg)
		}
		if cfg.ID == "runtime-home-artifacts" {
			t.Fatalf("managed artifact root registered for generic cleanup: %#v", cfg)
		}
		if cfg.ID == "runtime-home-backups" || cfg.ID == "runtime-home-secrets" || cfg.ID == "runtime-home-data" {
			t.Fatalf("protected runtime-home entry registered for cleanup: %#v", cfg)
		}
		if cfg.ID == "runtime-home-plan_artifacts" {
			t.Fatalf("plan-artifacts registered for generic cleanup: %#v", cfg)
		}
	}
}

// A folder with an owner of its own is not offered by the general provider too:
// two owners means two sets of safety rules, and the looser one wins.
func TestEveryCleanupFolderHasOneOwner(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	specs, err := governedRootSpecs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	builtIns, err := providers.ConservativeBuiltIns(providers.BuiltInDeps{
		RuntimeHomeProviders: runtimeHomeProviderConfigs(repoRoot, home),
		GovernedRootSpecs:    specs,
		GovernedRoots:        declaredGovernedRoots(repoRoot),
	})
	if err != nil {
		t.Fatal(err)
	}
	owner := map[string]string{}
	for _, provider := range builtIns {
		reporter, ok := provider.(interface{ GovernedRoots() []string })
		if !ok {
			continue
		}
		for _, root := range reporter.GovernedRoots() {
			if other, taken := owner[root]; taken {
				t.Errorf("%s is owned by %s and %s", root, other, provider.Metadata().ID)
			}
			owner[root] = provider.Metadata().ID
		}
	}
	runtimeHome := filepath.Join(home, ".vrooli")
	if got := owner[filepath.Join(runtimeHome, "tmp", "go-work")]; got != "go-work-dirs" {
		t.Errorf("Go work folder owner = %q", got)
	}
	if got := owner[filepath.Join(runtimeHome, "test-runs")]; got != "" {
		t.Errorf("run evidence, which its owner prunes run by run, is offered whole by %q", got)
	}
	if got := owner[filepath.Join(runtimeHome, "logs")]; got != "runtime-home-logs" {
		t.Errorf("logs owner = %q", got)
	}
}

func TestGovernedRootProviderConfigsAreDeclarativeAndExcludeLeasedRoots(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..", "..", "..")
	configs := governedRootProviderConfigs(repoRoot)
	if len(configs) == 0 {
		t.Fatal("governed root provider configs are empty")
	}
	seen := map[string]bool{}
	for _, cfg := range configs {
		if cfg.Tier != cleanupcore.SafetyTierSafe && cfg.Tier != cleanupcore.SafetyTierRegenerable || len(cfg.Roots) != 1 || cfg.RetentionMaxAge <= 0 {
			t.Fatalf("governed config = %#v, want safe or regenerable root with age bound", cfg)
		}
		if seen[cfg.ID] {
			t.Fatalf("duplicate governed root provider %q", cfg.ID)
		}
		seen[cfg.ID] = true
		if cfg.ID == "spec-browser-recordings" || cfg.ID == "spec-browser-captures" || cfg.ID == "spec-go-build-cache" {
			t.Fatalf("owner-leased root was admitted to autonomous provider set: %q", cfg.ID)
		}
	}
	// go-work-dirs is open-handle leased, so the legacy no-lease adapter must
	// not admit it: that adapter carries no lease check at all.
	if seen["spec-go-work-dirs"] {
		t.Fatalf("open-handle leased go-work-dirs admitted by the no-lease adapter: %v", seen)
	}
	if !seen["spec-uv-cache"] || !seen["spec-go-module-cache"] {
		t.Fatalf("expected declarative cache roots, got %v", seen)
	}
	// The current startup path must also withhold the owner-required Go root,
	// not only the legacy spec- adapter above.
	specs, err := governedRootSpecs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) == 0 {
		t.Fatal("governed root specs are empty")
	}
	for _, spec := range specs {
		if spec.ID == "go-build-cache" {
			t.Fatal("Go build cache admitted to current autonomous provider registry")
		}
	}
}

func TestToolPruneSpecsStayOutOfFilePrunedTiers(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..", "..", "..")
	specs, err := toolPruneSpecs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range specs {
		// Roots the file providers already own must not be tool pruned too; that
		// would register a duplicate id and double the delete authority.
		if spec.Tier == cleanupcore.SafetyTierSafe || spec.Tier == cleanupcore.SafetyTierRegenerable {
			t.Fatalf("tool-prune spec %q is in a file-pruned tier %q", spec.ID, spec.Tier)
		}
		// go clean -cache deletes shards without build-use proof.
		if spec.ID == "go-build-cache" {
			t.Fatalf("go-build-cache must not reclaim through a tool prune command: %#v", spec)
		}
	}
}

// The Go build cache reclaims only through its control-plane owner, and that
// owner is the only reclaim path registered for it.
func TestOwnerReclaimSpecsDelegateGoBuildCacheToTheControlPlaneOwner(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..", "..", "..")
	specs, err := ownerReclaimSpecs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	var goCache *providers.OwnerReclaimProviderConfig
	for i := range specs {
		if specs[i].ID == "go-build-cache" {
			goCache = &specs[i]
		}
	}
	if goCache == nil {
		t.Fatalf("go-build-cache has no owner reclaim path; got %#v", specs)
	}
	if got := goCache.Command.Name + " " + strings.Join(goCache.Command.Args, " "); got != "vrooli host go-cache" {
		t.Errorf("go-build-cache owner command = %q, want `vrooli host go-cache`", got)
	}
	if goCache.Root != "" && (!filepath.IsAbs(goCache.Root) || filepath.Base(goCache.Root) != "go-build") {
		t.Errorf("go-build-cache root = %q, want the resolved absolute cache root", goCache.Root)
	}
	provider, err := providers.NewOwnerReclaimProvider(nil, nil, *goCache)
	if err != nil {
		t.Fatal(err)
	}
	if meta := provider.Metadata(); meta.SafetyTier != cleanupcore.SafetyTierSafeWithOwner || !meta.OwnerBudget {
		t.Errorf("go-build-cache owner provider metadata = %#v, want an owner-budgeted safe_with_owner provider", meta)
	}
	governed, err := governedRootSpecs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range governed {
		if spec.ID == "go-build-cache" {
			t.Fatal("Go build cache admitted to the file-pruned root specs")
		}
	}
}

func TestOwnerScenarioProviderConfigsComeFromDeclarations(t *testing.T) {
	repoRoot := t.TempDir()
	writeOwnerProviderManifest(t, repoRoot, "z-owner", `{"storage":{"entries":{"cache":{"regenerable":true,"budget":{"max_age":"7d"}}},"cleanup_providers":[{"id":"z-retention","name":"Z retained data","safety_tier":"safe_with_owner","default_mode":"disabled","default_approval":"owner"}]}}`)
	writeOwnerProviderManifest(t, repoRoot, "a-owner", `{"storage":{"entries":{"cache":{"regenerable":true,"budget":{"max_age":"7d"}}},"cleanup_providers":[{"id":"a-retention","name":"A retained data","safety_tier":"conditional","default_mode":"enabled","default_approval":"operator","storage_entries":["cache"]}]}}`)
	writeOwnerProviderManifest(t, repoRoot, "undeclared", `{"storage":{"entries":{}}}`)

	configs := ownerScenarioProviderConfigs(repoRoot)
	if len(configs) != 2 {
		t.Fatalf("owner provider count = %d, want two declared providers: %#v", len(configs), configs)
	}
	if configs[0].ID != "a-retention" || configs[0].OwnerScenario != "a-owner" || configs[0].SafetyTier != cleanupcore.SafetyTierConditional || configs[0].DefaultApproval != cleanupcore.ApprovalModeOperator {
		t.Fatalf("first declaration = %#v", configs[0])
	}
	if !configs[0].OwnerBudget || len(configs[0].StorageEntries) != 1 || configs[0].StorageEntries[0] != "cache" {
		t.Fatalf("linked owner budget = %#v, want explicit cache authority", configs[0])
	}
	if configs[1].ID != "z-retention" || configs[1].OwnerScenario != "z-owner" || configs[1].DefaultMode != cleanupcore.ProviderModeDisabled {
		t.Fatalf("second declaration = %#v", configs[1])
	}
	if configs[1].OwnerBudget {
		t.Fatalf("unlinked budget incorrectly granted authority: %#v", configs[1])
	}
}

func TestTestGenieOwnerProviderReceivesItsBoundedRunArtifactEntry(t *testing.T) {
	repoRoot := t.TempDir()
	writeOwnerProviderManifest(t, repoRoot, "test-genie", `{"storage":{"entries":{"run_artifacts":{"class":"test_runs","regenerable":true,"reclaim":{"pruner":"custom"},"budget":{"max_age":"30d","max_bytes":"20GiB"}}},"cleanup_providers":[{"id":"test-genie-run-retention","name":"Test Genie retained runs","safety_tier":"safe_with_owner","default_mode":"disabled","default_approval":"owner","storage_entries":["run_artifacts"]}]}}`)

	configs := ownerScenarioProviderConfigs(repoRoot)
	if len(configs) != 1 {
		t.Fatalf("owner configs = %#v, want only Test Genie run retention", configs)
	}
	got := configs[0]
	if got.ID != "test-genie-run-retention" || got.OwnerScenario != "test-genie" || got.SafetyTier != cleanupcore.SafetyTierSafeWithOwner || got.DefaultMode != cleanupcore.ProviderModeDisabled || got.DefaultApproval != cleanupcore.ApprovalModeOwner {
		t.Fatalf("Test Genie cleanup config = %#v, want disabled owner-approved safe_with_owner provider", got)
	}
	if !got.OwnerBudget || len(got.StorageEntries) != 1 || got.StorageEntries[0] != "run_artifacts" {
		t.Fatalf("Test Genie cleanup authority = %#v, want explicit bounded run_artifacts link", got)
	}
}

func writeOwnerProviderManifest(t *testing.T, repoRoot, scenario, body string) {
	t.Helper()
	dir := filepath.Join(repoRoot, "scenarios", scenario, ".vrooli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// [REQ:CLN-P0-005]
func TestConnectHandlerPlanApplyAndAuditUseServiceContracts(t *testing.T) {
	t.Parallel()

	svc := &fakeCleanupService{
		plan: orchestrator.Plan{
			ID:            "plan-test",
			PolicyVersion: "policy-test",
			CreatedAt:     fixedTime(),
			TotalBytes:    64,
			TotalItems:    1,
			Providers: []orchestrator.ProviderPlan{{
				ProviderID:      "tmp",
				ProviderVersion: "v1",
				Estimate:        cleanupcore.Estimate{EstimatedBytes: 64, ItemCount: 1},
				Preview: cleanupcore.Preview{Items: []cleanupcore.PreviewItem{{
					ID: "tmp/old", Path: "/redacted", Bytes: 64, SafetyTier: cleanupcore.SafetyTierSafe,
					Identity: "dev:13", ModTime: fixedTime().Add(-48 * time.Hour),
				}}},
				Policy: cleanupcore.ProviderPolicy{Enabled: true, ApprovalMode: cleanupcore.ApprovalModeNone},
			}},
		},
		apply: orchestrator.ApplyReport{
			PlanID:         "plan-test",
			IdempotencyKey: "idem-test",
			ReclaimedBytes: 64,
			Results:        []cleanupcore.ApplyResult{{ProviderID: "tmp", Applied: true, ReclaimedBytes: 64}},
		},
		audit: []orchestrator.AuditEvent{{
			ID: "audit-test", Time: fixedTime(), Type: "apply.completed", PlanID: "plan-test", Message: "64 bytes",
		}},
	}
	handler := NewConnectHandler(svc)

	planResp, err := handler.CreatePlan(context.Background(), connect.NewRequest(&cleanupv1.CreatePlanRequest{}))
	if err != nil {
		t.Fatalf("CreatePlan() error = %v", err)
	}
	planItem := planResp.Msg.GetPlan().GetProviders()[0].GetItems()[0]
	if planResp.Msg.GetPlan().GetId() != "plan-test" || planItem.GetBytes() != 64 {
		t.Fatalf("plan proto = %#v", planResp.Msg.GetPlan())
	}
	if planItem.GetObjectIdentity() != "dev:13" || !planItem.GetAgeKnown() || planItem.GetAgeSeconds() != int64(48*time.Hour/time.Second) || planItem.GetModifiedAt().AsTime() != fixedTime().Add(-48*time.Hour) {
		t.Fatalf("preview evidence = identity %q, age-known %t, age-seconds %d, modified-at %s; want the source observation", planItem.GetObjectIdentity(), planItem.GetAgeKnown(), planItem.GetAgeSeconds(), planItem.GetModifiedAt().AsTime())
	}

	applyResp, err := handler.ApplyPlan(context.Background(), connect.NewRequest(&cleanupv1.ApplyPlanRequest{
		PlanId: "plan-test", PolicyVersion: "policy-test", IdempotencyKey: "idem-test", ItemIds: []string{"tmp/old"},
	}))
	if err != nil {
		t.Fatalf("ApplyPlan() error = %v", err)
	}
	if applyResp.Msg.GetReclaimedBytes() != 64 || svc.applyInput.IdempotencyKey != "idem-test" {
		t.Fatalf("apply response/input = %#v / %#v", applyResp.Msg, svc.applyInput)
	}
	if len(svc.applyInput.ItemIDs) != 1 || svc.applyInput.ItemIDs[0] != "tmp/old" {
		t.Fatalf("exact selection lost at transport boundary: %#v", svc.applyInput)
	}

	auditResp, err := handler.ListAudit(context.Background(), connect.NewRequest(&cleanupv1.ListAuditRequest{}))
	if err != nil {
		t.Fatalf("ListAudit() error = %v", err)
	}
	if auditResp.Msg.GetEvents()[0].GetType() != "apply.completed" {
		t.Fatalf("audit proto = %#v", auditResp.Msg.GetEvents())
	}
}

func TestPlanToProtoLeavesUnavailableAgeUnknown(t *testing.T) {
	plan := orchestrator.Plan{
		CreatedAt: fixedTime(),
		Providers: []orchestrator.ProviderPlan{{
			ProviderID: "legacy-provider",
			Preview: cleanupcore.Preview{Items: []cleanupcore.PreviewItem{{
				ID: "legacy:item", Path: "/legacy/item",
			}}},
		}},
	}

	item := planToProto(plan).GetProviders()[0].GetItems()[0]
	if item.GetAgeKnown() || item.GetAgeSeconds() != 0 || item.GetModifiedAt() != nil {
		t.Fatalf("preview age = known:%t seconds:%d modified:%v, want explicitly unknown", item.GetAgeKnown(), item.GetAgeSeconds(), item.GetModifiedAt())
	}
}

func TestConnectHandlerMapsValidationErrorsToConnectCodes(t *testing.T) {
	t.Parallel()

	handler := NewConnectHandler(&fakeCleanupService{err: errors.New("bad profile")})
	_, err := handler.SetPolicyProfile(context.Background(), connect.NewRequest(&cleanupv1.SetPolicyProfileRequest{Profile: "invalid"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("SetPolicyProfile() code = %s, want invalid_argument", connect.CodeOf(err))
	}
	_, err = handler.ApplyPlan(context.Background(), connect.NewRequest(&cleanupv1.ApplyPlanRequest{PlanId: "missing"}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("ApplyPlan() code = %s, want failed_precondition", connect.CodeOf(err))
	}
}

func TestModuleShape(t *testing.T) {
	t.Parallel()

	module := ModuleWithService(&fakeCleanupService{policy: samplePolicy()})
	if module.Name != "cleanup" || module.Mount == nil || len(module.Endpoints) != len(Endpoints) {
		t.Fatalf("module shape = %#v", module)
	}
}

func TestDefaultRegistryWiresContractResolvedScenarioBinaryRoot(t *testing.T) {
	t.Parallel()

	registry, err := defaultRegistry(nil)
	if err != nil {
		t.Fatalf("defaultRegistry() error = %v", err)
	}
	provider, ok := registry.Get("scenario-binaries")
	if !ok {
		t.Fatal("scenario-binaries provider is not registered")
	}
	preview, err := provider.Preview(context.Background(), cleanupcore.PreviewRequest{
		Policy: cleanupcore.ProviderPolicy{Enabled: true, ApprovalMode: cleanupcore.ApprovalModeOwner},
	})
	if err != nil {
		t.Fatalf("scenario-binaries Preview() error = %v", err)
	}
	if preview.BlockedReason != "" {
		t.Fatalf("scenario-binaries provider is not wired to a usable contract root: %q", preview.BlockedReason)
	}
}

func TestAutohealLiveDatabasePathRejectsInvalidStorageRoot(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", "relative")
	if path, err := autohealLiveDatabasePath(); err == nil || path != "" {
		t.Fatalf("invalid root returned path %q, err %v", path, err)
	}
}

func TestAutohealLiveDatabasePathIgnoresCallerStorageNamespace(t *testing.T) {
	t.Setenv(corestorage.EnvStorageNamespace, "storage-manager")

	got, err := autohealLiveDatabasePath()
	if err != nil {
		t.Fatal(err)
	}
	resolver, err := corestorage.NewResolver(corestorage.ResolverConfig{AppID: "vrooli", Profile: corestorage.ProfileAuto})
	if err != nil {
		t.Fatalf("NewResolver() error = %v", err)
	}
	want, err := resolver.Path(corestorage.Options{ScenarioID: "vrooli-autoheal"}, corestorage.ClassData, "autoheal.sqlite")
	if err != nil {
		t.Fatalf("resolver.Path() error = %v", err)
	}
	if got != want {
		t.Fatalf("autohealLiveDatabasePath() = %q, want explicit autoheal path %q", got, want)
	}
}

type fakeCleanupService struct {
	catalog    []cleanupcore.ProviderMetadata
	policy     orchestrator.Policy
	plan       orchestrator.Plan
	apply      orchestrator.ApplyReport
	audit      []orchestrator.AuditEvent
	err        error
	applyInput orchestrator.ApplyInput

	pressureSignal  orchestrator.PressureSignal
	pressureOutcome orchestrator.PressureOutcome
}

func (s *fakeCleanupService) Catalog() []cleanupcore.ProviderMetadata { return s.catalog }
func (s *fakeCleanupService) CurrentPolicy(context.Context) (orchestrator.Policy, error) {
	if s.err != nil {
		return orchestrator.Policy{}, s.err
	}
	return s.policy, nil
}

func (s *fakeCleanupService) SetPolicyProfile(context.Context, policy.ProfileName) (orchestrator.Policy, error) {
	if s.err != nil {
		return orchestrator.Policy{}, s.err
	}
	return s.policy, nil
}

func (s *fakeCleanupService) Plan(context.Context, cleanupcore.ObservationScope) (orchestrator.Plan, error) {
	if s.err != nil {
		return orchestrator.Plan{}, s.err
	}
	return s.plan, nil
}

func (s *fakeCleanupService) Apply(_ context.Context, input orchestrator.ApplyInput) (orchestrator.ApplyReport, error) {
	s.applyInput = input
	if s.err != nil {
		return orchestrator.ApplyReport{}, s.err
	}
	return s.apply, nil
}

func (s *fakeCleanupService) ReportPressure(_ context.Context, signal orchestrator.PressureSignal) (orchestrator.PressureOutcome, error) {
	s.pressureSignal = signal
	if s.err != nil {
		return orchestrator.PressureOutcome{}, s.err
	}
	return s.pressureOutcome, nil
}

func (s *fakeCleanupService) Audit(context.Context) ([]orchestrator.AuditEvent, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.audit, nil
}

func sampleProvider(id string) cleanupcore.ProviderMetadata {
	return cleanupcore.ProviderMetadata{
		ID: id, Name: "Temporary files", Version: "v1", OwnerScenario: "storage-manager",
		SafetyTier: cleanupcore.SafetyTierSafe, DefaultMode: cleanupcore.ProviderModeEnabled,
		DefaultApproval: cleanupcore.ApprovalModeNone, SupportedPlatforms: []string{"linux"},
		IrreversibleEffects: []string{"delete temp files"}, TestSubstitute: "fake filesystem",
	}
}

func samplePolicy() orchestrator.Policy {
	return orchestrator.Policy{
		Version: "policy-test", Profile: policy.ProfileConservative, CreatedAt: fixedTime(),
		Providers: map[string]cleanupcore.ProviderPolicy{
			"tmp": {Enabled: true, MinAge: time.Hour, ApprovalMode: cleanupcore.ApprovalModeNone},
		},
	}
}

func fixedTime() time.Time {
	return time.Date(2026, 7, 8, 1, 0, 0, 0, time.UTC)
}
