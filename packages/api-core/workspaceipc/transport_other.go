//go:build !linux

package workspaceipc

import (
	"context"
	"net"
	"net/http"
)

func Serve(context.Context, string, string, http.Handler) (func(), error) {
	return nil, errUnavailable
}

func dialProvider(context.Context, string) (net.Conn, error) {
	return nil, errUnavailable
}
