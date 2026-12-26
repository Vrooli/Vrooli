package control

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	devicesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	devicesv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/shared"
	"google.golang.org/protobuf/types/known/structpb"
	_ "modernc.org/sqlite"
)

type systemInventoryHandlerFixture struct {
	*fakes.Strategy
	inventory strategy.SystemInventory
}

func (f *systemInventoryHandlerFixture) InspectSystemInventory(context.Context) (strategy.SystemInventory, error) {
	return f.inventory, nil
}

func (f *systemInventoryHandlerFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: "phone", Serial: "serial", IdentityKey: "serial", IdentityKind: "adb-serial", StrategyID: f.ID(), Transport: "usb", Health: strategy.StatusAvailable}}, nil
}

func TestInspectSystemInventoryHandlerReturnsBoundedInventoryAndAuditReceipt(t *testing.T) {
	fixture := &systemInventoryHandlerFixture{Strategy: fakes.New("inventory", strategy.StatusAvailable), inventory: strategy.SystemInventory{CPULogicalCores: 4, InstalledPackages: []string{"com.example.app"}, PackagesTruncated: true, ObservedAt: time.Now().UTC()}}
	// Seed the service with the strategy identity through its normal device inventory path.
	service := internal.New(strategyregistry.New(fixture))
	service.Devices(context.Background())
	devices := service.Devices(context.Background())
	require.NotEmpty(t, devices)
	deviceID := devices[0].ID
	lease, err := service.Acquire(deviceID, "operator", time.Minute)
	require.NoError(t, err)
	handler := &deviceConnect{h: &handler{service: service}}
	response, err := handler.InspectSystemInventory(context.Background(), connect.NewRequest(&devicesv1.InspectSystemInventoryRequest{DeviceId: deviceID, Actor: "operator", LeaseToken: lease.LeaseToken}))
	require.NoError(t, err)
	require.Equal(t, uint32(4), response.Msg.CpuLogicalCores)
	require.Equal(t, []string{"com.example.app"}, response.Msg.InstalledPackages)
	require.True(t, response.Msg.PackagesTruncated)
	require.NotEmpty(t, response.Msg.AuditId)
}

type captureAudioCapabilityFixture struct {
	*fakes.Strategy
	starts int
	stops  int
}

func (f *captureAudioCapabilityFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: "audio-gate-target", Name: "Audio gate fixture", StrategyID: f.ID(), Transport: "usb", Health: strategy.StatusAvailable}}, nil
}

func (f *captureAudioCapabilityFixture) StartRecording(context.Context, strategy.ClaimClass) (strategy.RecordingHandle, error) {
	f.starts++
	return strategy.RecordingHandle{ID: "audio-gate-recording"}, nil
}

func (f *captureAudioCapabilityFixture) StopRecording(context.Context, strategy.RecordingHandle) (strategy.RecordingArtifact, error) {
	f.stops++
	return strategy.RecordingArtifact{}, nil
}

func TestTypedCaptureRequiresAudioAndRefusesVideoOnlyRouteBeforeStart(t *testing.T) {
	fixture := &captureAudioCapabilityFixture{Strategy: fakes.New("audio-gate", strategy.StatusAvailable, strategy.CapScreenRecording)}
	service := internal.New(strategyregistry.New(fixture))
	devices := service.Devices(context.Background())
	require.Len(t, devices, 1)
	router := mux.NewRouter()
	registerConnectServices(router, &handler{service: service})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := devicesv1connect.NewDeviceServiceClient(server.Client(), server.URL)
	response, err := client.CaptureDevice(context.Background(), connect.NewRequest(&devicesv1.CaptureDeviceRequest{
		Device: devices[0].ID, Actor: "operator", Kind: "recording", Seconds: 5, RequireAudio: true,
	}))
	require.NoError(t, err)
	require.Equal(t, "capability_gap", response.Msg.Disposition)
	require.Equal(t, devices[0].ID, response.Msg.DeviceId)
	require.NotEmpty(t, response.Msg.NextAction)
	require.Zero(t, fixture.starts, "typed `require_audio` must reach the serving capture owner before recording starts")
	require.Zero(t, fixture.stops)
}

