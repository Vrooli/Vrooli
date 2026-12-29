package resources

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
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
	if store.Write != 5 || !slices.Equal(store.Reads, []stateformat.Version{1, 2, 3, 4, 5}) {
		t.Fatalf("state versions = write %d reads %v, want write v5 reading v1 through v5", store.Write, store.Reads)
	}
	if store.AdditiveFrom != 4 {
		t.Fatalf("additive_from = %d, want 4; v3 readers ignore v4 execution controls and must not be certified for automatic rollback", store.AdditiveFrom)
	}
	if got := store.Schemas[1]; got != resourcesSchemaDigestV1 {
		t.Fatalf("v1 schema digest = %s, want immutable prior digest %s", got, resourcesSchemaDigestV1)
	}
	if got := store.Schemas[2]; got != resourcesSchemaDigestV2 {
		t.Fatalf("v2 schema digest = %s, want immutable prior digest %s", got, resourcesSchemaDigestV2)
	}
	if got := store.Schemas[3]; got != resourcesSchemaDigestV3 {
		t.Fatalf("v3 schema digest = %s, want immutable prior digest %s", got, resourcesSchemaDigestV3)
	}
	if got := store.Schemas[4]; got != resourcesSchemaDigestV4 {
		t.Fatalf("v4 schema digest = %s, want immutable prior digest %s", got, resourcesSchemaDigestV4)
	}
	if got := store.Schemas[store.Write]; got != resourcesSchemaDigestV5 {
		t.Fatalf("v5 schema digest = %s, want pinned %s; a deliberate shape change must bump the write version and re-pin", got, resourcesSchemaDigestV5)
	}
	if !store.External || store.ContractOnly || store.Discardable || len(store.StatePaths) != 0 {
		t.Fatalf("resources owns authoritative bytes outside the runtime home: %+v", store)
	}
	stateformattest.AssertVocabularyCoversConstants(t, stateformattest.Options{
		Dir:        ".",
		Vocabulary: store.Vocabulary,
		Allow: []string{
			"resourcesSchemaDigestV1",
			"resourcesSchemaDigestV2",
			"resourcesSchemaDigestV3",
			"resourcesSchemaDigestV4",
			"resourcesSchemaDigestV5",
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

// resourceComposeStepV3Reader is the frozen ComposeStep shape understood by
// the v3 resources writer. ModuleOnly and Wheels were both added afterward.
// Keep this fixture independent of the current type so later edits cannot
// silently expand what the v3 reader is known to understand.
type resourceComposeStepV3Reader struct {
	Role             string   `json:"role"`
	Kind             string   `json:"kind"`
	Dest             string   `json:"dest"`
	Source           string   `json:"source,omitempty"`
	URL              string   `json:"url,omitempty"`
	SHA256           string   `json:"sha256,omitempty"`
	Archive          string   `json:"archive,omitempty"`
	DownloadBytes    int64    `json:"download_bytes,omitempty"`
	MaxExpandedBytes int64    `json:"max_expanded_bytes,omitempty"`
	MaxEntries       int64    `json:"max_entries,omitempty"`
	BinPath          string   `json:"bin_path,omitempty"`
	Mode             string   `json:"mode,omitempty"`
	Lockfile         string   `json:"lockfile,omitempty"`
	IndexURL         string   `json:"index_url,omitempty"`
	ExtraIndexURLs   []string `json:"extra_index_url,omitempty"`
	AllowSDists      bool     `json:"allow_sdists,omitempty"`
}

// TestResourcesV3ReaderFixtureAndRollbackRefusal proves which v4 controls the
// frozen v3 reader loses, and that the descriptor blocks automatic rollback.
func TestResourcesV3ReaderFixtureAndRollbackRefusal(t *testing.T) {
	current := binaryfetch.ComposeStep{
		Role: "wheels", Kind: "python-wheels", Dest: "wheels", Lockfile: "requirements.lock",
		ModuleOnly: true,
		Wheels: []binaryfetch.WheelArtifact{{
			URL: "https://wheels.example.test/package.whl", SHA256: strings.Repeat("a", 64),
			DownloadBytes: 4096, MaxExpandedBytes: 8192, MaxEntries: 40,
		}},
	}
	data, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	var downlevel resourceComposeStepV3Reader
	if err := json.Unmarshal(data, &downlevel); err != nil {
		t.Fatalf("v3 reader rejected v4 compose step: %v", err)
	}
	want := resourceComposeStepV3Reader{
		Role: current.Role, Kind: current.Kind, Dest: current.Dest, Source: current.Source,
		URL: current.URL, SHA256: current.SHA256, Archive: current.Archive,
		DownloadBytes: current.DownloadBytes, MaxExpandedBytes: current.MaxExpandedBytes,
		MaxEntries: current.MaxEntries, BinPath: current.BinPath, Mode: current.Mode,
		Lockfile: current.Lockfile, IndexURL: current.IndexURL,
		ExtraIndexURLs: current.ExtraIndexURLs, AllowSDists: current.AllowSDists,
	}
	if !reflect.DeepEqual(downlevel, want) {
		t.Fatalf("v3 reader changed fields it understands: got %+v, want %+v", downlevel, want)
	}
	// The frozen v3 shape cannot retain or honor module_only/wheels; in
	// particular it has no catalog and uses the previous index-based behavior.
	if !current.ModuleOnly || len(current.Wheels) != 1 || downlevel.Lockfile != current.Lockfile || downlevel.IndexURL != "" {
		t.Fatalf("fixture does not represent the ignored v4 execution controls: current=%+v v3=%+v", current, downlevel)
	}

	legacy, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var upgraded binaryfetch.ComposeStep
	if err := json.Unmarshal(legacy, &upgraded); err != nil {
		t.Fatalf("v4 reader rejected v3 compose step: %v", err)
	}
	if upgraded.Wheels != nil || upgraded.Role != want.Role || upgraded.Kind != want.Kind || upgraded.Dest != want.Dest || upgraded.Lockfile != want.Lockfile || upgraded.IndexURL != want.IndexURL || upgraded.ModuleOnly {
		t.Fatalf("v4 reader changed v3 semantics: %+v", upgraded)
	}

	prior := v3ResourceStateStore(t)
	candidate, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	priorManifest := stateformat.Manifest{Format: stateformat.ManifestFormat, Stores: []stateformat.Store{prior}}
	candidateManifest := stateformat.Manifest{Format: stateformat.ManifestFormat, Stores: []stateformat.Store{candidate}}
	if err := stateformat.SortStores(priorManifest.Stores); err != nil {
		t.Fatal(err)
	}
	if err := stateformat.SortStores(candidateManifest.Stores); err != nil {
		t.Fatal(err)
	}
	if err := priorManifest.Seal(); err != nil {
		t.Fatal(err)
	}
	if err := candidateManifest.Seal(); err != nil {
		t.Fatal(err)
	}
	assessment := stateformat.Check(priorManifest, candidateManifest)
	if assessment.Verdict != stateformat.Breaking {
		t.Fatalf("v3 to v4 resources transition = %s; want explicit rollback compatibility refusal: %+v", assessment.Verdict, assessment.Changes)
	}
	for _, change := range assessment.Changes {
		if change.Store == "resources" && change.Kind == stateformat.ChangePriorUnreadable {
			return
		}
	}
	t.Fatalf("v3 to v4 resources transition lacked the prior-reader refusal: %+v", assessment.Changes)
}

func v3ResourceStateStore(t *testing.T) stateformat.Store {
	t.Helper()
	current, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	current.Write = 3
	current.Reads = []stateformat.Version{1, 2, 3}
	current.AdditiveFrom = 0
	current.Schemas = map[stateformat.Version]string{
		1: resourcesSchemaDigestV1,
		2: resourcesSchemaDigestV2,
		3: resourcesSchemaDigestV3,
	}
	return current
}
