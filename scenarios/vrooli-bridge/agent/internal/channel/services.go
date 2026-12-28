package channel

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// handleServiceCommand runs one step for a listed program and reports what is
// true afterwards. The host refuses what this computer may not run.
func (c *Client) handleServiceCommand(command *companionv1.CompanionCommand) {
	if !validCompanionCommand(command) || command.GetNodeId() != c.cfg.NodeID || command.GetServiceId() == "" {
		return
	}
	ctx := c.baseCtxOrBackground()
	response := &companionv1.CompanionResponse{State: companionv1.CompanionState_COMPANION_STATE_FAILED, ReasonCode: "services_unavailable", Recovery: "update_the_agent", ObservedAt: timestamppb.Now()}
	if c.services != nil {
		response = c.services.Handle(ctx, command)
	}
	response.OperationId, response.NodeId, response.ServiceId = command.GetOperationId(), c.cfg.NodeID, command.GetServiceId()
	c.logger.Printf("channel: service %q %s: %s %s", command.GetServiceId(), command.GetKind(), response.GetState(), response.GetReasonCode())
	if c.companionReporter == nil {
		return
	}
	if err := c.companionReporter.ReportCompanionResponse(ctx, response); err != nil {
		c.logger.Printf("channel: service response report failed: %v", err)
	}
}

// ReadServiceBinary fetches one part of the program this node was told to
// install, over its own signed connection.
func (c *Client) ReadServiceBinary(ctx context.Context, operation string, offset int64) ([]byte, error) {
	if c.cred == nil {
		return nil, fmt.Errorf("this node is not paired")
	}
	req := connect.NewRequest(&presencev1.ReadServiceBinaryRequest{OperationId: operation, NodeId: c.cfg.NodeID, Offset: offset})
	for key, value := range c.cred.Headers(c.cfg.NodeID, c.now().UTC()) {
		req.Header().Set(key, value)
	}
	resp, err := c.rpc.ReadServiceBinary(ctx, req)
	if err != nil {
		return nil, err
	}
	return resp.Msg.GetData(), nil
}
