package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/agentcatalog"
	"github.com/vrooli/cli-core/agentcatalog/harness"
	"web-console/handlers/modelselection"
)

func TestRoleModelChoicesArePolicyDeclaredButAvailabilityUnknown(t *testing.T) {
	useRepoPolicy(t, "opencode", nil)

	got := (&Server{}).GetRoleModelChoices(t.Context(), "opencode", "local", "")
	if got.PolicyStatus != "ready" || got.Availability != "unknown" {
		t.Fatalf("expected policy-only choices, got status=%q availability=%q detail=%q", got.PolicyStatus, got.Availability, got.Detail)
	}
	var ollamaFound bool
	var paidChoiceFound bool
	for _, choice := range got.Choices {
		if choice.Source == "vrooli-credits" {
			paidChoiceFound = true
		}
		if choice.Source == "ollama" {
			ollamaFound = true
			if !strings.HasPrefix(choice.LaunchModel, "ollama/") {
				t.Fatalf("launch model %q did not bind declared source", choice.LaunchModel)
			}
		}
	}
	if !ollamaFound {
		t.Fatal("expected the resource-declared local Ollama choice")
	}
	if paidChoiceFound {
		t.Fatal("unqualified server must not advertise Vrooli-funded coding")
	}
}

func TestModelChoicesCarryOnlyOwnerDeclaredRouteAndLimitMetadata(t *testing.T) {
	useRepoPolicy(t, "opencode", nil)
	got := (&Server{}).GetRoleModelChoices(t.Context(), "opencode", "local", "")
	want := map[string]struct {
		kind  modelselection.RouteKind
		limit modelselection.LimitKind
	}{
		"ollama":      {modelselection.RouteKindLocal, modelselection.LimitKindNoMonetarySpend},
		"openrouter":  {modelselection.RouteKindOwnKey, modelselection.LimitKindNotReported},
		"opencode-go": {modelselection.RouteKindHosted, modelselection.LimitKindNotReported},
	}
	for source, expected := range want {
		found := false
		for _, choice := range got.Choices {
			if choice.Source != source {
				continue
			}
			found = true
			if choice.RouteKind != expected.kind || choice.ApplicableLimit.Kind != expected.limit {
				t.Fatalf("source %q metadata = %q/%q, want %q/%q", source, choice.RouteKind, choice.ApplicableLimit.Kind, expected.kind, expected.limit)
			}
			if expected.limit == modelselection.LimitKindNotReported && !choice.Metered && source == "openrouter" {
				t.Fatal("metered own-key route lost its metered declaration")
			}
		}
		if !found {
			t.Fatalf("resource-owned source %q missing from choices", source)
		}
	}
	unknownKind, unknownLimit := modelRouteMetadata(nil, "opaque-provider-id")
	if unknownKind != "" || unknownLimit.Kind != modelselection.LimitKindNotReported {
		t.Fatalf("unknown source metadata was inferred: %q/%+v", unknownKind, unknownLimit)
	}
}

