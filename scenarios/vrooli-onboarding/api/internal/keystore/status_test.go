package keystore

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

func TestCredentialStoreReadinessDoesNotHoldTheWholeRequestOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		previous := StoreAnswers
		started := make(chan struct{})
		release := make(chan struct{})

		StoreAnswers = func() error {
			close(started)
			<-release

			return nil
		}
		t.Cleanup(func() {
			StoreAnswers = previous
			ForgetStoreCheck()
		})
		ForgetStoreCheck()

		startedAt := time.Now()
		item := CheckStore(context.Background())
		if elapsed := time.Since(startedAt); elapsed > 100*time.Millisecond {
			t.Fatalf("credential store readiness blocked for %s, want an immediate pending result", elapsed)
		}
		if item.Item.Status != "pending" {
			t.Fatalf("credential store status = %q, want pending while the probe is running", item.Item.Status)
		}
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("credential store probe did not start")
		}
		close(release)
		// Returning from the provider and publishing its result happen on
		// separate goroutines. Wait for the cache write before reading.
		synctest.Wait()
		if item := CheckStore(context.Background()); item.Item.Status != "ready" {
			t.Fatalf("cached credential store status = %q, want ready", item.Item.Status)
		}
	})

}

func TestCredentialReadinessInventoryMergesSharedAddressProvenance(t *testing.T) {
	root := testutil.Root(t)
	for _, name := range []string{"alpha", "gamma"} {
		if err := os.MkdirAll(filepath.Join(root, "scenarios", name, ".vrooli"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{
  "service":{"name":"alpha"},
  "credentials":{"descriptors":[{"logical_id":"vrooli/shared","field":"token","required":true}],"consumers":[{"logical_id":"vrooli/shared","field":"token","kind":"delegated","consumer":"alpha broker","source_ref":"api/alpha.go:7"}]}
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "gamma", ".vrooli", "service.json"), []byte(`{
  "service":{"name":"gamma"},
  "credentials":{"descriptors":[{"logical_id":"vrooli/shared","field":"token","required":false}],"consumers":[{"logical_id":"vrooli/shared","field":"token","kind":"external","consumer":"gamma provider","source_ref":"api/gamma.go:9"}]}
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	previous := StatusCommand
	StatusCommand = func(context.Context, string, string) ([]byte, error) { return []byte(`{"configured":true}`), nil }
	t.Cleanup(func() { StatusCommand = previous })
	items, err := CheckAll(context.Background(), installation.Closure{
		Scenarios: []installation.Member{{Name: "alpha"}, {Name: "gamma"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].LogicalID != "vrooli/shared" || !items[0].Required || items[0].Status != "configured" {
		t.Fatalf("shared readiness items = %+v, want one configured aggregate", items)
	}
	if items[0].EvidenceStatus != Unverified || items[0].EvidenceDetail == "" {
		t.Fatalf("configured credential evidence = %q/%q, want explicit unverified state", items[0].EvidenceStatus, items[0].EvidenceDetail)
	}
	if len(items[0].Provenance) != 2 || len(items[0].Provenance[0].Consumers) != 1 || len(items[0].Provenance[1].Consumers) != 1 {
		t.Fatalf("shared readiness provenance = %+v, want both consumer declarations", items[0].Provenance)
	}
}

func TestCredentialReadinessDoesNotClaimEvidenceForStoredValue(t *testing.T) {
	previous := StatusCommand
	StatusCommand = func(context.Context, string, string) ([]byte, error) {
		return []byte(`{"configured":true}`), nil
	}
	t.Cleanup(func() { StatusCommand = previous })

	items := check(context.Background(), []credentialclient.CredentialRef{{Resource: "demo", LogicalID: "vrooli/demo", Field: "token", Required: true}})
	if len(items) != 1 || items[0].Status != "configured" {
		t.Fatalf("readiness items = %+v, want configured storage state", items)
	}
	if items[0].EvidenceStatus == "verified" || items[0].EvidenceStatus != Unverified {
		t.Fatalf("stored value was presented as exercised evidence: %+v", items[0])
	}
}

func TestCredentialReadinessNamesVerificationActionForRequiredEvidence(t *testing.T) {
	previous := StatusCommand
	StatusCommand = func(context.Context, string, string) ([]byte, error) {
		return []byte(`{"configured":true,"version":"0123456789abcdef0123456789abcdef"}`), nil
	}
	t.Cleanup(func() { StatusCommand = previous })

	items := check(context.Background(), []credentialclient.CredentialRef{
		{Resource: "demo", LogicalID: "vrooli/demo", Field: "token", Required: true, EvidencePolicy: "release-required"},
	})
	if len(items) != 1 || items[0].EvidenceNextAction != "verify-credential" || items[0].EvidenceCredentialVersion != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("required-evidence readiness = %+v, want verify-credential next action", items)
	}
}

func TestCredentialReadinessPreservesUnavailableProviderStateAndSafeDetail(t *testing.T) {
	previous := StatusCommand
	t.Cleanup(func() { StatusCommand = previous })

	cases := []struct {
		name       string
		output     string
		wantState  string
		wantDetail string
		wantNext   string
		wantStatus string
	}{
		{
			name:       "provider unavailable",
			output:     `{"configured":false,"provider_state":"unavailable","provider_detail":"secure store is locked"}`,
			wantState:  "unavailable",
			wantDetail: "secure store is locked",
			wantNext:   "retry-credential-verification",
			wantStatus: "unsupported",
		},
		{
			name:       "provider absent",
			output:     `{"configured":false,"provider_state":"absent"}`,
			wantState:  "absent",
			wantDetail: "not available on this host",
			wantNext:   "retry-credential-verification",
			wantStatus: "unsupported",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			StatusCommand = func(context.Context, string, string) ([]byte, error) {
				return []byte(tc.output), nil
			}
			items := check(context.Background(), []credentialclient.CredentialRef{
				{Resource: "demo", LogicalID: "vrooli/demo", Field: "token", Required: true},
			})
			if len(items) != 1 {
				t.Fatalf("readiness items = %+v", items)
			}
			item := items[0]
			if item.Status != tc.wantStatus || item.ProviderState != tc.wantState || item.EvidenceNextAction != tc.wantNext || !strings.Contains(item.Detail, tc.wantDetail) {
				t.Fatalf("readiness item = %+v, want status=%q provider_state=%q detail containing %q next=%q", item, tc.wantStatus, tc.wantState, tc.wantDetail, tc.wantNext)
			}
		})
	}
}

func TestCredentialReadinessCarriesProvisioningMetadataGenerically(t *testing.T) {
	previous := StatusCommand
	StatusCommand = func(context.Context, string, string) ([]byte, error) {
		return []byte(`{"configured":false}`), nil
	}
	t.Cleanup(func() { StatusCommand = previous })

	items := check(context.Background(), []credentialclient.CredentialRef{
		{Resource: "demo", LogicalID: "vrooli/demo", Field: "operator-key", Required: true, Provisioning: "operator"},
		{Resource: "demo", LogicalID: "vrooli/demo", Field: "derived-key", Required: true, Provisioning: "derived", DerivedFrom: "operator-key"},
	})
	if len(items) != 2 || items[1].Provisioning != "derived" || items[1].DerivedFrom != "operator-key" {
		t.Fatalf("readiness items = %+v", items)
	}
}

func TestCredentialReadinessProbesIndependentDescriptorsConcurrently(t *testing.T) {
	previous := StatusCommand
	t.Cleanup(func() { StatusCommand = previous })

	const descriptorCount = 4
	started := make(chan struct{}, descriptorCount)
	release := make(chan struct{})
	var calls atomic.Int32
	StatusCommand = func(context.Context, string, string) ([]byte, error) {
		calls.Add(1)
		started <- struct{}{}
		<-release
		return []byte(`{"configured":false}`), nil
	}

	refs := make([]credentialclient.CredentialRef, descriptorCount)
	for index := range refs {
		refs[index] = credentialclient.CredentialRef{Resource: "demo", LogicalID: fmt.Sprintf("vrooli/demo-%d", index), Field: "key", Required: true}
	}
	done := make(chan []readinessdomain.Credential, 1)
	go func() { done <- check(context.Background(), refs) }()

	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for range refs {
		select {
		case <-started:
		case <-deadline.C:
			close(release)
			t.Fatal("credential readiness probes did not start concurrently")
		}
	}
	close(release)

	select {
	case items := <-done:
		if len(items) != descriptorCount || calls.Load() != descriptorCount {
			t.Fatalf("credential readiness items = %d, calls = %d", len(items), calls.Load())
		}
	case <-time.After(time.Second):
		t.Fatal("credential readiness probes did not complete")
	}
}

func TestCredentialReadinessDefersOptionalDescriptors(t *testing.T) {
	previous := StatusCommand
	t.Cleanup(func() { StatusCommand = previous })
	var calls atomic.Int32
	StatusCommand = func(context.Context, string, string) ([]byte, error) {
		calls.Add(1)
		return []byte(`{"configured":true,"provider_state":"available"}`), nil
	}

	items := check(context.Background(), []credentialclient.CredentialRef{
		{Resource: "required", LogicalID: "vrooli/required", Field: "token", Required: true},
		{Resource: "optional", LogicalID: "vrooli/optional", Field: "token", Required: false},
	})
	if len(items) != 2 || items[1].Status != deferred || items[1].EvidenceNextAction != "optional-credential" {
		t.Fatalf("readiness items = %+v, want optional descriptor deferred", items)
	}
	if calls.Load() != 1 {
		t.Fatalf("credential status calls = %d, want only the required descriptor probed", calls.Load())
	}
}

func TestRecoveryReadinessCarriesEscrowClassesAndRootCopyIssues(t *testing.T) {
	var diagnosis DiagnosisAnswer
	err := json.Unmarshal([]byte(`{
		"recovery": {
			"receipt_exists": true,
			"entry_count": 2,
			"uncovered": ["vrooli/example:stale"],
			"required_absent": ["vrooli/example:required"],
			"required_absent_details": [{"address":"vrooli/example:required","description":"Required integration key."}],
			"root_copy": null,
			"root_copy_issues": ["no encrypted credential-store copy receipt exists"]
		}
	}`), &diagnosis)
	if err != nil {
		t.Fatal(err)
	}
	got := diagnosis.Recovery
	if len(got.Uncovered) != 1 || len(got.RequiredAbsent) != 1 || len(got.RequiredAbsentDetails) != 1 || len(got.RootCopyIssues) != 1 {
		t.Fatalf("recovery projection = %+v", got)
	}
	if got.RequiredAbsentDetails[0].Description != "Required integration key." {
		t.Fatalf("required-absent detail = %+v", got.RequiredAbsentDetails[0])
	}
}

func TestContextualCredentialProjectionExcludesUnrelatedManagedEntries(t *testing.T) {
	root, _ := testutil.ProjectScope(t)
	testutil.Swap(t, &DoctorCommand, testutil.HealthyKeys)
	refs, err := references(root, installation.Closure{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		if ref.Kind == "managed" {
			t.Fatalf("contextual projection included unrelated managed credential: %+v", ref)
		}
	}
}

// Each answer of the store says what a person can do, and only one that is known to
// be broken counts as broken.
func TestWhatTheStoreSaysBecomesASentence(t *testing.T) {
	for want, says := range map[string]error{
		"ready":   nil,
		"missing": fmt.Errorf("%w: no file", credentialauthority.ErrProviderAbsent),
		"locked":  fmt.Errorf("%w: no key wrap opened it", credentialauthority.ErrProviderUnavailable),
	} {
		row := storeRow(t.Context(), func() error { return says })
		if row.Status != want || (says != nil) != (row.Detail != "" && row.Remediation != "") || strings.Contains(row.Detail, "wrap") {
			t.Errorf("%s: %+v", want, row)
		}
	}
	over, cancel := context.WithCancel(t.Context())
	cancel()
	if row := storeRow(over, func() error { select {} }); row.Status != "unresponsive" {
		t.Errorf("a store that says nothing = %+v", row)
	}
}
