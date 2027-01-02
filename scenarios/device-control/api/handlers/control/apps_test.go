package control

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type appInventoryFixture struct {
	*fakes.Strategy
	writeSpec strategy.AppDataSQLiteWriteSpec
}

func (f *appInventoryFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "app-device", Name: "App Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "app-device-identity",
		Transports: []strategy.DeviceTransport{{StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable}},
	}}, nil
}

func (f *appInventoryFixture) InspectAppInventory(context.Context) (strategy.AppInventory, error) {
	return strategy.AppInventory{
		ObservedAt: time.Now().UTC(),
		Apps: []strategy.AppStorage{
			{Package: "com.android.settings", System: true, DataDir: "/data/data/com.android.settings"},
			{Package: "com.example.app", DataDir: "/data/data/com.example.app"},
		},
	}, nil
}

func (f *appInventoryFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ForegroundPackage: "com.example.app"}, nil
}

func (f *appInventoryFixture) InspectAppData(_ context.Context, packageName, relativePath string, limit int) (strategy.AppDataListing, error) {
	if packageName != "com.example.app" || relativePath == "forbidden" {
		return strategy.AppDataListing{}, fmt.Errorf("app data is not accessible")
	}
	return strategy.AppDataListing{
		Package: packageName, DataDir: "/data/data/" + packageName,
		Path:    "/data/data/" + packageName + "/" + relativePath,
		Entries: []strategy.AppDataEntry{{Name: "databases", Directory: true, SizeBytes: 4096}},
	}, nil
}

func (f *appInventoryFixture) ReadAppDataFile(_ context.Context, packageName, relativePath string, maxBytes int) (strategy.AppDataFile, error) {
	if packageName != "com.example.app" || relativePath == "forbidden" {
		return strategy.AppDataFile{}, fmt.Errorf("app data is not accessible")
	}
	return strategy.AppDataFile{
		Package: packageName, DataDir: "/data/data/" + packageName,
		Path: "/data/data/" + packageName + "/" + relativePath,
		Data: []byte("hello"), SizeBytes: 5,
	}, nil
}

func (f *appInventoryFixture) WriteAppDataSQLite(ctx context.Context, packageName, relativePath string, spec strategy.AppDataSQLiteWriteSpec) (strategy.AppDataWriteResult, error) {
	if packageName != "com.example.app" || relativePath == "forbidden" {
		return strategy.AppDataWriteResult{}, fmt.Errorf("app data is not accessible")
	}
	f.writeSpec = spec
	if spec.MaxSnapshotBytes < 0 {
		return strategy.AppDataWriteResult{}, appdata.ErrInvalidSnapshotLimit
	}
	if spec.MaxSnapshotBytes > 0 && spec.MaxSnapshotBytes < 4096 {
		return strategy.AppDataWriteResult{}, appdata.ErrSnapshotTooLarge
	}
	if spec.ExpectedChanges != nil && *spec.ExpectedChanges != 2 {
		return strategy.AppDataWriteResult{RowsAffected: 1}, appdata.ErrUnexpectedChanges
	}
	limit := spec.MaxSnapshotBytes
	if limit == 0 {
		limit = 33554432
	}
	appdata.ReportWriteProgress(ctx, appdata.WriteProgress{Stage: "snapshot", BytesDone: 2048, BytesTotal: 4096, ChunksDone: 1})
	appdata.ReportWriteProgress(ctx, appdata.WriteProgress{Stage: "snapshot", BytesDone: 4096, BytesTotal: 4096, ChunksDone: 2})
	return strategy.AppDataWriteResult{
		Package: packageName, DataDir: "/data/data/" + packageName,
		Path: "/data/data/" + packageName + "/" + relativePath, BackupPath: "/data/data/" + packageName + "/" + relativePath + ".dc-backup-test",
		RowsAffected: 2, BytesWritten: 4096, BackupBytes: 4096,
		SnapshotBytes: 4096, SnapshotSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", BackupSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", WrittenSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
		SnapshotChunks: 1, SnapshotLimitBytes: uint64(limit), Verified: true,
	}, nil
}

