package machines

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	"vrooli-bridge/internal/desktoplink"
	"vrooli-bridge/internal/registry"
)

type pairedUpdater struct {
	*desktoplink.Manager
	updates int
	target  registry.Enrollment
}

func (p *pairedUpdater) UpdatePairedAgent(_ context.Context, e registry.Enrollment, dry bool) (desktoplink.UpdateReceipt, error) {
	p.target = e
	if dry {
		return desktoplink.UpdateReceipt{}, nil
	}
	p.updates++
	return desktoplink.UpdateReceipt{Changed: true, BuildSHA256: "fixture-build", InstalledSHA256: "fixture-install"}, nil
}

func TestPairedAgentRPCRequiresOwnerAndExactReviewedEnrollment(t *testing.T) {
	updates := &pairedUpdater{}
	audit := &fakeAuditAppender{}
	handler := NewConnectHandler(Deps{DesktopLinks: updates, Audit: audit})
	req := connect.NewRequest(&machinesv1.UpdatePairedAgentRequest{})
	_, err := handler.UpdatePairedAgent(context.Background(), req)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	for _, invalid := range []*machinesv1.ReviewedEnrollment{
		nil, {MachineId: "machine", NodeId: "node"}, {MachineId: "machine", EnrollmentGeneration: 8}, {NodeId: "node", EnrollmentGeneration: 8}, {MachineId: "machine", NodeId: "node", EnrollmentGeneration: -2},
	} {
		req.Msg.Enrollment = invalid
		_, err := handler.UpdatePairedAgent(machineOwnerContext(), req)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	req.Msg.Enrollment = &machinesv1.ReviewedEnrollment{MachineId: "machine", NodeId: "node", EnrollmentGeneration: 8}
	req.Header().Set("X-Dry-Run", "true")
	preview, err := handler.UpdatePairedAgent(machineOwnerContext(), req)
	require.NoError(t, err)
	require.True(t, preview.Msg.DryRun)
	require.False(t, preview.Msg.Changed)
	require.Zero(t, updates.updates)
	require.Empty(t, audit.events)
	req.Header().Del("X-Dry-Run")
	response, err := handler.UpdatePairedAgent(machineOwnerContext(), req)
	require.NoError(t, err)
	require.Equal(t, 1, updates.updates)
	require.Equal(t, registry.Enrollment{MachineID: "machine", NodeID: "node", Generation: 8}, updates.target)
	require.True(t, response.Msg.Changed && response.Msg.Connected)
	require.False(t, response.Msg.DryRun)
	require.Equal(t, req.Msg.Enrollment, response.Msg.Enrollment)
	require.Len(t, audit.events, 1)
	require.Equal(t, "update-agent", audit.events[0].Action)
	require.Contains(t, audit.events[0].Detail, "generation=8")
}
