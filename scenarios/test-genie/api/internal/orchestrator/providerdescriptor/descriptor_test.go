package providerdescriptor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadValidDescriptor(t *testing.T) {
	path := writeDescriptor(t, "search-hub", validDescriptor("search-hub", "search"))

	result := Load(LoadOptions{Paths: []string{path}})
	if err := result.Err(); err != nil {
		t.Fatalf("Load returned diagnostics: %v", err)
	}
	if len(result.Descriptors) != 1 {
		t.Fatalf("descriptor count = %d, want 1", len(result.Descriptors))
	}
	got := result.Descriptors[0]
	if got.Scenario != "search-hub" || got.Phase != "search" {
		t.Fatalf("identity = %s/%s, want search-hub/search", got.Scenario, got.Phase)
	}
	if got.DisplayName != "Search" {
		t.Fatalf("displayName = %q, want Search", got.DisplayName)
	}
	if got.TimeoutValue == 0 {
		t.Fatal("timeout was not parsed")
	}
	if got.Validation.DeliveryMode != "inline" || !got.Validation.Execution {
		t.Fatalf("validation defaults = %+v, want inline execution provider", got.Validation)
	}
	if got.MaturitySpec == nil || got.MaturitySpec.Provider != "search-hub" || got.MaturitySpec.Phase != "search" {
		t.Fatalf("embedded maturity identity not stamped: %#v", got.MaturitySpec)
	}
}

func TestRepositoryDiscoveryIgnoresHiddenScratchDirectories(t *testing.T) {
	withSchema := func(body string) string {
		return strings.Replace(body, "{\n  \"schemaVersion\"", "{\n  \"$schema\":\"https://vrooli.dev/schemas/test-genie-phase-descriptor.schema.json\",\n  \"schemaVersion\"", 1)
	}
	root, _ := writeSchemaFixtureDescriptors(t, map[string]string{
		"search-hub/test-genie.json":                    withSchema(validDescriptor("search-hub", "search")),
		".search-hub-book-facts.abc123/test-genie.json": withSchema(validDescriptor("search-hub", "search")),
	})
	loaded := Load(LoadOptions{RepoRoot: root})
	if err := loaded.Err(); err != nil {
		t.Fatalf("Load repository descriptors: %v", err)
	}
	if len(loaded.Descriptors) != 1 || loaded.Descriptors[0].Scenario != "search-hub" {
		t.Fatalf("descriptors = %+v, want only search-hub", loaded.Descriptors)
	}
}

func TestValidationEndpointVariantIsDeclaredAndValidated(t *testing.T) {
	body := strings.Replace(validDescriptor("audio-tools", "soak"),
		`"validation":{"contract":"scenario-validation/v1","includeExecution":true}`,
		`"validation":{"contract":"scenario-validation/v1","includeExecution":true,"endpointVariant":"lab"}`, 1)
	result := Load(LoadOptions{Paths: []string{writeDescriptor(t, "audio-tools", body)}})
	if err := result.Err(); err != nil {
		t.Fatalf("valid endpoint variant rejected: %v", err)
	}
	if got := result.Descriptors[0].Validation.EndpointVariant; got != "lab" {
		t.Fatalf("endpointVariant = %q, want lab", got)
	}
	invalid := strings.Replace(body, `"endpointVariant":"lab"`, `"endpointVariant":"lab@product"`, 1)
	bad := Load(LoadOptions{Paths: []string{writeDescriptor(t, "audio-tools", invalid)}})
	if err := bad.Err(); err == nil {
		t.Fatal("invalid endpoint variant was accepted")
	}
}

