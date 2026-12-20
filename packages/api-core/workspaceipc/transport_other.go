//go:build !linux

package workspaceipc

import (
	"context"
	"net"
	"net/http"
)

func serveProvider(context.Context, string, string, http.Handler) (func(), error) {
	return nil, errUnavailable
}

func dialProvider(context.Context, string) (net.Conn, error) {
	return nil, errUnavailable
}

func servePair(context.Context, string, string, http.Handler) (func(), error) {
	return nil, errUnavailable
}

func dialPair(context.Context, string, string) (net.Conn, error) {
	return nil, errUnavailable
}
