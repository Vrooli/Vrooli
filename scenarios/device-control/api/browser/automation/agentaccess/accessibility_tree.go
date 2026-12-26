package agentaccess

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

// AccessibilityTree performs one View-authorized AX observation through the
// existing owned session. Personal Chrome advertises its bounded control list
// on the live, user-approved tab handshake, independently of the driver.
func (b *Broker) AccessibilityTree(ctx context.Context, sessionID string) (*driver.AccessibilityTreeResponse, error) {
	if strings.HasPrefix(sessionID, workspaceHandlePrefix) {
		return b.workspaceAccessibilityTree(ctx, sessionID)
	}
	e, err := b.get(sessionID)
	if err != nil {
		return nil, err
	}
	if err := b.lockEntry(ctx, e); err != nil {
		return nil, err
	}
	defer e.opMu.Unlock()
	if !e.profile.View {
		return nil, sessionpermission.ErrDenied
	}
	if e.session == nil {
		response, err := b.observeSelectedControls(ctx, e)
		if err != nil {
			return nil, err
		}
		return b.completeTreeObservation(ctx, e, response), nil
	}
	rows, err := b.Capabilities(ctx, []sessionpermission.Capability{
		sessionpermission.CapabilityObserve,
		sessionpermission.CapabilityAccessibilityTree,
	})
	if err != nil {
		return nil, err
	}
	qualified := false
	for _, row := range rows {
		if string(row.Backend) == e.backend {
			qualified = row.Accepted && row.Qualified
			break
		}
	}
	if !qualified {
		return nil, fmt.Errorf("accessibility tree capability is not live-qualified for backend %q", e.backend)
	}
	response, err := e.session.ObserveAccessibilityTree(ctx, "")
	if err != nil {
		return nil, err
	}
	return b.completeTreeObservation(ctx, e, response), nil
}

func (b *Broker) completeTreeObservation(ctx context.Context, e *entry, response *driver.AccessibilityTreeResponse) *driver.AccessibilityTreeResponse {
	b.addEvidenceBytes(e, evidencePayloadSize(response))
	b.record(e, TraceEvent{Kind: "observation", OccurredAt: time.Now().UTC(), URL: safeOrigin(response.Tree.URL)})
	if evidenceErr := b.recordActionEvidence(ctx, e, "observe", "completed"); evidenceErr != nil {
		response.EvidenceWarning = evidenceErr.Error()
	}
	return response
}