func TestHTTPCapturePassesSixtySecondRequiredAudioRequestToOwner(t *testing.T) {
	fixture := &captureAudioCapabilityFixture{Strategy: fakes.New("audio-gate", strategy.StatusAvailable, strategy.CapScreenRecording)}
	service := internal.New(strategyregistry.New(fixture))
	// Capture accepts an existing identity. Discover it just as a client would.
	devices := service.Devices(t.Context())
	require.Len(t, devices, 1)
	router := mux.NewRouter()
	Module(service).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/devices/"+devices[0].ID+"/capture", strings.NewReader(`{"kind":"recording","seconds":60,"require_audio":true}`))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		var problem struct {
			Error struct{ Code, Message string }
		}
		require.NoError(t, json.NewDecoder(response.Body).Decode(&problem))
		t.Fatalf("capture returned %d: %s %s", response.StatusCode, problem.Error.Code, problem.Error.Message)
	}
	var result internal.RunResult
	require.NoError(t, json.NewDecoder(response.Body).Decode(&result))
	require.Equal(t, "capability_gap", result.Disposition, "60-second request must reach strategy capability preflight")
	require.Equal(t, "audio-gate-target", result.Binding.DeviceID)
	require.Contains(t, result.Chapters[0].Message, "recording with audio")
	require.Zero(t, fixture.starts, "unsupported audio refuses before recorder dispatch")
	require.Zero(t, fixture.stops)
}

type failingRemoteDiscovery struct{}

func (failingRemoteDiscovery) DiscoverMDNS(context.Context) ([]androidtvremote.Device, error) {
	return nil, errors.New("multicast interface unavailable")
}

type castDiscoveryFixture struct{}

func (castDiscoveryFixture) DiscoverCast(context.Context) ([]googlecast.Device, error) {
	return []googlecast.Device{{ID: "cast-id-1", Name: "Living Room", Endpoint: "192.168.1.158:8009", Address: "192.168.1.158", Port: 8009, Service: "_googlecast._tcp", TXT: map[string]string{"id": "cast-id-1", "fn": "Living Room"}, IdentityKey: "cast-id-1"}}, nil
}

type remoteDiscoveryFixture struct{}

func (remoteDiscoveryFixture) DiscoverMDNS(context.Context) ([]androidtvremote.Device, error) {
	return []androidtvremote.Device{{Serial: "bt-1", IdentityKey: "bt-1", Name: "Living Room", Endpoint: "192.168.1.158:6466"}}, nil
}

func TestAcquireRequestUsesDistinctSnakeCaseFields(t *testing.T) {
	var got acquireRequest
	err := json.Unmarshal([]byte(`{"device_id":"phone-1","actor":"operator","ttl_seconds":90}`), &got)
	require.NoError(t, err)
	require.Equal(t, "phone-1", got.DeviceID)
	require.Equal(t, "operator", got.Actor)
	require.Equal(t, 90, got.TTLSeconds)
}

func TestFlowRequestUsesOneSnakeCaseConvention(t *testing.T) {
	var got flowRequest
	err := json.Unmarshal([]byte(`{"flow":{"id":"flow-1","name":"wake","redact_sensitive_content":true,"steps":[{"id":"wake","kind":"key","required_capabilities":["input"],"target":"KEYCODE_WAKEUP","timeout_ms":5000,"arguments":{"settle_ms":25}}]},"strategy_id":"android-adb","device_id":"phone-1","actor":"operator"}`), &got)
	require.NoError(t, err)
	require.Equal(t, "flow-1", got.Flow.ID)
	require.Equal(t, "wake", got.Flow.Name)
	require.Len(t, got.Flow.Steps, 1)
	require.Equal(t, "KEYCODE_WAKEUP", got.Flow.Steps[0].Target)
	require.Equal(t, int64(5000), got.Flow.Steps[0].TimeoutMS)
	require.Equal(t, "android-adb", got.StrategyID)
	require.Equal(t, "phone-1", got.DeviceID)
	require.Equal(t, "operator", got.Actor)
	require.True(t, got.Flow.RedactSensitiveContent)
}