func TestEvidenceProducerDeclarationAndSafeResolution(t *testing.T) {
	body := strings.Replace(validDescriptor("search-hub", "search"),
		`"validation":{"contract":"scenario-validation/v1","includeExecution":true}`,
		`"validation":{"contract":"scenario-validation/v1","includeExecution":true},"evidenceProducers":{"refresh":{"argv":["./produce","{run_id}","{output_dir}"],"workingDirectory":"tools","outputRoot":".vrooli/evidence","timeout":"2m","maximumOutputBytes":1024}}`, 1)
	path := writeDescriptor(t, "search-hub", body)
	result := Load(LoadOptions{Paths: []string{path}})
	if err := result.Err(); err != nil {
		t.Fatalf("valid producer declaration rejected: %v", err)
	}
	root := filepath.Join(filepath.Dir(filepath.Dir(path)))
	if err := os.MkdirAll(filepath.Join(root, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := result.Descriptors[0].ResolveEvidenceProducer(root, "refresh", "run-123")
	if err != nil {
		t.Fatalf("resolve producer: %v", err)
	}
	if got := strings.Join(resolved.Argv, " "); got != "./produce run-123 /dev/shm/tg-output" {
		t.Fatalf("resolved argv = %q", got)
	}
	second, err := result.Descriptors[0].ResolveEvidenceProducer(root, "refresh", "run-456")
	if err != nil {
		t.Fatalf("resolve second run: %v", err)
	}
	if got := strings.Join(second.Argv, " "); got != "./produce run-456 /dev/shm/tg-output" {
		t.Fatalf("second resolved argv = %q", got)
	}
	if got := result.Descriptors[0].EvidenceProducers["refresh"].Argv[1]; got != "{run_id}" {
		t.Fatalf("descriptor argv mutated across resolutions: %q", got)
	}
	if len(result.ProducerDeclarations) != 1 || result.ProducerDeclarations[0].Scenario != "search-hub" {
		t.Fatalf("producer declaration projection = %+v, want the validated phase declaration", result.ProducerDeclarations)
	}

	bad := strings.Replace(body, `"{run_id}"`, `"{caller_argv}"`, 1)
	badResult := Load(LoadOptions{Paths: []string{writeDescriptor(t, "search-hub", bad)}})
	if !hasDiagnostic(badResult.Diagnostics, "invalid_evidence_producer_placeholder") {
		t.Fatalf("unknown placeholder was accepted: %+v", badResult.Diagnostics)
	}
}

func TestProducerOnlyDeclarationDoesNotBecomeValidationPhase(t *testing.T) {
	root, paths := writeSchemaFixtureDescriptors(t, map[string]string{"browser-automation-studio": `{
  "$schema":"https://vrooli.dev/schemas/test-genie-phase-descriptor.schema.json",
  "schemaVersion":"1.0.0",
  "scenario":"browser-automation-studio",
  "evidenceProducers":{"evidence-completeness":{"argv":["node","api/cmd/evidence-completeness-cohort/qualification.mjs","{output_dir}"],"workingDirectory":".","timeout":"10m","maximumOutputBytes":16777216}}
}`})
	loaded := Load(LoadOptions{RepoRoot: root, Paths: paths})
	if err := loaded.Err(); err != nil {
		t.Fatalf("load producer-only declaration: %v", err)
	}
	if len(loaded.Descriptors) != 0 {
		t.Fatalf("producer-only declaration entered phase catalog: %+v", loaded.Descriptors)
	}
	if len(loaded.ProducerDeclarations) != 1 || loaded.ProducerDeclarations[0].ProducerOnly != true {
		t.Fatalf("producer-only declaration projection = %+v", loaded.ProducerDeclarations)
	}
	resolved, err := loaded.ProducerDeclarations[0].ResolveEvidenceProducer(filepath.Join(root, "scenarios", "browser-automation-studio"), "evidence-completeness", "run-1")
	if err != nil {
		t.Fatalf("resolve producer-only declaration: %v", err)
	}
	if len(resolved.Argv) != 3 || resolved.Argv[2] != "/dev/shm/tg-output" {
		t.Fatalf("resolved producer argv = %v", resolved.Argv)
	}
}

func TestProducerOnlyDeclarationRejectsPartialPhaseFields(t *testing.T) {
	root, paths := writeSchemaFixtureDescriptors(t, map[string]string{"browser-automation-studio": `{
  "$schema":"https://vrooli.dev/schemas/test-genie-phase-descriptor.schema.json",
  "schemaVersion":"1.0.0",
  "scenario":"browser-automation-studio",
  "phase":"evidence-completeness",
  "evidenceProducers":{"evidence-completeness":{"argv":["true"],"workingDirectory":".","timeout":"1m","maximumOutputBytes":1024}}
}`})
	loaded := Load(LoadOptions{RepoRoot: root, Paths: paths})
	if err := loaded.Err(); err == nil || !strings.Contains(err.Error(), "schema_validation_failed") {
		t.Fatalf("partial phase descriptor was reinterpreted as producer metadata: %v", err)
	}
}

func TestProducerOnlyDeclarationRequiresCanonicalSchema(t *testing.T) {
	path := writeDescriptor(t, "browser-automation-studio", `{
  "$schema":"https://vrooli.dev/schemas/test-genie-phase-descriptor.schema.json",
  "schemaVersion":"1.0.0",
  "scenario":"browser-automation-studio",
  "evidenceProducers":{"evidence-completeness":{"argv":["true"],"workingDirectory":".","timeout":"1m","maximumOutputBytes":1024}}
}`)
	loaded := Load(LoadOptions{Paths: []string{path}})
	if !hasDiagnostic(loaded.Diagnostics, "schema_unavailable") {
		t.Fatalf("producer-only declaration passed without the canonical schema: %+v", loaded.Diagnostics)
	}
}

func TestLoadRejectsDuplicateProducerAcrossDescriptorShapes(t *testing.T) {
	phaseBody := strings.Replace(validDescriptor("browser-automation-studio", "contracts"),
		`"validation":{"contract":"scenario-validation/v1","includeExecution":true}`,
		`"validation":{"contract":"scenario-validation/v1","includeExecution":true},"evidenceProducers":{"evidence-completeness":{"argv":["node","qualification.mjs"],"workingDirectory":".","timeout":"1m","maximumOutputBytes":1024}}`, 1)
	phaseBody = strings.Replace(phaseBody, "{\n  \"schemaVersion\"", "{\n  \"$schema\":\"https://vrooli.dev/schemas/test-genie-phase-descriptor.schema.json\",\n  \"schemaVersion\"", 1)
	producerBody := `{
  "$schema":"https://vrooli.dev/schemas/test-genie-phase-descriptor.schema.json",
  "schemaVersion":"1.0.0",
  "scenario":"browser-automation-studio",
  "evidenceProducers":{"evidence-completeness":{"argv":["node","qualification.mjs"],"workingDirectory":".","timeout":"1m","maximumOutputBytes":1024}}
}`
	root, paths := writeSchemaFixtureDescriptors(t, map[string]string{
		"browser-automation-studio/test-genie-phase.json":    phaseBody,
		"browser-automation-studio/test-genie-producer.json": producerBody,
	})
	loaded := Load(LoadOptions{RepoRoot: root, Paths: paths})
	if !hasDiagnostic(loaded.Diagnostics, "duplicate_evidence_producer") {
		t.Fatalf("duplicate producer across phase and producer-only declarations was accepted: %+v", loaded.Diagnostics)
	}
}

func TestEvidenceProducerAllowsScenarioRootWorkingDirectory(t *testing.T) {
	body := strings.Replace(validDescriptor("search-hub", "search"),
		`"validation":{"contract":"scenario-validation/v1","includeExecution":true}`,
		`"validation":{"contract":"scenario-validation/v1","includeExecution":true},"evidenceProducers":{"refresh":{"argv":["true","{output_dir}"],"workingDirectory":".","timeout":"2m","maximumOutputBytes":1024}}`, 1)
	result := Load(LoadOptions{Paths: []string{writeDescriptor(t, "search-hub", body)}})
	if err := result.Err(); err != nil {
		t.Fatalf("root working directory rejected: %v", err)
	}
}

func TestEvidenceProducerResolutionPinsPrivateOutputMountAndRejectsWorkingSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	d := Descriptor{EvidenceProducers: map[string]EvidenceProducer{"p": {Argv: []string{"true", "{output_dir}"}, WorkingDirectory: ".", Timeout: "1m", MaximumOutputBytes: 1024}}}
	resolved, err := d.ResolveEvidenceProducer(root, "p", "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.OutputRoot != "/dev/shm/tg-output" || resolved.Argv[1] != "/dev/shm/tg-output" {
		t.Fatalf("producer output was not private: %+v", resolved)
	}
	d.EvidenceProducers["p"] = EvidenceProducer{Argv: []string{"true"}, WorkingDirectory: "out", Timeout: "1m", MaximumOutputBytes: 1024}
	if _, err := d.ResolveEvidenceProducer(root, "p", "run-1"); err == nil {
		t.Fatal("escaping working directory symlink was accepted")
	}
}

func TestLoadAcceptsAssetTargetKind(t *testing.T) {
	body := strings.Replace(validDescriptor("search-hub", "search"), `"kinds":["scenario"]`, `"kinds":["asset"]`, 1)
	result := Load(LoadOptions{Paths: []string{writeDescriptor(t, "search-hub", body)}})
	if err := result.Err(); err != nil {
		t.Fatalf("asset target kind returned diagnostics: %v", err)
	}
	if got := result.Descriptors[0].Targets.EffectiveKinds(); len(got) != 1 || got[0] != "asset" {
		t.Fatalf("target kinds = %v, want [asset]", got)
	}
}

func TestLoadRejectsDescriptorWithoutTargetDeclaration(t *testing.T) {
	body := strings.Replace(validDescriptor("search-hub", "search"),
		`  "targets":{"kinds":["scenario"],"selection":"enumerate"},`+"\n", "", 1)
	result := Load(LoadOptions{Paths: []string{writeDescriptor(t, "search-hub", body)}})
	if !hasDiagnostic(result.Diagnostics, "missing_targets") {
		t.Fatalf("missing target declaration was accepted: %+v", result.Diagnostics)
	}
}

func TestLoadRejectsShortTargetKindExclusionReason(t *testing.T) {
	body := strings.Replace(validDescriptor("search-hub", "search"),
		`"targets":{"kinds":["scenario"],"selection":"enumerate"}`,
		`"targets":{"kinds":["scenario"],"selection":"enumerate","notApplicableKinds":[{"kind":"control-plane","reason":"not supported"}]}`, 1)
	result := Load(LoadOptions{Paths: []string{writeDescriptor(t, "search-hub", body)}})
	if !hasDiagnostic(result.Diagnostics, "short_target_kind_reason") {
		t.Fatalf("short not-applicable reason was accepted: %+v", result.Diagnostics)
	}
}

func TestLoadRejectsOverlappingTargetKindDeclaration(t *testing.T) {
	body := strings.Replace(validDescriptor("search-hub", "search"),
		`"targets":{"kinds":["scenario"],"selection":"enumerate"}`,
		`"targets":{"kinds":["scenario","control-plane"],"selection":"enumerate","notApplicableKinds":[{"kind":"control-plane","reason":"This is deliberately long enough to reach schema validation."}]}`, 1)
	result := Load(LoadOptions{Paths: []string{writeDescriptor(t, "search-hub", body)}})
	if !hasDiagnostic(result.Diagnostics, "overlapping_target_kind") {
		t.Fatalf("overlapping target declaration was accepted: %+v", result.Diagnostics)
	}
}

func TestLoadRejectsDescriptorErrors(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		want     string
		scenario string
	}{
		{
			name:     "missing required",
			body:     `{}`,
			want:     "missing_scenario",
			scenario: "search-hub",
		},
		{
			name:     "invalid enum",
			body:     strings.Replace(validDescriptor("search-hub", "search"), `"selection":"default_when_applicable"`, `"selection":"sometimes"`, 1),
			want:     "invalid_selection_policy",
			scenario: "search-hub",
		},
		{
			name:     "scenario mismatch",
			body:     validDescriptor("wrong", "search"),
			want:     "scenario_mismatch",
			scenario: "search-hub",
		},
		{
			name:     "invalid timeout",
			body:     strings.Replace(validDescriptor("search-hub", "search"), `"timeout":"120s"`, `"timeout":"soon"`, 1),
			want:     "invalid_timeout",
			scenario: "search-hub",
		},
		{
			name:     "unknown predicate rejected",
			body:     strings.Replace(validDescriptor("search-hub", "search"), `{"fileExists":".vrooli/search.json"}`, `{"unknown":"value"}`, 1),
			want:     "invalid_predicate",
			scenario: "search-hub",
		},
		{
			name:     "unknown host OS rejected",
			body:     strings.Replace(validDescriptor("search-hub", "search"), `{"fileExists":".vrooli/search.json"}`, `{"hostOS":"plan9"}`, 1),
			want:     "invalid_predicate_host_os",
			scenario: "search-hub",
		},
		{
			name:     "invalid embedded maturity",
			body:     strings.Replace(validDescriptor("search-hub", "search"), `"version":"2.0.0"`, `"version":""`, 1),
			want:     "invalid_maturity",
			scenario: "search-hub",
		},
		{
			name:     "missing docs path",
			body:     strings.Replace(validDescriptor("search-hub", "search"), `  "docs":{"path":"scenarios/test-genie/docs/phases/search/README.md"},`+"\n", "", 1),
			want:     "missing_docs_path",
			scenario: "search-hub",
		},
		{
			name: "invalid evidence kind",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"orderHint":100,`, `"orderHint":100,"evidenceKinds":["bad kind"],`, 1),
			want:     "invalid_evidence_kind",
			scenario: "search-hub",
		},
		{
			name: "any and all are mutually exclusive",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"applicability":{"default":"not_applicable","any":[{"fileExists":".vrooli/search.json"},{"serviceCapability":"search"}]}`,
				`"applicability":{"default":"not_applicable","any":[{"serviceTag":"search"}],"all":[{"hasAPI":true}]}`, 1),
			want: "ambiguous_applicability", scenario: "search-hub",
		},
		{
			name: "durable delivery requires execution",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"validation":{"contract":"scenario-validation/v1","includeExecution":true}`,
				`"validation":{"contract":"scenario-validation/v1","deliveryMode":"durable-run","runService":"scenario-validation/v1.DurableValidationRunService"}`, 1),
			want: "durable_delivery_requires_execution", scenario: "search-hub",
		},
		{
			name: "durable delivery rejects legacy execution switch",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"validation":{"contract":"scenario-validation/v1","includeExecution":true}`,
				`"validation":{"contract":"scenario-validation/v1","deliveryMode":"durable-run","execution":true,"includeExecution":true,"runService":"scenario-validation/v1.DurableValidationRunService"}`, 1),
			want: "durable_delivery_rejects_legacy_include_execution", scenario: "search-hub",
		},
		{
			name: "durable delivery requires generic run service",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"validation":{"contract":"scenario-validation/v1","includeExecution":true}`,
				`"validation":{"contract":"scenario-validation/v1","deliveryMode":"durable-run","execution":true}`, 1),
			want: "durable_delivery_requires_run_service", scenario: "search-hub",
		},
		{
			name: "static observational determinism is explicit diagnostic",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"source":"validation-provider",`, `"source":"validation-provider","runtimeClass":"static","determinism":{"default":"observational","reason":"reads a live service"},`, 1),
			want: "static_provider_declared_observational", scenario: "search-hub",
		},
		{
			name: "static boilerplate reason is rejected",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"source":"validation-provider",`, `"source":"validation-provider","runtimeClass":"static","determinism":{"default":"file-determined","inputs":["**/*.go"],"reason":"Provider inputs and external observations are not proven to be completely represented by a file digest."},`, 1),
			want: "boilerplate_determinism_reason", scenario: "search-hub",
		},
		// The rejection applies to EVERY runtime class. It used to fire for
		// "static" alone, which is why ten of the eleven observational
		// providers carried this exact sentence — and each one made its phase
		// permanently ineligible for the cache without anyone stating why.
		{
			name: "execution boilerplate reason is rejected",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"source":"validation-provider",`, `"source":"validation-provider","runtimeClass":"execution","determinism":{"default":"observational","reason":"Provider inputs and external observations are not proven to be completely represented by a file digest."},`, 1),
			want: "boilerplate_determinism_reason", scenario: "search-hub",
		},
		{
			name: "lifecycle boilerplate reason is rejected",
			body: strings.Replace(validDescriptor("search-hub", "search"),
				`"source":"validation-provider",`, `"source":"validation-provider","runtimeClass":"lifecycle","determinism":{"default":"observational","reason":"Provider inputs and external observations are not proven to be completely represented by a file digest."},`, 1),
			want: "boilerplate_determinism_reason", scenario: "search-hub",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writeDescriptor(t, tc.scenario, tc.body)
			result := Load(LoadOptions{Paths: []string{path}})
			if !hasDiagnostic(result.Diagnostics, tc.want) {
				t.Fatalf("diagnostics = %#v, want code %s", result.Diagnostics, tc.want)
			}
		})
	}
}