func (f *appInventoryFixture) QueryAppDataSQLite(_ context.Context, packageName, relativePath, query string, maxRows, maxBytes int, maxSnapshotBytes int64) (strategy.AppDataQueryResult, error) {
	if packageName != "com.example.app" || relativePath == "forbidden" {
		return strategy.AppDataQueryResult{}, fmt.Errorf("app data is not accessible")
	}
	if query == "DELETE FROM items" {
		return strategy.AppDataQueryResult{}, appdata.ErrInvalidQuery
	}
	if query == "SELECT big" {
		return strategy.AppDataQueryResult{}, appdata.ErrQueryTooLarge
	}
	if maxSnapshotBytes < 0 {
		return strategy.AppDataQueryResult{}, appdata.ErrInvalidSnapshotLimit
	}
	if maxSnapshotBytes > 0 && maxSnapshotBytes < 4096 {
		return strategy.AppDataQueryResult{}, appdata.ErrSnapshotTooLarge
	}
	return strategy.AppDataQueryResult{
		Package: packageName, DataDir: "/data/data/" + packageName,
		Path:    "/data/data/" + packageName + "/" + relativePath,
		Columns: []string{"name"}, Rows: [][]any{{"alpha"}}, SnapshotBytes: 4096,
		SnapshotSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", SnapshotChunks: 1,
	}, nil
}

func (f *appInventoryFixture) ExportAppDataChunk(_ context.Context, packageName, relativePath string, offset uint64, maxBytes int) (strategy.AppDataExportChunk, error) {
	if packageName != "com.example.app" || relativePath == "forbidden" {
		return strategy.AppDataExportChunk{}, fmt.Errorf("app data is not accessible")
	}
	if relativePath == "" || strings.Contains(relativePath, "..") || strings.HasPrefix(relativePath, "/") {
		return strategy.AppDataExportChunk{}, appdata.ErrInvalidPath
	}
	if offset > 12 {
		return strategy.AppDataExportChunk{}, fmt.Errorf("%w: offset past size", appdata.ErrInvalidOffset)
	}
	return strategy.AppDataExportChunk{
		Package: packageName, DataDir: "/data/data/" + packageName,
		Path:   "/data/data/" + packageName + "/" + relativePath,
		Offset: offset, NextOffset: offset + 5, SizeBytes: 12, BytesRead: 5,
		Data: []byte("hello"), EOF: false,
		SHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
	}, nil
}

