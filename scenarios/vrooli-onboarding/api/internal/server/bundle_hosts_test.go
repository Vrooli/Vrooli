package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

// [REQ:ONB-TIER-BUNDLE-COMPLETENESS]
func TestBundleModeExcludesProjectScopeHostItems(t *testing.T) {
	bundle, storageRoot := testutil.Bundle(t, true)
	testutil.Write(t, filepath.Join(bundle, "catalog", ".vrooli", "service.json"), `{
  "service": {"name": "vrooli", "description": "Project scope that must not be inherited"},
  "hostSafeguards": [{"name": "workspace_sandbox_userns", "required": true, "reason": "must not be inherited"}]
}`)

	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)

	w := doPost(t, New(fakecomputer.Auth()), "/vrooli.vrooli_onboarding.v1.host.HostService/ListHostRequirements", `{"target":"local"}`)
	if !strings.Contains(w.Body.String(), `"target":"local"`) {
		t.Error("the answer does not say which computer it is about")
	}
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var response hostcheck.Requirements
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	for _, item := range append(append([]hostcheck.Item(nil), response.Tools...), response.Safeguards...) {
		if item.Name == "workspace_sandbox_userns" {
			t.Fatalf("bundle mode inherited a project-scope host item: %s", w.Body.String())
		}
	}
}
