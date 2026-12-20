package runtimeapp

import (
	"fmt"
	"sort"

	"github.com/vrooli/cli-core/agentcatalog/harness"
	platform "github.com/vrooli/platform-go"

	"github.com/vrooli/vrooli/internal/sourcecontract"
	"github.com/vrooli/vrooli/internal/stateformat"
)

// The owners in this file have no stored bytes of their own. They describe a
// contract a prior image must interpret identically: native identity
// recomputation, the acquisition vocabulary, and the coding-agent catalog asset.
// ContractOnly is the honest kind: there is nothing to snapshot, but there is a
// format to keep.

// nativeOperationIdentitiesStateFormat describes the native operation and
// owned-service identities stored inside activation records, managed-update
// fences and service refs.
//
// The stored intent shapes, spec digests, unit names, slices and kinds are
// compiled types, but an older image does not merely decode them: it recomputes
// them and compares. A recomputation change breaks compatibility even when every
// field is unchanged, so the frozen source participates alongside the shapes.
func nativeOperationIdentitiesStateFormat() (stateformat.Store, error) {
	contract, ok := sourcecontract.Frozen("native-operation-identities")
	if !ok {
		return stateformat.Store{}, fmt.Errorf("native-operation-identities has no frozen source contract")
	}
	if !contract.Valid() {
		return stateformat.Store{}, sourcecontract.Incomplete(contract)
	}
	shapes, err := stateformat.DigestTypes(platform.NativeOwnedPersistentTypes()...)
	if err != nil {
		return stateformat.Store{}, err
	}
	facts, err := stateformat.DigestSchema(platform.NativeOwnedPersistentFacts())
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "native-operation-identities",
		Write: 1,
		Reads: []stateformat.Version{1},
		Schemas: map[stateformat.Version]string{
			1: stateformat.ComposeDigest(shapes, facts, contract.Digest),
		},
		ContractOnly: true,
	}, nil
}

// acquisitionStateFormat describes the acquisition vocabulary and the artifact
// identity digests the prior image recomputes to verify what it launches.
func acquisitionStateFormat() (stateformat.Store, error) {
	contract, ok := sourcecontract.Frozen("acquisition")
	if !ok {
		return stateformat.Store{}, fmt.Errorf("acquisition has no frozen source contract")
	}
	if !contract.Valid() {
		return stateformat.Store{}, sourcecontract.Incomplete(contract)
	}
	return stateformat.Store{
		Name:         "acquisition",
		Write:        1,
		Reads:        []stateformat.Version{1},
		Schemas:      map[stateformat.Version]string{1: contract.Digest},
		ContractOnly: true,
	}, nil
}

// descriptorCompatibility is the subset of a harness descriptor that selects
// persisted state readers and isolated-home layouts. Display metadata and other
// launch behaviour are not part of a state contract.
type descriptorCompatibility struct {
	Resource      string   `json:"resource"`
	ID            string   `json:"id"`
	SessionEnv    []string `json:"session_env,omitempty"`
	HomeIsolation struct {
		Kind        string `json:"kind"`
		Env         string `json:"env,omitempty"`
		SharedDir   string `json:"shared_dir,omitempty"`
		StateDir    string `json:"state_dir,omitempty"`
		SessionsEnv string `json:"sessions_env,omitempty"`
		Layout      string `json:"layout,omitempty"`
	} `json:"home_isolation"`
	Features struct {
		ContextWindowSource string `json:"context_window_source,omitempty"`
	} `json:"features"`
}

// catalogStoreVersion is the versioned compatibility of one catalog projection.
// frozen holds the canonical digest of every older format the image still
// declares; write is the projection's current format.
type catalogStoreVersion struct {
	write        stateformat.Version
	additiveFrom stateformat.Version
	frozen       map[stateformat.Version]string
}