// TestLoadAcceptsConcreteObservation is the other half of the widened bar: an
// observational declaration that NAMES what it watches must pass. The rule
// exists to force analysis, not to ban observational providers.
func TestLoadAcceptsConcreteObservation(t *testing.T) {
	body := strings.Replace(validDescriptor("search-hub", "search"),
		`"source":"validation-provider",`,
		`"source":"validation-provider","runtimeClass":"execution","determinism":{"default":"observational","reason":"Findings depend on the OSV advisory database, which changes independently of any file in the scenario."},`, 1)
	path := writeDescriptor(t, "search-hub", body)
	result := Load(LoadOptions{Paths: []string{path}})
	if hasDiagnostic(result.Diagnostics, "boilerplate_determinism_reason") {
		t.Fatalf("a concrete named observation must be accepted: %#v", result.Diagnostics)
	}
}

func TestLoadRejectsUnknownRecommendedSkill(t *testing.T) {
	path := writeDescriptor(t, "search-hub", validDescriptor("search-hub", "search"))
	result := Load(LoadOptions{Paths: []string{path}, SkillIDs: map[string]struct{}{"ecosystem-fit": {}}})
	if !hasDiagnostic(result.Diagnostics, "unknown_recommended_skill") {
		t.Fatalf("diagnostics = %#v, want unknown_recommended_skill", result.Diagnostics)
	}
}

