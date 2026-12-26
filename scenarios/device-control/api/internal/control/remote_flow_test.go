package control

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"github.com/vrooli/vrooli/scenarios/device-control/flowbundle"
)

func remoteFlowBundleFixture(t *testing.T, ref evidence.Reference, payload []byte, resultPatch func(map[string]any)) []byte {
	t.Helper()
	file := filepath.Join(t.TempDir(), "evidence.bin")
	if err := os.WriteFile(file, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{
		"run_id": "node-run", "disposition": "passed",
		"binding":  map[string]any{"device_id": "node-device", "transport": "remote", "lease_id": "node-lease"},
		"chapters": []map[string]any{{"id": "wait", "title": "wait", "disposition": "passed", "message": "completed", "evidence_ids": []string{ref.ID}}},
		"evidence": []evidence.Reference{ref},
	}
	if resultPatch != nil {
		resultPatch(result)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var bundle bytes.Buffer
	if err := flowbundle.WriteFiles(&bundle, encoded, []flowbundle.EvidenceFile{{ID: ref.ID, Path: file}}); err != nil {
		t.Fatal(err)
	}
	return bundle.Bytes()
}

func TestRemoteFlowDispatchesEncodedFlowAndImportsBundle(t *testing.T) {
	service, err := NewWithDB(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)), nil, evidenceRoots(t))
	if err != nil {
		t.Fatal(err)
	}
	service.devices.UpsertIdentity(devicedomain.Record{
		ID: "remote-tv", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1",
		StrategyID: "phone-1", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: time.Now().UTC(),
	})
	payload := []byte("captured-frame")
	ref, err := evidence.NewReference("ev-1", payload, evidence.Result{Bytes: payload, Policy: evidence.DefaultPolicy})
	if err != nil {
		t.Fatal(err)
	}
	ref.Producer = "device-control"
	bundleBytes := remoteFlowBundleFixture(t, ref, payload, nil)
	dispatcher := &capturingDispatch{run: FleetRun{ID: "run-1", NodeID: "mac-mini", ExitCode: 0, ArtifactRefs: []string{"bridge://run/run-1/flow-bundle.tar.gz"}}}
	leases := &stubLeases{}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(leases)
	service.SetBridgeArtifacts(&stubArtifacts{art: FleetArtifact{RunID: "run-1", Name: "flow-bundle.tar.gz", MediaType: "application/gzip", Data: bundleBytes}})
	lease, err := service.Acquire("remote-tv", "owner", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	flow := Flow{ID: "remote-flow", Steps: []Step{{ID: "wait", Kind: "wait", Arguments: map[string]any{"settle_ms": float64(1)}}}}
	result, err := service.RunWithLeaseConfirmed(t.Context(), flow, "remote-tv", "owner", lease.LeaseToken, false)
	if err != nil {
		t.Fatalf("remote flow: %v", err)
	}
	if result.RunID != "node-run" || result.Disposition != "passed" || result.Binding.DeviceID != "remote-tv" || result.Binding.LeaseID != lease.ID {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Evidence) != 1 || result.Evidence[0].Producer != "device-control@mac-mini" {
		t.Fatalf("evidence = %+v", result.Evidence)
	}
	stream, kind, err := service.OpenArtifact(t.Context(), "ev-1")
	if err != nil {
		t.Fatalf("open imported evidence: %v", err)
	}
	imported, _ := io.ReadAll(stream)
	_ = stream.Close()
	if string(imported) != string(payload) || kind != "image" {
		t.Fatalf("imported evidence = %q kind=%q", imported, kind)
	}
	if dispatcher.got.Verb != "flow run" || dispatcher.got.NodeID != "mac-mini" || dispatcher.got.DeviceID != "remote-tv" ||
		dispatcher.got.LeaseToken != lease.LeaseToken || dispatcher.got.Actor != "owner" || dispatcher.got.TimeoutSeconds < 1 {
		t.Fatalf("dispatch job = %+v", dispatcher.got)
	}
	var encoded, deviceID, token string
	for index := 0; index+1 < len(dispatcher.got.Args); index++ {
		switch dispatcher.got.Args[index] {
		case "--encoded-flow":
			encoded = dispatcher.got.Args[index+1]
		case "--device":
			deviceID = dispatcher.got.Args[index+1]
		case "--lease":
			token = dispatcher.got.Args[index+1]
		}
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode dispatched flow: %v", err)
	}
	var dispatched Flow
	if err := json.Unmarshal(raw, &dispatched); err != nil || dispatched.ID != flow.ID || len(dispatched.Steps) != 1 {
		t.Fatalf("dispatched flow = %+v, %v", dispatched, err)
	}
	if deviceID != "serial-1" || token != lease.LeaseToken {
		t.Fatalf("flow arguments = device %q lease %q", deviceID, token)
	}
	if len(leases.held) != 1 || leases.held[0] != "remote-tv:"+lease.LeaseToken || len(leases.released) != 1 {
		t.Fatalf("Bridge reach = held %v released %v", leases.held, leases.released)
	}
	if _, ok := service.runs[result.RunID]; !ok {
		t.Fatal("remote flow result was not published for export and retention")
	}
}

func TestRemoteFlowRejectsMissingOrCorruptEvidence(t *testing.T) {
	payload := []byte("captured-frame")
	ref, err := evidence.NewReference("ev-1", payload, evidence.Result{Bytes: payload, Policy: evidence.DefaultPolicy})
	if err != nil {
		t.Fatal(err)
	}
	ref.SHA256 = strings.Repeat("0", 64)
	ref.Checksum = ref.SHA256
	bundleBytes := remoteFlowBundleFixture(t, ref, payload, nil)
	if len(bundleBytes) == 0 {
		t.Fatal("fixture bundle was empty")
	}
	service, err := NewWithDB(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)), nil, evidenceRoots(t))
	if err != nil {
		t.Fatal(err)
	}
	service.devices.UpsertIdentity(devicedomain.Record{
		ID: "remote-tv", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1", StrategyID: "phone-1",
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(),
	})
	service.SetFleetDispatch(&capturingDispatch{run: FleetRun{ID: "run-1", NodeID: "mac-mini", ExitCode: 0, ArtifactRefs: []string{"bridge://run/run-1/flow-bundle.tar.gz"}}})
	service.SetBridgeDeviceLeases(&stubLeases{})
	service.SetBridgeArtifacts(&stubArtifacts{art: FleetArtifact{RunID: "run-1", Name: "flow-bundle.tar.gz", MediaType: "application/gzip", Data: bundleBytes}})
	lease, err := service.Acquire("remote-tv", "owner", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RunWithLeaseConfirmed(t.Context(), Flow{Steps: []Step{{ID: "wait", Kind: "wait"}}}, "remote-tv", "owner", lease.LeaseToken, false); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("corrupt evidence error = %v", err)
	}
	if len(service.runs) != 0 {
		t.Fatalf("corrupt remote run was published: %v", service.runs)
	}
	if _, _, err := service.OpenArtifact(t.Context(), "ev-1"); err == nil {
		t.Fatal("corrupt evidence must not be retained")
	}
}

