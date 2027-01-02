package ops

import (
	. "audio-tools/internal/evidence"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// CanaryProbe supplies fresh canary measurements for a drifted condition.
type CanaryProbe interface {
	Probe(ctx context.Context, req CanaryProbeRequest) ([]ProducerRecord, error)
}

// CanaryProbeRequest is passed to a probe on drift.
type CanaryProbeRequest struct {
	Job         Job           `json:"job"`
	Platform    string        `json:"platform"`
	Condition   string        `json:"condition"`
	DeviceClass string        `json:"device_class"`
	Store       *Store        `json:"-"`
	Sensors     SensorConfig  `json:"-"`
	Rule        SelectionRule `json:"-"`
}

// CanaryRequest starts or skips a drift canary.
type CanaryRequest struct {
	Job         Job         `json:"job"`
	Platform    string      `json:"platform"`
	DeviceClass string      `json:"device_class"`
	Trigger     string      `json:"trigger"`
	Probe       CanaryProbe `json:"-"`
}

// FileCanaryProbe is a data-driven probe that re-runs the sensors over a
// producer-record JSON list for the drifted condition.
type FileCanaryProbe struct {
	Path string
}

// NewFileCanaryProbe builds a probe from a producer-record JSON file.
func NewFileCanaryProbe(path string) *FileCanaryProbe { return &FileCanaryProbe{Path: path} }

// Probe reads and returns fresh canary producer records.
func (p *FileCanaryProbe) Probe(_ context.Context, req CanaryProbeRequest) ([]ProducerRecord, error) {
	if p == nil || strings.TrimSpace(p.Path) == "" {
		return nil, errors.New("canary probe file path is empty")
	}
	raw, err := os.ReadFile(p.Path)
	if err != nil {
		return nil, err
	}
	var records []ProducerRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, fmt.Errorf("parse canary probe: %w", err)
	}
	for i := range records {
		if records[i].Platform == "" {
			records[i].Platform = req.Platform
		}
		if records[i].Condition == "" {
			records[i].Condition = req.Condition
		}
		if records[i].Job == "" {
			records[i].Job = req.Job
		}
	}
	return records, nil
}

