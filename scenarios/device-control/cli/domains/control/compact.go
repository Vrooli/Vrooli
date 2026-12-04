package control

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

const compactRouteMaxAge = 15 * time.Minute

// compactDevices projects the full inventory payload to one short row per
// device with at least one transport whose latest observation is fresh. A
// transport health label alone is insufficient: it can outlive the observation
// that established it.
func compactDevices(raw []byte, includeUnreachable bool) (map[string]any, error) {
	return compactDevicesAt(raw, includeUnreachable, time.Now().UTC())
}

func compactDevicesAt(raw []byte, includeUnreachable bool, now time.Time) (map[string]any, error) {
	var payload struct {
		Devices []struct {
			ID           string                          `json:"id"`
			Name         string                          `json:"name"`
			Kind         string                          `json:"kind"`
			Status       string                          `json:"status"`
			Health       string                          `json:"health"`
			HealthReason string                          `json:"health_reason"`
			ObservedAt   string                          `json:"observed_at"`
			Capabilities []struct{ Name, Status string } `json:"capabilities"`
			Transports   []struct {
				Name         string `json:"name"`
				StrategyID   string `json:"strategy_id"`
				Health       string `json:"health"`
				ObservedAt   string `json:"observed_at"`
				Capabilities map[string]struct {
					Status string `json:"status"`
				} `json:"capabilities"`
			} `json:"transports"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rows := make([]map[string]any, 0, len(payload.Devices))
	hidden := 0
	for _, device := range payload.Devices {
		deviceFresh := observationFresh(device.ObservedAt, now)
		usable := len(device.Transports) == 0 && deviceFresh && (device.Status == "available" || device.Health == "available")
		for _, transport := range device.Transports {
			if transport.Health == "available" && observationFresh(transport.ObservedAt, now) {
				usable = true
				break
			}
		}
		if !usable && !includeUnreachable {
			hidden++
			continue
		}
		caps := map[string]bool{}
		if len(device.Transports) == 0 && deviceFresh {
			for _, capability := range device.Capabilities {
				if capability.Status == "available" {
					caps[capability.Name] = true
				}
			}
		}
		transports := make([]string, 0, len(device.Transports))
		for _, transport := range device.Transports {
			health := compactTransportHealth(transport.Health, transport.ObservedAt, now)
			transports = append(transports, transport.Name+"("+health+")")
			if transport.Health != "available" || health != "available" {
				continue
			}
			for name, capability := range transport.Capabilities {
				if capability.Status == "available" {
					caps[name] = true
				}
			}
		}
		status := device.Status
		healthValue := device.Health
		reason := device.HealthReason
		if len(device.Transports) == 0 && !deviceFresh && (status == "available" || healthValue == "available") {
			if healthValue == "" {
				healthValue = "unknown"
			}
			if reason == "" {
				reason = "device observation is missing or stale"
			}
			if status == "available" {
				status = "stale"
			}
		}
		row := map[string]any{"id": device.ID, "name": device.Name, "kind": device.Kind, "status": status, "can": userVerbsFor(caps)}
		if healthValue != "" {
			row["health"] = healthValue
		}
		if len(transports) > 0 {
			sort.Strings(transports)
			row["transports"] = transports
		}
		if reason != "" {
			row["reason"] = reason
		}
		rows = append(rows, row)
	}
	out := map[string]any{"devices": rows}
	if hidden > 0 {
		out["hidden_unreachable"] = hidden
		out["hint"] = "device list --all shows unreachable rows; device list --full shows every capability probe"
	}
	return out, nil
}

func observationFresh(raw string, now time.Time) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	observedAt, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || observedAt.IsZero() || observedAt.After(now) {
		return false
	}
	return now.Sub(observedAt) <= compactRouteMaxAge
}

func compactTransportHealth(health, observedAt string, now time.Time) string {
	if health != "available" {
		return health
	}
	if observationFresh(observedAt, now) {
		return health
	}
	if strings.TrimSpace(observedAt) == "" {
		return "unknown-freshness"
	}
	parsed, err := time.Parse(time.RFC3339Nano, observedAt)
	if err != nil || parsed.IsZero() || parsed.After(now) {
		return "unknown-freshness"
	}
	return "stale"
}

// userVerbsFor maps probed capabilities to the one-call verbs they enable.
func userVerbsFor(caps map[string]bool) []string {
	verbs := []string{}
	add := func(verb string, ok bool) {
		if ok {
			verbs = append(verbs, verb)
		}
	}
	add("screenshot", caps["screenshot"])
	add("record", caps["native-recording"] || caps["screen-recording"])
	add("open", caps["app-lifecycle"])
	add("wake", caps["screen-control"])
	add("input", caps["input"])
	add("media", caps["media"])
	add("semantics", caps["semantic-tree"])
	return verbs
}