func TestNodeFlowAcceptsBridgeConfirmedLeaseAcrossCrossNodeSerial(t *testing.T) {
	svc, _, phone := pairedPhone(t)
	ctx := t.Context()
	if len(svc.Devices(ctx)) == 0 {
		t.Fatal("node discovered no fixture device")
	}
	leases := &stubLeases{}
	if err := leases.Hold(ctx, svc.deviceReachID(localUSB), "bridge-token", "control-plane", time.Minute); err != nil {
		t.Fatal(err)
	}
	svc.SetBridgeDeviceLeases(leases)
	flow := Flow{Steps: []Step{
		{ID: "first", Kind: "key", Target: "HOME"},
		{ID: "second", Kind: "key", Target: "HOME"},
	}}
	result, err := svc.RunWithLeaseConfirmed(ctx, flow, "SERIAL1234", "control-plane", "bridge-token", true)
	if err != nil {
		t.Fatalf("node flow: %v", err)
	}
	if result.Disposition != "passed" || len(result.Chapters) != 2 {
		t.Fatalf("result = %+v", result)
	}
	if len(phone.Calls()) != 2 {
		t.Fatalf("device calls = %d, want both steps under one routed session", len(phone.Calls()))
	}
	if result.Binding.DeviceID != localUSB {
		t.Fatalf("binding = %+v, want local inventory id", result.Binding)
	}
}

type revokeAfterChecks struct {
	held      bool
	checks    int
	releaseAt int
}

func (r *revokeAfterChecks) Hold(_ context.Context, _, _, _ string, _ time.Duration) error {
	r.held = true
	return nil
}
func (r *revokeAfterChecks) Release(_ context.Context, _, _ string) error { r.held = false; return nil }
func (r *revokeAfterChecks) Held(_ context.Context, _, _ string) (bool, time.Time, error) {
	if !r.held {
		return false, time.Time{}, nil
	}
	r.checks++
	if r.checks == r.releaseAt {
		r.held = false
	}
	return true, time.Now().Add(time.Minute), nil
}

func TestNodeFlowRevalidatesBridgeLeaseBeforeEachStep(t *testing.T) {
	svc, _, phone := pairedPhone(t)
	ctx := t.Context()
	if len(svc.Devices(ctx)) == 0 {
		t.Fatal("node discovered no fixture device")
	}
	leases := &revokeAfterChecks{releaseAt: 3}
	if err := leases.Hold(ctx, svc.deviceReachID(localUSB), "bridge-token", "control-plane", time.Minute); err != nil {
		t.Fatal(err)
	}
	svc.SetBridgeDeviceLeases(leases)
	flow := Flow{Steps: []Step{
		{ID: "first", Kind: "key", Target: "HOME"},
		{ID: "second", Kind: "key", Target: "HOME"},
	}}
	result, err := svc.RunWithLeaseConfirmed(ctx, flow, "SERIAL1234", "control-plane", "bridge-token", true)
	if err != nil {
		t.Fatalf("node flow: %v", err)
	}
	if result.Disposition != "failed" || len(result.Chapters) != 2 || result.Chapters[1].Disposition != "failed" {
		t.Fatalf("result = %+v, want the second step refused after Bridge reach loss", result)
	}
	if len(phone.Calls()) != 1 {
		t.Fatalf("device calls = %d, want only the first step before lease loss", len(phone.Calls()))
	}
}