func TestLoadAcceptsKnownRecommendedSkill(t *testing.T) {
	path := writeDescriptor(t, "search-hub", validDescriptor("search-hub", "search"))
	result := Load(LoadOptions{Paths: []string{path}, SkillIDs: map[string]struct{}{"search": {}}})
	if err := result.Err(); err != nil {
		t.Fatalf("Load returned diagnostics: %v", err)
	}
}

func TestLoadRejectsDuplicatePhase(t *testing.T) {
	first := writeDescriptor(t, "search-hub", validDescriptor("search-hub", "search"))
	second := writeDescriptor(t, "other-health", validDescriptor("other-health", "search"))

	result := Load(LoadOptions{Paths: []string{first, second}})
	if !hasDiagnostic(result.Diagnostics, "duplicate_phase") {
		t.Fatalf("diagnostics = %#v, want duplicate_phase", result.Diagnostics)
	}
}

func TestLoadRejectsAmbiguousLineage(t *testing.T) {
	active := writeDescriptor(t, "search-hub", validDescriptor("search-hub", "search"))
	replacementBody := strings.Replace(validDescriptor("next-search", "next-search"),
		`"orderHint":100,`, `"orderHint":100,"aliases":["search"],"supersedes":["search-v0"],`, 1)
	replacement := writeDescriptor(t, "next-search", replacementBody)

	result := Load(LoadOptions{Paths: []string{active, replacement}})
	if !hasDiagnostic(result.Diagnostics, "lineage_active_phase_collision") {
		t.Fatalf("diagnostics = %#v, want lineage_active_phase_collision", result.Diagnostics)
	}
}

