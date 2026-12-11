package coreactivation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// A watchdog built before the manifest field existed must still decode
// canonically; otherwise a new root would reject the very watchdog it needs to
// read in order to upgrade.
func TestWorkerIdentityDecodesAWatchdogWithoutAStateFormat(t *testing.T) {
	legacy := []byte(`{"protocol":1,"build_identity":"managed:` + strings.Repeat("a", 64) + `","runtime_home_contract_sha256":"` + strings.Repeat("b", 64) + `","persistent_state_contract_sha256":"` + strings.Repeat("c", 64) + `"}`)
	var identity WorkerIdentity
	if err := canonicalMetadata(legacy, &identity); err != nil {
		t.Fatalf("legacy worker identity is not canonical: %v", err)
	}
	if identity.StateFormat != nil {
		t.Fatal("a legacy response invented a state format")
	}
}

func TestWorkerIdentityCarriesItsStateFormat(t *testing.T) {
	manifest := workerManifest(t, "registry", 1, []stateformat.Version{1})
	identity := WorkerIdentity{Protocol: 1, BuildIdentity: "managed:" + strings.Repeat("a", 64), RuntimeHomeContractSHA256: strings.Repeat("b", 64), PersistentStateContractSHA256: strings.Repeat("c", 64), StateFormat: &manifest}
	data, err := json.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	var decoded WorkerIdentity
	if err := canonicalMetadata(data, &decoded); err != nil {
		t.Fatalf("worker identity with a state format is not canonical: %v", err)
	}
	if decoded.StateFormat == nil || len(decoded.StateFormat.Stores) != 1 {
		t.Fatalf("state format did not survive the round trip: %+v", decoded.StateFormat)
	}
}
