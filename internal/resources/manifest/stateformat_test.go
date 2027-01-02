package manifest

import (
	"encoding/json"
	"reflect"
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
	if store.Write != 5 || !reflect.DeepEqual(store.Reads, []stateformat.Version{1, 2, 3, 4, 5}) {
		t.Fatalf("state versions = write %d reads %v, want write v5 reading v1 through v5", store.Write, store.Reads)
	}
	if store.AdditiveFrom != 4 {
		t.Fatalf("additive_from = %d, want 4; v3 readers ignore v4 execution controls and must not be certified for automatic rollback", store.AdditiveFrom)
	}
	if got := store.Schemas[1]; got != resourceManifestSchemaDigestV1 {
		t.Fatalf("v1 schema digest = %s, want immutable prior digest %s", got, resourceManifestSchemaDigestV1)
	}
	if got := store.Schemas[2]; got != resourceManifestSchemaDigestV2 {
		t.Fatalf("v2 schema digest = %s, want immutable prior digest %s", got, resourceManifestSchemaDigestV2)
	}
	if got := store.Schemas[3]; got != resourceManifestSchemaDigestV3 {
		t.Fatalf("v3 schema digest = %s, want immutable prior digest %s", got, resourceManifestSchemaDigestV3)
	}
	if got := store.Schemas[4]; got != resourceManifestSchemaDigestV4 {
		t.Fatalf("v4 schema digest = %s, want immutable prior digest %s", got, resourceManifestSchemaDigestV4)
	}
	if got := store.Schemas[store.Write]; got != resourceManifestSchemaDigestV5 {
		t.Fatalf("v5 schema digest = %s, want pinned %s; a deliberate shape change must bump the write version and re-pin", got, resourceManifestSchemaDigestV5)
	}
	stateformattest.AssertVocabularyCoversConstants(t, stateformattest.Options{
		Dir:        ".",
		Vocabulary: store.Vocabulary,
		Allow: []string{
			"resourceManifestSchemaDigestV1",
			"resourceManifestSchemaDigestV2",
			"resourceManifestSchemaDigestV3",
			"resourceManifestSchemaDigestV4",
			"resourceManifestSchemaDigestV5",
			"SchemaPath",
		},
	})
}

// resourceComposeStepV3Reader freezes the persisted nested compose-step shape
// from v3. It intentionally has neither v4 execution control so the fixture
// can show exactly what a v3 reader loses when it sees a v4 manifest.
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

func TestResourceManifestV3ReaderFixtureAndRollbackRefusal(t *testing.T) {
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
	var v3 resourceComposeStepV3Reader
	if err := json.Unmarshal(data, &v3); err != nil {
		t.Fatalf("frozen v3 reader rejected v4 compose step: %v", err)
	}
	wantV3 := resourceComposeStepV3Reader{
		Role: current.Role, Kind: current.Kind, Dest: current.Dest, Source: current.Source,
		URL: current.URL, SHA256: current.SHA256, Archive: current.Archive,
		DownloadBytes: current.DownloadBytes, MaxExpandedBytes: current.MaxExpandedBytes,
		MaxEntries: current.MaxEntries, BinPath: current.BinPath, Mode: current.Mode,
		Lockfile: current.Lockfile, IndexURL: current.IndexURL,
		ExtraIndexURLs: current.ExtraIndexURLs, AllowSDists: current.AllowSDists,
	}
	if !reflect.DeepEqual(v3, wantV3) {
		t.Fatalf("v3 reader changed fields it understands: got %+v, want %+v", v3, wantV3)
	}
	// The old type cannot preserve or honor these controls; structural JSON
	// acceptance alone is not an automatic rollback-safety proof.
	if !current.ModuleOnly || len(current.Wheels) != 1 || v3.Lockfile != current.Lockfile {
		t.Fatalf("fixture does not represent the v4 execution controls: current=%+v v3=%+v", current, v3)
	}

	prior := v3ResourceManifestStore(t)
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
		t.Fatalf("v3 to v4 manifest transition = %s; want explicit rollback compatibility refusal: %+v", assessment.Verdict, assessment.Changes)
	}
	for _, change := range assessment.Changes {
		if change.Store == "resource-manifest" && change.Kind == stateformat.ChangePriorUnreadable {
			return
		}
	}
	t.Fatalf("v3 to v4 transition lacked the prior-reader refusal: %+v", assessment.Changes)
}

// resourceManifestV4Reader is what a v4 executable knows of the fields around
// the ones v5 adds. It has no plain_name, job, sleeps_when_unused
// or restore_first.
type resourceManifestV4Reader struct {
	Name        string         `json:"name"`
	DisplayName string         `json:"display_name,omitempty"`
	Driver      string         `json:"driver"`
	Category    string         `json:"category,omitempty"`
	Ports       []ResourcePort `json:"ports,omitempty"`
}

func TestResourceManifestV4ReaderIsSafeOnV5(t *testing.T) {
	current := ResourceManifest{
		Name: "records", DisplayName: "Records Database", PlainName: "Records", Job: EngineJobStore,
		SleepsWhenUnused: true, RestoreFirst: true, Driver: DriverManagedService, Category: "storage",
		Ports: []ResourcePort{{Name: "main", Host: 5432}},
	}
	data, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	var v4 resourceManifestV4Reader
	if err := json.Unmarshal(data, &v4); err != nil {
		t.Fatalf("v4 reader rejected a v5 manifest: %v", err)
	}
	want := resourceManifestV4Reader{Name: current.Name, DisplayName: current.DisplayName, Driver: current.Driver, Category: current.Category, Ports: current.Ports}
	if !reflect.DeepEqual(v4, want) {
		t.Fatalf("v4 reader lost fields it runs services by: got %+v, want %+v", v4, want)
	}
}

func v3ResourceManifestStore(t *testing.T) stateformat.Store {
	t.Helper()
	current, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	current.Write = 3
	current.Reads = []stateformat.Version{1, 2, 3}
	current.AdditiveFrom = 0
	current.Schemas = map[stateformat.Version]string{
		1: resourceManifestSchemaDigestV1,
		2: resourceManifestSchemaDigestV2,
		3: resourceManifestSchemaDigestV3,
	}
	return current
}