func TestDeviceApplicationsReturnsSortedInventory(t *testing.T) {
	service := internal.New(strategyregistry.New(&appInventoryFixture{Strategy: fakes.New("app-fixture", strategy.StatusAvailable)}))
	require.NotEmpty(t, service.Devices(context.Background()))

	router := mux.NewRouter()
	Module(service).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/app-device/applications", nil))
	require.Equal(t, http.StatusOK, response.Code)

	var body struct {
		DeviceID          string `json:"device_id"`
		ForegroundPackage string `json:"foreground_package"`
		Apps              []struct {
			Package string `json:"package"`
			DataDir string `json:"data_dir"`
			System  bool   `json:"system"`
		} `json:"apps"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "app-device", body.DeviceID)
	require.Equal(t, "com.example.app", body.ForegroundPackage)
	require.Len(t, body.Apps, 2)
	require.Equal(t, "com.example.app", body.Apps[0].Package)
	require.Equal(t, "/data/data/com.example.app", body.Apps[0].DataDir)
	require.True(t, body.Apps[1].System)
}

func TestDeviceApplicationsRejectsUnknownDevice(t *testing.T) {
	router := mux.NewRouter()
	Module(internal.New(strategyregistry.New())).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/missing/applications", nil))
	require.Equal(t, http.StatusNotFound, response.Code)
}

func TestDeviceAppDataListsAndReadsThroughPlatformAuthority(t *testing.T) {
	service := internal.New(strategyregistry.New(&appInventoryFixture{Strategy: fakes.New("app-fixture", strategy.StatusAvailable)}))
	require.NotEmpty(t, service.Devices(context.Background()))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/app-device/applications/com.example.app/data?path=shared_prefs&limit=10", nil))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var listing strategy.AppDataListing
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &listing))
	require.Equal(t, "com.example.app", listing.Package)
	require.Equal(t, "/data/data/com.example.app/shared_prefs", listing.Path)
	require.Len(t, listing.Entries, 1)
	require.True(t, listing.Entries[0].Directory)

	fileResponse := httptest.NewRecorder()
	router.ServeHTTP(fileResponse, httptest.NewRequest(http.MethodGet, "/api/v1/devices/app-device/applications/com.example.app/data/file?path=shared_prefs/a.xml&max_bytes=16", nil))
	require.Equal(t, http.StatusOK, fileResponse.Code)
	var file strategy.AppDataFile
	require.NoError(t, json.Unmarshal(fileResponse.Body.Bytes(), &file))
	require.Equal(t, []byte("hello"), file.Data)

	denied := httptest.NewRecorder()
	router.ServeHTTP(denied, httptest.NewRequest(http.MethodGet, "/api/v1/devices/app-device/applications/com.example.app/data?path=forbidden", nil))
	require.Equal(t, http.StatusConflict, denied.Code)
	badLimit := httptest.NewRecorder()
	router.ServeHTTP(badLimit, httptest.NewRequest(http.MethodGet, "/api/v1/devices/app-device/applications/com.example.app/data?limit=abc", nil))
	require.Equal(t, http.StatusBadRequest, badLimit.Code)
}

func TestDeviceAppDataQueryRunsBoundedReadOnlySQLAndRejectsInvalidRequests(t *testing.T) {
	service := internal.New(strategyregistry.New(&appInventoryFixture{Strategy: fakes.New("app-fixture", strategy.StatusAvailable)}))
	require.NotEmpty(t, service.Devices(context.Background()))
	router := mux.NewRouter()
	Module(service).Mount(router)
	post := func(body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/devices/app-device/applications/com.example.app/data/query", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, request)
		return response
	}

	response := post(`{"path":"databases/app.db","query":"SELECT name FROM items","max_rows":5,"max_bytes":1024}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result strategy.AppDataQueryResult
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Equal(t, "/data/data/com.example.app/databases/app.db", result.Path)
	require.Equal(t, []string{"name"}, result.Columns)
	require.Equal(t, [][]any{{"alpha"}}, result.Rows)
	require.Equal(t, uint64(4096), result.SnapshotBytes)

	require.Equal(t, http.StatusConflict, post(`{"path":"forbidden","query":"SELECT 1"}`).Code)
	require.Equal(t, http.StatusBadRequest, post(`{"path":"databases/app.db","query":"DELETE FROM items"}`).Code)
	require.Equal(t, http.StatusConflict, post(`{"path":"databases/app.db","query":"SELECT big"}`).Code)
	require.Equal(t, http.StatusConflict, post(`{"path":"databases/app.db","query":"SELECT 1","max_snapshot_bytes":1024}`).Code)
	require.Equal(t, http.StatusBadRequest, post(`{"path":"databases/app.db","query":"SELECT 1","max_snapshot_bytes":-1}`).Code)
	require.Equal(t, http.StatusBadRequest, post(`{"path":"databases/app.db","query":"SELECT 1","extra":true}`).Code)
	require.Equal(t, http.StatusBadRequest, post(`not-json`).Code)
}

func TestDeviceAppDataExportReturnsResumableChunkAndRejectsInvalidOffsets(t *testing.T) {
	service := internal.New(strategyregistry.New(&appInventoryFixture{Strategy: fakes.New("app-fixture", strategy.StatusAvailable)}))
	require.NotEmpty(t, service.Devices(context.Background()))
	router := mux.NewRouter()
	Module(service).Mount(router)
	export := func(query string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/devices/app-device/applications/com.example.app/data/export?"+query, nil))
		return response
	}
	response := export("path=files/large.bin&offset=5&max_bytes=16")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var chunk strategy.AppDataExportChunk
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &chunk))
	require.Equal(t, uint64(5), chunk.Offset)
	require.Equal(t, uint64(10), chunk.NextOffset)
	require.Equal(t, uint64(5), chunk.BytesRead)
	require.Equal(t, []byte("hello"), chunk.Data)
	require.False(t, chunk.EOF)
	require.Len(t, chunk.SHA256, 64)

	require.Equal(t, http.StatusBadRequest, export("path=files/large.bin&offset=13").Code)
	require.Equal(t, http.StatusBadRequest, export("path=files/large.bin&offset=-1").Code)
	require.Equal(t, http.StatusBadRequest, export("path=..%2Fescape").Code)
	require.Equal(t, http.StatusBadRequest, export("path=files/large.bin&max_bytes=-1").Code)
	require.Equal(t, http.StatusConflict, export("path=forbidden").Code)
}

