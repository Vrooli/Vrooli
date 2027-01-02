package deployments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	matrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

func TestEmulatorUsesOneTemporaryMatrixForExactPackage(t *testing.T) {
	q := EmulatorCheck{BuildID: "test-build", Scenario: "example", Version: "1.2", Device: "emulator-avd-" + strings.Repeat("a", 32), Hash: strings.Repeat("a", 64)}
	store, err := matrix.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := matrix.NewService(store, matrix.Executors{})
	var run *matrix.MatrixRun
	starts := 0
	handler := http.NewServeMux()
	handler.HandleFunc("GET /api/v1/android/artifacts/metadata", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("immutable_ref") != "android-debug:"+q.Hash {
			t.Error("wrong ref")
		}
		json.NewEncoder(w).Encode(map[string]any{"immutable_ref": "android-debug:" + q.Hash, "checksum": "sha256:" + q.Hash, "apk_checksum": "sha256:" + strings.Repeat("b", 64), "package_name": "com.example.app", "version_name": "1.2", "version_code": 1, "signing": "debug-only"})
	})
	handler.HandleFunc("GET /api/v1/validation/catalog", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(matrix.CatalogSnapshot{Targets: []matrix.TargetSelection{
			{Kind: matrix.TargetBridge, Descriptor: &domain.ValidationTargetDescriptor{TargetId: "other", Available: true}},
			{Kind: matrix.TargetLocal, Descriptor: &domain.ValidationTargetDescriptor{TargetId: q.Device, DisplayName: "Test AVD", Available: true}},
		}})
	})
	handler.HandleFunc("POST /api/v1/android/matrices", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Selection matrix.MatrixSelection `json:"selection"`
			Ref       string                 `json:"artifact_ref"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || input.Ref != "android-debug:"+q.Hash {
			t.Error("invalid matrix request")
			return
		}
		created, e := service.Create(input.Selection)
		if e != nil {
			t.Error(e)
			return
		}
		if run == nil {
			run = matrix.PublicRun(created)
		}
		json.NewEncoder(w).Encode(run)
	})
	handler.HandleFunc("POST /api/v1/validation/matrices/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		starts++
		run.State = matrix.RunRunning
		json.NewEncoder(w).Encode(run)
	})
	handler.HandleFunc("GET /api/v1/validation/matrices/{id}", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(run)
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	c := &HTTPAndroidRamp{port: androidTestPort(server), Authorization: androidTestToken}
	check := func(query EmulatorCheck, wantErr bool) EmulatorResult {
		t.Helper()
		result, e := c.CheckEmulator(context.Background(), query)
		if (e != nil) != wantErr {
			t.Fatalf("result=%+v error=%v", result, e)
		}
		return result
	}
	verifyEmulatorFlow(t, q, check, func() *matrix.MatrixRun { return run }, func() int { return starts })
}

type emulatorCall func(EmulatorCheck, bool) EmulatorResult

func verifyEmulatorFlow(t *testing.T, q EmulatorCheck, check emulatorCall, current func() *matrix.MatrixRun, count func() int) {
	wrong := q
	wrong.Version = "3.4"
	check(wrong, true)
	wrong = q
	wrong.Device = "other"
	check(wrong, true)
	first := check(q, false)
	if first.State != matrix.RunRunning || first.Passed {
		t.Fatal(first)
	}
	check(q, false)
	run := current()
	q.RunID = first.RunID
	run.State = matrix.RunCompleted
	run.Cells[0].Cell.Disposition = domain.ValidationDisposition_VALIDATION_DISPOSITION_PASS
	if check(q, false).Passed {
		t.Error("missing gate accepted")
	}
	run.Gate = &domain.ReleaseGate{Passed: true, MatrixId: run.Matrix.MatrixId, RequiredCellCount: 1, PassingCellCount: 1}
	if !check(q, false).Passed || count() != 1 {
		t.Error("expected a single passing run")
	}
	verifyEmulatorDrift(t, q, check, run, count)
}
func verifyEmulatorDrift(t *testing.T, q EmulatorCheck, check emulatorCall, run *matrix.MatrixRun, count func() int) {
	run.Cells[0].Cell.ArtifactDigest = "sha256:" + strings.Repeat("b", 64)
	check(q, true)
	run.Cells[0].Cell.ArtifactDigest = "sha256:" + q.Hash
	run.Selection.Metadata["auth_profile_id"] = "unexpected"
	check(q, true)
	run.Selection.Metadata["auth_profile_id"] = ""
	run.Selection.Targets[0].Kind = matrix.TargetBridge
	run.State = matrix.RunQueued
	q.RunID = ""
	check(q, true)
	if count() != 1 {
		t.Fatal("started a bridge test")
	}
}