func TestFlowProtoCarriesExplicitTransport(t *testing.T) {
	got := flowFromProto(&sharedv1.Flow{Id: "flow-1", Transport: "wireless", RedactSensitiveContent: true})
	require.Equal(t, "wireless", got.Transport)
	require.True(t, got.RedactSensitiveContent)
}

func TestFlowProtoCarriesReliabilityContract(t *testing.T) {
	expected, err := structpb.NewValue(30.0)
	require.NoError(t, err)
	got := flowFromProto(&sharedv1.Flow{
		MaxDurationMs:       5000,
		RetryBudget:         2,
		ApplicationId:       "editor",
		ApplicationRevision: "editor-v1",
		Steps: []*sharedv1.Step{{
			Id: "set", Kind: "property-set", ObservationRequired: true, RetryBudget: 1, IdempotencyKey: "set-once",
			Preconditions: []*sharedv1.Condition{{Kind: "property-equals", Target: "volume", Expected: expected}},
		}},
	})
	require.Equal(t, int64(5000), got.MaxDurationMS)
	require.Equal(t, 2, got.RetryBudget)
	require.Equal(t, "editor", got.ApplicationID)
	require.Equal(t, "editor-v1", got.ApplicationRevision)
	require.True(t, got.Steps[0].ObservationRequired)
	require.Equal(t, 1, got.Steps[0].RetryBudget)
	require.Equal(t, "set-once", got.Steps[0].IdempotencyKey)
	require.Equal(t, 30.0, got.Steps[0].Preconditions[0].Expected)
}

func TestRunResultProtoCarriesDisconnectMetadata(t *testing.T) {
	got := runResultProto(internal.RunResult{RunID: "run-1", Disposition: "device_disconnected", Incomplete: true, DisconnectReason: "ADB endpoint disappeared", DisconnectStep: "actuate", Binding: internal.RunBinding{DeviceID: "phone-1", Transport: "usb", LeaseID: "lease-1", LeaseEpoch: 4, ApplicationID: "app", ApplicationRevision: "rev", SavedFlowID: "flow-7", SavedFlowVersion: 3, ContextKey: "settings:v1"}, Chapters: []internal.Chapter{{ID: "actuate", Attempts: 2, FailureClass: "transport", FailureCode: "screen-off", EvidenceIDs: []string{"e1"}, Outcome: &internal.OperationOutcome{Action: "launch", DispatchStatus: "adapter_error", ObservationStatus: "matching", PostconditionStatus: "verified", CausalityStatus: "unproven"}}}})
	require.Equal(t, "run-1", got.RunId)
	require.Equal(t, "device_disconnected", got.Disposition)
	require.True(t, got.Incomplete)
	require.Equal(t, "ADB endpoint disappeared", got.DisconnectReason)
	require.Equal(t, "actuate", got.DisconnectStep)
	require.Equal(t, "phone-1", got.Binding.DeviceId)
	require.Equal(t, "flow-7", got.Binding.SavedFlowId)
	require.Equal(t, int32(3), got.Binding.SavedFlowVersion)
	require.Equal(t, "settings:v1", got.Binding.ContextKey)
	require.Equal(t, uint64(4), got.Binding.LeaseEpoch)
	require.Equal(t, int32(2), got.Chapters[0].Attempts)
	require.Equal(t, "transport", got.Chapters[0].FailureClass)
	require.Equal(t, "screen-off", got.Chapters[0].FailureCode)
	require.Equal(t, []string{"e1"}, got.Chapters[0].EvidenceIds)
	require.Equal(t, "launch", got.Chapters[0].Outcome.Action)
	require.Equal(t, "adapter_error", got.Chapters[0].Outcome.DispatchStatus)
	require.Equal(t, "matching", got.Chapters[0].Outcome.ObservationStatus)
	require.Equal(t, "unproven", got.Chapters[0].Outcome.CausalityStatus)
}

