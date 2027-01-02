package cliinstall

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestStateFormatDescribesTheInstallationInventory(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if store.Write != 4 || !reflect.DeepEqual(store.Reads, []stateformat.Version{2, 3, 4}) || store.AdditiveFrom != 0 {
		t.Fatalf("store = %s@v%d reads=%v additive_from=%d, want v4 reads [2 3 4] and no additive claim", store.Name, store.Write, store.Reads, store.AdditiveFrom)
	}
	if got := store.Schemas[store.Write]; got != installationInventoryV4SchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the store version and re-pin", got, installationInventoryV4SchemaDigest)
	}
	if got := store.Schemas[3]; got != installationInventoryV3SchemaDigest {
		t.Fatalf("v3 schema digest = %s, want frozen %s", got, installationInventoryV3SchemaDigest)
	}
	if got := store.Schemas[2]; got != installationInventoryV2SchemaDigest {
		t.Fatalf("v2 schema digest = %s, want frozen %s", got, installationInventoryV2SchemaDigest)
	}
	for _, want := range []string{installationRecordPath, installationPlansPattern, installationMetadataGlob, installationManifestGlob} {
		found := false
		for _, declared := range store.StatePaths {
			if declared == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("state paths %v do not declare %s", store.StatePaths, want)
		}
	}
}

// uninstallDecisionV3Reader is the frozen decision shape of the v3 inventory.
type uninstallDecisionV3Reader struct {
	InstallEntry
	Reason string `json:"reason"`
}

// uninstallPlanV3Reader is the frozen plan JSON shape understood by the v3
// installation-inventory reader. It has no retention metadata and no running
// host path.
type uninstallPlanV3Reader struct {
	Version         int                         `json:"version"`
	ID              string                      `json:"plan_id"`
	CreatedAt       string                      `json:"created_at"`
	Target          string                      `json:"target"`
	Scope           InstallScope                `json:"scope"`
	RecordDigest    string                      `json:"record_digest"`
	PlanHash        string                      `json:"plan_hash"`
	Remove          []InstallEntry              `json:"remove"`
	Keep            []uninstallDecisionV3Reader `json:"keep"`
	CannotAttribute []uninstallDecisionV3Reader `json:"cannot_attribute"`
	Disk            []DiskSnapshot              `json:"disk"`
	Applied         []RemovalReceiptEntry       `json:"applied,omitempty"`
	Attempts        []RemovalAttempt            `json:"attempts,omitempty"`
}

// TestInstallationInventoryReadsFrozenV3Plan proves a real v3 record still
// decodes under the v4 reader with every shared field preserved and the new
// retention fields at their zero values.
func TestInstallationInventoryReadsFrozenV3Plan(t *testing.T) {
	legacy := uninstallPlanV3Reader{
		Version: planVersion, ID: "0123456789abcdef0123456789abcdef",
		CreatedAt: "2026-12-20T11:08:26Z", Target: "studio-pc", Scope: ScopeRuntime,
		RecordDigest: "record-digest", PlanHash: "plan-hash",
		Remove:          []InstallEntry{{Scope: ScopeRuntime, Kind: EntryFile, Path: "/owned/tool", Prefix: "/owned"}},
		Keep:            []uninstallDecisionV3Reader{{InstallEntry: InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: "/owned/keep", Prefix: "/owned"}, Reason: "shared"}},
		CannotAttribute: []uninstallDecisionV3Reader{{InstallEntry: InstallEntry{Scope: ScopeRuntime, Kind: EntryPackage, Path: "pkg", Prefix: "pkg"}, Reason: "unknown"}},
		Disk:            []DiskSnapshot{{Path: "/owned/tool", Exists: true, Fingerprint: "abc"}},
		Applied:         []RemovalReceiptEntry{},
		Attempts:        []RemovalAttempt{},
	}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	var current UninstallPlan
	if err := json.Unmarshal(data, &current); err != nil {
		t.Fatalf("v4 reader rejected v3 plan: %v", err)
	}
	if current.Version != planVersion || current.ID != legacy.ID || current.Target != legacy.Target ||
		!reflect.DeepEqual(current.Remove, legacy.Remove) || len(current.Keep) != 1 ||
		current.Keep[0].Reason != legacy.Keep[0].Reason || len(current.CannotAttribute) != 1 ||
		!reflect.DeepEqual(current.Disk, legacy.Disk) {
		t.Fatalf("v4 reader changed v3 shared fields: %+v", current)
	}
	if current.Retained != nil || current.KeepData || current.ReclaimableBytes != 0 || current.RetainedBytes != 0 {
		t.Fatalf("v4 reader invented retention metadata for a v3 plan: %+v", current)
	}
}

// TestInstallationInventoryDoesNotRewriteTransientRunningHostPath covers
// records written while running_host_path was accidentally serialized. A v4
// reader still reads their retention metadata, drops the transient request
// field, and never writes it back.
func TestInstallationInventoryDoesNotRewriteTransientRunningHostPath(t *testing.T) {
	legacy := []byte(`{
	  "version": 2,
	  "plan_id": "0123456789abcdef0123456789abcdef",
	  "created_at": "2026-12-29T10:41:43Z",
	  "target": "studio-pc",
	  "scope": "runtime",
	  "record_digest": "record-digest",
	  "plan_hash": "plan-hash",
	  "remove": [],
	  "keep": [],
	  "cannot_attribute": [],
	  "retained": [{"scope":"runtime","kind":"directory","path":"/home/person/.vrooli/apps","prefix":"/home/person/.vrooli","reason":"customer work","bytes":400}],
	  "disk": [],
	  "keep_data": true,
	  "running_host_path": "/opt/Vrooli/Vrooli",
	  "reclaimable_bytes": 12,
	  "retained_bytes": 400
	}`)
	var current UninstallPlan
	if err := json.Unmarshal(legacy, &current); err != nil {
		t.Fatalf("v4 reader rejected intermediate plan: %v", err)
	}
	if !current.KeepData || current.ReclaimableBytes != 12 || current.RetainedBytes != 400 ||
		len(current.Retained) != 1 || current.Retained[0].Bytes != 400 {
		t.Fatalf("v4 reader lost retention metadata: %+v", current)
	}
	rewritten, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rewritten), "running_host_path") {
		t.Fatalf("rewritten plan leaked transient running host path: %s", rewritten)
	}
}
