//go:build !linux

package lifecycle

import (
	"context"
	"net"

	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

func ServeHostLifecycle(context.Context, string, commonconnect.LifecycleMaintenanceServiceHandler) error {
	return ErrHostLifecycleUnsupported
}

func DialHostLifecycle(context.Context, uint32, string, int) (net.Conn, error) {
	return nil, ErrHostLifecycleUnsupported
}