func TestQualifiedPaidCodingChoiceIsApplicationOwnedAndFixed(t *testing.T) {
	root := t.TempDir()
	policyDir := filepath.Join(root, "resources", "opencode")
	if err := os.MkdirAll(policyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	policy, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", "opencode", "model-policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(policyDir, "model-policy.json"), policy, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_RESOURCE_ROOT", root)

	got := paidCodingAuthorityFixture(t).GetAccountRoleModelChoices(t.Context(), "opencode", "local", "", "account")
	for _, choice := range got.Choices {
		if choice.Source == "vrooli-credits" {
			if choice.Model != "coding" || choice.LaunchModel != "coding" || choice.SourceLabel != "Vrooli credits" {
				t.Fatalf("paid model must remain fixed to the qualified account-bound route: %+v", choice)
			}
			if (choice.ContextWindowTokens > 0 && choice.ContextWindowSource != harness.WindowSourceOpenCodeModelsCache) ||
				(choice.ContextWindowTokens == 0 && choice.ContextWindowSource != "") {
				t.Errorf("unexpected OpenCode window source: %+v", choice)
			}
			if len(choice.ContextLimitTokens) != 0 {
				t.Fatalf("an authority window without a reader provenance must remain unknown: %+v", choice)
			}
			if choice.RouteKind != modelselection.RouteKindVrooliCredit || choice.ApplicableLimit.Kind != modelselection.LimitKindSelectableCredits || choice.ApplicableLimit.MaxValue != 25_000_000 || choice.ApplicableLimit.DefaultValue != 5_000_000 || !slices.Equal(choice.ApplicableLimit.Options, []int64{2_000_000, 5_000_000, 10_000_000, 25_000_000}) || choice.ApplicableLimit.DisplayMultiplier != 0.001 {
				t.Fatalf("LPBS route and enforced cap options must be explicit: %+v", choice)
			}
			return
		}
	}
	t.Fatal("qualified local OpenCode policy did not advertise the application-owned paid route")
}

func TestOpenCodeCuratedCatalogUsesLongerStalenessBudget(t *testing.T) {
	useRepoPolicy(t, "opencode", func(doc map[string]any) {
		doc["provenance"].(map[string]any)["observed_at"] = time.Now().UTC().AddDate(0, 0, -100).Format("2006-01-02")
	})
	got := (&Server{}).GetRoleModelChoices(t.Context(), "opencode", "local", "")
	if got.CatalogStale || got.PolicyStatus != "ready" {
		t.Fatalf("a hand-curated catalog within its declared budget must stay fresh: %+v", got)
	}
}

func TestRoleModelChoicesExposeStalePolicyAndRejectRemoteCatalogGuess(t *testing.T) {
	root := t.TempDir()
	policyDir := filepath.Join(root, "resources", "opencode")
	if err := os.MkdirAll(policyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	policy, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", "opencode", "model-policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(policy, &doc); err != nil {
		t.Fatal(err)
	}
	provenance := doc["provenance"].(map[string]any)
	provenance["observed_at"] = "2025-01-01"
	policy, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(policyDir, "model-policy.json"), policy, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_RESOURCE_ROOT", root)

	stale := (&Server{}).GetRoleModelChoices(t.Context(), "opencode", "local", "")
	if stale.PolicyStatus != "stale" || stale.Availability != "unknown" || len(stale.Choices) == 0 {
		t.Fatalf("stale policy evidence was lost: %+v", stale)
	}
	if !stale.CatalogStale || stale.ModelFlag == "" {
		t.Fatalf("a stale list must warn and keep its choices launchable: %+v", stale)
	}
	remote := (&Server{}).GetRoleModelChoices(t.Context(), "opencode", "remote:one", "")
	if remote.PolicyStatus != "unsupported" || len(remote.Choices) != 0 {
		t.Fatalf("remote target should not inherit local choices: %+v", remote)
	}
}

func TestOpenCodeOffersEveryHostedProviderModelItsResourceDeclares(t *testing.T) {
	useRepoPolicy(t, "opencode", nil)
	result := (&Server{}).GetRoleModelChoices(t.Context(), "opencode", "local", "")
	offered := map[string]string{}
	for _, choice := range result.Choices {
		offered[choice.LaunchModel] = choice.DisplayName
	}
	rawAliases, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", "opencode", "model-policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var aliasDoc struct {
		ModelAliases map[string]struct {
			DisplayName string `json:"display_name"`
		} `json:"model_aliases"`
	}
	if err := json.Unmarshal(rawAliases, &aliasDoc); err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"abliteration", "orcarouter"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", provider, "model-policy.json"))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Models map[string]struct {
				DisplayName  string   `json:"display_name"`
				Endpoints    []string `json:"endpoints"`
				Capabilities []string `json:"capabilities"`
			} `json:"models"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		for model, meta := range doc.Models {
			if !slices.Contains(meta.Endpoints, "chat") && !slices.Contains(meta.Capabilities, "chat") {
				continue
			}
			launchModel := provider + "/" + model
			displayName, ok := offered[launchModel]
			if !ok {
				t.Errorf("%s is declared but not offered by the OpenCode launcher", launchModel)
				continue
			}
			if meta.DisplayName != "" && displayName != meta.DisplayName {
				t.Errorf("%s label = %q, provider name = %q", launchModel, displayName, meta.DisplayName)
			}
			if aliasDoc.ModelAliases[launchModel].DisplayName == "" {
				t.Errorf("%s has no display name in the launcher aliases", launchModel)
			}
		}
	}
}

func TestOpenCodeUsesProviderDisplayNames(t *testing.T) {
	// Provider catalogs rotate. Check the names of the current launchable
	// models instead of retaining a second, eventually stale list of IDs.
	want := map[string]string{}
	useRepoPolicy(t, "opencode", func(doc map[string]any) {
		for _, raw := range doc["model_aliases"].(map[string]any) {
			alias := raw.(map[string]any)
			name, _ := alias["display_name"].(string)
			if name != "" {
				want[alias["canonical_model"].(string)] = name
			}
		}
	})
	result := (&Server{}).GetRoleModelChoices(t.Context(), "opencode", "local", "")
	seen := map[string]bool{}
	for _, choice := range result.Choices {
		name, ok := want[choice.LaunchModel]
		if !ok {
			continue
		}
		seen[choice.Source] = true
		if choice.DisplayName != name {
			t.Errorf("%s label = %q, want provider name %q", choice.LaunchModel, choice.DisplayName, name)
		}
	}
	for _, provider := range []string{"abliteration", "openrouter", "opencode-go", "orcarouter", "ollama"} {
		if !seen[provider] {
			t.Errorf("no named model offered for %s", provider)
		}
	}
}

func TestSafeNativeModelArgRejectsShellSyntax(t *testing.T) {
	for _, model := range []string{"provider/model-v2:12b", "gemma4:12b"} {
		if !safeNativeModelArg.MatchString(model) {
			t.Errorf("safe model id %q was rejected", model)
		}
	}
	for _, model := range []string{"model;touch /tmp/pwned", "model$(id)", "model with spaces", "--flag"} {
		if safeNativeModelArg.MatchString(model) {
			t.Errorf("unsafe model id %q was accepted", model)
		}
	}
}

func TestModelSelectionDescriptorsDoNotAdvertiseUnqualifiedVrooliFunding(t *testing.T) {
	supported := 0
	for _, descriptor := range harness.Builtin().All() {
		if descriptor.Features.ModelSelection == nil {
			continue
		}
		supported++
		if slices.Contains(descriptor.Features.ModelSelection.Sources, "vrooli-credits") {
			t.Errorf("%q exposes Vrooli-funded model choices before coding execution and accounting are qualified", descriptor.Resource)
		}
	}
	if supported != 3 {
		t.Fatalf("expected codex, claude-code and opencode to have a native model mapping, got %d", supported)
	}
}

// useRepoPolicy points the resource root at a copy of one resource's real policy,
// edited as a generic document so a test states only what it changes.
func useRepoPolicy(t *testing.T, resource string, edit func(map[string]any)) {
	t.Helper()
	policy, err := os.ReadFile(filepath.Join("..", "..", "..", "resources", resource, "model-policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(policy, &doc); err != nil {
		t.Fatal(err)
	}
	doc["provenance"].(map[string]any)["observed_at"] = time.Now().UTC().Format("2006-01-02")
	if edit != nil {
		edit(doc)
	}
	if policy, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "resources", resource)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "model-policy.json"), policy, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_RESOURCE_ROOT", root)
}

func choiceNamed(t *testing.T, result modelselection.Result, model string) modelselection.Choice {
	t.Helper()
	for _, choice := range result.Choices {
		if choice.LaunchModel == model {
			return choice
		}
	}
	t.Fatalf("no choice %q in %+v", model, result.Choices)
	return modelselection.Choice{}
}

func TestClaudeChoicesOfferOnlyLimitsTheReportedWindowAllows(t *testing.T) {
	useRepoPolicy(t, "claude-code", nil)
	windows := filepath.Join(t.TempDir(), "windows.json")
	t.Setenv(harness.ModelWindowsEnv, windows)

	unknown := choiceNamed(t, (&Server{}).GetRoleModelChoices(t.Context(), "claude", "local", ""), "sonnet")
	if unknown.ContextWindowTokens != 0 || unknown.ContextWindowSource != "" || !slices.Equal(unknown.ContextLimitTokens, []int64{1000000, 900000, 800000, 700000, 600000, 500000, 400000, 300000, 200000, 150000, 100000}) {
		t.Fatalf("an unknown window is stated as zero and offers what Claude accepts: %+v", unknown)
	}
	for _, tc := range []struct {
		tokens int64
		want   []int64
	}{
		{1000000, []int64{1000000, 900000, 800000, 700000, 600000, 500000, 400000, 300000, 200000, 150000, 100000}},
		{200000, []int64{200000, 150000, 100000}},
		{120000, []int64{100000}}, {99999, nil},
	} {
		if err := harness.RecordModelWindow(windows, "claude-sonnet-5-5", tc.tokens, time.Now()); err != nil {
			t.Fatal(err)
		}
		got := choiceNamed(t, (&Server{}).GetRoleModelChoices(t.Context(), "claude", "local", ""), "sonnet")
		if got.ContextWindowTokens != tc.tokens || got.ContextWindowSource != harness.WindowSourceClaudeStatusline || !slices.Equal(got.ContextLimitTokens, tc.want) {
			t.Fatalf("window %d: got %+v, want limits %v", tc.tokens, got, tc.want)
		}
	}
}

func TestCodexChoicesReadWindowsThroughTheSharedPackage(t *testing.T) {
	useRepoPolicy(t, "codex", nil)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	for _, tc := range []struct {
		window int64
		limits []int64
	}{
		{500000, []int64{500000, 400000, 300000, 200000, 150000, 100000}},
		{272000, []int64{200000, 150000, 100000}},
	} {
		cache := fmt.Sprintf(`{"models":[{"slug":"gpt-6.1-terra","context_window":%d}]}`, tc.window)
		if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(cache), 0o600); err != nil {
			t.Fatal(err)
		}
		got := choiceNamed(t, (&Server{}).GetRoleModelChoices(t.Context(), "codex", "local", ""), "gpt-6.1-terra")
		if got.ContextWindowTokens != tc.window || got.ContextWindowSource != harness.WindowSourceCodexModelsCache || !slices.Equal(got.ContextLimitTokens, tc.limits) {
			t.Errorf("window %d: got %+v", tc.window, got)
		}
		if got.Metered {
			t.Errorf("%s bills through a subscription", got.Model)
		}
	}
}

func TestProviderPoliciesExposeEconomicsWithoutConflatingAllowanceAndPrice(t *testing.T) {
	useRepoPolicy(t, "codex", nil)
	got := choiceNamed(t, (&Server{}).GetRoleModelChoices(t.Context(), "codex", "local", ""), "gpt-6.3-astra")
	if got.Economics == nil || got.Economics.SubscriptionAllowanceFactor == nil || *got.Economics.SubscriptionAllowanceFactor != 3 || got.Economics.InputPricePerMillionUSD != nil || got.Economics.OutputPricePerMillionUSD != nil {
		t.Fatalf("Codex allowance was conflated with API price: %+v", got.Economics)
	}

	useRepoPolicy(t, "opencode", nil)
	flash := choiceNamed(t, (&Server{}).GetRoleModelChoices(t.Context(), "opencode", "local", ""), "openrouter/deepseek/deepseek-v4.1-flash-1214")
	if flash.Economics == nil || flash.Economics.InputPricePerMillionUSD == nil || *flash.Economics.InputPricePerMillionUSD != 0.018 || flash.Economics.OutputPricePerMillionUSD == nil || *flash.Economics.OutputPricePerMillionUSD != 0.45 || flash.Economics.SubscriptionAllowanceFactor != nil {
		t.Fatalf("OpenRouter price facts were not preserved as metered economics: %+v", flash.Economics)
	}
}

func TestHarnessWithoutContextLimitGetsNoLimitsAndMeteredChoicesAreMarked(t *testing.T) {
	useRepoPolicy(t, "opencode", nil)
	result := paidCodingAuthorityFixture(t).GetAccountRoleModelChoices(t.Context(), "opencode", "local", "", "account")
	if result.CatalogStale || result.PolicyStatus != "ready" {
		t.Fatalf("a fresh list must not read as stale: %+v", result)
	}
	metered := map[string]bool{}
	for _, choice := range result.Choices {
		if (choice.ContextWindowTokens > 0 && choice.ContextWindowSource != harness.WindowSourceOpenCodeModelsCache) ||
			(choice.ContextWindowTokens == 0 && choice.ContextWindowSource != "") {
			t.Errorf("unexpected OpenCode window source: %+v", choice)
		}
		if len(choice.ContextLimitTokens) != 0 {
			t.Errorf("%s offered a limit OpenCode cannot honour: %+v", choice.Model, choice)
		}
		metered[choice.Source] = choice.Metered
	}
	if !metered["vrooli-credits"] || !metered["openrouter"] || metered["ollama"] {
		t.Fatalf("metered by source: %v", metered)
	}
}

func TestFourHarnessModelChoiceSurfacesNeverClaimAnUnverifiedWindowSource(t *testing.T) {
	for _, tc := range []struct{ agentID, resource string }{
		{"claude", "claude-code"},
		{"codex", "codex"},
		{"grok", "grok"},
		{"opencode", "opencode"},
	} {
		t.Run(tc.agentID, func(t *testing.T) {
			useRepoPolicy(t, tc.resource, nil)
			t.Setenv(harness.ModelWindowsEnv, filepath.Join(t.TempDir(), "windows.json"))
			t.Setenv("CODEX_HOME", t.TempDir())
			result := (&Server{}).GetRoleModelChoices(t.Context(), tc.agentID, "local", "")
			descriptor, ok := harness.Active().ByID(tc.agentID)
			if !ok {
				t.Fatalf("missing descriptor for %s", tc.agentID)
			}
			wantStatus := "ready"
			if tc.agentID == "grok" {
				wantStatus = "unsupported"
			}
			if result.PolicyStatus != wantStatus {
				t.Fatalf("policy status = %q, want %q: %+v", result.PolicyStatus, wantStatus, result)
			}
			if tc.agentID != "grok" && len(result.Choices) == 0 {
				t.Fatal("supported model-choice API returned no choices")
			}
			for _, choice := range result.Choices {
				if descriptor.Features.ContextLimit == nil && len(choice.ContextLimitTokens) != 0 {
					t.Errorf("%s claims compactability without a harness-declared launch mechanism: %+v", choice.Model, choice.ContextLimitTokens)
				}
				if choice.ContextWindowTokens > 0 && choice.ContextWindowSource == "" {
					t.Errorf("%s claims %d tokens without a reader source: %+v", choice.Model, choice.ContextWindowTokens, choice)
				}
				if choice.ContextWindowTokens <= 0 && choice.ContextWindowSource != "" {
					t.Errorf("%s names source %q without a known window", choice.Model, choice.ContextWindowSource)
				}
			}
		})
	}
}

func TestBuiltinHarnessContextLimitAndWindowReaderDeclarationMatrix(t *testing.T) {
	cases := []struct {
		id, windowSource, limitKind, limitKey string
		modelSources                          []string
	}{
		{"agy", "", "", "", nil},
		{"claude", harness.WindowSourceClaudeStatusline, harness.ContextLimitEnv, "CLAUDE_CODE_AUTO_COMPACT_WINDOW", []string{"claude-subscription"}},
		{"codex", harness.WindowSourceCodexModelsCache, harness.ContextLimitArg, "model_auto_compact_token_limit", []string{"codex-subscription"}},
		{"opencode", harness.WindowSourceOpenCodeModelsCache, "", "", []string{"opencode-go", "openrouter", "ollama", "orcarouter", "abliteration", "subq"}},
		{"grok", "", "", "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			d, ok := harness.Active().ByID(tc.id)
			if !ok {
				t.Fatal("missing harness descriptor")
			}
			if d.Features.ContextWindowSource != tc.windowSource {
				t.Fatalf("window reader = %q, want %q", d.Features.ContextWindowSource, tc.windowSource)
			}
			if tc.limitKind == "" {
				if d.Features.ContextLimit != nil {
					t.Fatalf("unexpected compactability declaration: %+v", d.Features.ContextLimit)
				}
			} else if d.Features.ContextLimit == nil || d.Features.ContextLimit.Kind != tc.limitKind || d.Features.ContextLimit.Key != tc.limitKey {
				t.Fatalf("compactability = %+v, want %s %s", d.Features.ContextLimit, tc.limitKind, tc.limitKey)
			}
			var sources []string
			if d.Features.ModelSelection != nil {
				sources = d.Features.ModelSelection.Sources
			}
			if !slices.Equal(sources, tc.modelSources) {
				t.Fatalf("model authority sources = %v, want %v", sources, tc.modelSources)
			}
		})
	}
}

func TestShippedClaudeCatalogNamesTheCurrentModels(t *testing.T) {
	useRepoPolicy(t, "claude-code", nil)
	policy, err := os.ReadFile(filepath.Join(os.Getenv("VROOLI_RESOURCE_ROOT"), "resources", "claude-code", "model-policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		ModelAliases map[string]struct {
			CanonicalModel string `json:"canonical_model"`
		} `json:"model_aliases"`
	}
	if err := json.Unmarshal(policy, &doc); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-fable-5-2"} {
		if doc.ModelAliases[model].CanonicalModel != "anthropic/"+model {
			t.Errorf("%s is missing from the policy", model)
		}
	}
}

func TestClaudeChoicesOfferEveryCatalogModelOnceWithTheDefaultMarkedOnce(t *testing.T) {
	useRepoPolicy(t, "claude-code", nil)
	result := (&Server{}).GetRoleModelChoices(t.Context(), "claude", "local", "")
	names := map[string]string{}
	defaults := 0
	for _, choice := range result.Choices {
		if choice.Source != "claude-subscription" {
			t.Errorf("claude offers only its declared sources, got %+v", choice)
		}
		if prior, dup := names[choice.DisplayName]; dup {
			t.Fatalf("%q offered twice: %s and %s", choice.DisplayName, prior, choice.Model)
		}
		names[choice.DisplayName] = choice.Model
		if choice.IsDefault {
			defaults++
		}
		if choice.Metered {
			t.Errorf("%s bills through a subscription, so it is not metered", choice.DisplayName)
		}
	}
	if defaults != 1 || !result.Choices[0].IsDefault {
		t.Fatalf("the default comes first and exactly once: %+v", result.Choices)
	}
	for name, model := range map[string]string{
		"Sonnet 5.5": "sonnet",
		"Opus 5.5":   "opus",
		"Fable 5.2":  "fable",
		"Fable 5.1":  "claude-fable-5-1",
		"Haiku 5.5":  "haiku",
	} {
		if names[name] != model {
			t.Errorf("%s is %q, want %q; got %v", name, names[name], model, names)
		}
	}
}

func TestCodexChoicesLeaveOutExcludedModels(t *testing.T) {
	useRepoPolicy(t, "codex", nil)
	result := (&Server{}).GetRoleModelChoices(t.Context(), "codex", "local", "")
	got := map[string]bool{}
	for _, choice := range result.Choices {
		got[choice.Model] = true
		if choice.DisplayName == "" || choice.DisplayName == choice.Model {
			t.Errorf("%s has no friendly name: %q", choice.Model, choice.DisplayName)
		}
	}
	for _, excluded := range []string{"gpt-6-astra", "gpt-6.2-astra", "gpt-6.1-sol", "gpt-6-sol", "gpt-5.5", "gpt-5.6-luna", "gpt-5.6-sol", "gpt-5.6-terra", "codex-auto-review", "gpt-reserve"} {
		if got[excluded] {
			t.Errorf("%s is excluded and must not be offered", excluded)
		}
	}
	// gpt-6.2-sol is restricted to the fallback role, so a launcher does not offer it.
	if got["gpt-6.2-sol"] {
		t.Error("gpt-6.2-sol is restricted and must not be offered")
	}
	for _, offered := range []string{"gpt-6.1-terra", "gpt-6-luna"} {
		if !got[offered] {
			t.Errorf("%s should be offered, got %v", offered, got)
		}
	}
}

func TestChoicesSayWhenACommandIsTheOperatorsOwn(t *testing.T) {
	useRepoPolicy(t, "claude-code", nil)
	s := &Server{}
	if !s.GetRoleModelChoices(t.Context(), "claude", "local", "my-wrapper claude").CommandLiteral {
		t.Error("a wrapper must be reported literal")
	}
	if s.GetRoleModelChoices(t.Context(), "claude", "local", "claude --dangerously-skip-permissions").CommandLiteral {
		t.Error("a plain start takes settings")
	}
}

func TestClaudeChoicesOrderByTierThenNewest(t *testing.T) {
	useRepoPolicy(t, "claude-code", nil)
	var got []string
	for _, choice := range (&Server{}).GetRoleModelChoices(t.Context(), "claude", "local", "").Choices {
		got = append(got, choice.DisplayName)
	}
	want := []string{"Fable 5.2", "Fable 5.1", "Fable 5", "Opus 5.5", "Opus 5", "Sonnet 5.5", "Sonnet 5", "Haiku 5.5", "Haiku 4.5"}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestSplitModelName(t *testing.T) {
	for name, want := range map[string]struct {
		family  string
		version []int
	}{
		"Opus 5.5":            {"Opus", []int{5, 5}},
		"DeepSeek V4.1 Flash": {"DeepSeek", []int{4, 1}},
		"Grok Build":          {"Grok Build", nil},
	} {
		family, version := splitModelName(name)
		if family != want.family || !slices.Equal(version, want.version) {
			t.Errorf("%s: %q %v", name, family, version)
		}
	}
}

func TestModelDisplayNames(t *testing.T) {
	catalog := agentcatalog.CodingRoleCatalog{ModelAliases: map[string]agentcatalog.ModelAlias{
		"haiku":    {CanonicalModel: "anthropic/claude-haiku-4-5-20251001"},
		"friendly": {CanonicalModel: "vendor/internal-id", DisplayName: "Provider Friendly Name"},
	}}
	for model, want := range map[string]string{
		"friendly":      "Provider Friendly Name",
		"haiku":         "Haiku 4.5",
		"gpt-6.1-terra": "GPT 6.1 Terra",
		"openrouter/deepseek/deepseek-v4.1-flash": "DeepSeek V4.1 Flash",
		"opencode-go/mimo-v2.5":                   "MiMo V2.5",
		"gemma4:12b":                              "Gemma4 12b",
		"default":                                 "Default",
		"grok-build":                              "Grok Build",
	} {
		if got := modelDisplayName(catalog, model); got != want {
			t.Errorf("%s = %q, want %q", model, got, want)
		}
	}
}
