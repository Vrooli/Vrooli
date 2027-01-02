// Package rpc centralizes the error boundary around generated unary clients.
// Streaming calls, owner waits and requests with custom headers stay explicit.
package rpc

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
)

// Call preserves the generated request and response types. Handlers validate
// the fields they use after the transport has supplied a response.
func Call[Req, Res any](operation string, send func(context.Context, *connect.Request[Req]) (*connect.Response[Res], error), message *Req) (*Res, error) {
	resp, err := send(context.Background(), connect.NewRequest(message))
	if err != nil {
		return nil, cliapp.WrapAPIError(operation, err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("%s: server returned no response", operation)
	}
	return resp.Msg, nil
}
