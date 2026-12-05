// Package qemu provides the operator client for disposable QEMU references
// owned by Compute Manager.
package qemu

import (
	"context"

	"connectrpc.com/connect"
	qemuv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/qemu"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/qemu/qemuv1connect"
	"scenario-to-cloud/cli/internal/transport"
)

// Client calls Scenario-to-Cloud's generated QEMU consumer boundary. It does
// not own a provider or create a local guest directly.
type Client struct {
	service qemuv1connect.QEMUServiceClient
}

func NewClient(tr transport.Transport) *Client {
	return &Client{service: qemuv1connect.NewQEMUServiceClient(tr.HTTP, tr.BaseURL)}
}

func (c *Client) Acquire(ctx context.Context, request *qemuv1.AcquireRequest) (*qemuv1.InstanceReference, error) {
	response, err := c.service.Acquire(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (c *Client) Get(ctx context.Context, id string) (*qemuv1.InstanceReference, error) {
	response, err := c.service.Get(ctx, connect.NewRequest(&qemuv1.GetRequest{InstanceId: id}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (c *Client) Release(ctx context.Context, id string) (*qemuv1.ReleaseResponse, error) {
	response, err := c.service.Release(ctx, connect.NewRequest(&qemuv1.ReleaseRequest{InstanceId: id}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}
