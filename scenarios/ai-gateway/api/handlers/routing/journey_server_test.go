package routing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"ai-gateway/internal/catalog"
	internalrouting "ai-gateway/internal/routing"

	"github.com/gorilla/mux"
	"github.com/vrooli/ai-provider-go/policy"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/servicetoken"
	_ "modernc.org/sqlite"
)

// This helper serves the production Gateway router, SQL plan/receipt stores
// and executor. The router upstream and labelled approval are test fixtures.
func TestJourneyGatewayServer(t *testing.T) {
	upstream := os.Getenv("VROOLI_JOURNEY_UPSTREAM")
	if upstream == "" {
		t.Skip("helper invoked by LPBS journey runner")
	}
	db, err := sql.Open("sqlite", os.Getenv("VROOLI_JOURNEY_GATEWAY_DB"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(internalrouting.Schema()); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("VROOLI_JOURNEY_MULTI_SUPPLIER") == "1" {
		serveJourneyMultiSupplierFixture(t, db, upstream)
		return
	}
	// A real supplier must have a real Hub decision. Never overlay fixture
	// approvals on the operator's catalog.
	if os.Getenv("VROOLI_JOURNEY_REAL_DECISIONS") == "1" {
		if os.Getenv("VROOLI_JOURNEY_FIXTURE_HUB") == "1" {
			t.Fatal("real supplier decisions cannot be combined with the isolated fixture Hub")
		}
		root, err := filepath.Abs("../../../../..")
		if err != nil {
			t.Fatal(err)
		}
		source := internalrouting.ResourcePolicySource{Root: root, Hub: internalrouting.NewDefaultProviderDecisionHubClient()}
		serveJourneyGateway(t, db, source)
		return
	}
	if os.Getenv("VROOLI_JOURNEY_EMBEDDED_CATALOG_ONLY") == "1" {
		// Exercise the packaged provider declarations with no synthetic route
		// or decision overlay. The LPBS chooser should remain empty and fail
		// closed while the embedded or artifact-extracted candidate catalog is
		// present. The optional file path is supplied only by the scenario-to-
		// cloud AC2 artifact integration journey.
		source := internalrouting.NewPackagedResourcePolicySource(nil)
		if catalogPath := os.Getenv("VROOLI_JOURNEY_PACKAGED_CATALOG_FILE"); catalogPath != "" {
			catalogBytes, err := os.ReadFile(catalogPath)
			if err != nil {
				t.Fatalf("read provider catalog extracted from production artifact: %v", err)
			}
			var packaged catalog.Bundle
			if err := json.Unmarshal(catalogBytes, &packaged); err != nil {
				t.Fatalf("decode provider catalog extracted from production artifact: %v", err)
			}
			source = internalrouting.ResourcePolicySource{Catalog: &packaged}
		}
		snapshot, err := source.Snapshot(context.Background(), "ac2-embedded-catalog-only")
		if err != nil {
			t.Fatalf("load packaged supplier catalog into production policy source: %v", err)
		}
		candidateIDs := journeyAC2CandidateIDs(t)
		candidateSet := make(map[string]bool, len(candidateIDs))
		for _, id := range candidateIDs {
			candidateSet[id] = true
		}
		seenCandidates := make(map[string]bool, len(candidateIDs))
		modelRecords := 0
		for _, record := range snapshot.Records {
			if !candidateSet[record.Supplier] {
				continue
			}
			seenCandidates[record.Supplier] = true
			modelRecords += len(record.Models)
			if record.Terms.Review.Status != "proposed" {
				t.Errorf("packaged candidate %q status = %q; want proposal-only", record.Supplier, record.Terms.Review.Status)
			}
		}
		if len(seenCandidates) != 19 || modelRecords != 78 || len(snapshot.Routes) != 0 || len(snapshot.Agreements) != 0 {
			t.Fatalf("packaged candidate snapshot = %d providers, %d model records, %d routes, %d agreements; want 19/78/0/0", len(seenCandidates), modelRecords, len(snapshot.Routes), len(snapshot.Agreements))
		}
		serveJourneyGateway(t, db, source)
		return
	}
	supplier := "fixture-router"
	if value := os.Getenv("VROOLI_JOURNEY_SUPPLIER"); value != "" {
		supplier = value
	}
	terms := policy.ProviderTerms{PlanRules: []policy.PlanRule{{Plan: "fixture", AccessTier: policy.AccessTierGrant, UseClasses: map[policy.UseClass]policy.Permission{policy.UseBoundedFeature: policy.PermissionAllowed, policy.UseInApp: policy.PermissionAllowed, policy.UseHarnessAccess: policy.PermissionAllowed}}}, Evidence: policy.Evidence{URL: "https://fixture.invalid/terms"}, Review: policy.Review{Status: policy.ReviewApproved, DecisionRef: "fixture-human-approved"}, EffectiveFrom: "2026-01-01", ExpiresAt: "2030-01-01", OnExpiry: "deny", Downstream: policy.DownstreamRules{DataCollection: "deny", PinnedHosts: []string{"fixture-host"}}}
	if os.Getenv("VROOLI_JOURNEY_RULE_STATUS") == "proposed" {
		terms.Review.Status = policy.ReviewProposed
	}
	allowed := true
	agreement, err := policy.NewVerifiedAgreement(policy.Agreement{Supplier: supplier, Models: []string{"fixture-model"}, UseClasses: []policy.UseClass{policy.UseHarnessAccess}, DecisionRef: "fixture-human-approved", Trust: policy.TrustDecision{CustomerCodeAllowed: &allowed, DecisionRef: "fixture-human-approved"}}, func(ref string) bool { return ref == "fixture-human-approved" })
	if err != nil {
		t.Fatal(err)
	}
	routes := []policy.Route{{ID: "fixture-route", Supplier: supplier, Plan: "fixture", Model: "fixture-model", Endpoint: "chat", Profile: "balanced", QuoteRef: "fixture-price", QuotedCredits: 1000, StreamQuote: policy.StreamQuote{MaxInputBytes: 1 << 20, MaxOutputTokens: 65536, MaxCostMicros: 2, TokenLimitField: "max_tokens"}}}
	for _, harness := range []string{"opencode", "codex", "claude-code", "grok", "antigravity"} {
		route := routes[0]
		route.ID += "-" + harness
		route.Harness = harness
		routes = append(routes, route)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "resources", supplier)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	models := map[string]policy.Model{}
	modelRules := map[string]policy.ModelRule{}
	if os.Getenv("VROOLI_JOURNEY_DENY_MODEL_LICENCE") == "1" {
		commercial := false
		models["fixture-model"] = policy.Model{Licence: &policy.ModelLicence{ID: "fixture-restricted", CommercialUse: &commercial}}
		modelRules["fixture-model"] = policy.ModelRule{LicenceCommercialUse: &commercial}
	}
	ruleDigest, err := policy.ProviderRuleDigest(supplier, terms, modelRules)
	if err != nil {
		t.Fatal(err)
	}
	agreementDigest, err := policy.ProviderAgreementDigest(agreement)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	identityKind := "verified_human"
	if os.Getenv("VROOLI_JOURNEY_DECISION_ACTOR") == "agent" {
		identityKind = "agent"
	}
	decisions := map[string]policy.ProviderDecisionReceipt{}
	addDecision := func(ref, digest, scope string) {
		decisions[scope+"|"+ref+"|"+digest] = policy.ProviderDecisionReceipt{Source: "ai-gateway", EventType: policy.ProviderDecisionEventType, Requester: ref, EventID: ref, CanonicalTermsSHA256: digest, Scope: scope, State: "answered", Answer: "approve", AnsweredByIdentityKind: identityKind, AnsweredByIdentitySource: "immutable-fixture", CreatedAt: now.Add(-time.Hour).Format(time.RFC3339Nano), AnsweredAt: now.Add(-time.Minute).Format(time.RFC3339Nano), Deadline: now.Add(time.Hour).Format(time.RFC3339Nano)}
	}
	for scope, digest := range map[string]string{policy.ProviderDecisionScopeRule: ruleDigest, policy.ProviderDecisionScopeAgreement: agreementDigest} {
		addDecision("fixture-human-approved", digest, scope)
	}
	for _, harness := range []string{"opencode", "codex", "claude-code", "grok", "antigravity"} {
		launcherAllowed := harness != "claude-code" || os.Getenv("VROOLI_JOURNEY_CLAUDE_CREDITS") == "1"
		if harness == "antigravity" {
			launcherAllowed = os.Getenv("VROOLI_JOURNEY_ANTIGRAVITY_CREDITS") == "1"
		}
		source := policy.HarnessBillingSource{ID: "vrooli-credits", LauncherConfigAllowed: &launcherAllowed, CustomerConfigAllowed: policy.PermissionAllowed, Review: policy.Review{Status: policy.ReviewApproved, DecisionRef: "fixture-harness-" + harness}}
		digest, err := policy.HarnessBillingSourceDigest(harness, source)
		if err != nil {
			t.Fatal(err)
		}
		addDecision(source.Review.DecisionRef, digest, policy.ProviderDecisionScopeRule)
		if os.Getenv("VROOLI_JOURNEY_HARNESS_DENIED") == harness {
			source.Review.Status = policy.ReviewPending
		}
		path := filepath.Join(root, "resources", harness)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(map[string]any{"billing": map[string]any{"sources": []policy.HarnessBillingSource{source}}})
		if err := os.WriteFile(filepath.Join(path, "model-policy.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("VROOLI_JOURNEY_CHANGED_CLAUSE") == "1" {
		terms.PlanRules[0].Clause = "changed after approval"
	}
	catalog := map[string]any{"provider": map[string]any{"id": supplier, "terms": terms, "hosted_routes": routes, "agreements": []policy.Agreement{agreement}}, "models": models}
	encoded, _ := json.Marshal(catalog)
	if err := os.WriteFile(filepath.Join(dir, "model-policy.json"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	encoded, _ = json.Marshal(map[string]any{"endpoint": upstream + "/models"})
	if err := os.WriteFile(filepath.Join(dir, "resource.json"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	source := internalrouting.ResourcePolicySource{Root: root, VerifyDecision: func(_ context.Context, ref, digest, scope string) bool {
		expected := policy.ProviderDecisionReceipt{Source: "ai-gateway", EventType: policy.ProviderDecisionEventType, Requester: ref, CanonicalTermsSHA256: digest, Scope: scope}
		return policy.VerifyProviderDecisionReceipt(expected, decisions[scope+"|"+ref+"|"+digest], time.Now()) == nil
	}}
	if os.Getenv("VROOLI_JOURNEY_FIXTURE_HUB") == "1" {
		source = internalrouting.ResourcePolicySource{Root: root, Hub: journeyDecisionHub(t, decisions)}
	}
	serveJourneyGateway(t, db, source)
}

// Exercise the production authenticated Hub lookup using only the temporary
// catalog's immutable fixture receipts. Missing decisions remain refusals.
func journeyDecisionHub(t *testing.T, decisions map[string]policy.ProviderDecisionReceipt) *internalrouting.ProviderDecisionHubClient {
	t.Helper()
	var lookedUp atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/internal/provider-decisions/lookup" ||
			r.Header.Get("Authorization") != "Bearer fixture-hub-token" {
			http.Error(w, "invalid fixture Hub request", http.StatusForbidden)
			return
		}
		var query map[string]string
		if err := json.NewDecoder(r.Body).Decode(&query); err != nil {
			http.Error(w, "invalid query", http.StatusBadRequest)
			return
		}
		lookedUp.Store(true)
		receipt, ok := decisions[query["scope"]+"|"+query["requester_ref"]+"|"+query["canonical_terms_sha256"]]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(receipt)
	}))
	t.Cleanup(func() {
		server.Close()
		if !lookedUp.Load() {
			t.Error("gateway did not consult the authenticated fixture Hub")
		}
	})
	home := t.TempDir()
	t.Setenv("VROOLI_HOME", home)
	if err := os.Mkdir(filepath.Join(home, "peers"), 0700); err != nil {
		t.Fatal(err)
	}
	peer := fmt.Sprintf(`{"schema_version":1,"scenario":"notification-hub","owner_pid":%d,"ports":{"api":%d}}`, os.Getpid(), server.Listener.Addr().(*net.TCPAddr).Port)
	if err := os.WriteFile(filepath.Join(home, "peers", "notification-hub.json"), []byte(peer), 0600); err != nil {
		t.Fatal(err)
	}
	identity := internalrouting.NewProviderDecisionIdentity(
		func(context.Context) (string, error) { return "fixture-hub-credential", nil },
		servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
			return servicetoken.Exchanged{
				AccessToken: "fixture-hub-token", ExpiresAt: time.Now().Add(time.Hour),
				Subject: "ai-gateway", Audience: "scenario-authenticator:notification-hub-provider-decision",
				Scopes: []string{"notification-hub:provider-decision"},
			}, nil
		}),
	)
	return internalrouting.NewProviderDecisionHubClient(identity, server.Client())
}

// serveJourneyMultiSupplierFixture adds the current AC2 candidate identities
// as synthetic approved, recorded-shape suppliers with one shared model plus
// a candidate-specific model per supplier and distinct quotes. This is
// test-only eligibility; no real provider API is called and no draft supplier
// declaration is modified.
func serveJourneyMultiSupplierFixture(t *testing.T, db *sql.DB, upstream string) {
	root := t.TempDir()
	if configuredRoot := os.Getenv("VROOLI_JOURNEY_MULTI_SUPPLIER_ROOT"); configuredRoot != "" {
		root = configuredRoot
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatalf("create shared multi-supplier fixture root: %v", err)
		}
	}
	now := time.Now().UTC()
	identityKind := "verified_human"
	if os.Getenv("VROOLI_JOURNEY_DECISION_ACTOR") == "agent" {
		identityKind = "agent"
	}
	decisions := map[string]policy.ProviderDecisionReceipt{}
	addDecision := func(ref, digest, scope string) {
		decisions[scope+"|"+ref+"|"+digest] = policy.ProviderDecisionReceipt{Source: "ai-gateway", EventType: policy.ProviderDecisionEventType, Requester: ref, EventID: ref, CanonicalTermsSHA256: digest, Scope: scope, State: "answered", Answer: "approve", AnsweredByIdentityKind: identityKind, AnsweredByIdentitySource: "immutable-fixture", CreatedAt: now.Add(-time.Hour).Format(time.RFC3339Nano), AnsweredAt: now.Add(-time.Minute).Format(time.RFC3339Nano), Deadline: now.Add(time.Hour).Format(time.RFC3339Nano)}
	}
	candidateIDs := journeyAC2CandidateIDs(t)
	for index, candidateID := range candidateIDs {
		candidate := struct {
			id    string
			quote int64
		}{id: "fixture-router-" + candidateID, quote: int64(2000 + index*100)}
		if candidateID == "router-one" {
			candidate.quote = 1000
		}
		terms := policy.ProviderTerms{PlanRules: []policy.PlanRule{{Plan: "fixture", AccessTier: policy.AccessTierGrant, UseClasses: map[policy.UseClass]policy.Permission{policy.UseBoundedFeature: policy.PermissionAllowed, policy.UseInApp: policy.PermissionAllowed, policy.UseHarnessAccess: policy.PermissionAllowed}}}, Evidence: policy.Evidence{URL: "https://fixture.invalid/terms/" + candidate.id}, Review: policy.Review{Status: policy.ReviewApproved, DecisionRef: "fixture-human-approved-" + candidate.id}, EffectiveFrom: "2026-01-01", ExpiresAt: "2030-01-01", OnExpiry: "deny", Downstream: policy.DownstreamRules{DataCollection: "deny", PinnedHosts: []string{"fixture-host"}}}
		if os.Getenv("VROOLI_JOURNEY_RULE_STATUS") == "proposed" {
			terms.Review.Status = policy.ReviewProposed
		}
		allowed := true
		modelIDs := []string{"fixture-model", "fixture-model-" + candidateID}
		agreement, err := policy.NewVerifiedAgreement(policy.Agreement{Supplier: candidate.id, Models: modelIDs, UseClasses: []policy.UseClass{policy.UseHarnessAccess}, DecisionRef: "fixture-human-approved-" + candidate.id, Trust: policy.TrustDecision{CustomerCodeAllowed: &allowed, DecisionRef: "fixture-human-approved-" + candidate.id}}, func(ref string) bool { return ref == "fixture-human-approved-"+candidate.id })
		if err != nil {
			t.Fatal(err)
		}
		routes := make([]policy.Route, 0, len(modelIDs)*5)
		for _, modelID := range modelIDs {
			baseRoute := policy.Route{ID: candidate.id + "-" + modelID, Supplier: candidate.id, Plan: "fixture", Model: modelID, Endpoint: "chat", Profile: "balanced", QuoteRef: candidate.id + "-price", QuotedCredits: candidate.quote, StreamQuote: policy.StreamQuote{MaxInputBytes: 1 << 20, MaxOutputTokens: 65536, MaxCostMicros: 2, TokenLimitField: "max_tokens"}}
			for _, harness := range []string{"opencode", "codex", "claude-code", "grok", "antigravity"} {
				route := baseRoute
				route.ID += "-" + harness
				route.Harness = harness
				routes = append(routes, route)
			}
		}
		modelRules := map[string]policy.ModelRule{}
		if os.Getenv("VROOLI_JOURNEY_DENY_MODEL_LICENCE") == "1" {
			commercial := false
			modelRules["fixture-model"] = policy.ModelRule{LicenceCommercialUse: &commercial}
		}
		ruleDigest, err := policy.ProviderRuleDigest(candidate.id, terms, modelRules)
		if err != nil {
			t.Fatal(err)
		}
		agreementDigest, err := policy.ProviderAgreementDigest(agreement)
		if err != nil {
			t.Fatal(err)
		}
		for scope, digest := range map[string]string{policy.ProviderDecisionScopeRule: ruleDigest, policy.ProviderDecisionScopeAgreement: agreementDigest} {
			addDecision(terms.Review.DecisionRef, digest, scope)
		}
		for _, harness := range []string{"opencode", "codex", "claude-code", "grok", "antigravity"} {
			launcherAllowed := harness != "claude-code" || os.Getenv("VROOLI_JOURNEY_CLAUDE_CREDITS") == "1"
			if harness == "antigravity" {
				launcherAllowed = os.Getenv("VROOLI_JOURNEY_ANTIGRAVITY_CREDITS") == "1"
			}
			source := policy.HarnessBillingSource{ID: "vrooli-credits", LauncherConfigAllowed: &launcherAllowed, CustomerConfigAllowed: policy.PermissionAllowed, Review: policy.Review{Status: policy.ReviewApproved, DecisionRef: "fixture-harness-" + harness}}
			digest, err := policy.HarnessBillingSourceDigest(harness, source)
			if err != nil {
				t.Fatal(err)
			}
			addDecision(source.Review.DecisionRef, digest, policy.ProviderDecisionScopeRule)
			if os.Getenv("VROOLI_JOURNEY_HARNESS_DENIED") == harness {
				source.Review.Status = policy.ReviewPending
			}
			path := filepath.Join(root, "resources", harness)
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(map[string]any{"billing": map[string]any{"sources": []policy.HarnessBillingSource{source}}})
			if err := os.WriteFile(filepath.Join(path, "model-policy.json"), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		dir := filepath.Join(root, "resources", candidate.id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		catalog := map[string]any{"provider": map[string]any{"id": candidate.id, "terms": terms, "hosted_routes": routes, "agreements": []policy.Agreement{agreement}}, "models": map[string]policy.Model{}}
		encoded, _ := json.Marshal(catalog)
		if err := os.WriteFile(filepath.Join(dir, "model-policy.json"), encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		encoded, _ = json.Marshal(map[string]any{"endpoint": upstream + "/models"})
		if err := os.WriteFile(filepath.Join(dir, "resource.json"), encoded, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	source := internalrouting.ResourcePolicySource{Root: root, VerifyDecision: func(_ context.Context, ref, digest, scope string) bool {
		expected := policy.ProviderDecisionReceipt{Source: "ai-gateway", EventType: policy.ProviderDecisionEventType, Requester: ref, CanonicalTermsSHA256: digest, Scope: scope}
		return policy.VerifyProviderDecisionReceipt(expected, decisions[scope+"|"+ref+"|"+digest], time.Now()) == nil
	}}
	serveJourneyGateway(t, db, source)
}

func journeyAC2CandidateIDs(t *testing.T) []string {
	t.Helper()
	declarationDir := filepath.Join("..", "..", "..", "config", "suppliers")
	declarations, err := os.ReadDir(declarationDir)
	if err != nil {
		t.Fatalf("read supplier declarations for LPBS journey fixture: %v", err)
	}
	ids := []string{"openrouter"} // Existing registry provider, not a supplier declaration.
	for _, entry := range declarations {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		ids = append(ids, entry.Name()[:len(entry.Name())-len(filepath.Ext(entry.Name()))])
	}
	sort.Strings(ids)
	if len(ids) != 19 {
		t.Fatalf("LPBS journey candidate fixture contains %d candidates, want 19", len(ids))
	}
	return ids
}

func serveJourneyGateway(t *testing.T, db *sql.DB, source internalrouting.ResourcePolicySource) {
	var registry struct {
		Features []struct {
			Feature internalrouting.PrivateFeature `json:"feature"`
		} `json:"features"`
	}
	data, err := os.ReadFile("../../../../../packages/monetization-go/ai-features.generated.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &registry); err != nil {
		t.Fatal(err)
	}
	features := []internalrouting.PrivateFeature{{ID: "agent.session", Role: "chat", Profile: "balanced", MaxInputBytes: 1 << 20, MaxOutputBytes: 1 << 20, MaxUserTurns: 1}}
	for _, entry := range registry.Features {
		features = append(features, entry.Feature)
	}
	service := internalrouting.NewPrivatePolicyService(features, source.Snapshot, internalrouting.NewSQLPrivatePlanRepository(db), internalrouting.NewSQLPrivateReceiptRepository(db))
	service.SetStreamExecutor(&internalrouting.HTTPStreamExecutor{DB: db, ResolveSupplier: source.Endpoint})
	if os.Getenv("VROOLI_JOURNEY_RECEIPT_WRITE_FAILURE") == "1" {
		if _, err := db.Exec(`CREATE TRIGGER journey_receipt_write_failure BEFORE UPDATE ON private_provider_receipts BEGIN SELECT RAISE(ABORT,'fixture receipt persistence failure'); END`); err != nil {
			t.Fatal(err)
		}
	}

	router := mux.NewRouter()
	Module(Deps{DB: db, PrivatePolicy: service, CreditAssertions: journeyCreditAssertionVerifier{}}).Mount(router)
	done := make(chan struct{})
	router.HandleFunc("/__journey/stop", func(w http.ResponseWriter, r *http.Request) { close(done) })
	router.HandleFunc("/__journey/legacy-receipt/{operation}", func(w http.ResponseWriter, r *http.Request) {
		_, err := db.Exec(`UPDATE private_provider_receipts SET receipt_json=json_remove(receipt_json,'$.feature_id') WHERE operation_id=?`, mux.Vars(r)["operation"])
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.WriteHeader(204)
	}).Methods("POST")
	server := httptest.NewUnstartedServer(router)
	server.Config.WriteTimeout = 2 * time.Minute
	server.Start()
	defer server.Close()
	fmt.Println("GATEWAY_URL=" + server.URL)
	<-done
}

type journeyCreditAssertionVerifier struct{}

func (journeyCreditAssertionVerifier) VerifyCreditAssertion(_ *http.Request, token string, expected consumeridentity.CreditAssertionExpectation) error {
	if token != "fixture-credit-assertion" || expected.BusinessAccountID == "" || expected.ActorID == "" || expected.AppKey == "" || expected.FeatureID == "" || expected.MaxCredits <= 0 || expected.OperationID == "" || expected.Audience != consumeridentity.CreditGatewayAudience || expected.Source != consumeridentity.CreditAssertionSource {
		return errors.New("invalid synthetic journey credit assertion")
	}
	return nil
}