func TestLoadAcceptsExplicitRetiredLineageAndEvidenceKinds(t *testing.T) {
	body := strings.Replace(validDescriptor("next-search", "next-search"),
		`"orderHint":100,`, `"orderHint":100,"aliases":["legacy-search"],"supersedes":["search-v0"],"evidenceKinds":["findings.report","trace"],`, 1)
	path := writeDescriptor(t, "next-search", body)
	result := Load(LoadOptions{Paths: []string{path}})
	if err := result.Err(); err != nil {
		t.Fatalf("explicit lineage failed: %v", err)
	}
	got := result.Descriptors[0]
	if len(got.Aliases) != 1 || len(got.Supersedes) != 1 || len(got.EvidenceKinds) != 2 {
		t.Fatalf("lineage/evidence metadata = %+v", got)
	}
}

func TestLoadRejectsLeftoverMaturityJSON(t *testing.T) {
	path := writeDescriptor(t, "search-hub", validDescriptor("search-hub", "search"))
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "maturity.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	result := Load(LoadOptions{Paths: []string{path}})
	if !hasDiagnostic(result.Diagnostics, "leftover_maturity_json") {
		t.Fatalf("diagnostics = %#v, want leftover_maturity_json", result.Diagnostics)
	}
}

func TestRepositoryDescriptorsLoadWithoutRetiredMaturityFiles(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))
	result := Load(LoadOptions{RepoRoot: repoRoot})
	if err := result.Err(); err != nil {
		t.Fatalf("repository descriptors failed to load: %v", err)
	}
	if len(result.Descriptors) < 19 {
		t.Fatalf("repository descriptor count = %d, want at least 19 provider-backed phases", len(result.Descriptors))
	}
	for _, descriptor := range result.Descriptors {
		if strings.TrimSpace(descriptor.DisplayName) == "" {
			t.Fatalf("%s descriptor missing displayName", descriptor.Path)
		}
	}
	leftovers, err := filepath.Glob(filepath.Join(repoRoot, "scenarios", "*", ".vrooli", "maturity.json"))
	if err != nil {
		t.Fatalf("glob retired maturity specs: %v", err)
	}
	if len(leftovers) > 0 {
		t.Fatalf("retired maturity specs remain: %v", leftovers)
	}
}

