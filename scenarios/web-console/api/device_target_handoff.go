package main

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

type deviceTargetDecision struct {
	TargetID     string    `json:"target_id"`
	RunID        uuid.UUID `json:"run_id"`
	OwnerKey     string    `json:"owner_key"`
	GrantReceipt string    `json:"grant_receipt"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type deviceTargetOwnerHandoff struct {
	ControlID string               `json:"control_id"`
	Decision  deviceTargetDecision `json:"decision"`
}

func (r *webConsoleBrowserPaneReceiptResolver) authorizeDeviceTargetHandoff(ctx context.Context, target string, selection browserTargetHandoffSelection) (deviceTargetDecision, error) {
	var decision deviceTargetDecision
	owner, err := r.requestWorkspaceHandoff(ctx, "/api/v1/device/targets/authorize", target, selection, &decision)
	if err != nil {
		return deviceTargetDecision{}, err
	}
	if decision.TargetID != target || !matchesWorkspaceHandoff(selection, owner, decision.OwnerKey, decision.GrantReceipt, decision.RunID, decision.ExpiresAt) {
		return deviceTargetDecision{}, errors.New("Agent Manager device handoff decision did not match the target")
	}
	return decision, nil
}
