package computemanager

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

type stagingTargetKey struct{}

type stagingResolver interface {
	ResolveStagingTarget(context.Context, *connect.Request[releasesv1.ResolveStagingTargetRequest]) (*connect.Response[releasesv1.ResolveStagingTargetResponse], error)
}

type stagingTarget struct {
	client  stagingResolver
	binding *releasesv1.ResolveStagingTargetRequest
}

// WithStagingTarget scopes both inventory reads around Bridge verification to
// one deployment. It grants no listing, ordering or lifecycle authority.
func WithStagingTarget(ctx context.Context, client stagingResolver, binding *releasesv1.ResolveStagingTargetRequest) context.Context {
	return context.WithValue(ctx, stagingTargetKey{}, stagingTarget{client, binding})
}

func (c *Client) readInstance(ctx context.Context, id string) (*instancev1.GetInstanceResponse, error) {
	if stage, ok := ctx.Value(stagingTargetKey{}).(stagingTarget); ok {
		return stage.read(ctx, id)
	}
	service, err := c.inventoryService(ctx)
	if err != nil {
		return nil, err
	}
	response, err := service.GetInstance(ctx, connect.NewRequest(&instancev1.GetInstanceRequest{Id: id}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (s stagingTarget) read(ctx context.Context, id string) (*instancev1.GetInstanceResponse, error) {
	if s.client == nil || id == "" || id != s.binding.GetInstanceId() {
		return nil, errors.New("staging deployment does not name this server")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	reply, err := s.client.ResolveStagingTarget(ctx, connect.NewRequest(s.binding))
	if err != nil || reply == nil || reply.Msg.GetOperationId() != s.binding.OperationId {
		return nil, errors.New("Deployment Manager could not verify the active staging handoff")
	}
	server := reply.Msg.GetInstance()
	if server.GetId() != id || server.GetBridgeMachineId() == "" || "machine:"+server.GetBridgeMachineId() != s.binding.TargetId {
		return nil, errors.New("Deployment Manager returned a different staging server")
	}
	return &instancev1.GetInstanceResponse{Instance: server}, nil
}