func TestRunResultProtoCarriesArtifactInstallSigner(t *testing.T) {
	digest := strings.Repeat("a", 64)
	got := runResultProto(internal.RunResult{Chapters: []internal.Chapter{{ArtifactInstall: &execution.ArtifactInstallProof{SigningCertificateSHA256: digest, Outcome: &execution.OperationOutcome{Action: "install-artifact", DispatchStatus: "acknowledged", ObservationStatus: "matching", PostconditionStatus: "verified"}}}}})
	require.Equal(t, digest, got.Chapters[0].ArtifactInstall.SigningCertificateSha256)
	require.Equal(t, "install-artifact", got.Chapters[0].ArtifactInstall.Outcome.Action)
}

func TestUnknownDeviceIsBadRequestAndPreservesMessage(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	body := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/acquire", strings.NewReader(`{"device_id":"missing-phone","actor":"operator"}`))
	router.ServeHTTP(body, req)

	require.Equal(t, http.StatusBadRequest, body.Code)
	var response map[string]any
	require.NoError(t, json.Unmarshal(body.Body.Bytes(), &response))
	require.Equal(t, "unknown_device", response["code"])
	require.Contains(t, response["message"], "missing-phone")
}

func TestRunRetentionRequiresSensitiveDataAcknowledgment(t *testing.T) {
	service := internal.New(strategyregistry.New())
	router := mux.NewRouter()
	Module(service).Mount(router)
	for _, body := range []string{"{}", `{"acknowledge_sensitive":false}`} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/flows/run1/retained", strings.NewReader(body)))
		require.Equal(t, http.StatusBadRequest, response.Code)
		require.Contains(t, response.Body.String(), "retention_acknowledgment_required")
	}
	for _, body := range []string{`{"acknowledge_sensitive":true}`, `{"acknowledge_sensitive":true,"expires_at":"2000-01-01T00:00:00Z"}`} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/flows/run1/retained", strings.NewReader(body)))
		require.Equal(t, http.StatusBadRequest, response.Code)
		require.Contains(t, response.Body.String(), "retention_expiry_required")
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/flows/runs", nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"quiesced":false`)
}

func TestRunRetentionDistinguishesMissingRunFromUnavailableStore(t *testing.T) {
	db, err := sql.Open("sqlite", "file:retention-handler-test?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	service, err := internal.NewWithDB(strategyregistry.New(), db)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	call := func() *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/flows/missing/retained", strings.NewReader(`{"acknowledge_sensitive":true,"expires_at":"2099-01-01T00:00:00Z"}`)))
		return response
	}
	response := call()
	require.Equal(t, http.StatusNotFound, response.Code)
	require.Contains(t, response.Body.String(), "live_run_not_found")
	require.NoError(t, db.Close())
	// An unavailable store is reported separately for reads; an uncached ID
	// is refused before attempting a write to the store.
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/flows/missing/retained", nil))
	require.Equal(t, http.StatusInternalServerError, response.Code)
	require.Contains(t, response.Body.String(), "retained_run_read_failed")
}

func TestRetainedArtifactIsReadableWithoutExposingItsPath(t *testing.T) {
	service, err := internal.NewWithDB(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)), nil, filerouting.New(storage.Paths{DataDir: t.TempDir()}))
	require.NoError(t, err)
	result, err := service.Run(context.Background(), internal.Flow{Steps: []internal.Step{{ID: "capture", Kind: "observe"}}}, "phone-1", "operator")
	require.NoError(t, err)
	require.Len(t, result.Evidence, 1)

	router := mux.NewRouter()
	Module(service).Mount(router)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/evidence/"+result.Evidence[0].ID, nil)
	router.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "image/png", response.Header().Get("Content-Type"))
	require.NotEmpty(t, response.Body.Bytes())
}

