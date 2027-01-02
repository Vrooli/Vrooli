package monetization

import (
	"connectrpc.com/connect"
	"encoding/json"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/retention"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestPublisherCatalogBoundary(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "deployment-manager")
	name := "deployment-manager"
	if got, role := dependencyRole(root); got != name || role != "release_management" {
		t.Fatalf("dependency inventory returned %q", got)
	}
	db := openCatalogFixture(t)
	h := Handler{catalog: fixtureCatalogReader{db: db}}
	scenario, err := h.ValidateScenario(t.Context(), connect.NewRequest(&validation.ValidateScenarioRequest{Scenario: name, Phase: "monetization-conformance", Path: root}))
	if err != nil {
		t.Fatal(err)
	}
	target, err := h.ValidateTarget(t.Context(), connect.NewRequest(&validation.ValidateTargetRequest{Target: &commonv1.ValidationTarget{Id: name, Kind: commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_SCENARIO}, Path: root}))
	if err != nil {
		t.Fatal(err)
	}
	if target.Msg.Status != validation.ValidationStatus_VALIDATION_STATUS_PASSED || scenario.Msg.Status != target.Msg.Status || target.Msg.Assessment.Version != monetizationVersion || scenario.Msg.Assessment.Version != monetizationVersion {
		t.Fatalf("scenario %v, target %v", scenario.Msg, target.Msg)
	}
	var info structpb.Struct
	if target.Msg.NativeDetail.UnmarshalTo(&info) != nil || info.Fields["dependency_role"].GetStringValue() != "release_management" {
		t.Fatal("publisher role not reported")
	}
	if _, err := db.Exec("INSERT INTO download_apps(app_key,bundle_key) VALUES (?, 'business_suite')", name); err != nil {
		t.Fatal(err)
	}
	findings, status, _ := h.assess(t.Context(), root, name)
	if status != validation.ValidationStatus_VALIDATION_STATUS_FAILED || findCode(findings, "money.undeclared_monetization") == nil {
		t.Fatalf("registered publisher %v %+v", status, findings)
	}
	if _, status, _ = (Handler{}).assess(t.Context(), root, name); status != validation.ValidationStatus_VALIDATION_STATUS_DEGRADED {
		t.Fatal(status)
	}
}

func TestPublisherRequiresConsistentEvidence(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, ".vrooli/service.json", `{"service":{"name":"publisher"},"dependencies":{"scenarios":{"landing-page-business-suite":{"uses":[{"id":"release-management","name":"Release","description":"Manage delivery","group":"delivery"}]}}}}`)
	const principal = `{"principals":[{"resource":"landing-page-business-suite","name":"publisher-lpbs-release-manager","audience":"scenario-authenticator:landing-page-business-suite","scopes":["lpbs:release.manage"]}]}`
	writeFixtureFile(t, root, ".vrooli/service-principals.json", principal)
	assert := func(want bool) {
		t.Helper()
		if got := findCode(scan(root), "money.undeclared_monetization") != nil; got != want {
			t.Fatalf("expected missing declaration %t, got %t", want, got)
		}
	}
	assert(true)
	writeFixtureFile(t, root, "api/client.go", `const route = "/api/v1/deploy-readiness"`)
	assert(false)
	writeFixtureFile(t, root, ".vrooli/service-principals.json", strings.Replace(principal, `"lpbs:release.manage"`, `"lpbs:release.manage","lpbs:account-credit.lifecycle"`, 1))
	assert(true)
	writeFixtureFile(t, root, ".vrooli/service-principals.json", principal)
	for _, source := range []string{"entitlementclient-go", "/api/v1/usage/check", "/api/v1/account-credits/reservations", "/api/v1/entitlements", "ReportUsageRequest"} {
		writeFixtureFile(t, root, "ui/src/app.ts", source)
		assert(true)
	}
	writeFixtureFile(t, root, "ui/src/app.ts", "")
	snapshot := retention.BuildSnapshotTemporaryPrefix + "123"
	writeFixtureFile(t, root, filepath.Join(snapshot, "other.go"), "ReportUsageRequest")
	assert(true)
	writeFixtureFile(t, root, filepath.Join(snapshot, retention.BuildSnapshotTemporaryMarker), "")
	assert(false)
	writeFixtureFile(t, root, "api/creds.go", "LPBS_SERVICE_SECRET")
	if findCode(scan(root), "money.service_token_in_client_bundle") == nil {
		t.Fatal("missing service token finding")
	}
	writeFixtureFile(t, root, ".vrooli/monetization.json", "malformed")
	assert(true)
}

// Only product declarations use subscription limits. Publisher classification
// must still rely on a successful catalog read for the active bundle.
func TestPublisherUsesOnlyActiveProductInventory(t *testing.T) {
	db := openCatalogFixture(t)
	defer db.Close()
	if _, err := db.Exec("DROP TABLE subscription_tier_limits"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO download_apps(app_key,bundle_key) VALUES ('publisher','other')"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	h := Handler{catalog: fixtureCatalogReader{db: db}, bundleKey: func() string { calls++; return " active " }}
	findings, err := h.consumerFindings(t.Context(), t.TempDir(), "publisher")
	if err != nil || len(findings) != 0 || calls != 1 {
		t.Fatalf("independent inventory: %v, %v, bundle reads %d", findings, err, calls)
	}
	if _, err := db.Exec("INSERT INTO download_apps(app_key,bundle_key) VALUES ('publisher','active')"); err != nil {
		t.Fatal(err)
	}
	findings, err = h.consumerFindings(t.Context(), t.TempDir(), "publisher")
	if err != nil || !hasFindingCode(findings, "money.undeclared_monetization") {
		t.Fatalf("registered product: %v, %v", findings, err)
	}
	if _, err := db.Exec("DROP TABLE download_apps"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.consumerFindings(t.Context(), t.TempDir(), "publisher"); err == nil {
		t.Fatal("missing inventory passed as empty")
	}
}

func TestPublisherContractMatchesPhaseDescriptor(t *testing.T) {
	raw, err := os.ReadFile("../../../.vrooli/test-genie.json")
	if err != nil {
		t.Fatal(err)
	}
	var phase struct {
		Phase    string
		Maturity struct{ Version string }
	}
	if err := json.Unmarshal(raw, &phase); err != nil {
		t.Fatal(err)
	}
	response, err := (Handler{}).DescribeProvider(t.Context(), connect.NewRequest(&validation.DescribeProviderRequest{Phase: phase.Phase}))
	if err != nil {
		t.Fatal(err)
	}
	if phase.Phase != "monetization-conformance" || phase.Maturity.Version == "" || response.Msg.SpecVersion != phase.Maturity.Version {
		t.Fatalf("phase %q declares %q but LPBS serves %q", phase.Phase, phase.Maturity.Version, response.Msg.SpecVersion)
	}
}
