package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const tvHardwareProbeTimeout = 15 * time.Second
const tvInputSelectTimeout = 10 * time.Second
const tvInputOperationTimeout = 35 * time.Second

type TVHardwareResult struct {
	DeviceID   string                        `json:"device_id"`
	Transport  string                        `json:"transport"`
	Inspection strategy.TVHardwareInspection `json:"inspection"`
}

type TVInputSelectionRequest struct {
	DeviceID, Actor, LeaseToken, Transport, InputID string
}

type TVInputSelectionResult struct {
	DeviceID       string                         `json:"device_id"`
	Transport      string                         `json:"transport"`
	InputID        string                         `json:"input_id"`
	Outcome        string                         `json:"outcome"`
	DispatchStatus string                         `json:"dispatch_status"`
	ReadbackStatus string                         `json:"readback_status"`
	Verified       bool                           `json:"verified"`
	Before         strategy.TVHardwareInspection  `json:"before"`
	After          *strategy.TVHardwareInspection `json:"after,omitempty"`
	AuditID        string                         `json:"audit_id,omitempty"`
	Reason         string                         `json:"reason,omitempty"`
}

// InspectTVHardware exposes the adapter's source-attributed TV facts without
// changing inputs or claiming that Android screenshots show external HDMI.
func (s *Service) InspectTVHardware(ctx context.Context, deviceID, transport string) (TVHardwareResult, error) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return TVHardwareResult{}, fmt.Errorf("device is required")
	}
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		return TVHardwareResult{}, fmt.Errorf("device transport is unknown")
	}
	inspector, ok := adapter.(strategy.TVHardwareInspector)
	if !ok {
		return TVHardwareResult{}, fmt.Errorf("selected transport does not support TV hardware inventory")
	}
	probeCtx, cancel := context.WithTimeout(ctx, tvHardwareProbeTimeout)
	defer cancel()
	inspection, err := inspector.InspectTVHardware(probeCtx)
	if err != nil {
		return TVHardwareResult{}, err
	}
	return TVHardwareResult{DeviceID: deviceID, Transport: selectedDeviceTransport(s, deviceID, transport), Inspection: inspection}, nil
}

