package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/performance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const performanceProbeTimeout = 45 * time.Second

// PerformanceResult is one read-only performance observation with its triage
// and, when a baseline is supplied, the measured change since that baseline.
type PerformanceResult struct {
	DeviceID   string                       `json:"device_id"`
	Transport  string                       `json:"transport"`
	Snapshot   strategy.PerformanceSnapshot `json:"snapshot"`
	Triage     performance.Report           `json:"triage"`
	Comparison *performance.Comparison      `json:"comparison,omitempty"`
}

// InspectPerformance collects a bounded performance snapshot from the selected
// transport, ranks what is wrong, and optionally compares it to a baseline the
// caller previously observed. Observation never mutates the device and needs no
// input lease; the transport must declare the performance capability.
func (s *Service) InspectPerformance(ctx context.Context, deviceID, transport string, query strategy.PerformanceQuery, baseline *strategy.PerformanceSnapshot) (PerformanceResult, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return PerformanceResult{}, fmt.Errorf("device is required")
	}
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		return PerformanceResult{}, fmt.Errorf("device transport is unknown")
	}
	observer, ok := adapter.(strategy.PerformanceObserver)
	if !ok {
		return PerformanceResult{}, &strategy.AvailabilityError{
			Reason:     "selected transport does not support performance observation",
			NextAction: "Select a transport that declares the performance capability.",
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, performanceProbeTimeout)
	defer cancel()
	snapshot, err := observer.ObservePerformance(probeCtx, query)
	if err != nil {
		return PerformanceResult{}, fmt.Errorf("observe performance: %w", err)
	}
	snapshot.Transport = selectedDeviceTransport(s, deviceID, transport)
	result := PerformanceResult{
		DeviceID:  deviceID,
		Transport: snapshot.Transport,
		Snapshot:  snapshot,
		Triage:    performance.Triage(snapshot),
	}
	if baseline != nil {
		comparison := performance.Compare(deviceID, *baseline, snapshot)
		result.Comparison = &comparison
	}
	return result, nil
}