func TestAndroidConformancePlanAndUnavailableRunAreExplicit(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)))
	router := mux.NewRouter()
	Module(service).Mount(router)

	planResponse := httptest.NewRecorder()
	router.ServeHTTP(planResponse, httptest.NewRequest(http.MethodGet, "/api/v1/conformance/android", nil))
	require.Equal(t, http.StatusOK, planResponse.Code)
	var plan struct {
		ID       string `json:"id"`
		Chapters []any  `json:"chapters"`
	}
	require.NoError(t, json.Unmarshal(planResponse.Body.Bytes(), &plan))
	require.Equal(t, "android-device-capability-self-test-v1", plan.ID)
	require.Len(t, plan.Chapters, 5)

	runResponse := httptest.NewRecorder()
	router.ServeHTTP(runResponse, httptest.NewRequest(http.MethodPost, "/api/v1/conformance/android/run", strings.NewReader(`{"device_id":"phone-1","actor":"operator"}`)))
	require.Equal(t, http.StatusOK, runResponse.Code)
	var result struct {
		Disposition string `json:"disposition"`
		Reason      string `json:"reason"`
		Verdict     struct {
			Disposition int    `json:"disposition"`
			Detail      string `json:"detail"`
		} `json:"verdict"`
	}
	require.NoError(t, json.Unmarshal(runResponse.Body.Bytes(), &result))
	require.Equal(t, "unavailable", result.Disposition)
	require.Contains(t, result.Reason, "not present in device-control inventory")
	require.NotEmpty(t, result.Verdict.Disposition)
	require.Contains(t, result.Verdict.Detail, "device_id=phone-1")
}