// SelectTVInput is a one-shot, lease-bound exact-input workflow. It requires
// the exact ID in fresh inventory and an adapter-owned selector. After any
// dispatch attempt it reads back once; an adapter error is never retried.
func (s *Service) SelectTVInput(ctx context.Context, request TVInputSelectionRequest) (TVInputSelectionResult, error) {
	request.DeviceID = strings.TrimSpace(request.DeviceID)
	request.Actor = strings.TrimSpace(request.Actor)
	request.LeaseToken = strings.TrimSpace(request.LeaseToken)
	request.Transport = strings.TrimSpace(request.Transport)
	request.InputID = strings.TrimSpace(request.InputID)
	result := TVInputSelectionResult{DeviceID: request.DeviceID, Transport: request.Transport, InputID: request.InputID, Outcome: "failed", DispatchStatus: "not_dispatched", ReadbackStatus: "not_attempted"}
	if request.DeviceID == "" || request.Actor == "" || request.LeaseToken == "" || request.InputID == "" {
		return result, fmt.Errorf("device, actor, lease token, and exact input ID are required")
	}
	session, err := s.sessionToken(ctx, request.DeviceID, request.LeaseToken, false)
	if err != nil {
		return result, fmt.Errorf("validate TV input lease: %w", err)
	}
	if session.Actor != request.Actor {
		return result, fmt.Errorf("TV input actor does not own the device lease")
	}
	opCtx, finish, err := s.registerSessionOperation(ctx, session, request.DeviceID, tvInputOperationTimeout)
	if err != nil {
		return result, fmt.Errorf("admit TV input operation: %w", err)
	}
	defer finish()
	if request.Transport == "" {
		request.Transport = selectedDeviceTransport(s, request.DeviceID, "")
		result.Transport = request.Transport
	}
	adapter, ok := s.strategyForEffect(request.DeviceID, request.Transport)
	if !ok {
		return s.finishTVInputSelection(ctx, session, result, "failed", "selected device transport is unavailable", nil), fmt.Errorf("selected device transport is unavailable")
	}
	inspector, ok := adapter.(strategy.TVHardwareInspector)
	if !ok {
		return s.finishTVInputSelection(ctx, session, result, "unsupported", "selected transport does not support TV hardware inventory", nil), fmt.Errorf("selected transport does not support TV hardware inventory")
	}
	probeCtx, cancel := context.WithTimeout(opCtx, tvInputSelectTimeout)
	defer cancel()
	before, err := inspector.InspectTVHardware(probeCtx)
	if err != nil {
		return s.finishTVInputSelection(ctx, session, result, "failed", "TV input inventory is unavailable", nil), fmt.Errorf("inspect TV inputs before selection: %w", err)
	}
	result.Before = before
	target, found := uniqueTVInput(before.Inputs, request.InputID)
	if !found {
		return s.finishTVInputSelection(ctx, session, result, "rejected", "input ID was not present exactly once in fresh TV inventory", nil), fmt.Errorf("input ID was not present exactly once in fresh TV inventory")
	}
	if !tvInputConnected(target) {
		return s.finishTVInputSelection(ctx, session, result, "rejected", "input connection state is not explicitly connected", nil), fmt.Errorf("input connection state is not explicitly connected")
	}
	if before.CurrentInput.Status == strategy.HardwareFactObserved && before.CurrentInput.Value == target.ID {
		result.Outcome, result.DispatchStatus, result.ReadbackStatus, result.Verified = "already_selected", "not_dispatched", "verified", true
		return s.finishTVInputSelection(ctx, session, result, result.Outcome, "", nil), nil
	}
	selector, ok := adapter.(strategy.TVInputSelector)
	if !ok {
		return s.finishTVInputSelection(ctx, session, result, "unsupported", "selected TV transport has no exact-input selector; no input command was sent", nil), fmt.Errorf("selected TV transport has no exact-input selector")
	}
	dispatchCtx, dispatchCancel := context.WithTimeout(opCtx, tvInputSelectTimeout)
	dispatchErr := selector.SelectTVInput(dispatchCtx, target.ID)
	dispatchCancel()
	if dispatchErr == nil {
		result.DispatchStatus = "accepted"
	} else {
		result.DispatchStatus = "uncertain"
	}
	readCtx, readCancel := context.WithTimeout(opCtx, tvInputSelectTimeout)
	after, readErr := inspector.InspectTVHardware(readCtx)
	readCancel()
	if readErr != nil {
		result.ReadbackStatus = "unavailable"
	} else {
		result.After = &after
		if after.CurrentInput.Status == strategy.HardwareFactObserved && after.CurrentInput.Value == target.ID {
			result.ReadbackStatus, result.Verified = "verified", true
		} else if after.CurrentInput.Status == strategy.HardwareFactObserved {
			result.ReadbackStatus = "mismatch"
		} else {
			result.ReadbackStatus = "unavailable"
		}
	}
	if dispatchErr != nil {
		result.Outcome, result.Reason = "failed_uncertain", "input dispatch returned an error; readback was performed once and the effect was not replayed"
		return s.finishTVInputSelection(ctx, session, result, result.Outcome, result.Reason, dispatchErr), fmt.Errorf("TV input dispatch failed; command was not retried: %w", dispatchErr)
	}
	if readErr != nil {
		result.Outcome, result.Reason = "failed", "input command was accepted but fresh current-input readback failed"
		return s.finishTVInputSelection(ctx, session, result, result.Outcome, result.Reason, readErr), fmt.Errorf("read back selected TV input: %w", readErr)
	}
	if !result.Verified {
		result.Outcome, result.Reason = "failed", "input command was accepted but fresh current-input readback did not match the requested input"
		return s.finishTVInputSelection(ctx, session, result, result.Outcome, result.Reason, nil), fmt.Errorf("requested TV input was not verified")
	}
	result.Outcome = "passed"
	return s.finishTVInputSelection(ctx, session, result, result.Outcome, "", nil), nil
}

func uniqueTVInput(inputs []strategy.TVHardwareInput, id string) (strategy.TVHardwareInput, bool) {
	var matched strategy.TVHardwareInput
	count := 0
	for _, input := range inputs {
		if input.ID == id {
			matched = input
			count++
		}
	}
	return matched, count == 1
}

func tvInputConnected(input strategy.TVHardwareInput) bool {
	if input.Status != strategy.HardwareFactObserved || input.State.Status != strategy.HardwareFactObserved {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(input.State.Value)) {
	case "connected", "active":
		return true
	default:
		return false
	}
}

func selectedDeviceTransport(s *Service, deviceID, requested string) string {
	if strings.TrimSpace(requested) != "" {
		return strings.TrimSpace(requested)
	}
	if record, found := s.devices.Get(deviceID); found {
		return record.Transport
	}
	return ""
}

func (s *Service) finishTVInputSelection(ctx context.Context, session Session, result TVInputSelectionResult, outcome, reason string, operationErr error) TVInputSelectionResult {
	result.Outcome = outcome
	if reason != "" {
		result.Reason = reason
	}
	auditOutcome := outcome
	if operationErr != nil && auditOutcome == "passed" {
		auditOutcome = "failed"
	}
	causationID := uuid.NewString()
	audit := Audit{ID: uuid.NewString(), Actor: session.Actor, DeviceID: result.DeviceID, Transport: result.Transport, CausationID: causationID, LeaseID: session.ID, Verb: "tv-input-select", Outcome: auditOutcome, CreatedAt: time.Now().UTC(), RedactionVerified: true, Interactive: true, EvidenceBacked: result.Verified, Details: map[string]string{"input_id": result.InputID, "dispatch_status": result.DispatchStatus, "readback_status": result.ReadbackStatus, "verified": fmt.Sprint(result.Verified)}}
	s.journal.Append(ctx, audit)
	result.AuditID = audit.ID
	return result
}