// catalogAssetsV1SchemaDigest freezes the pre-change asset projection shape.
const catalogAssetsV1SchemaDigest = "02c392a9d4046e74535270a0b580e645613aad804b750fd7957072504b55dd75"

// agent-catalog-assets gained descriptor fields in the shared contract, so its
// projection bumps to v2 and keeps the frozen v1 digest. The change is not
// proven additive, so no additive_from claim is made. agent-catalogs-asset-policy
// did not change: its projection stays v1.
var (
	catalogAssetsVersion = catalogStoreVersion{write: 2, frozen: map[stateformat.Version]string{1: catalogAssetsV1SchemaDigest}}
	catalogPolicyVersion = catalogStoreVersion{write: 1}
)

// catalogAssetStateFormat describes one projection of the compiled harness
// asset. The asset is embedded in the binary, so the digest comes from the bytes
// this image actually carries; no file is read at runtime and no digest has to
// be re-pinned by hand.
func catalogAssetStateFormat(name string, version catalogStoreVersion, project func(descriptorCompatibility) any) (stateformat.Store, error) {
	return catalogStore(name, harness.Builtin().All(), version, project)
}

// catalogStore is the seam the catalog tests use: the asset is embedded, so the
// only way to prove that a projection separates stored layout from display
// metadata is to hand it descriptors directly.
func catalogStore(name string, descriptors []harness.Descriptor, version catalogStoreVersion, project func(descriptorCompatibility) any) (stateformat.Store, error) {
	// Order by the identity that names a harness, not by slice position, so the
	// digest is stable when the asset is regenerated.
	sort.Slice(descriptors, func(i, j int) bool {
		if descriptors[i].Resource == descriptors[j].Resource {
			return descriptors[i].ID < descriptors[j].ID
		}
		return descriptors[i].Resource < descriptors[j].Resource
	})
	projected := make([]any, 0, len(descriptors))
	for _, descriptor := range descriptors {
		var compatibility descriptorCompatibility
		compatibility.Resource = descriptor.Resource
		compatibility.ID = descriptor.ID
		compatibility.SessionEnv = descriptor.SessionEnv
		compatibility.HomeIsolation.Kind = descriptor.HomeIsolation.Kind
		compatibility.HomeIsolation.Env = descriptor.HomeIsolation.Env
		compatibility.HomeIsolation.SharedDir = descriptor.HomeIsolation.SharedDir
		compatibility.HomeIsolation.StateDir = descriptor.HomeIsolation.StateDir
		compatibility.HomeIsolation.SessionsEnv = descriptor.HomeIsolation.SessionsEnv
		compatibility.HomeIsolation.Layout = descriptor.HomeIsolation.Layout
		compatibility.Features.ContextWindowSource = descriptor.Features.ContextWindowSource
		projected = append(projected, project(compatibility))
	}
	digest, err := stateformat.DigestSchema(projected)
	if err != nil {
		return stateformat.Store{}, err
	}
	schemas := make(map[stateformat.Version]string, len(version.frozen)+1)
	for v, d := range version.frozen {
		schemas[v] = d
	}
	schemas[version.write] = digest
	reads := make([]stateformat.Version, 0, len(schemas))
	for v := range schemas {
		reads = append(reads, v)
	}
	sort.Slice(reads, func(i, j int) bool { return reads[i] < reads[j] })
	return stateformat.Store{
		Name:         name,
		Write:        version.write,
		Reads:        reads,
		AdditiveFrom: version.additiveFrom,
		Schemas:      schemas,
		ContractOnly: true,
	}, nil
}

func catalogAssetsStateFormat() (stateformat.Store, error) {
	return catalogAssetStateFormat("agent-catalog-assets", catalogAssetsVersion, func(d descriptorCompatibility) any { return d })
}

func catalogAssetPolicyStateFormat() (stateformat.Store, error) {
	return catalogAssetStateFormat("agent-catalogs-asset-policy", catalogPolicyVersion, func(d descriptorCompatibility) any { return d.HomeIsolation })
}
