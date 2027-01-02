package monetization

import (
	"path/filepath"
	"strings"
	"testing"

	validation "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestAccountViewCatalogBoundary(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "prose-studio")
	const name = "prose-studio"
	db := openCatalogFixture(t)
	h := Handler{catalog: fixtureCatalogReader{db: db}}
	findings, status, native := h.assess(t.Context(), root, name)
	var info structpb.Struct
	if status != validation.ValidationStatus_VALIDATION_STATUS_PASSED || native.UnmarshalTo(&info) != nil || info.Fields["dependency_role"].GetStringValue() != "account_view" {
		t.Fatalf("status %v findings %v detail %v", status, findings, &info)
	}
	if _, status, _ = (Handler{}).assess(t.Context(), root, name); status != validation.ValidationStatus_VALIDATION_STATUS_DEGRADED {
		t.Fatal(status)
	}
	if findings, _, _ = h.assess(t.Context(), root, "different"); findCode(findings, "money.undeclared_monetization") == nil {
		t.Fatal("incorrect scenario identity accepted")
	}
	if _, err := db.Exec("INSERT INTO download_apps(app_key,bundle_key) VALUES (?, 'business_suite')", name); err != nil {
		t.Fatal(err)
	}
	findings, status, _ = h.assess(t.Context(), root, name)
	if status != validation.ValidationStatus_VALIDATION_STATUS_FAILED || findCode(findings, "money.undeclared_monetization") == nil {
		t.Fatalf("registered customer view %v %+v", status, findings)
	}
}

func TestAccountViewRequiresOnlyReadAccess(t *testing.T) {
	const use = `{"id":"account-view","name":"Customer","description":"Read balances","group":"account"}`
	const declaration = `{"service":{"name":"viewer"},"dependencies":{"scenarios":{"landing-page-business-suite":{"enabled":true,"uses":[` + use + `]}}}}`
	const reader = "package viewer\nimport \"" + viewImport + "\"\nvar read = accountview.NewReader()"
	root := t.TempDir()
	writeFixtureFile(t, root, ".vrooli/service.json", declaration)
	writeFixtureFile(t, root, ".vrooli/service-principals.json", `{"principals":[]}`)
	assert := func(path, src string, allowed bool) {
		t.Helper()
		writeFixtureFile(t, root, path, src)
		if got := findCode(scan(root), "money.undeclared_monetization") == nil; got != allowed {
			t.Fatalf("%s %q allowed %t", path, src, got)
		}
	}
	assert("api/customer.go", "package viewer\n// "+viewImport+" accountview.NewReader()", false)
	assert("api/customer.go", reader, true)
	for _, source := range []string{
		"ReserveCredits()", "Checkout()", "/api/v1/checkout/confirm", "/api/v1/usage/reservations", "purchaseSubscription()", "billingClient", "/api/v1/billing", "/api/v1/subscriptions", "PayPal",
		"requireEntitlement()", "gate.Meter(ctx)", "FeatureGate", "NewGateForApp", "applyChange()", "ReportUsage()", "/api/v1/account-credits", "LPBS_URL", "entitlementclient-go",
	} {
		assert("ui/src/payment.ts", source, false)
	}
	assert("ui/src/payment.ts", "", true)
	assert("cli/billing.sh", "curl /api/v1/usage/report", false)
	assert("cli/billing.sh", "", true)
	assert("api/other.go", `package other
 import billing "github.com/vrooli/vrooli/packages/monetization-go"`, false)
	assert("api/other.go", "package other", true)
	assert(".vrooli/service.json", strings.Replace(declaration, use, use+","+use, 1), false)
	assert(".vrooli/service.json", declaration, true)
	assert(".vrooli/service-principals.json", `{"principals":[{"resource":"landing-page-business-suite"}]}`, false)
	assert(".vrooli/service-principals.json", `{"principals":[]}`, true)
	assert(".vrooli/monetization.json", "malformed", false)
}
