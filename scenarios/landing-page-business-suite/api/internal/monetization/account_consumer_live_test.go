package monetization

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

// This opt-in check runs the checkout's ValidateScenario implementation
// against the active bundle without replacing a running provider. The
// managed database is the lpbs-postgres binding in .vrooli/service.json.
// Do not use public download listings: a hidden product is still registered.
func TestActiveAccountViewCatalog(t *testing.T) {
	if os.Getenv("LPBS_ACCOUNT_VIEW_CATALOG_TEST") != "1" {
		t.Skip("opt in to a read of the installation's LPBS catalog")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	data, err := exec.CommandContext(ctx, "landing-page-business-suite", "plans", "--json").Output()
	if err != nil {
		t.Fatalf("active plans: %v", err)
	}
	var plans struct {
		Bundle struct {
			Key string `json:"bundle_key"`
		}
	}
	if json.Unmarshal(data, &plans) != nil || !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(plans.Bundle.Key) {
		t.Fatal("unrecognized active bundle")
	}
	reader := new(activeCatalogReader)
	h := Handler{catalog: reader, bundleKey: func() string { return plans.Bundle.Key }}
	root := filepath.Join("..", "..", "..", "..", "prose-studio")
	result, err := h.ValidateScenario(ctx, connect.NewRequest(&validation.ValidateScenarioRequest{Scenario: "prose-studio", Phase: "monetization-conformance", Path: root}))
	if err != nil {
		t.Fatal(err)
	}
	var info structpb.Struct
	if err := result.Msg.NativeDetail.UnmarshalTo(&info); err != nil {
		t.Fatal(err)
	}
	role := info.Fields["dependency_role"].GetStringValue()
	t.Logf("observed=%s active_bundle=%s registered_apps=%d prose_studio_registered=%t provider_version=%s role=%s status=%s", time.Now().UTC().Format(time.RFC3339), plans.Bundle.Key, reader.count, reader.registered, result.Msg.Assessment.Version, role, result.Msg.Status)
	if reader.count == 0 || reader.registered || result.Msg.Status != validation.ValidationStatus_VALIDATION_STATUS_PASSED || role != "account_view" || result.Msg.Assessment.Version != monetizationVersion {
		t.Fatalf("unexpected active catalog assessment: %v", result.Msg.Assessment)
	}
}

type activeCatalogReader struct {
	count      int
	registered bool
}

func (a *activeCatalogReader) ListAppKeysContext(ctx context.Context, bundle string) ([]string, error) {
	// Match delivery.CatalogService.ListAppKeysContext. Restrict the projection
	// to keys and verify both the transaction mode and completion marker.
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(bundle) {
		return nil, errors.New("invalid bundle key")
	}
	query := fmt.Sprintf("BEGIN READ ONLY; SELECT 'active-keys=' || json_agg(app_key ORDER BY app_key)::text FROM download_apps WHERE bundle_key = '%s' AND current_setting('transaction_read_only')='on'; ROLLBACK;", bundle)
	data, err := exec.CommandContext(ctx, "resource-postgres", "content", "execute", "--database", "vrooli_landing_page_business_suite", "--sql", query).Output()
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(strings.TrimSpace(string(data)), "ROLLBACK") {
		return nil, errors.New("catalog transaction did not complete")
	}
	for _, line := range strings.Split(string(data), "\n") {
		text, ok := strings.CutPrefix(strings.TrimSpace(line), "active-keys=")
		if !ok {
			continue
		}
		var keys []string
		if json.Unmarshal([]byte(text), &keys) != nil || len(keys) == 0 {
			return nil, errors.New("missing active app inventory")
		}
		a.count = len(keys)
		for _, key := range keys {
			if key == "prose-studio" {
				a.registered = true
			}
		}
		return keys, nil
	}
	return nil, errors.New("catalog response missing")
}

func (*activeCatalogReader) ListTierLimitKeys(context.Context, string) (map[string][]string, error) {
	return nil, errors.New("unexpected tier read during account-view validation")
}