func TestDiscoveryReturnsReachableTransportsWhenAnotherBrowseFails(t *testing.T) {
	remote := androidtvremote.New(androidtvremote.WithDiscovery(failingRemoteDiscovery{}))
	cast := googlecast.New(googlecast.WithDiscovery(castDiscoveryFixture{}))
	service := internal.New(strategyregistry.New(remote, cast))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/devices/discover", strings.NewReader(`{"scope":"nearby"}`)))

	require.Equal(t, http.StatusOK, response.Code)
	var body struct {
		Services []map[string]any `json:"services"`
		Health   string           `json:"health"`
		Reason   string           `json:"reason"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Len(t, body.Services, 1)
	require.Equal(t, "google-cast", body.Services[0]["strategy_id"])
	require.Equal(t, float64(8009), body.Services[0]["port"])
	require.Equal(t, "192.168.1.158", body.Services[0]["address"])
	require.Equal(t, map[string]any{"id": "cast-id-1", "fn": "Living Room"}, body.Services[0]["txt"])
	require.Equal(t, "degraded", body.Health)
	require.Contains(t, body.Reason, "android-tv-remote")
}

func TestDiscoveryUsesCanonicalDeviceIDForPairingTarget(t *testing.T) {
	remote := androidtvremote.New(androidtvremote.WithDiscovery(remoteDiscoveryFixture{}))
	service := internal.New(strategyregistry.New(remote))

	found, err := service.DiscoverLAN(context.Background())
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, "android-tv:bt-1", found[0].ID)
}

func TestStrategyListDerivesTiersFromCapabilities(t *testing.T) {
	service := internal.New(strategyregistry.New(googlecast.New(googlecast.WithDiscovery(castDiscoveryFixture{}))))
	router := mux.NewRouter()
	Module(service).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/strategies", nil))
	require.Equal(t, http.StatusOK, response.Code)
	var body struct {
		Strategies []struct {
			ID         string   `json:"id"`
			Tiers      []string `json:"tiers"`
			Substrates []string `json:"substrates"`
			Placement  struct {
				Status string `json:"status"`
			} `json:"placement"`
		} `json:"strategies"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	for _, item := range body.Strategies {
		require.NotEmpty(t, item.Placement.Status, "every strategy reports a placement status")
		if item.ID != "google-cast" {
			continue
		}
		require.ElementsMatch(t, []string{"floor", "property", "sensor", "media"}, item.Tiers)
		return
	}
	t.Fatal("google-cast strategy was not returned")
}

func TestAuthenticationProfileLifecycle(t *testing.T) {
	service := internal.New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)))
	router := mux.NewRouter()
	Module(service).Mount(router)
	create := httptest.NewRecorder()
	router.ServeHTTP(create, httptest.NewRequest(http.MethodPost, "/api/v1/auth/profiles", strings.NewReader(`{"profile":{"id":"profile-1","device_id":"phone-1","method":"pin","credential_identity":"device-control/phone-1/profile-1","credential_field":"unlock","verification":"fresh_lock_state_unlocked"},"actor":"test"}`)))
	require.Equal(t, http.StatusCreated, create.Code)
	require.NotContains(t, create.Body.String(), "value")
	get := httptest.NewRecorder()
	router.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/v1/auth/profiles/profile-1", nil))
	require.Equal(t, http.StatusOK, get.Code)
	var view struct {
		Profile  authdomain.Profile        `json:"profile"`
		Provider authdomain.ProviderStatus `json:"provider"`
	}
	require.NoError(t, json.Unmarshal(get.Body.Bytes(), &view))
	require.Equal(t, "device-control/phone-1/profile-1", view.Profile.CredentialIdentity)
	require.False(t, view.Provider.Configured)
	update := httptest.NewRecorder()
	router.ServeHTTP(update, httptest.NewRequest(http.MethodPut, "/api/v1/auth/profiles/profile-1", strings.NewReader(`{"profile":{"method":"numeric_passcode"},"actor":"test"}`)))
	require.Equal(t, http.StatusOK, update.Code)
	require.Contains(t, update.Body.String(), "numeric_passcode")
	testResponse := httptest.NewRecorder()
	router.ServeHTTP(testResponse, httptest.NewRequest(http.MethodPost, "/api/v1/auth/profiles/profile-1/test", nil))
	require.Equal(t, http.StatusOK, testResponse.Code)
	revoke := httptest.NewRecorder()
	router.ServeHTTP(revoke, httptest.NewRequest(http.MethodDelete, "/api/v1/auth/profiles/profile-1", nil))
	require.Equal(t, http.StatusOK, revoke.Code)
}

func TestUnlockErrorIsRedactedAtTheTransportBoundary(t *testing.T) {
	err := errors.New("runner output contained runtime-only-fixture")
	require.NotContains(t, safeUnlockError(err), "runtime-only-fixture")
	require.Equal(t, "device unlock transaction failed; inspect the typed result and next action", safeUnlockError(err))
	require.Equal(t, "unlock requires an active device lease", safeUnlockError(errors.New("unlock requires an active device lease")))
}

type partialRecordingStrategy struct {
	*fakes.Strategy
	data  []byte
	stops atomic.Int32
}

func (*partialRecordingStrategy) StartRecording(context.Context, strategy.ClaimClass) (strategy.RecordingHandle, error) {
	return strategy.RecordingHandle{ID: "handle", StartedAt: time.Now()}, nil
}
func (s *partialRecordingStrategy) StopRecording(context.Context, strategy.RecordingHandle) (strategy.RecordingArtifact, error) {
	s.stops.Add(1)
	return strategy.RecordingArtifact{Bytes: s.data, Method: "native", ClaimClass: strategy.ClaimTransition}, errors.New("restore failed")
}
func (*partialRecordingStrategy) InspectRecording(context.Context, strategy.RecordingHandle) (strategy.RecordingInspection, error) {
	return strategy.RecordingInspection{State: "process_active", ObservedAt: time.Now().UTC(), Reason: "fixture readback"}, nil
}