func TestLoadRejectsFieldsForbiddenByDescriptorSchema(t *testing.T) {
	root := t.TempDir()
	schemaRoot := filepath.Join(filepath.Clean(filepath.Join("..", "..", "..", "..", "..", "..")), "scenarios", "test-genie", "schemas")
	schema, err := os.ReadFile(filepath.Join(schemaRoot, "test-genie-phase-descriptor.schema.json"))
	if err != nil {
		t.Fatalf("read descriptor schema: %v", err)
	}
	destinationSchema := filepath.Join(root, "scenarios", "test-genie", "schemas", "test-genie-phase-descriptor.schema.json")
	if err := os.MkdirAll(filepath.Dir(destinationSchema), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destinationSchema, schema, 0o644); err != nil {
		t.Fatal(err)
	}

	descriptorPath := filepath.Join(root, "scenarios", "search-hub", ".vrooli", "test-genie.json")
	if err := os.MkdirAll(filepath.Dir(descriptorPath), 0o755); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(validDescriptor("search-hub", "search"),
		`"displayName":"Search",`, `"displayName":"Search","unexpected":true,`, 1)
	body = strings.Replace(body, "{\n  \"schemaVersion\"", "{\n  \"$schema\":\"https://vrooli.dev/schemas/test-genie-phase-descriptor.schema.json\",\n  \"schemaVersion\"", 1)
	if err := os.WriteFile(descriptorPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	result := Load(LoadOptions{RepoRoot: root})
	if !hasDiagnostic(result.Diagnostics, "schema_validation_failed") {
		t.Fatalf("diagnostics = %#v, want schema_validation_failed", result.Diagnostics)
	}
}

func TestEvidenceProducingProvidersDeclareTypedKinds(t *testing.T) { // [REQ:TESTGENIE-TYPED-EVIDENCE-P0]
	repoRoot := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))
	result := Load(LoadOptions{RepoRoot: repoRoot})
	if err := result.Err(); err != nil {
		t.Fatalf("repository descriptors failed to load: %v", err)
	}
	want := map[string][]string{
		"ui-health":          {"screenshot", "visual.diff", "console", "network", "dom"},
		"workflow-health":    {"workflow.video", "trace"},
		"performance-health": {"command.output", "findings.report", "trace"},
		"unit-health":        {"command.output", "coverage.report", "findings.report"},
		"tidiness-manager":   {"findings.report"},
	}
	byScenario := make(map[string]Descriptor, len(result.Descriptors))
	for _, descriptor := range result.Descriptors {
		byScenario[descriptor.Scenario] = descriptor
	}
	for scenario, kinds := range want {
		descriptor, ok := byScenario[scenario]
		if !ok {
			t.Fatalf("missing %s descriptor", scenario)
		}
		declared := make(map[string]struct{}, len(descriptor.EvidenceKinds))
		for _, kind := range descriptor.EvidenceKinds {
			declared[kind] = struct{}{}
		}
		for _, kind := range kinds {
			if _, ok := declared[kind]; !ok {
				t.Errorf("%s evidenceKinds = %v, missing %q", scenario, descriptor.EvidenceKinds, kind)
			}
		}
	}
}

