package control

import (
	"encoding/json"
	"testing"
	"time"
)

var compactNow = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func TestCompactDevicesUsesFreshDegradedTransportAndPreservesReason(t *testing.T) {
	raw := []byte(`{"devices":[{"id":"tv-1","name":"Living room TV","kind":"android-tv","status":"degraded","health":"degraded","health_reason":"Cast timed out; ADB remains available","observed_at":"2026-12-02T11:59:00Z","capabilities":[],"transports":[{"name":"adb","health":"available","observed_at":"2026-12-02T11:59:00Z","capabilities":{"screenshot":{"status":"available"},"input":{"status":"available"}}},{"name":"cast","health":"unavailable","capabilities":{}}]}]}`)
	result, err := compactDevicesAt(raw, false, compactNow)
	if err != nil {
		t.Fatal(err)
	}
	rows, ok := result["devices"].([]map[string]any)
	if !ok {
		t.Fatalf("devices has type %T, want []map[string]any", result["devices"])
	}
	if len(rows) != 1 {
		t.Fatalf("compact list has %d rows, want the device with its fresh ADB transport", len(rows))
	}
	row := rows[0]
	if row["status"] != "degraded" || row["health"] != "degraded" {
		t.Fatalf("row lost device health state: %#v", row)
	}
	if row["reason"] != "Cast timed out; ADB remains available" {
		t.Fatalf("row lost device health reason: %#v", row)
	}
	verbs, ok := row["can"].([]string)
	if !ok || len(verbs) != 2 || verbs[0] != "screenshot" || verbs[1] != "input" {
		t.Fatalf("row did not retain verbs from the fresh available transport: %#v", row["can"])
	}

	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["hidden_unreachable"] != nil {
		t.Fatalf("usable degraded device was counted as hidden: %#v", decoded)
	}
}

func TestCompactDevicesDoesNotAdvertiseStaleOrUnknownFreshnessRoutes(t *testing.T) {
	raw := []byte(`{"devices":[{"id":"tv-2","name":"Offline TV","kind":"android-tv","status":"degraded","health":"degraded","health_reason":"Last route observation expired","observed_at":"2026-12-02T11:40:00Z","transports":[{"name":"adb","health":"available","observed_at":"2026-12-02T11:40:00Z","capabilities":{"input":{"status":"available"}}},{"name":"cast","health":"available","capabilities":{"media":{"status":"available"}}}]}]}`)
	result, err := compactDevicesAt(raw, false, compactNow)
	if err != nil {
		t.Fatal(err)
	}
	if rows := result["devices"].([]map[string]any); len(rows) != 0 {
		t.Fatalf("stale or unknown transport was treated as usable: %#v", rows)
	}
	if result["hidden_unreachable"] != 1 {
		t.Fatalf("unusable device was not counted as hidden: %#v", result)
	}

	result, err = compactDevicesAt(raw, true, compactNow)
	if err != nil {
		t.Fatal(err)
	}
	rows := result["devices"].([]map[string]any)
	if len(rows) != 1 {
		t.Fatalf("--all returned %d devices, want 1", len(rows))
	}
	if verbs := rows[0]["can"].([]string); len(verbs) != 0 {
		t.Fatalf("verbs were inferred from stale or unknown-freshness transports: %#v", verbs)
	}
	if rows[0]["reason"] != "Last route observation expired" {
		t.Fatalf("stale row lost failure reason: %#v", rows[0])
	}
	transports := rows[0]["transports"].([]string)
	if len(transports) != 2 || transports[0] != "adb(stale)" || transports[1] != "cast(unknown-freshness)" {
		t.Fatalf("row did not preserve freshness distinctions: %#v", transports)
	}
}

func TestCompactDevicesUsesOnlyFreshCapabilitiesWhenRoutesDiffer(t *testing.T) {
	raw := []byte(`{"devices":[{"id":"phone","name":"Phone","kind":"physical","status":"degraded","health":"degraded","health_reason":"USB observation is stale; wireless is fresh","transports":[{"name":"usb","health":"available","observed_at":"2026-12-02T11:30:00Z","capabilities":{"screenshot":{"status":"available"},"input":{"status":"available"}}},{"name":"wireless","health":"available","observed_at":"2026-12-02T11:59:00Z","capabilities":{"input":{"status":"available"}}}]}]}`)
	result, err := compactDevicesAt(raw, false, compactNow)
	if err != nil {
		t.Fatal(err)
	}
	rows := result["devices"].([]map[string]any)
	if len(rows) != 1 {
		t.Fatalf("fresh wireless route was lost: %#v", result)
	}
	verbs := rows[0]["can"].([]string)
	if len(verbs) != 1 || verbs[0] != "input" {
		t.Fatalf("capabilities leaked from stale USB route: %#v", verbs)
	}
}

func TestCompactDevicesWithoutTransportRequiresFreshDeviceObservation(t *testing.T) {
	raw := []byte(`{"devices":[{"id":"desktop","name":"Desktop","kind":"desktop","status":"available","health":"available","health_reason":"Host was not refreshed","observed_at":"2026-12-02T11:30:00Z","capabilities":[{"name":"screenshot","status":"available"}]}]}`)
	result, err := compactDevicesAt(raw, true, compactNow)
	if err != nil {
		t.Fatal(err)
	}
	rows := result["devices"].([]map[string]any)
	if len(rows) != 1 {
		t.Fatalf("--all omitted stale device row: %#v", result)
	}
	if rows[0]["status"] != "stale" || rows[0]["reason"] != "Host was not refreshed" {
		t.Fatalf("stale device status/reason not preserved: %#v", rows[0])
	}
	if verbs := rows[0]["can"].([]string); len(verbs) != 0 {
		t.Fatalf("stale device-level capability advertised: %#v", verbs)
	}
}
