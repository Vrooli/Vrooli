package packs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testToolScript = `import base64, json, os, sys
mode = sys.argv[1]
args = json.loads(sys.stdin.read() or "{}")
state_path = os.path.join(os.getcwd(), "fixture-state.json")
state = {}
if os.path.exists(state_path):
    with open(state_path) as handle:
        state = json.load(handle)
if mode == "state":
    prop = args.get("property")
    if "value" in args:
        state[prop] = args["value"]
        with open(state_path, "w") as handle:
            json.dump(state, handle)
        print(json.dumps({"value": args["value"]}))
    else:
        print(json.dumps({"value": state.get(prop, "off")}))
elif mode == "media":
    with open(os.path.join(os.getcwd(), "media.log"), "a") as handle:
        handle.write(args.get("action", "") + "\n")
    print(json.dumps({"ok": True}))
elif mode == "sensor":
    print(json.dumps({"readings": [{"name": "temperature", "value": 21.5, "unit": "C"}]}))
elif mode == "observe":
    png = base64.b64encode(bytes.fromhex("89504e470d0a1a0a0000000d49484452000000010000000108060000001f15c4890000000d49444154789c6360000002000154a24f5d0000000049454e44ae426082")).decode()
    print(json.dumps({"media_type": "image/png", "data": png}))
elif mode == "fixture":
    print(json.dumps({"ok": True, "echo": args.get("value")}))
`

func testPackDocument() map[string]any {
	return map[string]any{
		"schema":          Schema,
		"id":              "test-device",
		"title":           "Test device",
		"description":     "Fixture pack with every modality.",
		"device_class":    "appliance",
		"transports":      []string{"network"},
		"version":         "1.0.0",
		"physical_policy": "ask",
		"capabilities": []any{
			map[string]any{
				"id": "device.power", "name": "Power", "kind": "property", "modality": "property", "safety": "free",
				"actions": []any{
					map[string]any{"name": "get", "tool": "state", "args": map[string]any{"property": "${name}"}},
					map[string]any{"name": "set", "tool": "state", "args": map[string]any{"property": "${name}", "value": "${value}"}},
				},
				"properties": []any{
					map[string]any{"name": "power", "value_type": "string", "writable": true, "enumeration": []string{"off", "on"}, "state_class": "state-bearing"},
				},
			},
			map[string]any{
				"id": "device.climate", "name": "Climate", "kind": "sensor", "modality": "sensor", "safety": "free",
				"actions": []any{map[string]any{"name": "read", "tool": "sensor"}},
			},
			map[string]any{
				"id": "device.media", "name": "Media", "kind": "media", "modality": "media", "safety": "free",
				"actions": []any{
					map[string]any{"name": "play", "tool": "media", "args": map[string]any{"action": "${action}"}},
					map[string]any{"name": "volume", "tool": "media", "args": map[string]any{"action": "${action}", "value": "${value}"}},
				},
			},
			map[string]any{
				"id": "device.screen", "name": "Screen", "kind": "observation", "modality": "screenshot", "safety": "free",
				"actions": []any{map[string]any{"name": "observe", "tool": "observe"}},
			},
			map[string]any{
				"id": "device.flight", "name": "Flight", "kind": "content", "modality": "media",
				"physical": true, "actions": []any{map[string]any{"name": "stop", "tool": "media", "args": map[string]any{"action": "stop"}}},
			},
			map[string]any{
				"id": "device.forbidden", "name": "Forbidden", "kind": "content", "modality": "media", "safety": "never",
				"actions": []any{map[string]any{"name": "play", "tool": "media", "args": map[string]any{"action": "play"}}},
			},
		},
		"tools": []any{
			map[string]any{"id": "state", "command": []string{"python3", "tools/tool.py", "state"},
				"args_schema": map[string]any{"type": "object", "properties": map[string]any{"property": map[string]any{"type": "string"}}, "required": []string{"property"}},
				"output":      "json", "timeout_ms": 5000},
			map[string]any{"id": "sensor", "command": []string{"python3", "tools/tool.py", "sensor"}, "output": "json"},
			map[string]any{"id": "media", "command": []string{"python3", "tools/tool.py", "media"}, "output": "json",
				"args_schema": map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "string"}, "value": map[string]any{}}}},
			map[string]any{"id": "observe", "command": []string{"python3", "tools/tool.py", "observe"}, "output": "json"},
			map[string]any{"id": "fixture", "command": []string{"python3", "tools/tool.py", "fixture"}, "output": "json",
				"args_schema": map[string]any{"type": "object", "properties": map[string]any{"value": map[string]any{"type": "integer"}}}},
		},
		"fixtures": []any{
			map[string]any{"id": "echoes-value", "tool": "fixture", "args": map[string]any{"value": 7}, "expect_stdout_contains": `"echo": 7`},
		},
		"provenance": map[string]any{"sources": []string{"unit test"}},
	}
}