func writeDescriptor(t *testing.T, scenario, body string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", scenario, ".vrooli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "test-genie.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeSchemaFixtureDescriptors(t *testing.T, declarations map[string]string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(filepath.Join(repoRoot, "scenarios", "test-genie", "schemas", "test-genie-phase-descriptor.schema.json"))
	if err != nil {
		t.Fatalf("read canonical descriptor schema: %v", err)
	}
	schemaPath := filepath.Join(root, "scenarios", "test-genie", "schemas", "test-genie-phase-descriptor.schema.json")
	if err := os.MkdirAll(filepath.Dir(schemaPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(schemaPath, schema, 0o644); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for name, body := range declarations {
		scenario, filename, found := strings.Cut(name, "/")
		if !found {
			filename = "test-genie.json"
		}
		if filename == "" || filepath.Base(filename) != filename || !strings.HasSuffix(filename, ".json") {
			t.Fatalf("invalid fixture declaration name %q", name)
		}
		path := filepath.Join(root, "scenarios", scenario, ".vrooli", filename)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	return root, paths
}

func hasDiagnostic(diagnostics []Diagnostic, code string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == code {
			return true
		}
	}
	return false
}

func validDescriptor(scenario, phase string) string {
	return `{
  "schemaVersion":"1.0.0",
  "scenario":"` + scenario + `",
  "phase":"` + phase + `",
  "displayName":"Search",
  "description":"Validates search registration.",
  "source":"validation-provider",
  "orderHint":100,
  "timeout":"120s",
  "findingSource":"search",
  "validation":{"contract":"scenario-validation/v1","includeExecution":true},
  "targets":{"kinds":["scenario"],"selection":"enumerate"},
  "applicability":{"default":"not_applicable","any":[{"fileExists":".vrooli/search.json"},{"serviceCapability":"search"}]},
  "policy":{
    "selection":"default_when_applicable",
    "providerReadiness":"required_when_applicable",
    "providerLifecycle":"start_if_needed",
    "freshness":"require_live_contract",
    "resultGating":"gating",
    "unavailable":"fail"
  },
  "runnability":{"needsUI":false,"needsAPI":false,"requiredResources":[]},
  "docs":{"path":"scenarios/test-genie/docs/phases/search/README.md"},
  "maturity":{
    "version":"2.0.0",
    "capabilities":[{"id":"registration","label":"Search registration","levels":[{"id":"L0","name":"Missing","description":"Missing search registration.","entry_criteria":[],"exit_criteria":[]}]}],
    "findings":{
      "SEARCH_REGISTRATION_MISSING":{
        "capability_id":"registration",
        "local_level_impact":"L0",
        "global_impact":"capability_gap",
        "dimension":"operational-targets",
        "severity_default":"SEVERITY_ERROR",
        "recommended_skill_ids":["search"],
        "clean_requirement":"required",
        "fix_class":"manual",
        "reason":"Requires provider-specific judgment."
      }
    },
    "fallback":{"capability_id":"registration","local_level_impact":"L0","global_impact":"unknown","dimension":"operational-targets","severity_default":"SEVERITY_WARNING","clean_requirement":"advisory"}
  }
}`
}