// RunCanary checks the previous canary's device class. When the device class
// drifts (for example gpu -> cpu), it re-runs the canary probe, updates the
// condition's evidence through the normal sensor/store path, recomputes the
// selection table, and records either the changed table or why it did not
// change. It never changes the selection rule or code.
func RunCanary(ctx context.Context, store *Store, sensors SensorConfig, rule SelectionRule, req CanaryRequest) (CanaryRun, error) {
	if store == nil {
		return CanaryRun{}, errors.New("canary requires an evidence store")
	}
	if req.Job == "" || req.Platform == "" {
		return CanaryRun{}, errors.New("canary requires job and platform")
	}
	if req.DeviceClass == "" {
		req.DeviceClass = DetectDeviceClass("")
	}
	if req.Trigger == "" {
		req.Trigger = "device_class_change"
	}
	latest, err := store.LatestCanaryRun(ctx, req.Job, req.Platform)
	if err != nil {
		return CanaryRun{}, err
	}
	previous := ""
	if latest != nil {
		previous = latest.Condition
		// A failed probe is auditable but cannot advance the measured baseline.
		if latest.Status == "error" {
			previous = latest.PreviousCondition
		}
	}
	drift := previous != "" && previous != req.DeviceClass
	run := CanaryRun{
		Job: req.Job, Platform: req.Platform, Condition: req.DeviceClass, PreviousCondition: previous,
		DeviceClass: req.DeviceClass, Trigger: req.Trigger, RunAt: nowRFC3339(),
	}

	if latest == nil {
		table, err := SelectionTable(ctx, store, rule, req.Job, req.Platform, []string{req.DeviceClass})
		if err != nil {
			return CanaryRun{}, err
		}
		run.Status = "baseline"
		run.Changed = false
		run.Table = map[string]any{"before": nil, "after": table[req.DeviceClass], "conditions": table}
		run.Reason = fmt.Sprintf("baseline canary recorded for %s on %s/%s; a device class drift will re-run the canary", req.Job, req.Platform, req.DeviceClass)
		return store.RecordCanaryRun(ctx, run)
	}
	if !drift {
		table, err := SelectionTable(ctx, store, rule, req.Job, req.Platform, []string{req.DeviceClass})
		if err != nil {
			return CanaryRun{}, err
		}
		run.Status = "no-drift"
		run.Changed = false
		run.Table = map[string]any{"before": table[req.DeviceClass], "after": table[req.DeviceClass], "conditions": table}
		run.Reason = fmt.Sprintf("no device drift (still %s); canary not re-run", req.DeviceClass)
		return store.RecordCanaryRun(ctx, run)
	}

	beforeTable, err := SelectionTable(ctx, store, rule, req.Job, req.Platform, []string{previous})
	if err != nil {
		return CanaryRun{}, err
	}
	before := beforeTable[previous]

	if err := measureDrift(ctx, req.Probe, CanaryProbeRequest{
		Job: req.Job, Platform: req.Platform, Condition: req.DeviceClass,
		DeviceClass: req.DeviceClass, Store: store, Sensors: sensors, Rule: rule,
	}); err != nil {
		run.Status = "error"
		run.Table = map[string]any{"before": before, "after": nil}
		run.Reason = fmt.Sprintf("drift %s->%s detected but canary probe failed: %v", previous, req.DeviceClass, err)
		recorded, recordErr := store.RecordCanaryRun(ctx, run)
		return recorded, errors.Join(fmt.Errorf("canary probe: %w", err), recordErr)
	}
	afterTable, err := SelectionTable(ctx, store, rule, req.Job, req.Platform, []string{req.DeviceClass})
	if err != nil {
		return CanaryRun{}, err
	}
	after := afterTable[req.DeviceClass]
	changed := tableRowDiffers(before, after)
	run.Status = "reran"
	run.Changed = changed
	run.Table = map[string]any{"before": before, "after": after, "conditions": mergeTable(beforeTable, afterTable)}
	if changed {
		run.Reason = fmt.Sprintf("canary re-ran after device drift %s->%s: table changed from route=%v (degraded=%v) to route=%v (degraded=%v)",
			previous, req.DeviceClass, before["route_id"], before["degraded"], after["route_id"], after["degraded"])
	} else {
		run.Reason = fmt.Sprintf("canary re-ran after device drift %s->%s: selection unchanged at route=%v because the decision still has degraded=%v; %s",
			previous, req.DeviceClass, after["route_id"], after["degraded"], after["reason"])
	}
	return store.RecordCanaryRun(ctx, run)
}

func measureDrift(ctx context.Context, probe CanaryProbe, req CanaryProbeRequest) error {
	if probe == nil {
		return errors.New("device drift requires a measurement probe")
	}
	records, err := probe.Probe(ctx, req)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		return errors.New("probe returned no measurements")
	}
	return req.Store.Record(ctx, func(batch Recorder) error {
		for i, rec := range records {
			if rec.Job != req.Job || rec.Platform != req.Platform || rec.Condition != req.Condition {
				return fmt.Errorf("measurement %d does not match %s/%s/%s", i+1, req.Job, req.Platform, req.Condition)
			}
			if _, err := ingestProducer(ctx, batch, req.Sensors, rec); err != nil {
				return fmt.Errorf("measurement %d: %w", i+1, err)
			}
		}
		return nil
	})
}

func tableRowDiffers(before, after map[string]any) bool {
	if before == nil || after == nil {
		return before != nil || after != nil
	}
	return before["route_id"] != after["route_id"] || before["degraded"] != after["degraded"]
}

func mergeTable(a, b map[string]map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
