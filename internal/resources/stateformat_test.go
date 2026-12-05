package resources

import (
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
	"github.com/vrooli/vrooli/internal/stateformat/stateformattest"
)

func TestStateFormatPinsItsShape(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if store.Write != 3 || len(store.Reads) != 3 || store.Reads[0] != 1 || store.Reads[1] != 2 || store.Reads[2] != 3 {
		t.Fatalf("state versions = write %d reads %v, want write v3 reading v1, v2, and v3", store.Write, store.Reads)
	}
	if got := store.Schemas[1]; got != resourcesSchemaDigestV1 {
		t.Fatalf("v1 schema digest = %s, want immutable prior digest %s", got, resourcesSchemaDigestV1)
	}
	if got := store.Schemas[2]; got != resourcesSchemaDigestV2 {
		t.Fatalf("v2 schema digest = %s, want immutable prior digest %s", got, resourcesSchemaDigestV2)
	}
	if got := store.Schemas[store.Write]; got != resourcesSchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the write version and re-pin", got, resourcesSchemaDigest)
	}
	if !store.External || store.ContractOnly || store.Discardable || len(store.StatePaths) != 0 {
		t.Fatalf("resources owns authoritative bytes outside the runtime home: %+v", store)
	}
	stateformattest.AssertVocabularyCoversConstants(t, stateformattest.Options{
		Dir:        ".",
		Vocabulary: store.Vocabulary,
		Allow: []string{
			"resourcesSchemaDigest",
			"resourcesSchemaDigestV1",
			"resourcesSchemaDigestV2",
			"companionStateSchemaDigest",
			"sampleResource",
			"openRGBAppDirPayload",
			"openRGBAppDirSHA256",
			"openRGBAppImageSHA256",
			"openRGBAppImageVersion",
			"openRGBPayloadSHA256",
			"accelBridgeNoWorkload",
			"brokerHttp",
			"brokerTransportHttp",
			"brokerTransportLogs",
			"brokerTransportRestart",
			"brokerTransportStart",
			"brokerTransportStop",
			"driversCliHealthChecksFailed",
			"driversCliInstall",
			"driversCliLogs",
			"driversCliStatus",
			"driversCliUninstall",
			"driversDockerUninstall",
			"fleetContractDir",
			"fleetContractExternalCLIDriver",
			"fleetContractUnsupported",
			"gpuOverrideEnvVar",
			"managedServiceOwnershipTokenEnv",
			"managedUpdateExecCommand",
			"openRGBInitialExecCommand",
			"modelCacheOwnerCommand",
			"modelCacheArtifactsOwnerCommand",
			// Console endpoint and operator config lookup paths are not
			// serialized resource state values.
			"managedConsoleFIFO",
			"pumpkinLocalPluginTrustFile",
			"BrowserRuntimeCamoufox",
			"BrowserRuntimeChrome",
			"BrowserRuntimeChromium",
			"activityNetworkJoinedEnv",
			"ArtifactRetainActive",
			"ArtifactRetainInUse",
			"ArtifactRetainRemove",
			"ArtifactRetainRollback",
			"ArtifactRetainRunning",
			"ArtifactRetainUpdate",
			"resourceConfigRef",
			"resourceDefinitionsRelPath",
			"resourcesSchemaRelPath",
		},
	})
}
