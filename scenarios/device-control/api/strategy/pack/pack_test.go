package pack

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/packs"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const strategyTool = `import base64, json, os, sys
mode = sys.argv[1]
args = json.loads(sys.stdin.read() or "{}")
state_path = os.path.join(os.getcwd(), "pack-state.json")
state = {}
if os.path.exists(state_path):
    with open(state_path) as handle:
        state = json.load(handle)
if mode == "state":
    if "value" in args:
        state[args["property"]] = args["value"]
        with open(state_path, "w") as handle:
            json.dump(state, handle)
        print(json.dumps({"value": args["value"]}))
    else:
        print(json.dumps({"value": state.get(args["property"], "off")}))
elif mode == "media":
    with open(os.path.join(os.getcwd(), "media.log"), "a") as handle:
        handle.write(args.get("action", "") + " " + str(args.get("value", "")) + "\n")
    print(json.dumps({"ok": True}))
elif mode == "sensor":
    print(json.dumps({"readings": [{"name": "temperature", "value": 21.5, "unit": "C"}]}))
elif mode == "observe":
    png = base64.b64encode(bytes.fromhex("89504e470d0a1a0a0000000d49484452000000010000000108060000001f15c4890000000d49444154789c6360000002000154a24f5d0000000049454e44ae426082")).decode()
    print(json.dumps({"media_type": "image/png", "data": png}))
