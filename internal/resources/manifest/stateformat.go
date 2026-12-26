package manifest

import (
	"reflect"

	"github.com/vrooli/vrooli/internal/stateformat"
)

// resourceManifestSchemaDigestV3 freezes the v3 manifest shape. v4 adds
// `module_only` and `wheels` to nested compose steps; older readers ignore
// those controls, so v4 must not claim automatic rollback compatibility.
// Digests are derived from the types, so every stored field change moves them.
const resourceManifestSchemaDigestV1 = "abbf02a263f791d3eb957854c32ec2fc5ecbc302d616e19e62a8dba6e6766e1b"
const resourceManifestSchemaDigestV2 = "010eb7c1e1f88873111e8080d3dce80f412f0f79e63929a570bcd3d564cf9023"
const resourceManifestSchemaDigestV3 = "70c6e63dfea11bfd9bebd822e05fa6a2797f2b94cc9a29f5a5b1ef04ea2f61cc"
const resourceManifestSchemaDigestV4 = "da4d409505c5a200fce5ed182348dfbe9448b833461bbf144fa69d9afbd002c7"

// StateFormat describes the resource-manifest vocabulary and shape. Manifests are repository and resource state owned by other stores, so this store declares the contract only.
func StateFormat() (stateformat.Store, error) {
	digest, err := stateformat.DigestTypes(
		reflect.TypeFor[ResourceManifest](),
	)
	if err != nil {
		return stateformat.Store{}, err
	}
	return stateformat.Store{
		Name:  "resource-manifest",
		Write: 4,
		Reads: []stateformat.Version{1, 2, 3, 4},
		Schemas: map[stateformat.Version]string{
			1: resourceManifestSchemaDigestV1,
			2: resourceManifestSchemaDigestV2,
			3: resourceManifestSchemaDigestV3,
			4: digest,
		},
		Vocabulary: stateformat.CanonicalVocabulary(
			ActivityEdgeCompanionName,
			BackendCPU,
			BackendCUDA,
			BackendMetal,
			BackendROCm,
			BackendVulkan,
			DegradeVerb,
			DurableDataDir,
			DurableDataFile,
			DurableDataJSON,
			DurableDataSQLite,
			HealthCheckHTTP,
			HealthCheckTCP,
			HealthCheckPostgreSQL,
			HealthCheckRedis,
			HealthCheckCommand,
			HealthCheckLiveness,
			HealthCheckOpenRGBV6,
			HealthCheckReadiness,
			PlatformSupportSupported,
			RequireNone,
			RequirePreferred,
			RequireRequired,
			TunableBoolean,
			TunableInteger,
			TunableString,
			UpstreamBridgeCompanionName,
			VerifyContainerDevice,
			VerifyNone,
			VerifyProcessDevice,
			manifestCloudAPI,
			DriverExternalCLI,
			DriverManagedService,
			manifestNativeCli,
			manifestUnsupported,
		),
		ContractOnly: true,
	}, nil
}