func TestDeviceAppDataWriteRequiresControlLeaseConfirmationAndReturnsAudit(t *testing.T) {
	fixture := &appInventoryFixture{Strategy: fakes.New("app-fixture", strategy.StatusAvailable)}
	service := internal.New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	lease, err := service.Acquire("app-device", "tester", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	post := func(body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/devices/app-device/applications/com.example.app/data/write", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, request)
		return response
	}

	unconfirmed := post(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":false,"path":"databases/app.db","statement":"DELETE FROM items"}`)
	require.Equal(t, http.StatusPreconditionRequired, unconfirmed.Code, unconfirmed.Body.String())
	require.Contains(t, unconfirmed.Body.String(), "confirmation_required")

	invalid := post(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statement":"SELECT * FROM items"}`)
	require.Equal(t, http.StatusBadRequest, invalid.Code, invalid.Body.String())

	invalidLimit := post(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statement":"DELETE FROM items","max_snapshot_bytes":-1}`)
	require.Equal(t, http.StatusBadRequest, invalidLimit.Code, invalidLimit.Body.String())

	tooLarge := post(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statement":"DELETE FROM items","max_snapshot_bytes":1024}`)
	require.Equal(t, http.StatusConflict, tooLarge.Code, tooLarge.Body.String())
	require.Contains(t, tooLarge.Body.String(), "app_data_snapshot_too_large")

	success := post(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statement":"DELETE FROM items","expected_changes":2,"max_snapshot_bytes":67108864}`)
	require.Equal(t, http.StatusOK, success.Code, success.Body.String())
	var response struct {
		CommandID string                      `json:"command_id"`
		Result    strategy.AppDataWriteResult `json:"result"`
		Audit     struct {
			Verb    string `json:"verb"`
			Outcome string `json:"outcome"`
		} `json:"audit"`
	}
	require.NoError(t, json.Unmarshal(success.Body.Bytes(), &response))
	require.NotEmpty(t, response.CommandID)
	require.True(t, response.Result.Verified)
	require.Equal(t, int64(2), response.Result.RowsAffected)
	require.Contains(t, response.Result.BackupPath, ".dc-backup-")
	require.Equal(t, uint64(67108864), response.Result.SnapshotLimitBytes)
	require.Len(t, response.Result.SnapshotSHA256, 64)
	require.Len(t, response.Result.BackupSHA256, 64)
	require.Len(t, response.Result.WrittenSHA256, 64)
	require.Equal(t, 1, response.Result.SnapshotChunks)
	require.Equal(t, "app-data-write", response.Audit.Verb)
	require.Equal(t, "success", response.Audit.Outcome)
	require.Equal(t, "DELETE FROM items", fixture.writeSpec.Statement)
	require.Empty(t, fixture.writeSpec.Statements)

	migration := post(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statements":["CREATE TABLE audit (id INTEGER PRIMARY KEY)","INSERT INTO audit (id) VALUES (1)"]}`)
	require.Equal(t, http.StatusOK, migration.Code, migration.Body.String())
	require.Empty(t, fixture.writeSpec.Statement)
	require.Equal(t, []string{"CREATE TABLE audit (id INTEGER PRIMARY KEY)", "INSERT INTO audit (id) VALUES (1)"}, fixture.writeSpec.Statements)

	migrationExpectation := post(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statements":["DELETE FROM items"],"expected_changes":1}`)
	require.Equal(t, http.StatusBadRequest, migrationExpectation.Code, migrationExpectation.Body.String())

	mismatch := post(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statement":"DELETE FROM items","expected_changes":1}`)
	require.Equal(t, http.StatusConflict, mismatch.Code, mismatch.Body.String())
	require.Contains(t, mismatch.Body.String(), "app_data_write_expectation_mismatch")

	observation, err := service.AcquireObservationContext(context.Background(), "app-device", "observer", time.Minute)
	require.NoError(t, err)
	observationLease := post(`{"actor":"observer","lease_token":"` + observation.LeaseToken + `","confirmed":true,"path":"databases/app.db","statement":"DELETE FROM items"}`)
	require.Equal(t, http.StatusConflict, observationLease.Code, observationLease.Body.String())
	require.Contains(t, observationLease.Body.String(), "observation session cannot authorize input")
}

func TestDeviceAppDataWriteStreamEmitsProgressAndResultOrError(t *testing.T) {
	service := internal.New(strategyregistry.New(&appInventoryFixture{Strategy: fakes.New("app-fixture", strategy.StatusAvailable)}))
	require.NotEmpty(t, service.Devices(context.Background()))
	lease, err := service.Acquire("app-device", "tester", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	stream := func(body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/v1/devices/app-device/applications/com.example.app/data/write/stream", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, request)
		return response
	}
	parseEvents := func(body string) []map[string]any {
		var events []map[string]any
		for _, line := range strings.Split(body, "\n") {
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var event map[string]any
			require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event))
			events = append(events, event)
		}
		return events
	}

	success := stream(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statement":"DELETE FROM items","expected_changes":2}`)
	require.Equal(t, http.StatusOK, success.Code, success.Body.String())
	require.Contains(t, success.Header().Get("Content-Type"), "text/event-stream")
	events := parseEvents(success.Body.String())
	require.GreaterOrEqual(t, len(events), 3)
	require.Equal(t, "progress", events[0]["event"])
	require.Equal(t, "starting", events[0]["stage"])
	sawSnapshotProgress := false
	for _, event := range events[:len(events)-1] {
		require.Equal(t, "progress", event["event"])
		if event["stage"] == "snapshot" && event["chunks_done"] == float64(2) {
			sawSnapshotProgress = true
		}
	}
	require.True(t, sawSnapshotProgress)
	final := events[len(events)-1]
	require.Equal(t, "result", final["event"])
	response := final["response"].(map[string]any)
	require.Equal(t, "success", response["audit"].(map[string]any)["outcome"])
	require.Equal(t, true, response["result"].(map[string]any)["verified"])

	tooLarge := stream(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":true,"path":"databases/app.db","statement":"DELETE FROM items","max_snapshot_bytes":1024}`)
	require.Equal(t, http.StatusOK, tooLarge.Code, tooLarge.Body.String())
	events = parseEvents(tooLarge.Body.String())
	require.NotEmpty(t, events)
	last := events[len(events)-1]
	require.Equal(t, "error", last["event"])
	require.Equal(t, "app_data_snapshot_too_large", last["code"])
	require.Equal(t, float64(http.StatusConflict), last["status"])

	unconfirmed := stream(`{"actor":"tester","lease_token":"` + lease.LeaseToken + `","confirmed":false,"path":"databases/app.db","statement":"DELETE FROM items"}`)
	require.Equal(t, http.StatusPreconditionRequired, unconfirmed.Code, unconfirmed.Body.String())
	require.Contains(t, unconfirmed.Body.String(), "confirmation_required")
	require.NotContains(t, unconfirmed.Body.String(), "text/event-stream")
}