`

func writeStrategyPack(t *testing.T) *packs.Store {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "test-device")
	if err := os.MkdirAll(filepath.Join(dir, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{
		"schema": packs.Schema, "id": "test-device", "title": "Test device", "device_class": "speaker",
		"version": "1.0.0", "physical_policy": "ask",
		"capabilities": []any{
			map[string]any{"id": "device.power", "kind": "property", "modality": "property", "safety": "free",
				"actions": []any{
					map[string]any{"name": "get", "tool": "state", "args": map[string]any{"property": "${name}"}},
					map[string]any{"name": "set", "tool": "state", "args": map[string]any{"property": "${name}", "value": "${value}"}},
				},
				"properties": []any{map[string]any{"name": "power", "value_type": "string", "writable": true, "enumeration": []string{"off", "on"}, "state_class": "state-bearing"}},
			},
			map[string]any{"id": "device.climate", "kind": "sensor", "modality": "sensor", "safety": "free",
				"actions": []any{map[string]any{"name": "read", "tool": "sensor"}}},
			map[string]any{"id": "device.media", "kind": "media", "modality": "media", "safety": "free",
				"actions": []any{
					map[string]any{"name": "play", "tool": "media", "args": map[string]any{"action": "${action}"}},
					map[string]any{"name": "volume", "tool": "media", "args": map[string]any{"action": "${action}", "value": "${value}"}},
				}},
			map[string]any{"id": "device.screen", "kind": "observation", "modality": "screenshot", "safety": "free",
				"actions": []any{map[string]any{"name": "observe", "tool": "observe"}}},
		},
		"tools": []any{
			map[string]any{"id": "state", "command": []string{"python3", "tools/tool.py", "state"}, "output": "json",
				"args_schema": map[string]any{"type": "object", "properties": map[string]any{"property": map[string]any{"type": "string"}}, "required": []string{"property"}}},
			map[string]any{"id": "sensor", "command": []string{"python3", "tools/tool.py", "sensor"}, "output": "json"},
			map[string]any{"id": "media", "command": []string{"python3", "tools/tool.py", "media"}, "output": "json",
				"args_schema": map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "string"}, "value": map[string]any{}}}},
			map[string]any{"id": "observe", "command": []string{"python3", "tools/tool.py", "observe"}, "output": "json"},
		},
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pack.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tools", "tool.py"), []byte(strategyTool), 0o644); err != nil {
		t.Fatal(err)
	}
	store := packs.New(root)
	if _, err := store.Activate("test-device", nil); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestPackStrategyEnumeratesDescribesAndDrivesEveryModality(t *testing.T) {
	ctx := context.Background()
	store := writeStrategyPack(t)
	base := New(store)

	devices, err := base.Enumerate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 1 || devices[0].ID != "pack:test-device" || devices[0].DeviceClass != "speaker" || devices[0].StrategyID != StrategyID {
		t.Fatalf("unexpected enumerated devices: %+v", devices)
	}
	bound := base.ForDevice("test-device")
	declaration, err := bound.Describe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if declaration.Status != strategy.StatusAvailable {
		t.Fatalf("bound pack should be available: %+v", declaration)
	}
	for _, name := range []string{strategy.CapProperty, strategy.CapSensor, strategy.CapMedia, strategy.CapScreenshot} {
		if declaration.Capabilities[name].Status != strategy.StatusAvailable {
			t.Errorf("capability %s should be available: %+v", name, declaration.Capabilities[name])
		}
	}
	if len(declaration.Properties) != 1 || declaration.Properties[0].Name != "power" {
		t.Fatalf("properties not projected: %+v", declaration.Properties)
	}

	actuator, ok := bound.(strategy.PropertyActuator)
	if !ok {
		t.Fatal("pack strategy must implement PropertyActuator")
	}
	value, err := actuator.GetProperty(ctx, "power")
	if err != nil || value != "off" {
		t.Fatalf("GetProperty = %v, %v", value, err)
	}
	if err := actuator.SetProperty(ctx, strategy.PropertySet{Name: "power", Value: "on"}); err != nil {
		t.Fatal(err)
	}
	value, err = actuator.GetProperty(ctx, "power")
	if err != nil || value != "on" {
		t.Fatalf("GetProperty after set = %v, %v", value, err)
	}
	if err := actuator.SetProperty(ctx, strategy.PropertySet{Name: "power", Value: "burst"}); err == nil {
		t.Fatal("enumeration violation should be refused before invoking the tool")
	}
	state, err := bound.(strategy.StateReader).ReadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Properties["power"].Value != "on" || state.Properties["power"].Status != strategy.StatusAvailable {
		t.Fatalf("ReadState did not project the property: %+v", state.Properties)
	}

	readings, err := bound.(strategy.SensorReader).ReadSensors(ctx)
	if err != nil || len(readings) != 1 || readings[0].Name != "temperature" {
		t.Fatalf("ReadSensors = %+v, %v", readings, err)
	}
	media := bound.(strategy.MediaController)
	if err := media.ControlMedia(ctx, strategy.MediaCommand{Action: "play"}); err != nil {
		t.Fatal(err)
	}
	if err := media.ControlMedia(ctx, strategy.MediaCommand{Action: "volume", Value: 3}); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(store.Root(), "test-device", "media.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "play") || !strings.Contains(string(log), "volume 3") {
		t.Fatalf("media actions not invoked with rendered arguments:\n%s", log)
	}
	frame, err := bound.(strategy.Observer).Observe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if frame.Width != 1 || frame.Height != 1 || frame.MediaType != "image/png" || len(frame.Bytes) == 0 {
		t.Fatalf("unexpected observed frame: %+v", frame)
	}

	report := strategy.Verify(ctx, bound)
	if len(report.Failed) != 0 || report.Status != strategy.StatusAvailable {
		t.Fatalf("bound pack failed strategy conformance: %+v", report)
	}
	for _, proof := range []string{"property", "sensor", "media", "observe-interface", "state-reader"} {
		found := false
		for _, passed := range report.Passed {
			if passed == proof {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("conformance report missing %q: %v", proof, report.Passed)
		}
	}
}

func TestPackStrategyProjectsOnlyEnabledCapabilities(t *testing.T) {
	ctx := context.Background()
	store := writeStrategyPack(t)
	if _, err := store.Activate("test-device", []string{"device.power"}); err != nil {
		t.Fatal(err)
	}
	bound := New(store).ForDevice("test-device")
	declaration, err := bound.Describe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if declaration.Capabilities[strategy.CapMedia].Status == strategy.StatusAvailable {
		t.Fatal("disabled media capability must not be advertised")
	}
	if !strings.Contains(declaration.Capabilities[strategy.CapMedia].Reason, "not enabled") {
		t.Fatalf("disabled capability reason missing: %+v", declaration.Capabilities[strategy.CapMedia])
	}
	if err := bound.(strategy.MediaController).ControlMedia(ctx, strategy.MediaCommand{Action: "play"}); err == nil {
		t.Fatal("disabled capability must not execute")
	}
}

func TestPackStrategyBaseWithoutActivePacksIsUnavailable(t *testing.T) {
	declaration, err := New(packs.New(t.TempDir())).Describe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if declaration.Status != strategy.StatusUnavailable {
		t.Fatalf("empty pack store should be unavailable: %+v", declaration)
	}
}
