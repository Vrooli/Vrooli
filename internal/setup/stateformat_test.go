package setup

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestStateFormatDescribesSetupState(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if store.Write != 2 || !reflect.DeepEqual(store.Reads, []stateformat.Version{1, 2}) || store.AdditiveFrom != 1 {
		t.Fatalf("store = %s@v%d reads=%v additive_from=%d, want v2 reads [1 2] additive_from 1", store.Name, store.Write, store.Reads, store.AdditiveFrom)
	}
	if got := store.Schemas[store.Write]; got != setupStateV2SchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the version and re-pin", got, setupStateV2SchemaDigest)
	}
	if got := store.Schemas[1]; got != setupStateV1SchemaDigest {
		t.Fatalf("v1 schema digest = %s, want frozen %s", got, setupStateV1SchemaDigest)
	}
	if len(store.StatePaths) != 1 || store.StatePaths[0] != setupProgressPathPattern {
		t.Fatalf("state paths = %v, want [%s]", store.StatePaths, setupProgressPathPattern)
	}
}

// setupResultV1Reader is the frozen JSON shape understood by the previous
// setup-result writer. Its nested helper types did not change, so it reuses
// them; the only difference from the live type is the additive
// needs_sudo_requirements field.
type setupResultV1Reader struct {
	Version              string            `json:"version"`
	Status               string            `json:"status"`
	Category             string            `json:"category"`
	Stage                string            `json:"stage"`
	Retryable            bool              `json:"retryable"`
	BlockedRequirements  []string          `json:"blocked_requirements,omitempty"`
	Remediation          string            `json:"remediation"`
	ConfigurationPending bool              `json:"configuration_pending,omitempty"`
	DegradedResources    []string          `json:"degraded_resources,omitempty"`
	Onboarding           *OnboardingResult `json:"onboarding,omitempty"`
	Readiness            *SetupReadiness   `json:"readiness,omitempty"`
}

// TestSetupStateAdditiveFromFixture proves the v1 reader can consume current v2
// writes: encoding/json ignores the additive needs_sudo_requirements field and
// preserves every value the v1 reader knows.
func TestSetupStateAdditiveFromFixture(t *testing.T) {
	current := SetupResult{
		Version:               SetupResultVersion,
		Status:                SetupStatusFailed,
		Category:              SetupCategoryRequiredRequirementBlocked,
		Stage:                 "requirements",
		Retryable:             true,
		BlockedRequirements:   []string{"buf"},
		NeedsSudoRequirements: []string{"kdump-tools", "sysctl-hardening"},
		Remediation:           "retry",
	}
	data, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	var downlevel setupResultV1Reader
	if err := json.Unmarshal(data, &downlevel); err != nil {
		t.Fatalf("v1 reader rejected v2 result: %v", err)
	}
	want := setupResultV1Reader{
		Version:             current.Version,
		Status:              current.Status,
		Category:            current.Category,
		Stage:               current.Stage,
		Retryable:           current.Retryable,
		BlockedRequirements: current.BlockedRequirements,
		Remediation:         current.Remediation,
	}
	if !reflect.DeepEqual(downlevel, want) {
		t.Fatalf("v1 reader changed shared fields: got %+v, want %+v", downlevel, want)
	}

	// A v1 file keeps decoding under the v2 reader with the additive field at
	// its zero value.
	legacy := []byte(`{"version":"v1","status":"success","category":"success","stage":"complete","remediation":"done"}`)
	var upgraded SetupResult
	if err := json.Unmarshal(legacy, &upgraded); err != nil {
		t.Fatalf("v2 reader rejected v1 result: %v", err)
	}
	if upgraded.Status != SetupStatusSuccess || upgraded.NeedsSudoRequirements != nil {
		t.Fatalf("v2 reader did not preserve v1 semantics: %+v", upgraded)
	}
}