func writeTestPack(t *testing.T, root string, doc map[string]any) string {
	t.Helper()
	id := doc["id"].(string)
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(filepath.Join(dir, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, packFileName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tools", "tool.py"), []byte(testToolScript), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestParseAndValidateRejectPatchesAndUnsafePaths(t *testing.T) {
	root := t.TempDir()
	doc := testPackDocument()
	dir := writeTestPack(t, root, doc)
	pack, problems, err := New(root).load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("valid pack reported problems: %v", problems)
	}
	if pack.PhysicalPolicy != PolicyAsk || pack.Tools[0].Output != OutputJSON {
		t.Fatalf("normalization did not fill defaults: %+v", pack)
	}

	bad := testPackDocument()
	bad["id"] = "Bad ID"
	bad["tools"].([]any)[0].(map[string]any)["command"] = []string{"python3", "/etc/passwd"}
	bad["fixtures"].([]any)[0].(map[string]any)["tool"] = "missing"
	raw, _ := json.Marshal(bad)
	parsed, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	problems = Validate(parsed, dir)
	joined := strings.Join(problems, "\n")
	for _, want := range []string{"id must match", "must stay inside the pack", "tool \"missing\" is not declared"} {
		if !strings.Contains(joined, want) {
			t.Errorf("validation problems missing %q:\n%s", want, joined)
		}
	}

	unknown := []byte(`{"schema":"device-control.pack/v1","id":"x","unexpected":true}`)
	if _, err := Parse(unknown); err == nil {
		t.Fatal("unknown fields must be rejected")
	}
}

func TestVerifyReplaysFixturesOnlyWhenAskedAndRecordsEvidence(t *testing.T) {
	root := t.TempDir()
	dir := writeTestPack(t, root, testPackDocument())
	store := New(root)

	report, err := store.Verify("test-device", VerifyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Fixtures != 0 {
		t.Fatalf("static verify should pass without running fixtures: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(dir, evidenceFileName)); !os.IsNotExist(err) {
		t.Fatal("static verify must not write evidence unless recorded")
	}
	foundSkipped := false
	for _, check := range report.Checks {
		if check.Name == "fixtures" && check.Skipped {
			foundSkipped = true
		}
	}
	if !foundSkipped {
		t.Fatalf("fixture check should be reported as skipped: %+v", report.Checks)
	}

	report, err = store.Verify("test-device", VerifyOptions{ReplayFixtures: true, Record: true})
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Fixtures != 1 || report.Recorded == "" {
		t.Fatalf("replay verify failed: %+v", report)
	}
	evidence, err := os.ReadFile(filepath.Join(dir, evidenceFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(evidence), "fixture:echoes-value") || !strings.Contains(string(evidence), "passed") {
		t.Fatalf("evidence file missing fixture result:\n%s", evidence)
	}
}

func TestActivationLifecycleAndSafetyEnvelope(t *testing.T) {
	root := t.TempDir()
	writeTestPack(t, root, testPackDocument())
	store := New(root)
	ctx := context.Background()

	if _, err := store.Activate("test-device", []string{"device.power"}); err != nil {
		t.Fatal(err)
	}
	entries, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].Active || entries[0].EnabledCapabilities[0] != "device.power" {
		t.Fatalf("activation not reflected in list: %+v", entries)
	}
	if _, err := store.Invoke(ctx, "test-device", "device.media", "play", map[string]any{"action": "play"}, InvokeOptions{}); !errors.Is(err, ErrCapabilityDisabled) {
		t.Fatalf("disabled capability should refuse, got %v", err)
	}
	result, err := store.Invoke(ctx, "test-device", "device.power", "set", map[string]any{"name": "power", "value": "on"}, InvokeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if output, _ := result.Output.(map[string]any); output["value"] != "on" {
		t.Fatalf("unexpected tool output: %#v", result.Output)
	}
	if _, err := store.Activate("test-device", []string{"missing"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown capability activation should fail, got %v", err)
	}

	if _, err := store.Activate("test-device", nil); err != nil {
		t.Fatal(err)
	}
	// Physical capability defaults to the pack policy (ask) and needs a grant.
	if _, err := store.Invoke(ctx, "test-device", "device.flight", "stop", map[string]any{"action": "stop"}, InvokeOptions{}); !errors.Is(err, ErrGrantRequired) {
		t.Fatalf("ask action should require grant, got %v", err)
	}
	if _, err := store.Invoke(ctx, "test-device", "device.flight", "stop", map[string]any{"action": "stop"}, InvokeOptions{AllowPhysical: true}); err != nil {
		t.Fatalf("explicit grant should allow ask action: %v", err)
	}
	if _, err := store.Invoke(ctx, "test-device", "device.forbidden", "play", map[string]any{"action": "play"}, InvokeOptions{AllowPhysical: true}); !errors.Is(err, ErrRefused) {
		t.Fatalf("never action should refuse even with grant, got %v", err)
	}

	if err := store.Deactivate("test-device"); err != nil {
		t.Fatal(err)
	}
	if store.Activation("test-device").Active {
		t.Fatal("deactivation did not clear activation")
	}
	if _, err := store.Invoke(ctx, "test-device", "device.power", "get", map[string]any{"name": "power"}, InvokeOptions{}); !errors.Is(err, ErrNotActive) {
		t.Fatalf("inactive pack should refuse invocation, got %v", err)
	}
}

func TestToolSchemaAndMissingPathsAreRejected(t *testing.T) {
	root := t.TempDir()
	doc := testPackDocument()
	writeTestPack(t, root, doc)
	store := New(root)
	if _, err := store.Activate("test-device", []string{"device.power"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Invoke(context.Background(), "test-device", "device.power", "get", map[string]any{"wrong": "power"}, InvokeOptions{}); err == nil {
		t.Fatal("arguments violating args_schema must fail before running the tool")
	}

	missing := testPackDocument()
	missing["id"] = "missing-file"
	dir := writeTestPack(t, root, missing)
	if err := os.Remove(filepath.Join(dir, "tools", "tool.py")); err != nil {
		t.Fatal(err)
	}
	report, err := store.Verify("missing-file", VerifyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK {
		t.Fatalf("pack referencing a missing tool file must fail verification: %+v", report)
	}
}

func TestExamplePackStaysValidAndPassesFixtureReplay(t *testing.T) {
	store := New(filepath.Join("..", "..", "..", "examples", "device-packs"))
	entries, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ID != "example-light" || !entries[0].Valid {
		t.Fatalf("example pack is not valid: %+v", entries)
	}
	report, err := store.Verify("example-light", VerifyOptions{ReplayFixtures: true})
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Fixtures != 2 {
		t.Fatalf("example pack verification failed: %+v", report)
	}
}
