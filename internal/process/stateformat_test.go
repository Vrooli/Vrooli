package process

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/stateformat"
)

func TestStateFormatDescribesProcessRecords(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if store.Name != "process-records" || store.Write != 2 {
		t.Fatalf("store = %s@v%d, want process-records@v2", store.Name, store.Write)
	}
	if !reflect.DeepEqual(store.Reads, []stateformat.Version{1, 2}) || store.AdditiveFrom != 1 {
		t.Fatalf("reads=%v additive_from=%d; want reads [1 2] and additive_from 1", store.Reads, store.AdditiveFrom)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
	if got := store.Schemas[store.Write]; got != processRecordV2SchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the version and re-pin", got, processRecordV2SchemaDigest)
	}
	if got := store.Schemas[1]; got != processRecordV1SchemaDigest {
		t.Fatalf("v1 schema digest = %s, want frozen %s", got, processRecordV1SchemaDigest)
	}
	for _, want := range []string{processRecordPathPattern, processPIDSidecarPattern} {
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
	for _, want := range []string{RecordStatusRunning, RecordStatusExitedVerified} {
		found := false
		for _, declared := range store.Vocabulary {
			if declared == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("vocabulary %v does not declare the stored status %q", store.Vocabulary, want)
		}
	}
}

// processRecordV1Reader is the frozen JSON shape understood by the previous
// process-record writer. Keep this declaration independent of Record so future
// edits cannot silently expand the downlevel compatibility claim.
type processRecordV1Reader struct {
	Generation        string    `json:"generation,omitempty"`
	Incarnation       string    `json:"incarnation,omitempty"`
	RuntimeInstanceID string    `json:"runtime_instance_id,omitempty"`
	PID               int       `json:"pid"`
	PGID              int       `json:"pgid,omitempty"`
	ProcessID         string    `json:"process_id,omitempty"`
	Phase             string    `json:"phase,omitempty"`
	Scenario          string    `json:"scenario,omitempty"`
	Step              string    `json:"step,omitempty"`
	Command           string    `json:"command,omitempty"`
	WorkingDir        string    `json:"working_dir,omitempty"`
	LogFile           string    `json:"log_file,omitempty"`
	Port              int       `json:"port,omitempty"`
	PortKey           string    `json:"port_key,omitempty"`
	StartedAt         time.Time `json:"started_at"`
	Status            string    `json:"status,omitempty"`
}

// TestProcessRecordAdditiveFromFixture proves the old reader can consume
// current v2 writes: encoding/json ignores the additive runtime_generation
// field and preserves all values the v1 reader knows.
func TestProcessRecordAdditiveFromFixture(t *testing.T) {
	current := Record{
		Generation: "launch-1", Incarnation: "boot:123", RuntimeInstanceID: "instance-1",
		RuntimeGeneration: 7, PID: 42, PGID: 42, ProcessID: "vrooli.api.demo",
		Phase: "develop", Scenario: "demo", Step: "start-api", Command: "demo serve",
		WorkingDir: "/srv/demo", LogFile: "/logs/demo.log", Port: 1234, PortKey: "api",
		StartedAt: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), Status: RecordStatusRunning,
	}
	data, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	var downlevel processRecordV1Reader
	if err := json.Unmarshal(data, &downlevel); err != nil {
		t.Fatalf("v1 reader rejected v2 record: %v", err)
	}
	want := processRecordV1Reader{
		Generation: current.Generation, Incarnation: current.Incarnation,
		RuntimeInstanceID: current.RuntimeInstanceID, PID: current.PID, PGID: current.PGID,
		ProcessID: current.ProcessID, Phase: current.Phase, Scenario: current.Scenario,
		Step: current.Step, Command: current.Command, WorkingDir: current.WorkingDir,
		LogFile: current.LogFile, Port: current.Port, PortKey: current.PortKey,
		StartedAt: current.StartedAt, Status: current.Status,
	}
	if !reflect.DeepEqual(downlevel, want) {
		t.Fatalf("v1 reader changed shared fields: got %+v, want %+v", downlevel, want)
	}

	// Omitted v2 fields keep decoding old v1 files to the zero value.
	legacy := []byte(`{"generation":"launch-old","pid":42,"started_at":"2026-12-07T12:00:00Z","status":"running"}`)
	var upgraded Record
	if err := json.Unmarshal(legacy, &upgraded); err != nil {
		t.Fatalf("v2 reader rejected v1 record: %v", err)
	}
	if upgraded.Generation != "launch-old" || upgraded.PID != 42 || upgraded.RuntimeGeneration != 0 {
		t.Fatalf("v2 reader did not preserve v1 semantics: %+v", upgraded)
	}
}
