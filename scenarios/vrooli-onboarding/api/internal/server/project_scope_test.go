package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"net/http"
	"path/filepath"
	"testing"
)

// [REQ:ONB-CRED-PROJECT-SCOPE]
// A host-owned credential has no scenario directory, so the project manifest is
// its only possible owner. If the wizard cannot show it, the operator has to
// leave the flow to provision it, which is the defect this asserts against.
func TestV2CredentialsIncludeProjectScope(t *testing.T) {
	testutil.ProjectScope(t)
	answerProbes(t)
	w := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.readiness.ReadinessService/GetReadiness", `{"target":"local"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	byAddress := testutil.CredentialAddresses(t, w.Body.Bytes())
	for _, field := range []string{"username", "password"} {
		credential, found := byAddress["vrooli/remote-desktop:"+field]
		if !found {
			t.Fatalf("credential surface is missing vrooli/remote-desktop:%s: %s", field, w.Body.String())
		}
		if credential.Resource != "project" {
			t.Fatalf("owner = %q, want project", credential.Resource)
		}
		if credential.Label == "" || credential.Description == "" {
			t.Fatalf("declared label and description did not reach the card: %+v", credential)
		}
		if credential.ObtainURL == "" {
			t.Fatalf("declared acquisition guidance did not reach the card: %+v", credential)
		}
		if credential.Required {
			t.Fatalf("required = true, want the declared false for %s", field)
		}
	}
}

// [REQ:ONB-TIER-BUNDLE-COMPLETENESS]
// A desktop bundle stages no repository-root manifest by design, so it must
// inherit no project-scope credential. Asserting it keeps the exclusion from
// being widened silently by a later packaging change.
func TestBundleModeExcludesProjectScopeCredentials(t *testing.T) {
	bundle, storageRoot := testutil.Bundle(t, true)
	testutil.Write(t, filepath.Join(bundle, "catalog", ".vrooli", "service.json"), `{
  "service": {"name": "vrooli", "description": "Project scope that must not be inherited"},
  "credentials": {"descriptors": [{"logical_id": "vrooli/remote-desktop", "field": "username", "required": false}]}
}`)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)
	answerProbes(t)

	w := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.readiness.ReadinessService/GetReadiness", `{"target":"local"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if _, found := testutil.CredentialAddresses(t, w.Body.Bytes())["vrooli/remote-desktop:username"]; found {
		t.Fatalf("a bundle inherited a project-scope credential: %s", w.Body.String())
	}
}