func TestInspectRecordingHTTPReturnsReadOnlyOwnerSnapshot(t *testing.T) {
	recorder := &partialRecordingStrategy{Strategy: fakes.New("fake", strategy.StatusAvailable, strategy.CapInput)}
	service := internal.New(strategyregistry.New(recorder))
	session, err := service.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	_, err = service.StartExternalRecording(context.Background(), "fake", "operator", session.LeaseToken)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	body, err := json.Marshal(map[string]string{"device_id": "fake", "lease_token": session.LeaseToken, "handle_id": "handle"})
	require.NoError(t, err)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/recordings/inspect", strings.NewReader(string(body))))
	require.Equal(t, http.StatusOK, response.Code)
	var inspection internal.ExternalRecordingInspection
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &inspection))
	require.Equal(t, "handle", inspection.HandleID)
	require.Equal(t, "active", inspection.OwnerState)
	require.Equal(t, "process_active", inspection.ProcessState)
	require.Equal(t, "fixture readback", inspection.Reason)
	require.Zero(t, recorder.stops.Load(), "inspection must not stop the recording")
}

func TestStopRecordingReturnsRecoveredReferenceAndUncertainStatus(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	require.NoError(t, exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=5:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", path).Run())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	recorder := &partialRecordingStrategy{Strategy: fakes.New("fake", strategy.StatusAvailable, strategy.CapInput), data: data}
	service, err := internal.NewWithDB(strategyregistry.New(recorder), nil, filerouting.New(storage.Paths{DataDir: t.TempDir()}))
	require.NoError(t, err)
	session, err := service.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	_, err = service.StartExternalRecording(context.Background(), "fake", "operator", session.LeaseToken)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	body, err := json.Marshal(map[string]string{"device_id": "fake", "actor": "operator", "lease_token": session.LeaseToken, "handle_id": "handle"})
	require.NoError(t, err)
	call := func() *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/recordings/stop", strings.NewReader(string(body))))
		return response
	}
	first := call()
	require.Equal(t, http.StatusConflict, first.Code)
	var result struct {
		Code      string                           `json:"code"`
		Recovered internal.ExternalRecordingResult `json:"recovered_recording"`
	}
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &result))
	require.Equal(t, "recording_stop_uncertain", result.Code)
	require.NotEmpty(t, result.Recovered.Reference.ID)
	second := call()
	require.Equal(t, http.StatusConflict, second.Code)
	require.Contains(t, second.Body.String(), result.Recovered.Reference.ID)
	require.EqualValues(t, 1, recorder.stops.Load())
}

func TestRunRetentionHTTPShowsSelectedDeadlineOnCaptureListAndRead(t *testing.T) {
	db, err := sql.Open("sqlite", "file:retention-expiry-handler?mode=memory&cache=shared")
	require.NoError(t, err)
	defer db.Close()
	service, err := internal.NewWithDB(strategyregistry.New(fakes.New("fake", strategy.StatusAvailable, strategy.CapInput)), db, filerouting.New(storage.Paths{DataDir: t.TempDir()}))
	require.NoError(t, err)
	result, err := service.Run(context.Background(), internal.Flow{Steps: []internal.Step{{ID: "key", Kind: "key", Target: "HOME"}}}, "fake", "operator")
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	expiry := "2099-01-01T00:00:00Z"
	call := func(method, path, body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
		return response
	}
	path := "/api/v1/flows/" + result.RunID + "/retained"
	response := call(http.MethodPost, path, `{"acknowledge_sensitive":true,"expires_at":"`+expiry+`"}`)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), expiry)
	response = call(http.MethodGet, "/api/v1/flows/retained", "")
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), expiry)
	require.Contains(t, response.Body.String(), result.RunID)
	response = call(http.MethodGet, path, "")
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), expiry)
}
