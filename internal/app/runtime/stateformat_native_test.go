package runtimeapp

import (
	"reflect"
	"testing"

	"github.com/vrooli/cli-core/agentcatalog/harness"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func catalogDigest(t *testing.T, descriptors []harness.Descriptor, project func(descriptorCompatibility) any) string {
	t.Helper()
	store, err := catalogStore("fixture", descriptors, catalogStoreVersion{write: 1}, project)
	if err != nil {
		t.Fatal(err)
	}
	return store.Schemas[store.Write]
}

func fullProjection(d descriptorCompatibility) any { return d }

func policyProjection(d descriptorCompatibility) any { return d.HomeIsolation }

// Display metadata is not a state contract: renaming a harness or changing its
// icon must not force a transition for every agent.
func TestCatalogAssetDigestsIgnoreDisplayMetadata(t *testing.T) {
	base := harness.Descriptor{Resource: "claude-code", ID: "claude", HomeIsolation: harness.HomeIsolation{Kind: harness.HomeIsolationEnv, Env: "CLAUDE_HOME"}}
	renamed := base
	renamed.DisplayName = "Claude (renamed)"
	renamed.Binary = "a-different-binary"
	renamed.Icon = "other"
	renamed.Aliases = []string{"other"}
	for name, projection := range map[string]func(descriptorCompatibility) any{
		"assets": fullProjection,
		"policy": policyProjection,
	} {
		if catalogDigest(t, []harness.Descriptor{base}, projection) != catalogDigest(t, []harness.Descriptor{renamed}, projection) {
			t.Fatalf("%s projection moved on display metadata", name)
		}
	}
}

func TestCatalogAssetDigestsFollowStoredBehaviour(t *testing.T) {
	base := harness.Descriptor{Resource: "claude-code", ID: "claude", HomeIsolation: harness.HomeIsolation{Kind: harness.HomeIsolationEnv, Env: "CLAUDE_HOME"}}
	relocated := base
	relocated.HomeIsolation.Kind = harness.HomeIsolationNone
	if catalogDigest(t, []harness.Descriptor{base}, policyProjection) == catalogDigest(t, []harness.Descriptor{relocated}, policyProjection) {
		t.Fatal("the home-isolation policy did not move when the layout changed")
	}
	sourced := base
	sourced.Features.ContextWindowSource = "statusline"
	if catalogDigest(t, []harness.Descriptor{base}, fullProjection) == catalogDigest(t, []harness.Descriptor{sourced}, fullProjection) {
		t.Fatal("the asset digest ignored the stored context-window source")
	}
}

func TestCatalogAssetDigestIsOrderIndependent(t *testing.T) {
	first := harness.Descriptor{Resource: "a", ID: "a", HomeIsolation: harness.HomeIsolation{Kind: harness.HomeIsolationNone}}
	second := harness.Descriptor{Resource: "b", ID: "b", HomeIsolation: harness.HomeIsolation{Kind: harness.HomeIsolationNone}}
	forward := catalogDigest(t, []harness.Descriptor{first, second}, fullProjection)
	reversed := catalogDigest(t, []harness.Descriptor{second, first}, fullProjection)
	if forward != reversed {
		t.Fatal("the digest depends on the order the asset lists harnesses in")
	}
}

func TestCatalogStoresAreContractOnly(t *testing.T) {
	for name, provider := range map[string]func() (stateformat.Store, error){
		"agent-catalog-assets":        catalogAssetsStateFormat,
		"agent-catalogs-asset-policy": catalogAssetPolicyStateFormat,
		"acquisition":                 acquisitionStateFormat,
		"native-operation-identities": nativeOperationIdentitiesStateFormat,
	} {
		store, err := provider()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if store.Name != name {
			t.Fatalf("%s reported itself as %q", name, store.Name)
		}
		if !store.ContractOnly || store.External || store.Discardable || len(store.StatePaths) != 0 {
			t.Fatalf("%s owns no bytes of its own: %+v", name, store)
		}
		if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
			t.Fatalf("%s is invalid: %v", name, err)
		}
	}
}

// The embedded asset changed its descriptor fields, so its projection must
// declare a bumped format with the frozen prior digest. The policy projection
// was untouched and stays at v1.
func TestCatalogAssetProjectionVersions(t *testing.T) {
	assets, err := catalogAssetsStateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if assets.Write != 2 || !reflect.DeepEqual(assets.Reads, []stateformat.Version{1, 2}) {
		t.Fatalf("agent-catalog-assets = v%d reads %v, want v2 reads [1 2]", assets.Write, assets.Reads)
	}
	if got := assets.Schemas[1]; got != catalogAssetsV1SchemaDigest {
		t.Fatalf("agent-catalog-assets v1 digest = %s, want frozen %s", got, catalogAssetsV1SchemaDigest)
	}
	if assets.Schemas[2] == catalogAssetsV1SchemaDigest {
		t.Fatal("agent-catalog-assets v2 digest equals the frozen v1 digest")
	}
	policy, err := catalogAssetPolicyStateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if policy.Write != 1 || !reflect.DeepEqual(policy.Reads, []stateformat.Version{1}) {
		t.Fatalf("agent-catalogs-asset-policy = v%d reads %v, want v1 reads [1]", policy.Write, policy.Reads)
	}
}
